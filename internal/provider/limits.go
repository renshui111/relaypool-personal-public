package provider

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// LimitReport contains only whitelisted numeric fields, never the original headers.
type LimitReport struct {
	Model      string        `json:"model"`
	ObservedAt time.Time     `json:"observed_at"`
	RetryAt    time.Time     `json:"retry_at,omitzero"`
	Windows    []QuotaAmount `json:"windows,omitempty"`
}
type observerKey struct{}

func WithLimitObserver(ctx context.Context, observer func(LimitReport)) context.Context {
	return context.WithValue(ctx, observerKey{}, observer)
}
func ObserveLimits(ctx context.Context, res *http.Response) {
	observe, ok := ctx.Value(observerKey{}).(func(LimitReport))
	if !ok || res == nil {
		return
	}
	report := ParseLimits(res.Header, time.Now().UTC())
	if len(report.Windows) > 0 || !report.RetryAt.IsZero() {
		observe(report)
	}
}

func ParseLimits(h http.Header, now time.Time) LimitReport {
	r := LimitReport{ObservedAt: now}
	num := func(key string) *float64 {
		v, err := strconv.ParseFloat(strings.TrimSpace(h.Get(key)), 64)
		if err != nil || v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return nil
		}
		return &v
	}
	reset := func(key string) time.Time {
		raw := strings.TrimSpace(h.Get(key))
		if raw == "" {
			return time.Time{}
		}
		if t, err := time.Parse(time.RFC3339, raw); err == nil {
			return t.UTC()
		}
		if t, err := http.ParseTime(raw); err == nil {
			return t.UTC()
		}
		if d, err := time.ParseDuration(raw); err == nil && d >= 0 {
			return now.Add(d)
		}
		if v := num(key); v != nil {
			switch {
			case *v >= 1e12 && *v < 1e14:
				return time.UnixMilli(int64(*v)).UTC()
			case *v >= 1e9 && *v < 1e11:
				return time.Unix(int64(*v), 0).UTC()
			case *v < 366*86400:
				return now.Add(time.Duration(*v * float64(time.Second)))
			}
		}
		return time.Time{}
	}
	r.RetryAt = reset("Retry-After")
	for _, k := range []struct{ name, label, unit string }{{"requests", "请求数", "次"}, {"tokens", "Token 限额", "Token"}, {"input-tokens", "输入限额", "Token"}, {"output-tokens", "输出限额", "Token"}, {"requests-day", "每日请求", "次"}, {"tokens-day", "每日 Token", "Token"}, {"images", "图片限额", "张"}} {
		for _, prefix := range []string{"x-ratelimit-", "anthropic-ratelimit-", "ratelimit-"} {
			key := func(metric string) string {
				if prefix == "anthropic-ratelimit-" {
					return prefix + k.name + "-" + metric
				}
				return prefix + metric + "-" + k.name
			}
			total, left := num(key("limit")), num(key("remaining"))
			if total == nil && left == nil {
				continue
			}
			r.Windows = append(r.Windows, QuotaAmount{Label: k.label, Unit: k.unit, Total: total, Remaining: left, ResetAt: reset(key("reset"))})
			break
		}
	}
	for _, prefix := range []string{"x-ratelimit-", "ratelimit-"} {
		total, left := num(prefix+"limit"), num(prefix+"remaining")
		if total != nil || left != nil {
			r.Windows = append(r.Windows, QuotaAmount{Label: "通用限额", Unit: "次", Total: total, Remaining: left, ResetAt: reset(prefix + "reset")})
			break
		}
	}
	for _, k := range []struct{ prefix, label string }{{"x-codex-primary", "主窗口"}, {"x-codex-secondary", "次窗口"}, {"anthropic-ratelimit-unified-5h", "5 小时"}, {"anthropic-ratelimit-unified-7d", "7 天"}} {
		used := num(k.prefix + "-used-percent")
		end := reset(k.prefix + "-reset-at")
		if strings.HasPrefix(k.prefix, "anthropic-") {
			used = num(k.prefix + "-utilization")
			if used != nil {
				*used *= 100
			}
			end = reset(k.prefix + "-reset")
		}
		if used == nil || *used > 100 {
			continue
		}
		if end.IsZero() {
			end = reset(k.prefix + "-reset-after-seconds")
		}
		left, total := 100-*used, 100.0
		r.Windows = append(r.Windows, QuotaAmount{Label: k.label, Unit: "%", Remaining: &left, Used: used, Total: &total, ResetAt: end})
	}
	return r
}
