package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/store"
)

func egressTestDB(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.OpenWithCredentialKey(t.Context(), filepath.Join(t.TempDir(), "pool.db"), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestEgressAllProviders(t *testing.T) {
	s := newTestServerNoAdapter(t)
	for _, family := range s.registry.Families() {
		t.Run(family, func(t *testing.T) {
			a := s.newEgressRoute(family, "socks5://127.0.0.1:1080")
			if family == "muse-app" || family == "muse-code" {
				if a != nil {
					t.Fatal("client bridge must not claim fixed proxy support")
				}
				return
			}
			b := s.newEgressRoute(family, "socks5://127.0.0.1:1080")
			shared, _ := s.registry.Lookup(family)
			if a == nil || b == nil || a.adapter.Family() != family || a.adapter == b.adapter || a.adapter == shared {
				t.Fatal("missing dedicated adapter")
			}
		})
	}
}

func TestEgressWorkBuddyIsolation(t *testing.T) {
	st := egressTestDB(t)
	cfg := testConfig(t)
	var hits [3]atomic.Int32
	proxy := func(i int) string {
		p := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "CONNECT" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
				t.Error("unexpected proxy request")
			}
			if i == 0 && r.Header.Get("Proxy-Authorization") == "" {
				t.Error("missing proxy auth")
			}
			hits[i].Add(1)
			w.WriteHeader(502)
		}))
		t.Cleanup(p.Close)
		return p.URL
	}
	cfg.Upstream.ProxyURL = proxy(2)
	opts := Options{Config: cfg, Store: st, APIKey: "rp_test"}
	s := New(opts)
	defer func() { s.Close() }()
	for i, id := range []string{"acc_a", "acc_b"} {
		seedCredential(t, st, id, "workbuddy")
		s.reloadAccounts()
		raw := proxy(i)
		if i == 0 {
			raw = strings.Replace(raw, "://", "://proxyname:privatevalue@", 1)
		}
		res := callComplete(t, s, "PUT", "/admin/accounts/"+id+"/egress", fmt.Sprintf(`{"proxy_url":%q}`, raw))
		if res.Code != 200 || strings.Contains(res.Body.String(), "privatevalue") || strings.Contains(res.Body.String(), "proxyname") {
			t.Fatalf("bind %s: %d", id, res.Code)
		}
	}
	s.Close()
	s = New(opts)
	res := callComplete(t, s, "GET", "/admin/accounts", "")
	if strings.Contains(res.Body.String(), "privatevalue") || !strings.Contains(res.Body.String(), `"endpoint"`) {
		t.Fatal("unexpected account view")
	}
	if _, err := s.registry.LookupForAccount("openai", "acc_a"); err == nil {
		t.Fatal("wrong family fell back")
	}
	cred := provider.Credential{Fields: map[string]string{"uid": "123", "access_token": "dummy", "refresh_token": "fake", "domain": "www.codebuddy.cn"}}
	for i, id := range []string{"acc_a", "acc_b"} {
		client := s.workbuddyLoginClient(id)
		if client == nil || client == s.workbuddyLoginClient() {
			t.Fatal("expected independent login client")
		}
		path := "/admin/accounts/" + id + "/egress"
		req := &provider.ChatRequest{Model: "test", Messages: []provider.Message{{Role: "user", Content: []byte(`"hello"`)}}}
		for name, run := range map[string]func(){
			"chat":    func() { client.ChatNonStream(t.Context(), cred, req) },
			"stream":  func() { client.ChatStream(t.Context(), cred, req) },
			"catalog": func() { client.FetchCatalog(t.Context(), cred) },
			"checkin": func() { client.Checkin(t.Context(), cred) },
			"quota":   func() { client.FetchQuota(t.Context(), cred) },
			"renew":   func() { client.Refresh(t.Context(), cred) },
			"reauthorize": func() {
				callComplete(t, s, "POST", "/admin/accounts/login/start", fmt.Sprintf(`{"account_id":%q}`, id))
			},
			"probe": func() {
				if callComplete(t, s, "POST", path+"/test", "{}").Code != 502 {
					t.Fatal("proxy outage hidden")
				}
			},
		} {
			before, other := hits[i].Load(), hits[1-i].Load()
			run()
			if hits[i].Load() <= before || hits[1-i].Load() != other || hits[2].Load() != 0 {
				t.Errorf("%s: incorrect route %d: %d %d %d", name, i, hits[0].Load(), hits[1].Load(), hits[2].Load())
			}
		}
	}
	path := "/admin/accounts/acc_a/egress"
	for _, body := range []string{`{}`, `{"proxy_url":"bad-secret"}`, `{"proxy_url":"http://a:0"}`, `{"proxy_url":"http://a:80/path"}`, `{"proxy_url":"ftp://a:80"}`, `{"proxy_url":"http://a:80","inherit":true}`, `{"proxy_url":"http://a:80?token=x"}`} {
		if res := callComplete(t, s, "PUT", path, body); res.Code != 400 || strings.Contains(res.Body.String(), "bad-secret") {
			t.Fatal("invalid update")
		}
	}
	a, b := s.egress.get("acc_a"), s.egress.get("acc_b")
	now := time.Now()
	if a == nil || b == nil {
		t.Fatal("lost binding")
	}
	s.egress.recordIP("acc_a", a, "203.0.113.1", now)
	if n, ok := s.egress.recordIP("acc_b", b, "203.0.113.1", now); !ok || n != 1 {
		t.Fatal("missing shared IP warning")
	}
	if n, _ := s.egress.recordIP("acc_b", b, "203.0.113.1", now.Add(16*time.Minute)); n != 0 {
		t.Fatal("stale IP warning")
	}
	if res := callComplete(t, s, "PUT", path, `{"inherit":true}`); res.Code != 200 || s.workbuddyLoginClient("acc_a") != s.workbuddyLoginClient() {
		t.Fatal("explicit unbind failed")
	}
	if _, ok := s.egress.recordIP("acc_a", a, "203.0.113.1", now); ok {
		t.Fatal("accepted stale result")
	}
	if res := callComplete(t, s, "DELETE", "/admin/accounts/acc_b", ""); res.Code != 204 || s.egress.get("acc_b") != nil {
		t.Fatal("delete failed")
	}
	if records, err := st.ListAccountEgress(t.Context()); err != nil || len(records) != 0 {
		t.Fatal("stale database route")
	}
}

