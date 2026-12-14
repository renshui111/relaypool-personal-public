package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/store"
)

type quotaCacheEntry struct {
	key     string
	value   provider.QuotaSnapshot
	expires time.Time
	done    chan struct{}
}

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

func (s *Server) cachedAccountQuota(accountID string) *provider.QuotaSnapshot {
	if accountID == "" {
		return nil
	}
	now := time.Now()
	s.inspectionMu.Lock()
	defer s.inspectionMu.Unlock()
	if s.quotaCache == nil {
		return nil
	}
	entry := s.quotaCache[accountID]
	if entry == nil || entry.done != nil || !entry.expires.After(now) {
		return nil
	}
	val := entry.value
	return &val
}

func (s *Server) cachedQuotaSnapshots() map[string]provider.QuotaSnapshot {
	now := time.Now()
	s.inspectionMu.Lock()
	defer s.inspectionMu.Unlock()
	out := map[string]provider.QuotaSnapshot{}
	for id, entry := range s.quotaCache {
		if entry != nil && entry.done == nil && entry.expires.After(now) {
			out[id] = entry.value
		}
	}
	return out
}

// 只缓存非敏感显示数据，凭证指纹参与校验；余额查询不调用健康报告或启停接口。
func (s *Server) queryQuota(ctx context.Context, id string, cred provider.Credential, adapter provider.QuotaProvider, force bool) provider.QuotaSnapshot {
	sum := sha256.Sum256(cred.Raw)
	key := cred.Provider + ":" + hex.EncodeToString(sum[:])
	for {
		s.inspectionMu.Lock()
		if s.quotaCache == nil {
			s.quotaCache = map[string]*quotaCacheEntry{}
		}
		entry := s.quotaCache[id]
		if entry != nil && entry.done != nil {
			done := entry.done
			s.inspectionMu.Unlock()
			select {
			case <-done:
				continue
			case <-ctx.Done():
				return provider.QuotaSnapshot{State: "error", Message: "额度查询已取消"}
			}
		}
		now := time.Now()
		if entry != nil && entry.key == key && entry.expires.After(now) && (!force || now.Sub(entry.value.CheckedAt) < 5*time.Second) {
			value := entry.value
			s.inspectionMu.Unlock()
			return value
		}
		// 有上限的缓存，已失效且没有在途查询的条目可安全移除。
		if len(s.quotaCache) >= 2048 && entry == nil {
			for other, cached := range s.quotaCache {
				if cached.done == nil {
					delete(s.quotaCache, other)
					break
				}
			}
			if len(s.quotaCache) >= 2048 {
				s.inspectionMu.Unlock()
				return provider.QuotaSnapshot{State: "error", Message: "额度查询较多，请稍后刷新"}
			}
		}
		entry = &quotaCacheEntry{key: key, done: make(chan struct{})}
		s.quotaCache[id] = entry
		s.inspectionMu.Unlock()
		value, err := adapter.FetchQuota(ctx, cred)
		value.CheckedAt = time.Now().UTC()
		if err != nil {
			value = provider.QuotaSnapshot{State: "error", CheckedAt: time.Now().UTC(), Message: inspectionProblem(err, "额度")}
		}
		ttl := time.Minute
		if value.State != "ok" {
			ttl = 15 * time.Second
		}
		s.inspectionMu.Lock()
		entry.value = value
		entry.expires = time.Now().Add(ttl)
		close(entry.done)
		entry.done = nil
		s.inspectionMu.Unlock()
		return value
	}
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
	it, ok := s.pool.ByID(account.ID)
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
	// Only providers with a quota-specific policy renew expiring credentials.
	// No health reset, account enablement, or reward claim is performed here.
	cred, err := (credentialSource{store: s.store, registry: s.registry, OnRevoked: s.recordCredentialRevocation}).loadCredentialWithPolicy(ctx, account.ID, true, true)
	if err != nil {
		if account.AuthType == "api_key" {
			return provider.QuotaSnapshot{State: "error", Message: "无法读取 API 凭证，请核对密钥和地区后重新导入"}
		}
		return provider.QuotaSnapshot{State: "error", Message: "无法读取或续期积分登录态，请检查网络；持续失败时请重新进行浏览器授权"}
	}
	adapter, _ := s.registry.LookupForAccount(account.Provider, account.ID)
	quota, ok := adapter.(provider.QuotaProvider)
	if !ok {
		return provider.QuotaSnapshot{State: "error", Message: "账号出口不可用"}
	}
	value := s.queryQuota(ctx, account.ID, cred, quota, force)
	current, currentErr := s.store.GetCredential(ctx, account.ID)
	if currentErr != nil || current.Revoked || !bytes.Equal(current.Payload, cred.Raw) {
		value = provider.QuotaSnapshot{State: "unknown", Message: "账号凭证已变化，请重新查询额度"}
	}
	return value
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
