package api

import (
	"encoding/json"
	"errors"
	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/scheduler"
	"github.com/relaypool/relaypool/internal/store"
	"net/http"
)

const newAPICheckinFormat = provider.NewAPICheckinFormat

func gatewayFormat(family string, raw []byte, format string) string {
	if family != "openai-compatible" {
		return format
	}
	var g struct {
		Gateway string
		Token   string `json:"checkin_user_token"`
		User    int64  `json:"checkin_user_id"`
	}
	if json.Unmarshal(raw, &g) == nil && g.Gateway == "newapi" && g.Token != "" && g.User > 0 {
		return newAPICheckinFormat
	}
	if format == newAPICheckinFormat {
		return "openai-compatible-api_key-v1"
	}
	return format
}
func accountCheckinCapability(a store.Account) provider.CheckinCapability {
	if a.Provider == "openai-compatible" && a.CredentialFormat != newAPICheckinFormat {
		return provider.CheckinCapability{Mode: "none", Label: "未配置签到", Note: "仅支持已单独配置本人签到凭证的 New API 网关"}
	}

	return provider.CheckinForCredential(a.Provider, a.Region, a.CredentialFormat)
}

func (s *Server) handleAccountCheckin(w http.ResponseWriter, r *http.Request) {
	a, err := s.store.GetAccount(r.Context(), r.PathValue("id"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, 404, "not_found", "账号不存在")
		} else {
			writeError(w, 500, "internal_error", "读取账号失败")
		}
		return
	}
	if !a.Enabled {
		writeError(w, 400, "account_disabled", "请先启用账号再领取奖励")
		return
	}
	if a.CredentialRevoked {
		writeError(w, 409, "credential_revoked", "当前凭证已撤销，请重新授权后签到")
		return
	}
	result, err := s.scheduler.Checkin(r.Context(), scheduler.AccountRef{ID: a.ID, Provider: a.Provider, Region: a.Region, CredentialFormat: a.CredentialFormat, Enabled: a.Enabled, Binding: a.Runtime.Binding}, true)
	// A claim may change the balance even if verification subsequently fails.
	// Do not show the pre-claim cached balance when the console reloads.
	s.inspectionMu.Lock()
	delete(s.quotaCache, a.ID)
	s.inspectionMu.Unlock()
	if err != nil {
		if errors.Is(err, provider.ErrUnsupported) {
			writeError(w, 400, "unsupported_checkin", accountCheckinCapability(a).Note)
			return
		}
		writeError(w, 502, "checkin_failed", "领取未成功，请检查登录态、领取资格和原设备信息；若正在领取，请稍后查看结果")
		return
	}
	writeJSON(w, 200, map[string]any{"status": result.Status, "message": result.Message})
}