func TestEgressFailClosed(t *testing.T) {
	s := newTestServerNoAdapter(t)
	seedCredential(t, s.store, "test1", "workbuddy")
	if callComplete(t, s, "PUT", "/admin/accounts/test1/egress", `{"proxy_url":"http://a:80"}`).Code != 503 {
		t.Fatal("plaintext storage allowed")
	}
	s.egress.set("test1", &egressRoute{})
	if s.workbuddyLoginClient("test1") != nil {
		t.Fatal("broken route fell back")
	}
	if res := callComplete(t, s, "POST", "/admin/accounts/test1/egress/test", "{}"); res.Code != 409 {
		t.Fatal("probed without valid route")
	}
}

func TestEgressConnectionPoolsAndOutage(t *testing.T) {
	s := newTestServerNoAdapter(t)
	var direct atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { direct.Add(1); w.WriteHeader(500) }))
	defer target.Close()
	peers := map[string]string{}

	requests := make(chan [2]string, 4)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- [2]string{r.Header.Get("Authorization"), r.RemoteAddr}

		fmt.Fprint(w, `{"data":[{"id":"test-model"}]}`)
	}))
	defer proxy.Close()
	for _, id := range []string{"a", "b"} {
		route := s.newEgressRoute("openai-compatible", proxy.URL)
		s.egress.set(id, route)
	}
	for i, id := range []string{"a", "b", "a", "b", "a"} {
		client, err := s.registry.LookupForAccount("openai-compatible", id)
		if err != nil {
			t.Fatal(err)
		}
		models, err := client.FetchCatalog(t.Context(), provider.Credential{Fields: map[string]string{"base_url": target.URL, "api_key": id}})
		if i == 4 {
			if err == nil || direct.Load() != 0 {
				t.Fatal("failed proxy unexpectedly connected")
			}
			return
		}
		if err != nil || len(models) != 1 {
			t.Fatalf("catalog: %v", err)
		}
		request := <-requests
		if request[0] != "Bearer "+id {
			t.Fatal("wrong account credentials")
		}
		if prev := peers[id]; prev != "" && prev != request[1] {
			t.Fatal("account did not reuse connection")
		}
		peers[id] = request[1]
		if i == 3 {
			if peers["a"] == peers["b"] {
				t.Fatal("accounts reused the same connection")
			}
			proxy.Close()

		}
	}
}

