package compatible

import (
	"github.com/relaypool/relaypool/internal/provider"
	"io"
	"net/http"
	"strings"
	"testing"
)

type quotaFixture func(*http.Request) (*http.Response, error)

func (f quotaFixture) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestQuotaWindows(t *testing.T) {
	for _, tc := range []struct {
		family, base, path, body string
		size                     int
	}{
		{"opencode-go", "https://opencode.ai/zen/go", "/zen/go/v1/usage", `{"usage":{"rolling":{"percent":35,"resetsAt":"2026-12-14T10:00:00Z"}}}`, 1},
		{"opencode-go", "https://opencode.ai/inference/go/openai/v1", "/inference/go/v1/usage", `{"usage":{"rolling":{"percent":35,"resetsAt":"2026-12-14T10:00:00Z"}}}`, 1},
		{"opencode-go", "https://opencode.ai/inference/go/v1", "/inference/go/v1/usage", `{"usage":{"rolling":{"percent":35,"resetsAt":"2026-12-14T10:00:00Z"},"weekly":{"percent":0},"monthly":{"percent":11}}}`, 3},
		{"glm", "https://api.z.ai/api/coding/paas/v4", "/api/monitor/usage/quota/limit", `{"success":true,"data":{"limits":[{"unit":3,"type":"TOKENS_LIMIT","percentage":35,"nextResetTime":1797242400000},{"type":"CREDIT_LIMIT","unit":6,"percentage":0}]}}`, 2},
		{"minimax", "https://api.minimaxi.com/v1", "/v1/api/openplatform/coding_plan/remains", `{"model_remains":[{"model_name":"general","current_interval_remaining_percent":65,"end_time":1797242400,"current_weekly_status":1,"current_weekly_remaining_percent":100}]}`, 2},
		{"kimi", "https://api.kimi.com/coding/v1", "/coding/v1/usages", `{"usages":{"limit_5h":{"used_ratio":0.35,"reset_time":"2026-12-14T10:00:00Z"},"limit_7d":{"used_ratio":0.1},"limit_month_total":{"used_ratio":0.25},"limit_month_code":{"used_ratio":0.8}}}`, 4},
		{"kimi", "https://api.kimi.com/coding/v1", "/coding/v1/usages", `{"limits":[{"detail":{"limit":"100","remaining":"65","resetTime":1797242400}}],"usage":{"limit":100,"remaining":99}}`, 2},
	} {
		t.Run(tc.family, func(t *testing.T) {
			c := NewFor(tc.family, tc.base, Config{})
			c.http.Transport = quotaFixture(func(r *http.Request) (*http.Response, error) {
				key := "Bearer synthetic"
				if tc.family == "glm" {
					key = "synthetic"
				}
				if !strings.HasPrefix(tc.base, "https://"+r.URL.Host+"/") || r.Method != "GET" || r.URL.Path != tc.path || r.Header.Get("Authorization") != key {
					t.Error("wrong quota request", r.URL)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})
			cred := provider.Credential{Fields: map[string]string{"base_url": tc.base, "api_key": "synthetic"}}
			result, err := c.FetchQuota(t.Context(), cred)
			if err != nil || len(result.Amounts) != tc.size || result.State != "ok" || *result.Amounts[0].Remaining != 65 || result.Amounts[0].ResetAt.IsZero() || cred.Field("base_url") != tc.base {
				t.Fatal(result, err)
			}
			if empty, err := decodeWindows(tc.family, []byte("{}")); err == nil && empty.State != "unknown" {
				t.Fatal("missing data presented as balance")
			}
		})
	}
	for _, family := range []string{"glm", "minimax"} {
		c := NewFor(family, "", Config{})
		_, _, ok := c.quotaTarget(provider.Credential{Fields: map[string]string{"base_url": "https://example.invalid/v1"}}, "")
		if ok {
			t.Fatal("unsupported origin")
		}
	}
}
