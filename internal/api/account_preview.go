package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/provider/compatible"
)

var platformDocs = map[string]string{
	"openai":    "https://platform.openai.com/api-keys",
	"claude":    "https://console.anthropic.com/settings/keys",
	"gemini":    "https://aistudio.google.com/apikey",
	"codex":     "https://developers.openai.com/codex/auth",
	"workbuddy": "https://www.codebuddy.cn/",
	"qoder":     "https://docs.qoder.com/cli/quickstart",
}

// Only reviewed decoders produce field-level messages. Raw JSON errors and
// upstream bodies can contain bearer tokens or other private material.
func credentialProblem(family string, err error) string {
	if family == "workbuddy" {
		return "请导入包含 access_token 的完整 WorkBuddy 登录态，或使用浏览器授权"
	}
	return err.Error()
}

// Match only published regional sites on new imports. Custom proxies and
// previously saved credentials retain their existing routing semantics.
func importRegion(cred provider.Credential) string {
	if cred.Region != "" {
		return string(cred.Region)
	}
	base := cred.Field("base_url")
	if base == "" || cred.Field("api_key") == "" {
		return ""
	}
	for _, p := range compatible.Profiles() {
		if p.ID != cred.Provider {
			continue
		}
		for _, e := range p.Endpoints {
			if strings.EqualFold(base, e.URL) {
				return e.Region
			}
			prefix, suffix, ok := strings.Cut(e.URL, "{workspace_id}")
			if ok && strings.HasPrefix(base, prefix) && strings.HasSuffix(base, suffix) && len(base) > len(prefix)+len(suffix) {
				workspace := base[len(prefix) : len(base)-len(suffix)]
				if !strings.ContainsAny(workspace, "./:") {
					return e.Region
				}
			}
		}
		break
	}
	return ""
}

func inspectionProblem(err error, kind string) string {
	if f, ok := provider.AsFailure(err); ok {
		switch f.Status {
		case 401:
			return kind + "鉴权失败，请核对密钥、登录有效期和站点"
		case 403:
			return kind + "访问被拒绝，请核对项目、套餐和权限"
		case 404, 405:
			return kind + "接口不可用，请核对基础地址和接口前缀"
		case 429:
			return kind + "查询受限，请稍后重试并检查上游额度"
		}
	}
	return kind + "查询失败，请检查网络、地址或上游支持情况"
}

type modelDetails struct {
	ID        string `json:"id"`
	Name      string `json:"name,omitempty"`
	Context   int    `json:"context_window,omitempty"`
	MaxOutput int    `json:"max_output,omitempty"`
	Tools     bool   `json:"tools,omitempty"`
	Images    bool   `json:"images,omitempty"`
	Reasoning bool   `json:"reasoning,omitempty"`
}

func catalogDetails(models []provider.ModelInfo, cred provider.Credential) []modelDetails {
	var out []modelDetails
	seen := map[string]bool{}
	containsCredential := func(text string) bool {
		for _, field := range []string{"api_key", "access_token", "refresh_token", "id_token", "client_secret", "secret_key", "security_token", "aws_secret_access_key", "aws_session_token", "aws_access_key_id", "model_app_secret", "personal_token"} {
			if secret := cred.Field(field); secret != "" && (text == secret || len(secret) >= 8 && strings.Contains(text, secret)) {
				return true
			}
		}
		return false
	}
	for _, m := range models {
		id := strings.TrimSpace(m.NativeModel)
		if id == "" || seen[id] || len(id) > 256 || strings.ContainsAny(id, "\r\n\x00") || containsCredential(id) {
			continue
		}
		seen[id] = true
		name := strings.TrimSpace(m.DisplayName)
		if name == id || len(name) > 256 || containsCredential(name) {
			name = ""
		}
		out = append(out, modelDetails{id, name, m.ContextWindow, m.MaxOutput, m.Tools, m.Images, m.Reasoning})
	}
	return out
}

