package compatible

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/url"
	"strings"

	"github.com/relaypool/relaypool/internal/provider"
)

// Only use the credential's original base URL. A balance lookup must never
// forward a custom gateway's key to a different host or require an admin key.
func (c *Client) quotaPath() string {
	switch c.family {
	case "opencode-go":
		return "/usage"
	case "glm":
		return "/api/monitor/usage/quota/limit"
	case "minimax":
		return "/api/openplatform/coding_plan/remains"
	case "deepseek":
		return "/user/balance"
	case "kimi":
		return "/users/me/balance"
	case "siliconflow":
		return "/user/info"
	case "openrouter":
		return "/key"
	}
	return ""
}

func (c *Client) SupportsQuota() bool {
	return c.family == "novita" || c.family == "openai-compatible" || c.oauth != nil || c.family == "ollama-cloud" || c.family == "muse-app" || c.family == "cline" || c.family == "command-code" || c.quotaPath() != ""
}

func quotaValue(n json.Number) *float64 {
	v, err := n.Float64()
	if err != nil || math.IsInf(v, 0) || math.IsNaN(v) {
		return nil
	}
	return &v
}

func (c *Client) FetchQuota(ctx context.Context, cred provider.Credential) (provider.QuotaSnapshot, error) {
	var out provider.QuotaSnapshot
	if c.family == "openai-compatible" || c.family == "novita" {
		return c.gatewayQuota(ctx, cred)
	}
	if c.oauth != nil || c.family == "ollama-cloud" {
		return c.extraQuota(ctx, cred)
	}
	if c.family == "muse-app" {
		return c.museQuota(ctx, cred)
	}
	if c.family == "cline" || c.family == "command-code" {
		if cred.Field("base_url") != profileFor(c.family).DefaultBaseURL {
			return provider.QuotaSnapshot{State: "unsupported"}, nil
		}
		if c.family == "cline" {
			return c.clineQuota(ctx, cred)
		}
		return c.commandQuota(ctx, cred)
	}
	path := c.quotaPath()
	var supported bool
	cred, path, supported = c.quotaTarget(cred, path)
	if !supported {
		return provider.QuotaSnapshot{State: "unsupported", Message: "该地址未接入套餐额度查询"}, nil
	}
	if path == "" {
		return provider.QuotaSnapshot{State: "unsupported"}, nil
	}
	res, err := c.request(ctx, cred, "GET", path, nil, false)
	if err != nil {
		return out, err
	}
	defer res.Body.Close()
	const limit = 256 << 10
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(raw) > limit {
		return out, fmt.Errorf("余额响应读取失败")
	}
	if c.family == "opencode-go" || c.family == "glm" || c.family == "minimax" || path == "/usages" {
		return decodeWindows(c.family, raw)
	}
	var r struct {
		Status    *bool
		Code      *int
		Available *bool `json:"is_available"`
		Balances  []struct {
			Currency string
			Total    json.Number `json:"total_balance"`
			Granted  json.Number `json:"granted_balance"`
			ToppedUp json.Number `json:"topped_up_balance"`
		} `json:"balance_infos"`
		Data struct {
			Available json.Number `json:"available_balance"`
			Cash      json.Number `json:"cash_balance"`
			Voucher   json.Number `json:"voucher_balance"`
			Total     json.Number `json:"totalBalance"`
			Limit     json.Number `json:"limit"`
			Remaining json.Number `json:"limit_remaining"`
			Usage     json.Number `json:"usage"`
			Daily     json.Number `json:"usage_daily"`
			Monthly   json.Number `json:"usage_monthly"`
		}
	}
	if json.Unmarshal(raw, &r) != nil || (r.Status != nil && !*r.Status) {
		return out, fmt.Errorf("上游未返回有效余额")
	}
	add := func(label, unit string, n json.Number) {
		if v := quotaValue(n); v != nil {
			out.Amounts = append(out.Amounts, provider.QuotaAmount{Label: label, Unit: unit, Remaining: v})
		}
	}
	host := ""
	if u, err := url.Parse(cred.Field("base_url")); err == nil {
		host = strings.ToLower(u.Hostname())
	}
	switch c.family {
	case "deepseek":
		for _, b := range r.Balances {
			if b.Currency != "CNY" && b.Currency != "USD" {
				continue
			}
			add("账户余额", b.Currency, b.Total)
			if g, p := quotaValue(b.Granted), quotaValue(b.ToppedUp); g != nil && p != nil {
				out.Message += fmt.Sprintf("赠送 %g %s，充值 %g %s。", *g, b.Currency, *p, b.Currency)
			}
		}
		if r.Available != nil && !*r.Available {
			out.Message += "上游报告余额不足。"
		}
	case "kimi":
		unit := map[string]string{"api.moonshot.cn": "CNY", "api.moonshot.ai": "USD"}[host]
		if unit == "" {
			unit = "账户单位"
		}
		add("可用余额", unit, r.Data.Available)
		if cash, voucher := quotaValue(r.Data.Cash), quotaValue(r.Data.Voucher); cash != nil && voucher != nil {
			out.Message = fmt.Sprintf("现金 %g %s，代金券 %g %s。", *cash, unit, *voucher, unit)
		}
	case "siliconflow":
		if r.Code != nil && *r.Code != 20000 {
			return out, fmt.Errorf("硅基流动账户查询未成功")
		}
		unit := map[string]string{"api.siliconflow.cn": "CNY", "api.siliconflow.com": "USD"}[host]
		if unit == "" {
			unit = "账户单位"
		}
		add("账户总余额", unit, r.Data.Total)
	case "openrouter":
		a := provider.QuotaAmount{Label: "当前 Key 限额", Unit: "USD", Remaining: quotaValue(r.Data.Remaining), Used: quotaValue(r.Data.Usage), Total: quotaValue(r.Data.Limit)}
		if a.Used != nil || a.Remaining != nil || a.Total != nil {
			out.Amounts = append(out.Amounts, a)
		}
		out.Message = "仅表示当前 Key 的限额与用量。未设置限额时，剩余金额未知。"
		if day, month := quotaValue(r.Data.Daily), quotaValue(r.Data.Monthly); day != nil && month != nil {
			out.Message += fmt.Sprintf("今日已用 %g USD，本月已用 %g USD。", *day, *month)
		}
	}
	if c.family == "openrouter" && cred.Field("base_url") == "https://openrouter.ai/api/v1" {
		var credits struct {
			Credits *float64 `json:"total_credits"`
			Usage   *float64 `json:"total_usage"`
		}
		var result struct{ Data *json.RawMessage }
		if c.walletGet(ctx, cred, "/credits", &result) == nil && result.Data != nil && json.Unmarshal(*result.Data, &credits) == nil && credits.Credits != nil && credits.Usage != nil {
			left := *credits.Credits - *credits.Usage
			out.Amounts = append(out.Amounts, provider.QuotaAmount{Label: "账户余额", Unit: "USD", Total: credits.Credits, Used: credits.Usage, Remaining: &left})
			out.Message = "账户余额和当前密钥限额分别计算。"
		}
	}
	if len(out.Amounts) == 0 {
		return provider.QuotaSnapshot{State: "unknown", Message: "上游未返回可识别的余额或用量。"}, nil
	}
	out.State = "ok"
	return out, nil
}
