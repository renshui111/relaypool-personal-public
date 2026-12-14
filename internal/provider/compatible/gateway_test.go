package compatible

import (
	"encoding/json"
	"github.com/relaypool/relaypool/internal/provider"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func wireReply(body string) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}
func TestGatewayBilling(t *testing.T) {
	for _, v := range []struct {
		family, base, mode, path, body string
		want                           float64
	}{
		{"novita", "https://api.novita.ai/openai", "", "/openapi/v1/billing/balance/detail", `{"availableBalance":"12345"}`, 1.2345},
		{"openai-compatible", "https://example.org/v1", "sub2api", "/v1/usage", `{"balance":3.2}`, 3.2},
		{"openai-compatible", "https://example.org/v1", "newapi", "/api/usage/token/", `{"code":true,"data":{"total_available":0}}`, 0},
		{"openrouter", "https://openrouter.ai/api/v1", "", "/api/v1/credits", `{"data":{"total_usage":2,"total_credits":5}}`, 3},
	} {
		t.Run(v.family+v.mode, func(t *testing.T) {
			c := NewFor(v.family, v.base, Config{})
			cred, e := c.DecodeCredential([]byte(`{"api_key":"test","gateway":"` + v.mode + `"}`))
			if e != nil {
				t.Fatal(e)
			}
			c.http.Transport = fakeExtension(func(r *http.Request) (*http.Response, error) {
				if r.Header.Get("Authorization") != "Bearer test" || r.Method != "GET" {
					t.Fatal("auth")
				}
				if r.URL.Path == "/api/v1/key" {
					return wireReply(`{"data":{"usage":2}}`)
				}
				if r.URL.Path != v.path {
					t.Fatal(r.URL)
				}
				return wireReply(v.body)
			})
			q, e := c.FetchQuota(t.Context(), cred)
			if e != nil || q.State != "ok" || len(q.Amounts) == 0 {
				t.Fatal(q, e)
			}
			left := q.Amounts[len(q.Amounts)-1].Remaining
			if left == nil || *left != v.want || cred.Field("base_url") != v.base {
				t.Fatal(q)
			}
		})
	}
}
func TestNewAPICheckin(t *testing.T) {
	for _, mode := range []string{"claim", "already", "no-proof", "challenge", "missing"} {
		t.Run(mode, func(t *testing.T) {
			c := New(Config{})
			raw := `{"api_key":"model","base_url":"https://gateway.example/v1","gateway":"newapi","checkin_user_token":"user","checkin_user_id":7}`
			if mode == "missing" {
				raw = `{"api_key":"model","base_url":"https://gateway.example/v1"}`
			}
			cred, e := c.DecodeCredential([]byte(raw))
			if e != nil {
				t.Fatal(e)
			}
			calls := ""
			c.http.Transport = fakeExtension(func(r *http.Request) (*http.Response, error) {
				if r.URL.String() != "https://gateway.example/api/user/checkin" || r.Header.Get("Authorization") != "Bearer user" || r.Header.Get("New-Api-User") != "7" {
					t.Fatal("wrong credential")
				}
				calls += r.Method
				if r.Method == "POST" {
					if mode == "challenge" {
						return wireReply(`{"success":false}`)
					}
					return wireReply(`{"success":true}`)
				}
				checked := mode == "already" || mode == "claim" && calls == "GETPOSTGET"
				b, _ := json.Marshal(checked)
				return wireReply(`{"success":true,"data":{"enabled":true,"stats":{"checked_in_today":` + string(b) + `}}}`)
			})
			res, e := c.Checkin(t.Context(), cred)
			if mode == "already" {
				if e != nil || res.Status != provider.CheckinAlready || calls != "GET" {
					t.Fatal(res, e, calls)
				}
			} else if mode == "claim" {
				if e != nil || res.Status != provider.CheckinSuccess || calls != "GETPOSTGET" {
					t.Fatal(res, e, calls)
				}
			} else if e == nil || mode == "missing" && calls != "" || strings.Count(calls, "POST") > 1 {
				t.Fatal(mode, e, calls)
			}
		})
	}
}
func TestOpenRouterPKCE(t *testing.T) {
	c := NewFor("openrouter", "https://openrouter.ai/api/v1", Config{})
	o := provider.BrowserLoginOptions{Region: "global", RedirectURI: "http://127.0.0.1:8787/auth/callback"}
	session, e := c.BeginBrowserLogin(t.Context(), o)
	if e != nil {
		t.Fatal(e)
	}
	auth, _ := url.Parse(session.AuthURL)
	if auth.Host != "openrouter.ai" || auth.Query().Get("callback_url") != o.RedirectURI || auth.Query().Get("state") != session.State || auth.Query().Get("code_challenge") == "" || strings.Contains(session.AuthURL, session.Verifier) {
		t.Fatal("PKCE")
	}
	calls := 0
	c.http.Transport = fakeExtension(func(r *http.Request) (*http.Response, error) {
		calls++
		var v map[string]string
		if json.NewDecoder(r.Body).Decode(&v) != nil || v["code_verifier"] != session.Verifier || v["code_challenge_method"] != "S256" || v["code"] != "test" || r.URL.String() != "https://openrouter.ai/api/v1/auth/keys" {
			t.Fatal("exchange")
		}
		return wireReply(`{"key":"temporary-test"}`)
	})
	if _, e = c.CompleteBrowserLogin(t.Context(), session, o.RedirectURI+"?state=wrong&code=test"); e == nil || calls != 0 {
		t.Fatal("invalid state")
	}
	if _, e = c.CompleteBrowserLogin(t.Context(), session, o.RedirectURI+"?state="+session.State+"&code=test"); e != nil {
		t.Fatal(e)
	}
	raw, done, e := c.PollBrowserLogin(t.Context(), session)
	if e != nil || !done || calls != 1 {
		t.Fatal(e, calls)
	}
	cred, e := c.DecodeCredential(raw)
	if e != nil || cred.Field("api_key") != "temporary-test" {
		t.Fatal(e)
	}
}
