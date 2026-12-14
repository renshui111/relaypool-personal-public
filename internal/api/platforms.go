package api

import (
	"net/http"
	"slices"

	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/provider/compatible"
)

// 能力清单只展示已经注册的渠道，登录态与官方 API 分开说明。
func (s *Server) handlePlatforms(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"data": s.providerEntries()})
}

func (s *Server) providerEntries() []map[string]any {
	entries := []map[string]any{
		{"id": "codearts", "name": "华为云码道 CodeArts", "auth_types": []string{"oauth"}, "default_region": "cn", "regions": []string{"cn"}, "note": "接入码道自身模型服务；导入本人临时 AK/SK、security_token、expires_at，或显式 credential_kind=aksk 的永久 AK/SK。模型目录从上游查询；与华为云 MaaS API Key 不通用。", "documentation": "https://codearts.huaweicloud.com/"},
		{"id": "officeace", "name": "华为云果办 OfficeAce", "auth_types": []string{"oauth"}, "default_region": "cn", "regions": []string{"cn"}, "note": "接入果办自身模型网关；导入本人 model_app_key、model_app_secret 及下发的 model_base_url。聊天使用 Basic 应用鉴权，不接受码道 AK/SK 代替；模型目录不代表每个型号均有推理权限。", "documentation": "https://www.huaweicloud.com/product/officeace.html"},
		{"id": "trae-intl", "name": "Trae 国际远程会话", "auth_types": []string{"oauth"}, "default_region": "global", "regions": []string{"global"}, "note": "导入本人 Trae 国际完整登录态（access_token、uid，可选 refresh_token、原 web_id、referer_origin、timezone）。通过远程会话协议提供文本回复，不自动创建项目。当前不支持客户端函数工具、图片、采样或思考控制；创建成功后不自动重复换号。", "documentation": "https://www.trae.ai"},
		{"id": "qoder", "name": "Qoder 登录态", "auth_types": []string{"oauth"}, "default_region": "cn", "regions": []string{"cn", "global"}, "note": "导入本人 Qoder 完整账户 JSON（account/auth），或填写 personal_token 与 region；直接调用桌面协议，无需额外运行 CLI。型号填写 Qoder 实际 key，例如 auto。原生 CLI 加密凭证不可直接导入。", "documentation": "https://qoder.com"},
		{"id": "trae", "name": "Trae 国内聊天登录态", "auth_types": []string{"oauth"}, "default_region": "cn", "regions": []string{"cn"}, "note": "导入本人国内完整账户 JSON：access_token、uid、machine_id、device_id；保留原设备信息。可选 variant=solo/cn、scene=solo_work_lite/chat_v3。国际版请选择 Trae 国际远程会话渠道。", "documentation": "https://www.trae.cn"},
		{"id": "workbuddy", "name": "WorkBuddy 订阅", "auth_types": []string{"oauth"}, "browser_login": true, "default_base_url": "", "note": "保留原有国内、海外浏览器授权。"},
		{"id": "claude", "name": "Claude / Anthropic", "auth_types": []string{"api_key", "oauth"}, "default_base_url": "https://api.anthropic.com/v1", "note": "支持官方 API、浏览器授权和本人 Claude Code 登录态导入；本机接收回调，局域网和远程可回填授权码，登录态加密保存并自动续期。模型权限与用量以该账号上游返回为准。"},
		{"id": "gemini", "name": "Gemini / Google", "auth_types": []string{"api_key", "oauth"}, "default_base_url": "https://generativelanguage.googleapis.com/v1beta", "note": "官方 API 或 Code Assist 登录态。浏览器授权后自动查询可用项目。"},
		{"id": "openai", "name": "OpenAI 官方 API", "auth_types": []string{"api_key"}, "default_base_url": "https://api.openai.com/v1", "note": "通过原生 Responses API 接入；ChatGPT 订阅请选择 Codex。"},
		{"id": "codex", "name": "ChatGPT / Codex 登录态", "auth_types": []string{"oauth"}, "default_base_url": "https://chatgpt.com/backend-api/codex", "note": "浏览器授权或导入本人 Codex auth.json。自动读取可用型号和订阅窗口，也可手填型号。"},
		{"id": "openai-compatible", "name": "其他 OpenAI 兼容服务", "auth_types": []string{"api_key"}, "default_base_url": "", "note": "适用于本人配置的兼容服务或独立登录态网关，基础地址需含接口前缀。"},
	}
	for _, p := range compatible.Profiles() {
		entries = append(entries, map[string]any{"id": p.ID, "name": p.Name, "auth_types": []string{"api_key"}, "default_base_url": p.DefaultBaseURL, "default_region": p.DefaultRegion, "models_required": p.ModelsRequired, "note": p.Note, "documentation": p.Documentation, "endpoints": p.Endpoints})
	}
	out := []map[string]any{}
	for _, entry := range entries {
		id := entry["id"].(string)
		if id == "openrouter" {
			entry["browser_login_note"] = "通过 OpenRouter 官方授权页生成用户控制的 API Key，授权后可在平台撤销。"
		}
		if id == "grok" || id == "antigravity" {
			entry["auth_types"] = []string{"api_key", "oauth"}
			if id == "grok" {
				entry["browser_login_note"] = "使用自己获准的 xAI OAuth 客户端 ID。"
			}
		}
		entry["browser_login"] = provider.BrowserLoginSupported(id)
		entry["text_generation"] = id != "typesafe"
		entry["account_probe"] = true
		entry["structured_evaluation"] = id == "typesafe"
		entry["renewal_mode"] = "none"
		switch id {
		case "workbuddy", "qoder", "trae", "trae-intl", "claude", "codex", "grok", "antigravity", "codearts":
			entry["renewal_mode"] = "authorization"
		case "gemini":
			entry["renewal_mode"] = "authorization_or_service_account"
		case "officeace":
			entry["renewal_mode"] = "billing_session"
		}
		entry["keepalive_supported"] = entry["renewal_mode"] != "none" || id == "muse-app"
		entry["keepalive_enabled"] = s.cfg.Schedule.KeepaliveEnabled && entry["keepalive_supported"] == true
		switch id {
		case "muse-app":
			entry["browser_login_note"] = "内置模式用独立浏览器，定时保活只检查空闲会话。过期后请重新授权。密钥入口仅供已有桥接服务使用。"
		case "muse-code":
			entry["browser_login_note"] = "支持官方客户端或设备授权，按账号权限刷新目录。授权时若有用量可短时展示。密钥入口仅供已有桥接服务使用。"
		}
		entry["quota_supported"] = s.quotaSupported(id)
		entry["limits_from_headers"] = true
		for _, kind := range []string{"tts", "stt", "embeddings", "systemone", "web_search", "x_search"} {
			entry[kind] = provider.SupportsExtension(id, kind)
		}
		entry["image_edits"] = provider.SupportsOperation(id, "image", "edits")
		entry["video_edits"] = provider.SupportsOperation(id, "video", "edits")
		entry["video_extensions"] = provider.SupportsOperation(id, "video", "extensions")
		entry["image_generation"] = provider.SupportsMedia(id, "image")
		entry["video_generation"] = provider.SupportsMedia(id, "video")
		entry["catalog_probe"] = entry["models_required"] == true && id != "antigravity" && id != "perplexity"
		entry["catalog_mode"] = "upstream"
		if entry["models_required"] == true {
			entry["catalog_mode"] = "manual"
		}
		if id == "gemini" || id == "qoder" || id == "antigravity" {
			entry["catalog_mode"] = "conditional"
		}
		if id == "openai" || id == "openai-compatible" {
			entry["default_region"] = "global"
		}
		if region, ok := entry["default_region"].(string); ok && entry["regions"] == nil && id != "openai-compatible" {
			regions := []string{region}
			if endpoints, ok := entry["endpoints"].([]compatible.Endpoint); ok {
				for _, e := range endpoints {
					if !slices.Contains(regions, e.Region) {
						regions = append(regions, e.Region)
					}
				}
			}
			entry["regions"] = regions
		}
		if id == "openai-compatible" {
			entry["regions"] = []string{"cn", "global"}
		}
		if id == "openai-compatible" {
			entry["newapi_checkin"] = provider.CheckinFor("newapi", "cn")
		}
		entry["checkin"] = provider.CheckinFor(id, "cn")
		entry["checkin_by_region"] = map[string]any{"cn": provider.CheckinFor(id, "cn"), "global": provider.CheckinFor(id, "global")}
		if id == "gemini" || id == "codex" || id == "trae-intl" || id == "claude" {
			entry["regions"] = []string{"global"}
			entry["default_region"] = "global"
		}
		if id == "workbuddy" {
			entry["regions"] = []string{"cn", "global"}
			entry["default_region"] = "cn"
		}
		if id == "gemini" || id == "antigravity" {
			entry["browser_login_note"] = "用 Google 账号登录，自动识别 Code Assist 项目。网关没有配置 OAuth 客户端时，使用 Google Cloud CLI 并回填一次性验证码。"
		}
		if id == "claude" {
			entry["browser_login_note"] = "在本人浏览器同意授权，本机可自动保存；远程部署请复制完整授权码（包含 # 后的状态）。可配置获准的自有 OAuth 客户端与注册回调地址。"
		}
		if doc := platformDocs[id]; doc != "" {
			entry["documentation"] = doc
		}
		if s.registry.Has(entry["id"].(string)) {
			out = append(out, entry)
		}
	}
	return out
}
