package api

import (
	"fmt"
	"github.com/relaypool/relaypool/internal/provider"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestMuseAccountProxyLifecycle(t *testing.T) {
	st := egressTestDB(t)
	var hits atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "CONNECT" || r.Host != "auth.meta.com:443" {
			t.Error("unexpected login connection")
		}
		hits.Add(1)
		w.WriteHeader(502)
	}))
	defer proxy.Close()
	opts := Options{Config: testConfig(t), Store: st, APIKey: "rp_test"}
	s := New(opts)
	defer func() { s.Close() }()
	for _, family := range []string{"muse-app", "muse-code"} {
		seedCredential(t, st, family, family)
		s.reloadAccounts()
		path := "/admin/accounts/" + family + "/egress"
		res := callComplete(t, s, "PUT", path, fmt.Sprintf(`{"proxy_url":%q}`, proxy.URL))
		if res.Code != 200 {
			t.Fatal("could not bind", family, res.Code)
		}
		if family == "muse-app" {
			if out := callComplete(t, s, "PUT", path, `{"proxy_url":"socks5://u:p@localhost:1080"}`); out.Code != 400 {
				t.Fatal("unsupported Chrome proxy silently accepted")
			}
		}
	}
	s.Close()
	s = New(opts)
	for _, family := range []string{"muse-app", "muse-code"} {
		shared, _ := s.registry.Lookup(family)
		routed, err := s.registry.LookupForAccount(family, family)
		if err != nil || shared == routed || s.egress.get(family).proxy.String() != proxy.URL {
			t.Fatal("did not restore", family)
		}
		if _, ok := routed.(provider.BrowserLoginAdapter); !ok {
			t.Fatal("missing browser login", family)
		}
	}
	out := callComplete(t, s, "POST", "/admin/accounts/login/start", fmt.Sprintf(`{"provider":"muse-code","proxy_url":%q}`, proxy.URL))
	if out.Code != 201 {
		t.Fatal(out.Code)
	}
	var id string
	s.loginMu.Lock()
	for k := range s.logins {
		id = k
	}
	s.loginMu.Unlock()
	if id == "" {
		t.Fatal("missing pending session")
	}
	for deadline := time.Now().Add(4 * time.Second); ; {
		res := callComplete(t, s, "GET", "/admin/accounts/login/"+id, "")
		if strings.Contains(res.Body.String(), `"status":"failed"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("device failure not surfaced")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if hits.Load() != 1 || s.egress.get(id) != nil {
		t.Fatal("login bypass or leaked route")
	}
	if rows, err := st.ListAccountEgress(t.Context()); err != nil || len(rows) != 2 {
		t.Fatal("unexpected bindings")
	}
}
