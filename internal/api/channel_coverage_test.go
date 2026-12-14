package api

import (
	"encoding/json"
	"github.com/relaypool/relaypool/internal/provider"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestChannelCoverage(t *testing.T) {
	s := newTestServerNoAdapter(t)
	entries := s.providerEntries()
	if len(entries) != 54 {
		t.Fatal("review newly registered channels")
	}
	for _, p := range entries {
		f := p["id"].(string)
		t.Run(f, func(t *testing.T) {
			for _, k := range []string{"quota_supported", "text_generation", "image_generation", "video_generation", "browser_login", "keepalive_supported", "account_probe", "keepalive_enabled"} {
				if _, ok := p[k].(bool); !ok {
					t.Fatal(k)
				}
			}
			adapter, e := s.registry.Lookup(f)
			if e != nil {
				t.Fatal(e)
			}
			if f == "workbuddy" {
				if s.workbuddyLoginClient() == nil {
					t.Fatal("WorkBuddy login")
				}
			} else if p["browser_login"] == true {
				if _, ok := adapter.(provider.BrowserLoginAdapter); !ok {
					t.Fatal("login")
				}
			}
			if p["image_generation"] == true || p["video_generation"] == true {
				if _, ok := adapter.(provider.MediaProvider); !ok {
					t.Fatal("media")
				}
			}
			if p["keepalive_supported"] == true {
				if _, ok := adapter.(provider.RefreshPolicy); !ok {
					t.Fatal("renewal")
				}
			}
			region := p["regions"].([]string)[0]
			auth := p["auth_types"].([]string)[0]
			sample := sampleCredential(f, auth, region, p)
			body := map[string]any{"name": "fixture-" + f, "provider": f, "region": region, "enabled": false, "credential": string(mustJSON(sample))}
			w := callComplete(t, s, "POST", "/admin/accounts", string(mustJSON(body)))
			var a struct{ ID string }
			if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &a) != nil || a.ID == "" {
				t.Fatal(w.Code, w.Body.String())
			}
			w = callComplete(t, s, "GET", "/admin/accounts/"+a.ID+"/inspect/verification", "")
			if w.Code != 200 || !strings.Contains(w.Body.String(), `"availability":"disabled"`) || strings.Contains(w.Body.String(), previewSecret) {
				t.Fatal(w.Body.String())
			}
			proof := map[string]any{}
			for _, key := range []string{"id", "catalog_mode", "quota_supported", "text_generation", "image_generation", "video_generation", "renewal_mode", "browser_login", "keepalive_supported", "checkin", "account_probe"} {
				proof[key] = p[key]
			}
			t.Logf("coverage-json %s", mustJSON(proof))
		})
	}
}
func TestGatewayAccountBoundary(t *testing.T) {
	s := newTestServerNoAdapter(t)
	for _, enabled := range []bool{false, true} {
		cred := map[string]any{"api_key": "inference", "base_url": "https://example.invalid/v1"}
		if enabled {
			cred["gateway"] = "newapi"
			cred["checkin_user_token"] = "sensitive-test-token"
			cred["checkin_user_id"] = 13
		}
		req := map[string]any{"name": "fixture", "provider": "openai-compatible", "region": "global", "enabled": false, "auto_checkin": true, "credential": string(mustJSON(cred))}
		w := callComplete(t, s, "POST", "/admin/accounts", string(mustJSON(req)))
		if !enabled {
			if w.Code != 400 {
				t.Fatal("ordinary gateway enabled")
			}
			continue
		}
		var row struct{ Checkin provider.CheckinCapability }
		if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &row) != nil || !row.Checkin.Supported || strings.Contains(w.Body.String(), "sensitive-test-token") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}
func TestOptionalCatalogBeforeSave(t *testing.T) {
	s := newTestServerNoAdapter(t)
	n := 0
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/v1/models" {
			t.Error(r.URL)
		}
		io.WriteString(w, `{"data":[{"id":"sample"}]}`)
	}))
	defer up.Close()
	for _, entry := range s.providerEntries() {
		if entry["catalog_probe"] != true {
			continue
		}
		n++
		f := entry["id"].(string)
		t.Run(f, func(t *testing.T) {
			req := map[string]any{"provider": f, "auth_type": "api_key", "query_catalog": true, "credential": string(mustJSON(map[string]string{"base_url": up.URL + "/v1", "api_key": "test"}))}
			r := callComplete(t, s, "POST", "/admin/accounts/preview", string(mustJSON(req)))
			if r.Code != 200 || !strings.Contains(r.Body.String(), `"state":"catalog"`) {
				t.Fatal(r.Body.String())
			}
			delete(req, "query_catalog")
			req["name"] = "example"
			if callComplete(t, s, "POST", "/admin/accounts", string(mustJSON(req))).Code != 400 {
				t.Fatal("saved missing models")
			}
		})
	}
	if n != 9 {
		t.Fatal(n)
	}
}
