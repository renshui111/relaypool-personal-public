package api

import (
	"github.com/relaypool/relaypool/internal/provider"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMuseQuotaAndLimits(t *testing.T) {
	s := newTestServerNoAdapter(t)
	u := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/readyz":
			io.WriteString(w, `{"ready":true,"driver":{"driver":"browser"}}`)
		case "/v1/chat/completions":
			w.Header().Set("X-RateLimit-Remaining-Requests", "0")
			w.Header().Set("X-RateLimit-Limit-Requests", "10")
			w.Header().Set("X-RateLimit-Reset-Requests", "12s")
			w.Header().Set("Set-Cookie", "private-cookie")
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}]}`)
		case "/admin/accounts/demo/quota":
			if r.Header.Get("Authorization") != "Bearer private-key" {
				t.Error("incorrect bridge key")
			}
			io.WriteString(w, `{"account_id":"demo","quota":{"found":true,"weekly_used_pct":17,"resets_at":"Jan 1","name":"private-profile"}}`)
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer u.Close()
	c := map[string]any{"api_key": "private-key", "base_url": u.URL + "/v1", "bridge_account_id": "demo", "models": []string{"muse-chat"}}
	id := createPlatformAccount(t, s, "muse-app", c)
	old, _ := s.pool.ByID(id)
	if r := s.testAccount(t.Context(), old, "muse-chat"); r.Status != "success" {
		t.Fatal(r)
	}
	read := func() string {
		return callComplete(t, s, "GET", "/admin/accounts/"+id+"/inspect/quota", "").Body.String()
	}
	first := read()
	if !strings.Contains(first, `"remaining":83`) || !strings.Contains(first, `"remaining":0`) || !strings.Contains(first, `"local_usage_24h"`) || strings.Contains(first, "private-") {
		t.Fatal(first)
	}
	c["api_key"] = "new-key"
	delete(c, "bridge_account_id")
	if r := callComplete(t, s, "PUT", "/admin/accounts/"+id+"/credential", string(mustJSON(map[string]any{"payload": c}))); r.Code != 200 {
		t.Fatal(r.Code)
	}
	s.captureLimits(old, provider.LimitReport{Model: "muse-chat", ObservedAt: time.Now(), RetryAt: time.Now().Add(time.Minute)})
	if second := read(); strings.Contains(second, `"limits"`) || strings.Contains(second, `"remaining"`) {
		t.Fatal(second)
	}
}

func TestEveryProviderHasDiscoveryAndQuotaState(t *testing.T) {
	s := newTestServerNoAdapter(t)
	active := 0
	for _, p := range s.providerEntries() {
		if p["quota_supported"] == true {
			active++
		}
		family := p["id"].(string)
		t.Run(family, func(t *testing.T) {
			if p["limits_from_headers"] != true || p["catalog_mode"] == nil {
				t.Fatal("incomplete metadata")
			}
			auth := p["auth_types"].([]string)[0]
			region := p["regions"].([]string)[0]
			cred := sampleCredential(family, auth, region, p)
			body := map[string]any{"provider": family, "name": family, "region": region, "auth_type": auth, "credential": string(mustJSON(cred)), "enabled": false}
			if r := callComplete(t, s, "POST", "/admin/accounts", string(mustJSON(body))); r.Code != 201 {
				t.Fatal(r.Code)
			}
			var id string
			for _, a := range s.pool.Items() {
				if a.Provider == family {
					id = a.ID
				}
			}
			r := callComplete(t, s, "GET", "/admin/accounts/"+id+"/inspect/catalog?local=1", "")
			if r.Code != 200 || !strings.Contains(r.Body.String(), `"models":`) || strings.Contains(r.Body.String(), previewSecret) {
				t.Fatal(r.Body.String())
			}
			if p["quota_supported"] == false {
				q := callComplete(t, s, "GET", "/admin/accounts/"+id+"/inspect/quota", "")
				if q.Code != 200 || !strings.Contains(q.Body.String(), `"state":"unsupported"`) || !strings.Contains(q.Body.String(), `"local_usage_24h"`) {
					t.Fatal(q.Body.String())
				}
			}
		})
	}
	t.Logf("channels=%d active_quota_adapters=%d", len(s.providerEntries()), active)
}

func TestMuseOpenCodeRouting(t *testing.T) {
	s := newTestServerNoAdapter(t)
	for _, tc := range []struct{ raw, want, family string }{
		{"opencode/muse-spark-1.3-contributor", "muse-spark-1.3-contributor", "opencode-go"},
		{"opencode/muse-ember-1.1-free", "muse-ember-1.1-free", "opencode-zen"},
		{"opencode-go/muse-ember-1.1-free", "muse-ember-1.1-free", "opencode-go"},
		{"muse-code/muse-wonder-1.0", "muse-wonder-1.0", "muse-code"},
		{"opencode/other", "opencode/other", ""},
	} {
		m, f := s.modelRoute(tc.raw)
		if m != tc.want || f != tc.family {
			t.Errorf("%s => %s, %s", tc.raw, m, f)
		}
	}
}
