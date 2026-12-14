package compatible

import (
	"encoding/json"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
)

// Keep requests on the configured origin. A regular pay-as-you-go key must
// not be probed against a different host's subscription endpoint.
func (c *Client) quotaTarget(cred provider.Credential, path string) (provider.Credential, string, bool) {
	base := cred.Field("base_url")
	switch c.family {
	case "opencode-go":
		if strings.HasSuffix(base, "/zen/go") || strings.HasSuffix(base, "/inference/go") {
			path = "/v1/usage"
		}
		if strings.HasSuffix(base, "/openai/v1") {
			cred.Fields = maps.Clone(cred.Fields)
			cred.Fields["base_url"] = strings.TrimSuffix(base, "/openai/v1") + "/v1"
		}
	case "glm":
		if base != "https://open.bigmodel.cn/api/coding/paas/v4" && base != "https://api.z.ai/api/coding/paas/v4" {
			return cred, "", false
		}
		cred.Fields = maps.Clone(cred.Fields)
		cred.Fields["base_url"] = strings.TrimSuffix(base, "/api/coding/paas/v4")
	case "minimax":
		if base != "https://api.minimaxi.com/v1" && base != "https://api.minimax.io/v1" {
			return cred, "", false
		}
	case "kimi":
		if base == "https://api.kimi.com/coding/v1" {
			path = "/usages"
		}
	}
	return cred, path, true
}

func resetTime(raw json.RawMessage) time.Time {
	value := strings.Trim(string(raw), `"`)
	if n, err := strconv.ParseInt(value, 10, 64); err == nil && n > 0 {
		if n > 100000000000 {
			return time.UnixMilli(n).UTC()
		}
		return time.Unix(n, 0).UTC()
	}
	t, _ := time.Parse(time.RFC3339, value)
	return t
}

func decodeWindows(family string, raw []byte) (provider.QuotaSnapshot, error) {
	var out provider.QuotaSnapshot
	add := func(label string, used float64, reset json.RawMessage) {
		if label == "" || used < 0 {
			return
		}
		remaining, total := max(0, 100-used), 100.0
		out.Amounts = append(out.Amounts, provider.QuotaAmount{Label: label, Unit: "%", Used: &used, Remaining: &remaining, Total: &total, ResetAt: resetTime(reset)})
	}
	invalid := fmt.Errorf("上游套餐用量响应无效")
	switch family {
	case "opencode-go":
		type window struct {
			Percent  json.Number
			ResetsAt json.RawMessage
		}
		var body struct{ Usage map[string]window }
		if json.Unmarshal(raw, &body) != nil {
			return out, invalid
		}
		if body.Usage == nil && json.Unmarshal(raw, &body.Usage) != nil {
			return out, invalid
		}
		for i, key := range []string{"rolling", "weekly", "monthly"} {
			w := body.Usage[key]
			if used := quotaValue(w.Percent); used != nil {
				add([]string{"滚动额度", "每周额度", "每月额度"}[i], *used, w.ResetsAt)
			}
		}
	case "glm":
		var body struct {
			Success *bool
			Data    struct {
				Limits []struct {
					Type          string
					Unit          int
					Percentage    json.Number
					NextResetTime json.RawMessage
				}
			}
		}
		if json.Unmarshal(raw, &body) != nil || body.Success != nil && !*body.Success {
			return out, invalid
		}
		for _, limit := range body.Data.Limits {
			if limit.Type != "TOKENS_LIMIT" && limit.Type != "CREDIT_LIMIT" {
				continue
			}
			if used := quotaValue(limit.Percentage); used != nil {
				add(map[int]string{3: "5 小时额度", 6: "每周额度"}[limit.Unit], *used, limit.NextResetTime)
			}
		}
	case "minimax":
		var body struct {
			Status struct {
				Code int `json:"status_code"`
			} `json:"base_resp"`
			Models []struct {
				Name      string          `json:"model_name"`
				Remaining json.Number     `json:"current_interval_remaining_percent"`
				End       json.RawMessage `json:"end_time"`
				Active    int             `json:"current_weekly_status"`
				Week      json.Number     `json:"current_weekly_remaining_percent"`
				WeekEnd   json.RawMessage `json:"weekly_end_time"`
			} `json:"model_remains"`
		}
		if json.Unmarshal(raw, &body) != nil || body.Status.Code != 0 {
			return out, invalid
		}
		for _, m := range body.Models {
			if !strings.EqualFold(m.Name, "general") {
				continue
			}
			if v := quotaValue(m.Remaining); v != nil && *v >= 0 {
				add("当前周期额度", 100-*v, m.End)
			}
			if v := quotaValue(m.Week); m.Active == 1 && v != nil && *v >= 0 {
				add("每周额度", 100-*v, m.WeekEnd)
			}
			break
		}
	case "kimi":
		type count struct {
			Limit, Remaining json.Number
			ResetTime        json.RawMessage
		}
		var body struct {
			Usages map[string]struct {
				Ratio json.Number     `json:"used_ratio"`
				Reset json.RawMessage `json:"reset_time"`
			}
			Usage  count
			Limits []struct{ Detail count }
		}
		if json.Unmarshal(raw, &body) != nil {
			return out, invalid
		}
		for i, key := range []string{"limit_5h", "limit_7d", "limit_month_total", "limit_month_code"} {
			label := []string{"5 小时额度", "每周额度", "每月总额度", "每月代码额度"}[i]
			w := body.Usages[key]
			if v := quotaValue(w.Ratio); v != nil && *v >= 0 && *v <= 1 {
				add(label, 100*(*v), w.Reset)
				continue
			}
			var counts count
			if i == 0 && len(body.Limits) > 0 {
				counts = body.Limits[0].Detail
			} else if i == 1 {
				counts = body.Usage
			} else {
				continue
			}
			limit, left := quotaValue(counts.Limit), quotaValue(counts.Remaining)
			if limit != nil && left != nil && *limit > 0 && *left >= 0 && *left <= *limit {
				add(label, 100*(1 - *left / *limit), counts.ResetTime)
			}
		}
	}
	if len(out.Amounts) == 0 {
		return provider.QuotaSnapshot{State: "unknown", Message: "未返回可识别的套餐用量"}, nil
	}
	out.State = "ok"
	return out, nil
}