func TestEgressInitialLogin(t *testing.T) {
	st := egressTestDB(t)
	s := New(Options{Config: testConfig(t), Store: st, APIKey: "rp_test"})
	defer s.Close()
	var count atomic.Int32
	p := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		w.WriteHeader(502)
	}))
	defer p.Close()
	start := func(family string) *httptest.ResponseRecorder {
		return callComplete(t, s, "POST", "/admin/accounts/login/start", fmt.Sprintf(`{"provider":%q,"proxy_url":%q}`, family, p.URL))
	}
	if res := start("workbuddy"); res.Code != 502 || count.Load() != 1 {
		t.Fatalf("first request was not proxied: %d", res.Code)
	}
	if items, err := st.ListAccounts(t.Context()); err != nil || len(items) > 0 {
		t.Fatal("failed login left account")
	}
	res := start("openrouter")
	var login struct {
		ID string `json:"login_id"`
	}
	if res.Code != 201 || json.Unmarshal(res.Body.Bytes(), &login) != nil || login.ID == "" || s.egress.get(login.ID) == nil {
		t.Fatalf("missing login route: %d", res.Code)
	}
	if out := callComplete(t, s, "PUT", "/admin/accounts/"+login.ID+"/egress", `{"inherit":true}`); out.Code != 409 {
		t.Fatal("changed proxy during login")
	}
	callComplete(t, s, "POST", "/admin/accounts/login/"+login.ID+"/cancel", "{}")
	entries, err := st.ListAccountEgress(t.Context())
	if err != nil || len(entries) != 0 || s.egress.get(login.ID) != nil {
		t.Fatal("cancellation retained proxy")
	}
}

func TestEgressPreviewImportAndChat(t *testing.T) {
	st := egressTestDB(t)
	s := New(Options{Config: testConfig(t), Store: st, APIKey: "rp_test"})
	defer s.Close()
	var count atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+previewSecret {
			t.Error("missing synthetic credential")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"test-model"}]}`)
		case "/v1/chat/completions":
			fmt.Fprint(w, `{"id":"synthetic","object":"chat.completion","model":"test-model","choices":[{"index":0,"message":{"role":"assistant","content":"via-fixed-proxy"},"finish_reason":"stop"}]}`)
		default:
			t.Error("unexpected path", r.URL.Path)
		}
	}))
	defer proxy.Close()
	cred := map[string]any{"base_url": "http://127.0.0.1:1/v1", "api_key": previewSecret, "models": []string{"test-model"}}
	body := map[string]any{"provider": "openai-compatible", "auth_type": "api_key", "credential": string(mustJSON(cred)), "proxy_url": proxy.URL, "query_catalog": true}
	res := callComplete(t, s, "POST", "/admin/accounts/preview", string(mustJSON(body)))
	if res.Code != 200 || count.Load() != 1 || !strings.Contains(res.Body.String(), "test-model") {
		t.Fatal("preview did not use proxy", res.Code)
	}
	delete(body, "query_catalog")
	res = callComplete(t, s, "POST", "/admin/accounts", string(mustJSON(body)))
	var account struct {
		ID string `json:"id"`
	}
	if res.Code != 201 || json.Unmarshal(res.Body.Bytes(), &account) != nil || account.ID == "" || s.egress.get(account.ID) == nil {
		t.Fatal("missing imported route", res.Code)
	}
	res = callComplete(t, s, "POST", "/admin/accounts/"+account.ID+"/chat/completions", `{"model":"test-model","messages":[{"role":"user","content":"hello"}]}`)
	if res.Code != 200 || count.Load() != 2 || !strings.Contains(res.Body.String(), "via-fixed-proxy") {
		t.Fatal("chat did not use proxy", res.Code, count.Load())
	}
}
