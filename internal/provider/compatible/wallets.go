package compatible

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/url"
	"strings"

	"github.com/relaypool/relaypool/internal/provider"
)

// Only decode fields needed to locate the current user's wallet. Never store
// or forward a profile response in quota snapshots or diagnostics.
func (c *Client) walletGet(ctx context.Context, cred provider.Credential, path string, target any) error {
	res, err := c.request(ctx, cred, "GET", path, nil, false)
	if err != nil {
		return fmt.Errorf("账户额度接口不可用")
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 256<<10))
	if err != nil {
		return fmt.Errorf("读取额度失败")
	}
	if c.family == "cline" {
		var envelope struct {
			Success *bool
			Data    json.RawMessage
		}
		if json.Unmarshal(raw, &envelope) != nil {
			return fmt.Errorf("额度格式无效")
		}
		if envelope.Success != nil {
			if !*envelope.Success {
				return fmt.Errorf("额度查询未成功")
			}
			raw = envelope.Data
		}
	}
	if json.Unmarshal(raw, target) != nil {
		return fmt.Errorf("额度格式无效")
	}
	return nil
}

func (c *Client) clineQuota(ctx context.Context, cred provider.Credential) (provider.QuotaSnapshot, error) {
	out := provider.QuotaSnapshot{State: "unknown"}
	var limits struct {
		Limits []struct {
			Type        string
			PercentUsed json.Number
			ResetsAt    json.RawMessage
		}
	}
	if c.walletGet(ctx, cred, "/users/me/plan/usage-limits", &limits) == nil {
		for _, w := range limits.Limits {
			label := map[string]string{"five_hour": "ClinePass 5 小时", "weekly": "ClinePass 每周", "monthly": "ClinePass 每月"}[w.Type]
			used := quotaValue(w.PercentUsed)
			if label == "" || used == nil || *used < 0 {
				continue
			}
			total, remaining := 100.0, max(0, 100-*used)
			out.Amounts = append(out.Amounts, provider.QuotaAmount{Label: label, Unit: "%", Used: used, Remaining: &remaining, Total: &total, ResetAt: resetTime(w.ResetsAt)})
		}
	}
	var me struct{ ID string }
	if c.walletGet(ctx, cred, "/users/me", &me) == nil && me.ID != "" && len(me.ID) <= 128 && !strings.ContainsAny(me.ID, "./\\?#%") {
		var wallet struct {
			Balance json.Number
			UserID  string
		}
		if c.walletGet(ctx, cred, "/users/"+url.PathEscape(me.ID)+"/balance", &wallet) == nil && (wallet.UserID == "" || wallet.UserID == me.ID) {
			if micro := quotaValue(wallet.Balance); micro != nil {
				credits := *micro / 1e6
				out.Amounts = append(out.Amounts, provider.QuotaAmount{Label: "按量积分", Unit: "积分", Remaining: &credits})
			}
		}
	}
	if len(out.Amounts) == 0 {
		return out, fmt.Errorf("无法获取 Cline 额度")
	}
	out.State = "ok"
	out.Message = "ClinePass、按量积分和免费模型分别计量，仅显示查询成功的额度。"
	return out, nil
}

func (c *Client) commandQuota(ctx context.Context, cred provider.Credential) (provider.QuotaSnapshot, error) {
	out := provider.QuotaSnapshot{State: "unknown"}
	cred.Fields = maps.Clone(cred.Fields)
	cred.Fields["base_url"] = strings.TrimSuffix(cred.Field("base_url"), "/provider/v1")
	var me struct{ Org json.RawMessage }
	if err := c.walletGet(ctx, cred, "/alpha/whoami", &me); err != nil {
		return out, err
	}
	path := "/alpha/billing/credits"
	if string(me.Org) != "null" {
		var org struct{ ID string }
		if json.Unmarshal(me.Org, &org) != nil || strings.TrimSpace(org.ID) == "" {
			return out, fmt.Errorf("无法确认计费组织")
		}
		path += "?orgId=" + url.QueryEscape(org.ID)
	}
	var data struct {
		Credits      map[string]json.Number
		WindowLimits struct {
			FiveHour, Weekly struct {
				Used, Cap json.Number
				ResetAt   json.RawMessage
			}
		}
	}
	if err := c.walletGet(ctx, cred, path, &data); err != nil {
		return out, err
	}
	for i, key := range []string{"monthlyCredits", "purchasedCredits", "freeCredits"} {
		if left := quotaValue(data.Credits[key]); left != nil {
			out.Amounts = append(out.Amounts, provider.QuotaAmount{Label: []string{"月度积分", "充值积分", "免费积分"}[i], Unit: "USD", Remaining: left})
		}
	}
	for i := range 2 {
		w := data.WindowLimits.FiveHour
		if i == 1 {
			w = data.WindowLimits.Weekly
		}
		used, total := quotaValue(w.Used), quotaValue(w.Cap)
		if used == nil || total == nil || *total <= 0 || *used < 0 {
			continue
		}
		left := max(0, *total-*used)
		out.Amounts = append(out.Amounts, provider.QuotaAmount{Label: []string{"5 小时额度", "每周额度"}[i], Unit: "USD", Remaining: &left, Used: used, Total: total, ResetAt: resetTime(w.ResetAt)})
	}
	if len(out.Amounts) > 0 {
		out.State = "ok"
	}
	return out, nil
}
