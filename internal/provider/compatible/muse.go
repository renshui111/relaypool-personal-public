package compatible

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
)

var bridgeID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// The reference bridge starts in mock mode. Check its public readiness
// endpoint without a user credential before accepting a generation.
func (c *Client) checkMuseDriver(ctx context.Context, cred provider.Credential) error {
	if c.family != "muse-app" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	endpoint := strings.TrimSuffix(cred.Field("base_url"), "/v1") + "/readyz"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return &provider.Failure{Status: 502, Message: "无法连接 Muse App 桥接服务"}
	}
	defer res.Body.Close()
	// Other compatible implementations can omit this optional endpoint.
	if res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusMethodNotAllowed {
		return nil
	}
	var health struct {
		Ready  *bool
		Driver struct{ Driver string }
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 32<<10)).Decode(&health) != nil {
		return &provider.Failure{Status: 502, Message: "无法读取 Muse App 桥接状态"}
	}
	if health.Driver.Driver == "mock" {
		return &provider.Failure{Status: 400, KindHint: "invalid_request", Code: "mock_bridge", Message: "muse2api 正在使用 mock 模拟驱动，请连接已授权的客户端服务"}
	}
	if health.Ready != nil && !*health.Ready {
		return &provider.Failure{Status: 503, Message: "Muse App 桥接服务未就绪"}
	}
	return nil
}

// Only request the explicitly linked bridge account. Never enumerate client sessions.
func (c *Client) museQuota(ctx context.Context, cred provider.Credential) (provider.QuotaSnapshot, error) {
	out := provider.QuotaSnapshot{State: "unknown"}
	id := cred.Field("bridge_account_id")
	if !bridgeID.MatchString(id) {
		out.Message = "未指定 muse2api 的账号 ID，无法归属订阅额度。"
		return out, nil
	}
	base := strings.TrimSuffix(cred.Field("base_url"), "/v1")
	cred.Fields = maps.Clone(cred.Fields)
	cred.Fields["base_url"] = base
	var body struct {
		Account string `json:"account_id"`
		Quota   struct {
			Weekly json.Number `json:"weekly_used_pct"`
			Reset  string      `json:"resets_at"`
			Found  *bool       `json:"found"`
		}
	}
	if err := c.walletGet(ctx, cred, "/admin/accounts/"+id+"/quota", &body); err != nil {
		return out, err
	}
	if body.Account != id || body.Quota.Found != nil && !*body.Quota.Found {
		return out, nil
	}
	used := quotaValue(body.Quota.Weekly)
	if used == nil || *used < 0 || *used > 100 {
		out.Message = "未读到周用量，模拟驱动返回的计数不会作为真实额度。"
		return out, nil
	}
	left, total := 100-*used, 100.0
	out.Amounts = []provider.QuotaAmount{{Label: "Muse App 每周额度", Unit: "%", Remaining: &left, Total: &total, Used: used}}
	out.State = "ok"
	out.Message = "来自指定桥接账号的快照，桥接池可能调度其他账号。"
	if value := body.Quota.Reset; value != "" && len(value) <= 40 && !strings.Contains(value, cred.Field("api_key")) && !strings.ContainsAny(value, "\r\n") {
		out.Message += "上游显示的重置日期为 " + value + "。"
	}
	return out, nil
}

// FetchMuseCodeCatalog uses the same transport and origin as inference. The
// subscription inventory has richer metadata than the generic model list.
// Only a missing endpoint may fall back. Never retry auth or quota failures.
func (c *Client) FetchMuseCodeCatalog(ctx context.Context, cred provider.Credential) ([]provider.ModelInfo, error) {
	if c.family != "muse" || cred.Field("base_url") != c.defaultBaseURL || !strings.HasSuffix(c.defaultBaseURL, "/v1") {
		return nil, provider.ErrNotReady
	}
	cred.Fields = maps.Clone(cred.Fields)
	delete(cred.Fields, "models")
	cred.Fields["base_url"] = strings.TrimSuffix(c.defaultBaseURL, "/v1")
	resp, err := c.request(ctx, cred, http.MethodGet, "/muse-code/models", nil, false)
	if err != nil {
		if f, ok := provider.AsFailure(err); ok && (f.Status == 404 || f.Status == 405) {
			cred.Fields["base_url"] = c.defaultBaseURL
			return c.FetchCatalog(ctx, cred)
		}
		return nil, err
	}
	defer resp.Body.Close()
	return decodeCatalog(resp.Body, "muse-code")
}
