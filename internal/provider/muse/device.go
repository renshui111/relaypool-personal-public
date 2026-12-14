package muse

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Public device-client identifier, not an account secret. The device grant
// and access token never leave this attempt or enter the credential store.
const deviceClientID = "1031625952748946"
const deviceBase = "https://auth.meta.com/oidc/device/"
const keyEndpoint = "https://api.meta.ai/muse-code/key"

var errDeviceNetwork = errors.New("Muse Code 设备授权请求失败，请检查代理和 Meta 服务")

func devicePost(ctx context.Context, client *http.Client, endpoint string, values url.Values, token string, result any) (int, error) {
	body := values.Encode()
	if token != "" {
		body = "{}"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(body))
	if err != nil {
		return 0, errDeviceNetwork
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if token != "" {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("x-api-version", "1.0.0")
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, errDeviceNetwork
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil || len(data) > 65536 || json.Unmarshal(data, result) != nil {
		return 0, errDeviceNetwork
	}
	return resp.StatusCode, nil
}

func (c *Client) deviceLogin(ctx context.Context, a *attempt) (string, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if c.proxyURL != "" {
		u, err := url.Parse(c.proxyURL)
		if err != nil || u.Hostname() == "" || u.Port() == "" {
			return "", errDeviceNetwork
		}
		tr.Proxy = http.ProxyURL(u)
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return pollDevice(ctx, client, a)
}

func pollDevice(ctx context.Context, client *http.Client, a *attempt) (string, error) {
	a.report("正在申请 Meta 设备授权。")
	var grant struct {
		DeviceCode string `json:"device_code"`
		Code       string `json:"user_code"`
		URI        string `json:"verification_uri"`
		Complete   string `json:"verification_uri_complete"`
		Interval   int    `json:"interval"`
		Expires    int    `json:"expires_in"`
	}
	status, err := devicePost(ctx, client, deviceBase+"authorization/", url.Values{"client_id": {deviceClientID}}, "", &grant)
	if err != nil || status != 200 || grant.DeviceCode == "" || grant.Code == "" || len(grant.Code) > 64 || grant.Expires <= 0 {
		return "", errDeviceNetwork
	}
	link := grant.Complete
	if link == "" {
		link = grant.URI
	}
	u, err := url.Parse(link)
	if err != nil || u.User != nil || u.Scheme != "https" || (u.Host != "auth.meta.com" && u.Host != "meta.com" && u.Host != "www.meta.com") || len(link) > 4096 {
		return "", errors.New("Meta 设备授权地址无效")
	}
	a.mu.Lock()
	a.link = link
	a.progress = "请打开 Meta 授权页，核对设备码 " + grant.Code + " 后确认本人授权。"
	a.mu.Unlock()
	defer func() { a.mu.Lock(); a.link = ""; a.progress = ""; a.mu.Unlock() }()
	if grant.Interval <= 0 {
		grant.Interval = 5
	}
	interval := time.Duration(min(grant.Interval, 900)) * time.Second
	ctx, cancel := context.WithTimeout(ctx, time.Duration(min(grant.Expires, 900))*time.Second)
	defer cancel()
	values := url.Values{"client_id": {deviceClientID}, "device_code": {grant.DeviceCode}, "grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}}
	for {
		select {
		case <-ctx.Done():
			return "", errors.New("Meta 设备授权已取消或超时")
		case <-time.After(interval):
		}
		var reply struct {
			Access string `json:"access_token"`
			Error  string `json:"error"`
		}
		status, err = devicePost(ctx, client, deviceBase+"token/", values, "", &reply)
		if err != nil {
			return "", err
		}
		if status == 400 || status == 200 {
			switch reply.Error {
			case "authorization_pending":
				continue
			case "slow_down":
				interval += 5 * time.Second
				continue
			case "access_denied", "expired_token":
				return "", errors.New("Meta 授权已拒绝或过期")
			}
		}
		if status != 200 || reply.Error != "" || reply.Access == "" {
			return "", errDeviceNetwork
		}
		var key struct {
			APIKey  string          `json:"api_key"`
			Active  *bool           `json:"is_subs_active"`
			Payment bool            `json:"require_payment"`
			Usage   json.RawMessage `json:"subs_usage"`
		}
		status, err = devicePost(ctx, client, keyEndpoint, nil, reply.Access, &key)
		if err != nil {
			return "", err
		}
		if status != 200 || key.Payment || (key.Active != nil && !*key.Active) || strings.TrimSpace(key.APIKey) == "" {
			return "", errors.New("本次授权未取得模型密钥，请检查 Muse Code 订阅状态")
		}
		a.usage = parseLoginUsage(key.Usage, time.Now())
		return strings.TrimSpace(key.APIKey), nil
	}
}
