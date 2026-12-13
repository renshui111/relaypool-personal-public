package compatible

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestWalletIsolation(t *testing.T) {
	for _, family := range []string{"cline", "command-code"} {
		t.Run(family, func(t *testing.T) {
			c := NewFor(family, profileFor(family).DefaultBaseURL, Config{})
			cred, err := c.DecodeCredential([]byte(`{"api_key":"test-key"}`))
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			c.http.Transport = quotaFixture(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer test-key" {
					t.Error("unexpected auth")
				}
				body := map[string]string{
					"https://api.cline.bot/api/v1/users/me":                              `{"success":true,"data":{"id":"u1","email":"private-email"}}`,
					"https://api.cline.bot/api/v1/users/u1/balance":                      `{"success":true,"data":{"userId":"u1","balance":1234000}}`,
					"https://api.cline.bot/api/v1/users/me/plan/usage-limits":            `{"success":true,"data":{"limits":[{"type":"weekly","percentUsed":17,"resetsAt":"2026-12-14T00:00:00Z"}]}}`,
					"https://api.commandcode.ai/alpha/whoami":                            `{"user":{"name":"private-name"},"org":{"id":"private-org"}}`,
					"https://api.commandcode.ai/alpha/billing/credits?orgId=private-org": `{"credits":{"purchasedCredits":"1.234"},"windowLimits":{"weekly":{"used":17,"cap":100,"resetAt":1797242400000}}}`,
				}[r.URL.String()]
				if body == "" {
					t.Error("wrong endpoint", r.URL)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			result, err := c.FetchQuota(t.Context(), cred)
			if err != nil || len(result.Amounts) != 2 || result.State != "ok" {
				t.Fatal(result, err)
			}
			raw, _ := json.Marshal(result)
			for _, expected := range []string{`"remaining":83`, `"remaining":1.234`, `"reset_at"`} {
				if !strings.Contains(string(raw), expected) || strings.Contains(string(raw), "private-") {
					t.Fatal(string(raw))
				}
			}
			before := calls
			cred.Fields["base_url"] = "https://proxy.invalid/v1"
			snapshot, err := c.FetchQuota(t.Context(), cred)
			if err != nil || snapshot.State != "unsupported" || before != calls {
				t.Fatal("unexpected request to custom host")
			}
		})
	}
}
