package compatible

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/provider/browserlogin"
)

func (c *Client) BeginBrowserLogin(ctx context.Context, o provider.BrowserLoginOptions) (*provider.BrowserLoginSession, error) {
	if (c.oauth == nil && c.family != "openrouter") || o.Region != "global" {
		return nil, provider.ErrUnsupported
	}
	return browserlogin.Begin(ctx, c.http, c.family, o)
}
func (c *Client) PollBrowserLogin(ctx context.Context, s *provider.BrowserLoginSession) ([]byte, bool, error) {
	if (c.oauth == nil && c.family != "openrouter") || s == nil || s.Family != c.family {
		return nil, false, provider.ErrUnsupported
	}
	return browserlogin.Poll(ctx, c.http, s)
}
func (c *Client) CompleteBrowserLogin(ctx context.Context, s *provider.BrowserLoginSession, callback string) ([]byte, error) {
	if (c.oauth == nil && c.family != "openrouter") || s == nil || s.Family != c.family {
		return nil, provider.ErrUnsupported
	}
	return browserlogin.Complete(ctx, c.http, s, callback)
}
func (c *Client) NeedsRefresh(cred provider.Credential) bool {
	return c.oauth != nil && cred.Field("mode") == c.family && c.oauth.NeedsRefresh(cred)
}
func (c *Client) NeedsQuotaRefresh(cred provider.Credential) bool { return c.NeedsRefresh(cred) }
func percentage(label string, percent float64, end time.Time) provider.QuotaAmount {
	total, left := 100., 100-percent
	return provider.QuotaAmount{Label: label, Unit: "%", Total: &total, Used: &percent, Remaining: &left, ResetAt: end}
}
func (c *Client) googleModels(ctx context.Context, cred provider.Credential) ([]provider.ModelInfo, []provider.QuotaAmount, error) {
	body, _ := json.Marshal(map[string]string{"project": cred.Field("project_id")})
	res, err := c.request(ctx, cred, "POST", ":fetchAvailableModels", body, false)
	if err != nil {
		return nil, nil, err
	}
	defer res.Body.Close()
	var doc struct {
		Models map[string]struct {
			DisplayName                      string
			SupportsImages, SupportsThinking bool
			QuotaInfo                        struct {
				RemainingFraction *float64
				ResetTime         string
			}
		}
	}
	if json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&doc) != nil || len(doc.Models) == 0 {
		return nil, nil, errors.New("未取得 Google 项目目录")
	}
	var models []provider.ModelInfo
	var amounts []provider.QuotaAmount
	for id, m := range doc.Models {
		if !strings.HasPrefix(id, "gemini-") && !strings.HasPrefix(id, "claude-") || len(id) > 256 || strings.ContainsAny(id, "\r\n/?#") {
			continue
		}
		models = append(models, provider.ModelInfo{NativeModel: id, PublicModel: id, DisplayName: m.DisplayName, Images: m.SupportsImages, Reasoning: m.SupportsThinking})
		q := m.QuotaInfo
		if q.RemainingFraction != nil && *q.RemainingFraction >= 0 && *q.RemainingFraction <= 1 {
			end, _ := time.Parse(time.RFC3339, q.ResetTime)
			amounts = append(amounts, percentage(id, (1-*q.RemainingFraction)*100, end))
		}
	}
	sort.Slice(models, func(i, j int) bool { return models[i].NativeModel < models[j].NativeModel })
	sort.Slice(amounts, func(i, j int) bool { return amounts[i].Label < amounts[j].Label })
	if len(models) == 0 {
		return nil, nil, errors.New("项目没有可用的 Gemini 或 Claude 型号")
	}
	return models, amounts, nil
}

