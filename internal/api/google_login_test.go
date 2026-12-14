package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/provider/browserlogin"
)

type googleLoginProbe struct {
	provider.Provider
	grants, lists int
}

func (p *googleLoginProbe) BeginBrowserLogin(_ context.Context, o provider.BrowserLoginOptions) (*provider.BrowserLoginSession, error) {
	return &provider.BrowserLoginSession{Family: p.Family(), Mode: "google_code", Region: "global", AuthURL: "https://accounts.google.com/fixture", Options: o, ExpiresAt: time.Now().Add(time.Minute), GoogleADC: func(code string) (provider.GoogleADC, error) {
		if code != "once" {
			return provider.GoogleADC{}, provider.ErrNotReady
		}
		p.grants++
		return provider.GoogleADC{ClientID: "client", ClientSecret: "secret-fixture", RefreshToken: "refresh-fixture"}, nil
	}}, nil
}
func (p *googleLoginProbe) PollBrowserLogin(ctx context.Context, s *provider.BrowserLoginSession) ([]byte, bool, error) {
	return browserlogin.Poll(ctx, &http.Client{Transport: p}, s)
}
func (p *googleLoginProbe) CompleteBrowserLogin(ctx context.Context, s *provider.BrowserLoginSession, code string) ([]byte, error) {
	return browserlogin.Complete(ctx, &http.Client{Transport: p}, s, code)
}
func (p *googleLoginProbe) RoundTrip(r *http.Request) (*http.Response, error) {
	raw := ""
	switch r.URL.String() {
	case "https://oauth2.googleapis.com/token":
		if r.FormValue("grant_type") != "refresh_token" || r.FormValue("refresh_token") != "refresh-fixture" {
			return nil, provider.ErrNotReady
		}
		raw = `{"access_token":"access-fixture","expires_in":3600}`
	case "https://cloudcode-pa.googleapis.com/v1internal:loadCodeAssist":
		if r.Header.Get("Authorization") != "Bearer access-fixture" {
			return nil, provider.ErrNotReady
		}
		raw = `{"cloudaicompanionProject":"fixture-project"}`
	default:
		return nil, provider.ErrUnsupported
	}
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(raw))}, nil
}
func (p *googleLoginProbe) FetchCatalog(ctx context.Context, c provider.Credential) ([]provider.ModelInfo, error) {
	if c.Field("project_id") != "fixture-project" {
		return nil, provider.ErrNotReady
	}
	p.lists++
	return []provider.ModelInfo{{NativeModel: "gemini-unit", PublicModel: "gemini-unit"}}, nil
}
func TestGoogleBrowserLoginAndReauthorization(t *testing.T) {
	for _, family := range []string{"gemini", "antigravity"} {
		t.Run(family, func(t *testing.T) {
			s := newTestServerNoAdapter(t)
			actual, err := s.registry.Lookup(family)
			if err != nil {
				t.Fatal(err)
			}
			p := &googleLoginProbe{Provider: actual}
			s.registry.Register(p)
			account := ""
			for i := 0; i < 3; i++ {
				start := loginTestRequest(s, "POST", "/admin/accounts/login/start", string(mustJSON(map[string]string{"provider": family, "region": "global", "account_id": account})))
				var body map[string]any
				if start.Code != 201 || json.Unmarshal(start.Body.Bytes(), &body) != nil || body["mode"] != "google_code" {
					t.Fatal("start", start.Code)
				}
				if account == "" {
					account = body["account_id"].(string)
				}
				if account != body["account_id"] {
					t.Fatal("reauthorization changed account")
				}
				path := "/admin/accounts/login/" + body["login_id"].(string)
				if i == 2 {
					loginTestRequest(s, "POST", path+"/cancel", "")
					break
				}
				if res := loginTestRequest(s, "POST", path+"/complete", `{"callback_url":"once"}`); res.Code != 200 {
					t.Fatal("complete", res.Code)
				}
				status := loginTestRequest(s, "GET", path, "")
				if status.Code != 200 || !strings.Contains(status.Body.String(), `"status":"done"`) || strings.Contains(status.Body.String(), "-fixture") {
					t.Fatal("status or leaked secret", status.Code)
				}
			}
			data, err := s.store.GetCredential(t.Context(), account)
			if err != nil {
				t.Fatal(err)
			}
			cred, err := actual.DecodeCredential(data.Payload)
			if err != nil || cred.Field("project_id") != "fixture-project" || cred.Field("refresh_token") != "refresh-fixture" || cred.ExpiresAt.IsZero() {
				t.Fatal("refresh data lost", err)
			}
			it, ok := s.pool.ByID(account)
			if !ok || !it.Enabled || len(it.Models) != 1 || it.Models[0] != "gemini-unit" || p.lists != 2 || p.grants != 2 {
				t.Fatal("catalog, reauth or cancellation", p.grants, p.lists)
			}
		})
	}
}
