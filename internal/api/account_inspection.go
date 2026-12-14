package api

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/store"
)

func (s *Server) quotaSupported(family string) bool {
	adapter, err := s.registry.Lookup(family)
	if err != nil {
		return false
	}
	quota, ok := adapter.(provider.QuotaProvider)
	return ok && quota.SupportsQuota()
}

func (s *Server) invalidateQuotaCache(accountID string) {
	if accountID == "" {
		return
	}
	s.inspectionMu.Lock()
	delete(s.observedLimits, accountID)
	if s.quotaCache != nil {
		delete(s.quotaCache, accountID)
	}
	s.inspectionMu.Unlock()
}

func (s *Server) handleAccountQuota(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !keyFromRequest(r).Permissions.AllowsAccount(id) {
		writeError(w, 403, "key_permission_denied", "无权查看此账号")
		return
	}
	account, err := s.store.GetAccount(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "账号不存在")
		} else {
			writeError(w, http.StatusInternalServerError, "internal_error", "无法读取账号")
		}
		return
	}
	value := s.inspectAccountQuota(r.Context(), account, r.URL.Query().Get("refresh") == "1")
	type view struct {
		provider.QuotaSnapshot
		Usage *store.AccountTrafficStat `json:"local_usage_24h,omitempty"`
	}
	response := view{QuotaSnapshot: value}
	if usage, err := s.store.AccountTrafficSingle(r.Context(), id, time.Now().Add(-24*time.Hour)); err == nil {
		response.Usage = &usage
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) inspectAccountQuota(parent context.Context, account store.Account, force bool) provider.QuotaSnapshot {
	it, ok := s.pool.RuntimeRef(account.ID)
	result := s.fetchAccountQuota(parent, account, force)
	if ok && it.Binding == account.Runtime.Binding && result.State == "ok" {
		switch account.Provider {
		case "antigravity", "codex", "claude", "kimi", "minimax", "glm", "opencode-go", "command-code", "ollama-cloud", "grok":
			s.pool.ObserveWindows(it, false, result.CheckedAt, quotaWindows(result.Amounts))
		}
	}
	result.Limits = s.limitsFor(parent, account)
	return result
}

func (s *Server) fetchAccountQuota(parent context.Context, account store.Account, force bool) provider.QuotaSnapshot {
	if account.CredentialRevoked {
		return provider.QuotaSnapshot{State: "error", Message: "当前凭证已撤销，请重新授权后查询额度"}
	}
	if !s.quotaSupported(account.Provider) {
		return provider.QuotaSnapshot{State: "unsupported", Message: "此渠道未提供已接入的余额接口。若实际调用返回限额，将单独显示。"}
	}
	if !account.HasCredential {
		return provider.QuotaSnapshot{State: "unknown", Message: "尚未配置凭证"}
	}
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	return s.queryQuota(ctx, account, force)
}

// 直接查询上游目录，不把手填型号伪装成上游返回；失败保留原目录与调度状态。
func (s *Server) handleAccountCatalog(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	permissions := keyFromRequest(r).Permissions
	if !permissions.AllowsAccount(id) {
		writeError(w, 403, "key_permission_denied", "无权查看此账号")
		return
	}
	account, err := s.store.GetAccount(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "账号不存在")
		} else {
			writeError(w, http.StatusInternalServerError, "internal_error", "无法读取账号")
		}
		return
	}
	fallback := func(state, message string) {
		names := []string{}
		source := "none"
		if item, ok := s.pool.ByID(id); ok && item.Binding == account.Runtime.Binding {
			for _, model := range availableModels(item) {
				if s.keyAllowsModel(permissions, model, item.Provider) {
					names = append(names, model)
				}
			}
			if len(names) > 0 {
				source = "local"
				message += "。以下为本地已知型号，包含手填、缓存或曾成功调用的型号。"
			}
		}
		writeJSON(w, 200, map[string]any{"state": state, "source": source, "models": names, "message": message})
	}
	if r.URL.Query().Get("local") == "1" {
		fallback("local", "仅查询本地目录")
		return
	}
	if !account.HasCredential {
		fallback("unknown", "尚未配置凭证")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if account.CredentialRevoked {
		fallback("error", "当前凭证已撤销，请重新授权后查询目录")
		return
	}
	cred, err := s.requestCredentials().loadCredential(ctx, id, true)
	if err != nil {
		fallback("error", "无法读取账号凭证")
		return
	}
	if cred.Field("muse_mode") == "muse-app" {
		fallback("local", "内置浏览器提供聊天、图片和视频入口，实际权限由 Muse App 决定")
		return
	}
	if (cred.Provider == "antigravity" && cred.Field("mode") != "antigravity") || cred.Field("mode") == "bedrock" || cred.Field("mode") == "vertex" || cred.Field("mode") == "code_assist" {
		fallback("unsupported", "该渠道需要手动配置型号")
		return
	}
	fields := make(map[string]string, len(cred.Fields))
	for k, v := range cred.Fields {
		fields[k] = v
	}
	fields["models"] = "[]"
	cred.Fields = fields
	adapter, lookupErr := s.registry.LookupForAccount(account.Provider, account.ID)
	if lookupErr != nil {
		fallback("unsupported", "此渠道没有可用的目录适配器")
		return
	}
	models, err := adapter.FetchCatalog(ctx, cred)
	if s.scheduler != nil {
		s.scheduler.RecordCatalogStatus(id, account.Runtime.Binding, err)
	}
	if err != nil && account.Enabled && account.Provider == "workbuddy" && s.scheduler != nil && (account.CredentialExpiresAt.IsZero() || time.Until(account.CredentialExpiresAt) > 10*time.Minute) {
		models, cred, err = s.scheduler.RetryRejectedCatalog(ctx, adapter, cred, account.Runtime.Binding, err)
		s.scheduler.RecordCatalogStatus(id, account.Runtime.Binding, err)
	}
	if err != nil {
		fallback("error", inspectionProblem(err, "模型目录"))
		return
	}
	details := catalogDetails(models, cred)
	names := make([]string, 0, len(details))
	for _, m := range details {
		names = append(names, m.ID)
	}
	if len(names) > 2048 {
		fallback("error", "上游目录超过查询上限")
		return
	}
	if len(names) == 0 {
		fallback("unknown", "上游未返回型号")
		return
	}
	// 网络请求期间允许修改账号；提交目录前确认仍为同一份凭证，避免旧结果覆盖新配置。
	s.accountMu.Lock()
	current, currentErr := s.store.GetCredential(ctx, id)
	if currentErr != nil || current.Revoked || !bytes.Equal(current.Payload, cred.Raw) {
		s.accountMu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"state": "unknown", "message": "账号凭证已变化，请重新查询上游型号"})
		return
	}
	s.pool.MergeModelsForBinding(id, account.Runtime.Binding, names)
	s.accountMu.Unlock()
	if !permissions.AllModels {
		permitted := details[:0]
		names = names[:0]
		for _, m := range details {
			if s.keyAllowsModel(permissions, m.ID, account.Provider) {
				permitted = append(permitted, m)
				names = append(names, m.ID)
			}
		}
		details = permitted
	}
	writeJSON(w, http.StatusOK, map[string]any{"state": "ok", "source": "upstream", "models": names, "details": details, "checked_at": time.Now().UTC(), "message": "来自上游目录，渠道可能使用短时缓存；目录不等于本账号已获准调用全部型号"})
}