// Preview never saves an account, refreshes OAuth, claims rewards or sends
// inference traffic. The catalog read is opt-in and limited to API keys.
func (s *Server) handleAccountPreview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req struct {
		Provider     string `json:"provider"`
		Region       string `json:"region"`
		AuthType     string `json:"auth_type"`
		Credential   string `json:"credential"`
		ProxyURL     string `json:"proxy_url"`
		QueryCatalog bool   `json:"query_catalog"`
	}
	if err := decodeJSONBody(w, r, &req, 1<<20); err != nil || req.Credential == "" {
		writeError(w, 400, "invalid_request", "请填写完整凭证")
		return
	}
	adapter, err := s.registry.Lookup(req.Provider)
	if err != nil {
		writeError(w, 400, "invalid_request", "未知渠道")
		return
	}
	route, ok := s.prepareEgress(w, r, req.Provider, req.ProxyURL)
	if !ok {
		return
	}
	if route != nil {
		adapter = route.adapter
	}
	var entry map[string]any
	for _, p := range s.providerEntries() {
		if p["id"] == req.Provider {
			entry = p
			break
		}
	}
	if entry == nil {
		writeError(w, 400, "invalid_request", "未注册渠道")
		return
	}
	cred, err := decodeImportedCredential(adapter, []byte(req.Credential))
	if c, ok := adapter.(*compatible.Client); ok && req.QueryCatalog && entry["catalog_probe"] == true && err != nil {
		cred, err = c.DecodeCatalogCredential([]byte(req.Credential))
	}
	if err != nil {
		writeError(w, 400, "invalid_credential", credentialProblem(req.Provider, err))
		return
	}
	site := importRegion(cred)
	if req.Region == "" {
		req.Region = site
	}
	if req.Region == "" {
		req.Region, _ = entry["default_region"].(string)
	}
	if regions, ok := entry["regions"].([]string); ok && !slices.Contains(regions, req.Region) {
		writeError(w, 400, "invalid_request", "请选择平台支持的地区")
		return
	}
	if req.Provider == "workbuddy" && strings.TrimSpace(cred.Field("uid")) == "" {
		writeError(w, 400, "invalid_credential", "WorkBuddy 还需要 uid 才能查询目录和聊天，请导入完整登录态")
		return
	}
	if !cred.Ready() || (site != "" && site != req.Region) {
		writeError(w, 400, "invalid_credential", "凭证不完整或地区不匹配")
		return
	}
	auth := credentialAuthType(cred)
	if !slices.Contains(entry["auth_types"].([]string), auth) || validateAuthType(req.AuthType, cred) != nil {
		writeError(w, 400, "invalid_credential", "凭证类型与所选渠道不一致")
		return
	}
	result := map[string]any{"state": "local", "auth_type": auth, "quota_supported": s.quotaSupported(req.Provider), "message": "本地格式检查通过。尚未验证上游身份或推理权限。"}
	if !cred.ExpiresAt.IsZero() {
		result["expires_at"] = cred.ExpiresAt
		if !cred.ExpiresAt.After(time.Now()) {
			result["state"] = "expired"
			result["message"] = "凭证已到期，请重新授权或确认可续期后再使用。"
		}
	}
	if cred.Field("mode") == "code_assist" && result["state"] == "local" {
		switch cred.Field("models") {
		case "", "null", "[]":
			result["state"] = "unknown"
			result["message"] = "登录态格式通过。保存后可从 Google 额度窗口读取型号，未返回名称时可手动补充。"
		}
	}
	if req.QueryCatalog && auth == "api_key" {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		cred.Fields["models"] = "[]"
		models, err := adapter.FetchCatalog(ctx, cred)
		switch {
		case err != nil:
			result["state"] = "error"
			result["message"] = inspectionProblem(err, "模型目录") + "。可手填型号后单独测活。"
		case len(models) > 2048:
			result["state"] = "error"
			result["message"] = "目录过大，请手动填写型号。"
		default:
			details := catalogDetails(models, cred)
			if len(details) == 0 {
				result["state"] = "unknown"
				result["message"] = "未返回可用目录，请手填实际聊天型号。"
			} else {
				result["state"] = "catalog"
				result["details"] = details
				result["message"] = fmt.Sprintf("读到 %d 个型号。公开目录不能证明密钥有效，推理权限需要单独测活。", len(details))
			}
		}
	}
	writeJSON(w, 200, result)
}
