package compatible

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/relaypool/relaypool/internal/provider"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type gatewayConfig struct {
	Gateway string `json:"gateway"`
	UserID  int64  `json:"checkin_user_id"`
	Token   string `json:"checkin_user_token"`
}

func gatewaySettings(raw []byte, base string) (gatewayConfig, error) {
	var g gatewayConfig
	err := json.Unmarshal(raw, &g)
	u, e := url.Parse(base)
	if err != nil || e != nil || (g.Gateway != "" && g.Gateway != "sub2api" && g.Gateway != "newapi") || (g.Gateway != "" && !strings.HasSuffix(base, "/v1")) {
		return g, errors.New("兼容网关仅支持 newapi 或 sub2api，地址需以 /v1 结尾")
	}
	if g.Token != "" || g.UserID != 0 {
		if g.Gateway != "newapi" || g.UserID <= 0 || strings.TrimSpace(g.Token) == "" || strings.ContainsAny(g.Token, "\r\n\x00") || len(g.Token) > 4096 || u.Scheme != "https" {
			return g, errors.New("New API 签到需要 HTTPS、本人用户令牌和正整数用户 ID")
		}
	}
	return g, nil
}

func (c *Client) gatewayQuota(ctx context.Context, cred provider.Credential) (provider.QuotaSnapshot, error) {
	out := provider.QuotaSnapshot{State: "unsupported", Message: "该账号未选择支持的用量接口"}
	base := cred.Field("base_url")
	cred.Fields = maps.Clone(cred.Fields)
	var left *float64
	label, unit := "账户余额", "USD"
	switch c.family {
	case "novita":
		if base != "https://api.novita.ai/openai" {
			return out, nil
		}
		cred.Fields["base_url"] = "https://api.novita.ai"
		var v struct {
			Available json.Number `json:"availableBalance"`
		}
		if e := c.walletGet(ctx, cred, "/openapi/v1/billing/balance/detail", &v); e != nil {
			return out, e
		}
		if n, e := v.Available.Int64(); e == nil {
			value := float64(n) / 10000
			left = &value
		}
	case "openai-compatible":
		g, e := gatewaySettings(cred.Raw, base)
		if e != nil || g.Gateway == "" {
			return out, nil
		}
		if g.Gateway == "sub2api" {
			var v struct {
				Balance, Remaining *float64
				IsValid            *bool
			}
			if e := c.walletGet(ctx, cred, "/usage", &v); e != nil {
				return out, e
			}
			if v.IsValid != nil && !*v.IsValid {
				return provider.QuotaSnapshot{State: "unknown", Message: "网关报告密钥不可用"}, nil
			}
			left = v.Balance
			if left == nil {
				left = v.Remaining
				label = "剩余配额"
				unit = "网关单位"
			}
		} else {
			cred.Fields["base_url"] = strings.TrimSuffix(base, "/v1")
			var v struct {
				Code, Success *bool
				Data          struct {
					Left      *float64 `json:"total_available"`
					Unlimited bool     `json:"unlimited_quota"`
				}
			}
			if e := c.walletGet(ctx, cred, "/api/usage/token/", &v); e != nil {
				return out, e
			}
			if (v.Code != nil && !*v.Code) || (v.Success != nil && !*v.Success) {
				return out, errors.New("网关未返回有效额度")
			}
			if v.Data.Unlimited {
				return provider.QuotaSnapshot{State: "unknown", Message: "密钥未设置额度上限，账户余额未知"}, nil
			}
			left = v.Data.Left
			label = "令牌剩余额度"
			unit = "网关单位"
		}
	}
	if left == nil {
		return provider.QuotaSnapshot{State: "unknown", Message: "未取得可用额度字段"}, nil
	}
	return provider.QuotaSnapshot{State: "ok", Message: "来自上游余额接口", Amounts: []provider.QuotaAmount{{Label: label, Unit: unit, Remaining: left}}}, nil
}

func (c *Client) Checkin(ctx context.Context, cred provider.Credential) (provider.CheckinResult, error) {
	var result provider.CheckinResult
	if c.family != "openai-compatible" {
		return result, provider.ErrUnsupported
	}
	base := cred.Field("base_url")
	g, e := gatewaySettings(cred.Raw, base)
	if e != nil || g.Token == "" {
		return result, provider.ErrUnsupported
	}
	client := *c.http
	client.Timeout = 12 * time.Second
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	request := func(method string) (bool, error) {
		r, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(base, "/v1")+"/api/user/checkin", nil)
		if err != nil {
			return false, provider.ErrNotReady
		}
		r.Header.Set("Authorization", "Bearer "+g.Token)
		r.Header.Set("New-Api-User", strconv.FormatInt(g.UserID, 10))
		res, err := client.Do(r)
		bad := errors.New("未确认 New API 签到状态，请检查站点授权或在网站手动完成验证")
		if err != nil {
			return false, bad
		}
		defer res.Body.Close()
		var v struct {
			Success bool
			Data    struct {
				Enabled bool
				Stats   struct {
					Today *bool `json:"checked_in_today"`
				}
			}
		}
		if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 256<<10)).Decode(&v) != nil || !v.Success {
			return false, bad
		}
		if method == "POST" {
			return true, nil
		}
		if !v.Data.Enabled || v.Data.Stats.Today == nil {
			return false, bad
		}
		return *v.Data.Stats.Today, nil
	}
	done, e := request("GET")
	if e != nil {
		return result, e
	}
	if done {
		return provider.CheckinResult{Status: provider.CheckinAlready, Message: "今日已签到"}, nil
	}
	if _, e = request("POST"); e != nil {
		return result, e
	}
	done, e = request("GET")
	if e != nil || !done {
		return result, errors.New("未确认签到成功，请到站点核对")
	}
	return provider.CheckinResult{Status: provider.CheckinSuccess, Message: "站点已确认今日签到"}, nil
}
