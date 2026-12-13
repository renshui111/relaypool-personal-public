package compatible

import (
	"github.com/relaypool/relaypool/internal/provider"
	"io"
	"net/http"
	"strings"
	"testing"
)

type fakeExtension func(*http.Request) (*http.Response, error)

func (f fakeExtension) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestExtensionOAuthCatalogAndQuota(t *testing.T) {
	for _, family := range []string{"antigravity", "grok", "ollama-cloud"} {
		t.Run(family, func(t *testing.T) {
			c := NewFor(family, profileFor(family).DefaultBaseURL, Config{})
			c.http.Transport = fakeExtension(func(r *http.Request) (*http.Response, error) {
				var data string
				switch r.URL.Host + r.URL.Path {
				case "oauth2.googleapis.com/token", "auth.x.ai/oauth2/token":
					if r.FormValue("code_verifier") == "" || r.FormValue("client_id") != "client" {
						t.Fatal("pkce")
					}
					data = `{"access_token":"user","refresh_token":"refresh","expires_in":3600}`
				case "api.x.ai/v1/models":
					data = `{"data":[{"id":"grok-demo"}]}`
				case "api.x.ai/v1/billing":
					data = `{"config":{"creditUsagePercent":50}}`
				case "cloudcode-pa.googleapis.com/v1internal:fetchAvailableModels":
					data = `{"models":{"gemini-test":{"quotaInfo":{"remainingFraction":0.5}},"internal":{}}}`
				case "ollama.com/settings":
					if r.Header.Get("Cookie") != "session=fixture" {
						t.Fatal("cookie")
					}
					data = "Session usage: 50%"
				default:
					t.Fatal(r.URL)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data)), Header: http.Header{"Content-Type": {"application/json"}}}, nil
			})
			raw := []byte(`{"api_key":"fixture","usage_cookie":"session=fixture","base_url":"https://ollama.com/v1"}`)
			if family != "ollama-cloud" {
				o := provider.BrowserLoginOptions{Region: "global", ClientID: "client", ProjectID: "demo", RedirectURI: "http://127.0.0.1:8080/callback"}
				s, e := c.BeginBrowserLogin(t.Context(), o)
				if e != nil || !strings.Contains(s.AuthURL, "code_challenge=") {
					t.Fatal(e)
				}
				if _, e = c.CompleteBrowserLogin(t.Context(), s, o.RedirectURI+"?state=bad&code=example"); e == nil {
					t.Fatal("state mismatch")
				}
				raw, e = c.CompleteBrowserLogin(t.Context(), s, o.RedirectURI+"?state="+s.State+"&code=example")
				if e != nil {
					t.Fatal(e)
				}
			}
			cred, e := c.DecodeCredential(raw)
			if e != nil {
				t.Fatal(e)
			}
			if family != "ollama-cloud" {
				m, e := c.FetchCatalog(t.Context(), cred)
				if e != nil || len(m) != 1 {
					t.Fatal(m, e)
				}
			}
			q, e := c.FetchQuota(t.Context(), cred)
			if e != nil || q.State != "ok" || len(q.Amounts) != 1 || *q.Amounts[0].Remaining != 50 {
				t.Fatal(q, e)
			}
		})
	}
}
func TestExtendedModelProtocols(t *testing.T) {
	for _, tc := range []struct{ family, model, protocol string }{
		{"opencode-go", "minimax-new", "messages"}, {"opencode-zen", "qwen-x", "messages"}, {"opencode-zen", "qwen3.8-max", "chat-completions"},
	} {
		if got := protocolFor(tc.family, tc.model); got != tc.protocol {
			t.Error(tc, got)
		}
	}
}
func TestExtensionScopesAndOllamaWindow(t *testing.T) {
	c := NewFor("grok", "https://api.x.ai/v1", Config{})
	if _, e := c.DecodeCredential([]byte(`{"mode":"grok","access_token":"fake","base_url":"https://cli-chat-proxy.grok.com/v1"}`)); e == nil {
		t.Fatal("missing CLI scope accepted")
	}
	cred, e := c.DecodeCredential([]byte(`{"mode":"grok","access_token":"fake","base_url":"https://cli-chat-proxy.grok.com/v1","scope":"grok-cli:access api:access"}`))
	if e != nil {
		t.Fatal(e)
	}
	client, v, e := c.route(cred, "grok-demo")
	if client == nil || e != nil || v.Field("api_key") != "fake" || cred.Field("api_key") != "" {
		t.Fatal("Grok credential mutation")
	}
	q := ollamaAmounts(`<p>Session usage</p><div style="width:10%">75% remaining</div><time datetime="2030-01-01T00:00:00Z"></time><p>Weekly usage</p>30% used`)
	if len(q) != 2 || *q[0].Remaining != 75 || q[0].ResetAt.IsZero() || *q[1].Used != 30 {
		t.Fatal(q)
	}
}
