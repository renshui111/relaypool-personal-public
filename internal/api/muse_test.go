package api

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/provider/compatible"
	"github.com/relaypool/relaypool/internal/provider/muse"
)

type museLoginFixture struct {
	provider.Provider
	payload string
}

func (m *museLoginFixture) BeginBrowserLogin(_ context.Context, o provider.BrowserLoginOptions) (*provider.BrowserLoginSession, error) {
	return &provider.BrowserLoginSession{Family: m.Family(), Region: "global", Mode: "local_browser", Options: o, ExpiresAt: time.Now().Add(time.Minute)}, nil
}
func (m *museLoginFixture) PollBrowserLogin(context.Context, *provider.BrowserLoginSession) ([]byte, bool, error) {
	return []byte(m.payload), true, nil
}
func (m *museLoginFixture) CompleteBrowserLogin(context.Context, *provider.BrowserLoginSession, string) ([]byte, error) {
	return nil, provider.ErrUnsupported
}

func startMuseFixture(t *testing.T, s *Server, name string) string {
	t.Helper()
	w := loginTestRequest(s, "POST", "/admin/accounts/login/start", `{"provider":"`+name+`","region":"global"}`)
	var r struct {
		ID   string `json:"login_id"`
		Mode string `json:"mode"`
	}
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &r) != nil || r.ID == "" || r.Mode != "local_browser" {
		t.Fatal(w.Body.String())
	}
	return r.ID
}

func TestMuseLoginFailureCleansPendingAccount(t *testing.T) {
	for _, family := range []string{"muse-app", "muse-code"} {
		t.Run(family, func(t *testing.T) {
			s := newTestServerNoAdapter(t)
			cfg := compatible.Config{}
			root := t.TempDir()
			t.Setenv("RELAYPOOL_MUSE_CLI", filepath.Join(root, "absent"))
			t.Setenv("RELAYPOOL_MUSE_BROWSER", filepath.Join(root, "absent"))
			s.registry.Register(muse.New(compatible.NewFor(family, "", cfg), root, cfg))
			id := startMuseFixture(t, s, family)
			for deadline := time.Now().Add(5 * time.Second); ; {
				w := loginTestRequest(s, "GET", "/admin/accounts/login/"+id, "")
				if w.Code != 200 || time.Now().After(deadline) {
					t.Fatal(w.Body.String())
				}
				if strings.Contains(w.Body.String(), `"status":"failed"`) {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			if _, err := s.store.GetAccount(t.Context(), id); err == nil {
				t.Fatal("incomplete account retained")
			}
		})
	}
}

func TestMuseLoginSaveAndImportBoundary(t *testing.T) {
	for _, tc := range []struct{ family, payload string }{
		{"muse-code", `{"muse_mode":"muse-code","api_key":"synthetic-model-key","base_url":"https://api.meta.ai/v1","models":["muse-spark-test"]}`},
		{"muse-app", `{"muse_mode":"muse-app","muse_profile":"` + strings.Repeat("a", 32) + `"}`},
	} {
		t.Run(tc.family, func(t *testing.T) {
			s := newTestServerNoAdapter(t)
			orig, err := s.registry.Lookup(tc.family)
			if err != nil {
				t.Fatal(err)
			}
			s.registry.Register(&museLoginFixture{orig, tc.payload})
			defer s.registry.Register(orig)
			id := startMuseFixture(t, s, tc.family)
			w := loginTestRequest(s, "GET", "/admin/accounts/login/"+id, "")
			if w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"done"`) || strings.Contains(w.Body.String(), "synthetic-model-key") || strings.Contains(w.Body.String(), strings.Repeat("a", 32)) {
				t.Fatal("invalid login response", w.Code)
			}
			if again:=loginTestRequest(s,"GET","/admin/accounts/login/"+id,"");again.Code!=200||!strings.Contains(again.Body.String(),`"status":"done"`){t.Fatal("lost login result")}
            item, ok := s.pool.ByID(id)
			if !ok || len(item.Models) == 0 {
				t.Fatal("login missing from pool")
			}
			a, err := s.store.GetAccount(t.Context(), id)
			if err != nil || !a.Enabled || !a.HasCredential || a.AuthType != "oauth" {
				t.Fatal("login was not persisted")
			}
			body, _ := json.Marshal(map[string]string{"provider": tc.family, "region": "global", "name": "manual", "credential": tc.payload})
			for _, route := range []string{"/admin/accounts", "/admin/accounts/preview"} {
				if w := loginTestRequest(s, "POST", route, string(body)); w.Code != 400 {
					t.Fatal(route, w.Code)
				}
			}
			if w := loginTestRequest(s, "PUT", "/admin/accounts/"+id+"/credential", `{"payload":`+tc.payload+`}`); w.Code != 400 {
				t.Fatal(w.Code)
			}
			if tc.family == "muse-app" {
				if w := loginTestRequest(s, "PUT", "/admin/accounts/"+id+"/models", `{"models":["other"]}`); w.Code != 400 {
					t.Fatal("model override", w.Code)
				}
			}
		})
	}
}