func (c *Client) extraQuota(ctx context.Context, cred provider.Credential) (provider.QuotaSnapshot, error) {
	out := provider.QuotaSnapshot{State: "unknown", Message: "未取得可用的额度窗口"}
	switch {
	case c.family == "antigravity" && cred.Field("mode") == "antigravity":
		_, amounts, err := c.googleModels(ctx, cred)
		if err != nil {
			return out, err
		}
		out.Amounts = amounts
	case c.family == "grok" && cred.Field("mode") == "grok":
		res, err := c.request(ctx, cred, "GET", "/billing?format=credits", nil, false)
		if err != nil {
			return out, err
		}
		defer res.Body.Close()
		var bill struct {
			Config struct {
				CreditUsagePercent *float64
				CurrentPeriod      struct{ End string }
			}
		}
		if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&bill) != nil {
			return out, nil
		}
		if used := bill.Config.CreditUsagePercent; used != nil && *used >= 0 && *used <= 100 {
			end, _ := time.Parse(time.RFC3339, bill.Config.CurrentPeriod.End)
			out.Amounts = []provider.QuotaAmount{percentage("Grok 积分周期", *used, end)}
		}
	case c.family == "ollama-cloud":
		var settings struct {
			Cookie string `json:"usage_cookie"`
		}
		if json.Unmarshal(cred.Raw, &settings) != nil || settings.Cookie == "" || cred.Field("base_url") != "https://ollama.com/v1" {
			return provider.QuotaSnapshot{State: "unsupported", Message: "仅限官方地址并显式配置本人用量查询会话"}, nil
		}
		if len(settings.Cookie) > 16384 || strings.ContainsAny(settings.Cookie, "\r\n\x00") {
			return out, provider.ErrNotReady
		}
		req, _ := http.NewRequestWithContext(ctx, "GET", "https://ollama.com/settings", nil)
		req.Header.Set("Cookie", settings.Cookie)
		res, err := c.http.Do(req)
		if err != nil {
			return out, errors.New("无法读取 Ollama 用量页")
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return out, nil
		}
		raw, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
		if err != nil {
			return out, nil
		}
		out.Amounts = ollamaAmounts(string(raw))
	default:
		return provider.QuotaSnapshot{State: "unsupported", Message: "当前授权类型只支持响应头限额"}, nil
	}
	if len(out.Amounts) > 0 {
		out.State = "ok"
		out.Message = "来自上游账号用量页面或接口"
	}
	return out, nil
}

var usageLabel = regexp.MustCompile(`(?i)(session|5[- ]hour|5h|weekly|7[- ]day|7d)\s+(?:usage|limit)`)
var usageTime = regexp.MustCompile(`(?i)<time[^>]*datetime=["']([^"']+)["']`)
var usageTag = regexp.MustCompile(`<[^>]{1,512}>`)
var usagePercent = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)\s*%`)

func ollamaAmounts(page string) []provider.QuotaAmount {
	if strings.Contains(strings.ToLower(page), "sign in to ollama") {
		return nil
	}
	start := usageLabel.FindAllStringIndex(page, 16)
	var out []provider.QuotaAmount
	for n, v := range start {
		end := min(len(page), v[1]+640)
		if n+1 < len(start) {
			end = min(end, start[n+1][0])
		}
		block := page[v[1]:end]
		text := strings.ToLower(usageTag.ReplaceAllString(block, " "))
		sub := usagePercent.FindStringSubmatch(text)
		if len(sub) == 0 && strings.Count(block, "width:") == 1 {
			sub = usagePercent.FindStringSubmatch(block[strings.Index(block, "width:"):])
		}
		if len(sub) != 2 {
			continue
		}
		x, e := strconv.ParseFloat(sub[1], 64)
		if e != nil || x > 100 {
			continue
		}
		label := "5 小时"
		if strings.ContainsAny(page[v[0]:v[0]+1], "7Ww") {
			label = "7 天"
		}
		if strings.Contains(text, "remaining") && !strings.Contains(text, "used") {
			x = 100 - x
		}
		var reset time.Time
		if stamp := usageTime.FindStringSubmatch(block); len(stamp) == 2 {
			reset, _ = time.Parse(time.RFC3339, stamp[1])
		}
		out = append(out, percentage(label, x, reset))
	}
	return out
}
