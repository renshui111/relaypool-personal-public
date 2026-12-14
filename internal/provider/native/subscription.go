package native

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/relaypool/relaypool/internal/provider"
	"strconv"
	"strings"
	"time"
)

func (c *Client) codexCatalog(ctx context.Context, cred provider.Credential) ([]provider.ModelInfo, error) {
	res, err := c.request(ctx, cred, "GET", cred.Field("base_url")+"/models?client_version=0.177.3", nil, false)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Models []struct {
			Slug, Visibility string
			Display          string   `json:"display_name"`
			Context          int      `json:"context_window"`
			Inputs           []string `json:"input_modalities"`
		}
		Data []struct{ ID string }
	}
	if err = decodeResponse(res, &doc); err != nil {
		return nil, err
	}
	out := []provider.ModelInfo{}
	seen := map[string]bool{}
	add := func(id, name string, limit int, inputs []string) {
		if id == "" || strings.ContainsAny(id, "*\r\n\x00") || len(id) > 256 || seen[id] || len(out) >= 2048 || strings.HasPrefix(id, "gpt-image-") {
			return
		}
		seen[id] = true
		if name == "" {
			name = id
		}
		m := provider.ModelInfo{NativeModel: id, PublicModel: id, DisplayName: name, ContextWindow: limit}
		for _, v := range inputs {
			if v == "image" {
				m.Images = true
			}
		}
		out = append(out, m)
	}
	for _, m := range doc.Models {
		if m.Visibility == "" || m.Visibility == "list" {
			add(m.Slug, m.Display, m.Context, m.Inputs)
		}
	}
	for _, m := range doc.Data {
		add(m.ID, "", 0, nil)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("未取得可见的 Codex 型号，请保留本地清单")
	}
	return out, nil
}

func (c *Client) SupportsQuota() bool {
	return c.family == "codex" || c.family == "claude" || c.family == "gemini"
}
func (c *Client) NeedsRefresh(cred provider.Credential) bool {
	if cred.Field("api_key") != "" || cred.Field("refresh_token") == "" || cred.ExpiresAt.IsZero() || time.Until(cred.ExpiresAt) >= 10*time.Minute {
		return false
	}
	switch c.family {
	case "codex", "claude":
		return true
	case "gemini", "grok", "antigravity":
		return cred.Field("client_id") != ""
	}
	return false
}
func (c *Client) NeedsQuotaRefresh(cred provider.Credential) bool {
	return c.SupportsQuota() && c.NeedsRefresh(cred)
}
func (c *Client) FetchQuota(ctx context.Context, cred provider.Credential) (provider.QuotaSnapshot, error) {
	out := provider.QuotaSnapshot{State: "unsupported", Message: "仅支持在官方站点使用本人订阅授权查询"}
	if cred.Field("access_token") == "" {
		return out, nil
	}
	var endpoint string
	switch {
	case c.family == "gemini" && cred.Field("mode") == "code_assist" && cred.Field("base_url") == codeAssistBase:
		_, quota, err := c.assistUsage(ctx, cred)
		return quota, err
	case c.family == "codex" && cred.Field("base_url") == "https://chatgpt.com/backend-api/codex":
		endpoint = "https://chatgpt.com/backend-api/wham/usage"
	case c.family == "claude" && cred.Field("base_url") == "https://api.anthropic.com/v1":
		endpoint = "https://api.anthropic.com/api/oauth/usage"
	default:
		return out, nil
	}
	res, err := c.request(ctx, cred, "GET", endpoint, nil, false)
	if err != nil {
		return out, err
	}
	var data map[string]json.RawMessage
	if err = decodeResponse(res, &data); err != nil {
		return out, err
	}
	return subscriptionWindows(c.family, data, time.Now()), nil
}

func subscriptionWindows(family string, data map[string]json.RawMessage, now time.Time) provider.QuotaSnapshot {
	out := provider.QuotaSnapshot{State: "unknown", Message: "上游未返回套餐用量"}
	add := func(label string, used *float64, end time.Time) {
		if used == nil || *used < 0 || *used > 100 {
			return
		}
		total, left := 100., 100-*used
		out.Amounts = append(out.Amounts, provider.QuotaAmount{Label: label, Unit: "%", Remaining: &left, Total: &total, Used: used, ResetAt: end})
	}
	if family == "codex" {
		var limits map[string]json.RawMessage
		json.Unmarshal(data["rate_limit"], &limits)
		for _, id := range []string{"primary_window", "secondary_window"} {
			var w struct {
				Used  *float64 `json:"used_percent"`
				Reset int64    `json:"reset_at"`
				After int64    `json:"reset_after_seconds"`
				Span  int      `json:"limit_window_seconds"`
			}
			if json.Unmarshal(limits[id], &w) != nil {
				continue
			}
			var end time.Time
			if w.Reset > 0 && w.Reset < 253402300800 {
				end = time.Unix(w.Reset, 0).UTC()
			} else if w.After > 0 && w.After <= 32*86400 {
				end = now.Add(time.Duration(w.After) * time.Second)
			}
			label := map[string]string{"primary_window": "主窗口", "secondary_window": "次窗口"}[id]
			if w.Span > 0 && w.Span%86400 == 0 {
				label = fmt.Sprintf("%d 天", w.Span/86400)
			} else if w.Span > 0 && w.Span%3600 == 0 {
				label = fmt.Sprintf("%d 小时", w.Span/3600)
			}
			add(label, w.Used, end)
		}
		var credits struct{ Balance json.RawMessage }
		if json.Unmarshal(data["credits"], &credits) == nil {
			if n, e := strconv.ParseFloat(strings.Trim(string(credits.Balance), "\""), 64); e == nil && n >= 0 && n < 1e18 {
				out.Amounts = append(out.Amounts, provider.QuotaAmount{Label: "Codex 积分", Unit: "credits", Remaining: &n})
			}
		}
	} else {
		for _, id := range []string{"five_hour", "seven_day", "seven_day_sonnet", "seven_day_opus"} {
			var w struct {
				Used  *float64 `json:"utilization"`
				Reset string   `json:"resets_at"`
			}
			if json.Unmarshal(data[id], &w) != nil {
				continue
			}
			end, _ := time.Parse(time.RFC3339, w.Reset)
			add(map[string]string{"five_hour": "5 小时", "seven_day": "7 天", "seven_day_sonnet": "Sonnet 7 天", "seven_day_opus": "Opus 7 天"}[id], w.Used, end)
		}
	}
	if len(out.Amounts) > 0 {
		out.State = "ok"
		out.Message = "来自官方订阅用量接口"
	}
	return out
}
