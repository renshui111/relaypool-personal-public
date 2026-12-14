package browserlogin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
)

const assistAPI = "https://cloudcode-pa.googleapis.com/v1internal"

var googleProject = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,254}$`)

func isGoogle(family string) bool { return family == "gemini" || family == "antigravity" }

// Settings are selected as a pair. Never attach an operator's secret to
// a client ID supplied by a login request.
func googleDefaults(family string, o *provider.BrowserLoginOptions) error {
	o.ProjectID = strings.TrimSpace(o.ProjectID)
	o.ClientID = strings.TrimSpace(o.ClientID)
	if o.ClientID == "" && o.ClientSecret != "" {
		return errors.New("使用自定义客户端密钥时需要填写对应的客户端 ID")
	}
	if o.ClientID == "" {
		for _, prefix := range []string{"RELAYPOOL_" + strings.ToUpper(family) + "_OAUTH_", "RELAYPOOL_GOOGLE_OAUTH_"} {
			if id := strings.TrimSpace(os.Getenv(prefix + "CLIENT_ID")); id != "" {
				o.ClientID = id
				o.ClientSecret = strings.TrimSpace(os.Getenv(prefix + "CLIENT_SECRET"))
				break
			}
		}
	}
	if len(o.ClientID) > 1024 || len(o.ClientSecret) > 4096 || strings.ContainsAny(o.ClientID+o.ClientSecret, "\r\n\x00") {
		return errors.New("Google OAuth 配置格式无效")
	}
	if o.ProjectID != "" && !googleProject.MatchString(o.ProjectID) {
		return errors.New("请填写 Google 项目 ID，不要填写网址或项目名称")
	}
	return nil
}

func discoverProject(ctx context.Context, client *http.Client, family, access string) (string, error) {
	ctx, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	ide := "IDE_UNSPECIFIED"
	if family == "antigravity" {
		ide = "ANTIGRAVITY"
	}
	meta := map[string]string{"ideType": ide, "platform": "PLATFORM_UNSPECIFIED", "pluginType": "GEMINI"}
	doc, status, err := call(ctx, client, http.MethodPost, assistAPI+":loadCodeAssist", encode(map[string]any{"metadata": meta}), http.Header{"Authorization": {"Bearer " + access}})
	if err != nil {
		return "", err
	}
	switch status {
	case 401, 403:
		return "", fmt.Errorf("Google 未允许当前授权访问 Code Assist（HTTP %d）。请检查此账号及客户端的使用权限，或在高级设置中指定已获授权的项目", status)
	case 429:
		return "", errors.New("Google 项目查询限流，请稍后重试")
	}
	if status != 200 {
		return "", fmt.Errorf("Google 项目查询失败（HTTP %d），请稍后重试", status)
	}
	for _, key := range []string{"cloudaicompanionProject", "cloudAICompanionProject"} {
		v, _ := doc[key].(string)
		if v == "" {
			v, _ = object(doc, key)["id"].(string)
		}
		if id := strings.TrimSpace(v); googleProject.MatchString(id) {
			return id, nil
		}
	}
	return "", errors.New("Google 未分配可用项目。请先在官方客户端完成首次开通，或在高级设置中填写已开通 Code Assist 的项目 ID")
}

func finishGoogle(ctx context.Context, client *http.Client, s *provider.BrowserLoginSession, code string) ([]byte, error) {
	if len(s.Raw) > 0 {
		return s.Raw, nil
	}
	var tokens map[string]any
	if len(s.Exchanged) > 0 {
		if json.Unmarshal(s.Exchanged, &tokens) != nil {
			return nil, provider.ErrNotReady
		}
	} else {
		var err error
		if s.GoogleADC != nil {
			var adc provider.GoogleADC
			adc, err = s.GoogleADC(code)
			if err != nil {
				return nil, err
			}
			s.Options.ClientID = adc.ClientID
			s.Options.ClientSecret = adc.ClientSecret
			values := url.Values{"grant_type": {"refresh_token"}, "client_id": {adc.ClientID}, "client_secret": {adc.ClientSecret}, "refresh_token": {adc.RefreshToken}}
			tokens, err = oauthToken(ctx, client, "https://oauth2.googleapis.com/token", values)
			if err == nil && stringField(tokens, "refresh_token") == "" {
				tokens["refresh_token"] = adc.RefreshToken
			}
		} else {
			values := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "client_id": {s.Options.ClientID}, "redirect_uri": {s.Options.RedirectURI}, "code_verifier": {s.Verifier}}
			if s.Options.ClientSecret != "" {
				values.Set("client_secret", s.Options.ClientSecret)
			}
			tokens, err = oauthToken(ctx, client, "https://oauth2.googleapis.com/token", values)
		}
		if err != nil {
			return nil, err
		}
		if stringField(tokens, "expires_at") == "" {
			return nil, errors.New("Google 未返回有效的令牌期限，请重新授权")
		}
		tokens = map[string]any{
			"access_token":  stringField(tokens, "access_token"),
			"refresh_token": stringField(tokens, "refresh_token"),
			"expires_at":    stringField(tokens, "expires_at"),
		}
		s.Exchanged = encode(tokens)
	}
	project := s.Options.ProjectID
	if project == "" {
		var err error
		project, err = discoverProject(ctx, client, s.Family, stringField(tokens, "access_token"))
		if err != nil {
			s.Progress = err.Error()
			return nil, err
		}
	}
	tokens["project_id"] = project
	tokens["mode"] = "code_assist"
	if s.Family == "antigravity" {
		tokens["mode"] = "antigravity"
	}
	tokens["client_id"] = s.Options.ClientID
	tokens["client_secret"] = s.Options.ClientSecret
	tokens["models"] = s.Options.Models
	s.Raw = encode(tokens)
	s.Exchanged = nil
	s.Progress = ""
	return s.Raw, nil
}
