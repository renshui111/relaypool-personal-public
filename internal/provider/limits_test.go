package provider

import (
	"net/http"
	"testing"
	"time"
)

func TestParseLimits(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		key, reset, remaining string
		want                  float64
	}{
		{"x-ratelimit-remaining-requests", "x-ratelimit-reset-requests", "0", 0},
		{"anthropic-ratelimit-input-tokens-remaining", "anthropic-ratelimit-input-tokens-reset", "7", 7},
		{"x-codex-primary-used-percent", "x-codex-primary-reset-after-seconds", "72.5", 27.5},
		{"anthropic-ratelimit-unified-5h-utilization", "anthropic-ratelimit-unified-5h-reset", "0.2", 80},
		{"ratelimit-remaining", "ratelimit-reset", "15", 15},
	} {
		t.Run(tc.key, func(t *testing.T) {
			for _, raw := range []string{"90", "1m30s", now.Add(90 * time.Second).Format(time.RFC3339), now.Add(90 * time.Second).Format(http.TimeFormat)} {
				h := http.Header{}
				h.Set(tc.key, tc.remaining)
				h.Set(tc.reset, raw)
				h.Set("Retry-After", "10")
				report := ParseLimits(h, now)
				if len(report.Windows) != 1 || *report.Windows[0].Remaining != tc.want || !report.Windows[0].ResetAt.Equal(now.Add(90*time.Second)) || !report.RetryAt.Equal(now.Add(10*time.Second)) {
					t.Fatal(raw, report)
				}
			}
		})
	}
	for _, invalid := range []string{"", "-1", "NaN", "+Inf", "not-a-count"} {
		h := http.Header{}
		h.Set("X-RateLimit-Remaining-Tokens", invalid)
		if len(ParseLimits(h, now).Windows) > 0 {
			t.Fatal(invalid)
		}
	}
}
