package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/store"
)

func (s *Server) handleAccountsOverview(w http.ResponseWriter, r *http.Request) {
	resolved, errMsg := resolveStatsQuery(r)
	if errMsg != "" {
		writeError(w, http.StatusBadRequest, "invalid_request", errMsg)
		return
	}
	accounts, err := s.store.ListAccounts(r.Context())
	if err != nil {
		log.Printf("admin: accounts overview: list accounts: %v", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "读取账号列表失败")
		return
	}
	poolItems := s.pool.Items()
	trafficMap, err := s.store.AccountTrafficSummaries(r.Context(), resolved.since)
	if err != nil {
		log.Printf("admin: accounts overview: traffic summaries: %v", err)
		trafficMap = map[string]store.AccountTrafficStat{}
	}
	views := s.buildAccountViews(accounts, poolItems)
	for i, acc := range accounts {
		if i >= len(views) {
			break
		}
		views[i]["traffic"] = trafficMap[acc.ID]
		var q provider.QuotaSnapshot
		cached := s.cachedAccountQuota(acc)
		ok := cached != nil
		if ok {
			q = *cached
		}
		q.Limits = s.limitsFor(r.Context(), acc)
		if acc.HasCredential && ((ok && s.quotaSupported(acc.Provider)) || len(q.Limits) > 0) {
			if !ok {
				q.State = "unsupported"
				if s.quotaSupported(acc.Provider) {
					q.State = "unknown"
				}
			}
			views[i]["cached_quota"] = q
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"window":       resolved.key,
		"window_label": resolved.specLabel,
		"accounts":     views,
		"providers":    s.providerEntries(),
		"schedule":     s.checkinScheduleView(),
		"routing":      s.poolRoutingView(),
	})
}

func (s *Server) handleBatchAccountQuotas(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs     []string `json:"ids"`
		Refresh bool     `json:"refresh"`
	}
	if r.Body != nil {
		if err := decodeJSONBody(w, r, &req, 64<<10); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "批量额度参数无效")
			return
		}
	}
	if len(req.IDs) > 500 {
		writeError(w, http.StatusBadRequest, "invalid_request", "单次最多查询 500 个账号的额度")
		return
	}
	accounts, err := s.store.ListAccounts(r.Context())
	if err != nil {
		log.Printf("admin: batch quotas: list accounts: %v", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "读取账号列表失败")
		return
	}

	var targets []store.Account
	if len(req.IDs) > 0 {
		want := make(map[string]struct{}, len(req.IDs))
		for _, id := range req.IDs {
			if trimmed := strings.TrimSpace(id); trimmed != "" {
				want[trimmed] = struct{}{}
			}
		}
		for _, acc := range accounts {
			if _, ok := want[acc.ID]; ok && keyFromRequest(r).Permissions.AllowsAccount(acc.ID) {
				targets = append(targets, acc)
			}
		}
	} else {
		for _, acc := range accounts {
			if acc.HasCredential && keyFromRequest(r).Permissions.AllowsAccount(acc.ID) {
				targets = append(targets, acc)
			}
		}
	}

	results := make(map[string]provider.QuotaSnapshot, len(targets))
	if len(targets) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"data": results})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()

	jobs := make(chan store.Account, len(targets))
	for _, acc := range targets {
		jobs <- acc
	}
	close(jobs)

	workers := 4
	if len(targets) < workers {
		workers = len(targets)
	}
	var (
		mu sync.Mutex
		wg sync.WaitGroup
	)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for acc := range jobs {
				if ctx.Err() != nil {
					return
				}
				snap := s.inspectAccountQuota(ctx, acc, req.Refresh)
				mu.Lock()
				results[acc.ID] = snap
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	writeJSON(w, http.StatusOK, map[string]any{"data": results})
}

func (s *Server) handleBatchAccounts(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs         []string `json:"ids"`
		Action      string   `json:"action"`
		Priority    *int     `json:"priority"`
		Weight      *int     `json:"weight"`
		MaxInflight *int     `json:"max_inflight"`
		QuotaScope  *string  `json:"quota_scope"`
		QuotaGroup  *string  `json:"quota_group"`
		AutoCheckin *bool    `json:"auto_checkin"`
		DropSystem  *bool    `json:"drop_system_prompt"`
	}
	if err := decodeJSONBody(w, r, &req, 64<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "批量操作 JSON 无效")
		return
	}
	ids := make([]string, 0, len(req.IDs))
	seen := make(map[string]struct{}, len(req.IDs))
	for _, raw := range req.IDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 || len(ids) > 500 {
		writeError(w, http.StatusBadRequest, "invalid_request", "请选择 1 到 500 个账号")
		return
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	switch action {
	case "enable", "disable", "clear_cooldown", "patch", "delete":
	default:
		writeError(w, http.StatusBadRequest, "invalid_request", "不支持的批量操作类型")
		return
	}
	if action == "patch" {
		if req.Priority == nil && req.Weight == nil && req.MaxInflight == nil &&
			req.QuotaScope == nil && req.QuotaGroup == nil && req.AutoCheckin == nil && req.DropSystem == nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "请至少提供一项需要修改的配置")
			return
		}
		if req.MaxInflight != nil && *req.MaxInflight < 0 {
			writeError(w, http.StatusBadRequest, "invalid_request", "并发上限须为非负数")
			return
		}
		if req.Weight != nil && (*req.Weight < 1 || *req.Weight > 1000000) {
			writeError(w, http.StatusBadRequest, "invalid_request", "权重须在 1 到 1000000 之间")
			return
		}
		if req.QuotaScope != nil && (*req.QuotaScope == "" || !validAccountQuotaScope(*req.QuotaScope)) {
			writeError(w, http.StatusBadRequest, "invalid_request", "额度范围须为 shared、account 或 model")
			return
		}
		if req.QuotaGroup != nil && len(strings.TrimSpace(*req.QuotaGroup)) > 128 {
			writeError(w, http.StatusBadRequest, "invalid_request", "额度组名称不能超过 128 字节")
			return
		}
	}

	s.accountMu.Lock()
	defer s.accountMu.Unlock()

	accounts := make([]store.Account, 0, len(ids))
	for _, id := range ids {
		acc, err := s.store.GetAccount(r.Context(), id)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				writeError(w, http.StatusNotFound, "not_found", "账号不存在或已被删除："+id)
			} else {
				writeError(w, http.StatusInternalServerError, "internal_error", "读取账号失败")
			}
			return
		}
		accounts = append(accounts, acc)
	}

	var (
		affected int
		skipped  int
		views    = make([]map[string]any, 0, len(accounts))
	)
	for _, acc := range accounts {
		switch action {
		case "enable", "disable":
			want := action == "enable"
			if err := s.store.SetAccountEnabled(r.Context(), acc.ID, want); err != nil {
				writeError(w, http.StatusInternalServerError, "internal_error", "批量更新启停状态失败")
				return
			}
			updated, err := s.store.GetAccount(r.Context(), acc.ID)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "internal_error", "读取更新后账号失败")
				return
			}
			s.pool.Upsert(s.accountPoolItem(updated))
			views = append(views, s.buildAccountView(updated))
			affected++
		case "clear_cooldown":
			s.pool.ClearCooldown(acc.ID, "")
			if live, ok := s.pool.ByID(acc.ID); ok {
				s.persistAccountState(live)
			}
			if refreshed, err := s.store.GetAccount(r.Context(), acc.ID); err == nil {
				acc = refreshed
			}
			views = append(views, s.buildAccountView(acc))
			affected++
		case "patch":
			onlyAutoCheckin := req.Priority == nil && req.Weight == nil && req.MaxInflight == nil &&
				req.QuotaScope == nil && req.QuotaGroup == nil && req.DropSystem == nil && req.AutoCheckin != nil
			if req.Priority != nil {
				acc.Priority = *req.Priority
			}
			if req.Weight != nil {
				acc.Weight = *req.Weight
			}
			if req.MaxInflight != nil {
				acc.MaxInflight = *req.MaxInflight
			}
			if req.QuotaScope != nil {
				acc.QuotaScope = *req.QuotaScope
			} else if acc.QuotaScope == "" {
				acc.QuotaScope = "shared"
			}
			if req.QuotaGroup != nil {
				acc.QuotaGroup = strings.TrimSpace(*req.QuotaGroup)
			}
			if req.DropSystem != nil {
				acc.DropSystemPrompt = *req.DropSystem
			}
			if req.AutoCheckin != nil {
				if *req.AutoCheckin && !accountCheckinCapability(acc).Supported {
					skipped++
					if onlyAutoCheckin {
						views = append(views, s.buildAccountView(acc))
						continue
					}
				} else {
					acc.AutoCheckin = *req.AutoCheckin
				}
			}
			if err := s.store.UpdateAccount(r.Context(), acc); err != nil {
				writeError(w, http.StatusInternalServerError, "internal_error", "批量保存账号配置失败")
				return
			}
			s.pool.Upsert(s.accountPoolItem(acc))
			views = append(views, s.buildAccountView(acc))
			affected++
		case "delete":
			cleanup := s.museProfileCleanup(r.Context(), acc.ID)
			if err := s.store.DeleteAccount(r.Context(), acc.ID); err != nil {
				if !errors.Is(err, store.ErrNotFound) {
					writeError(w, http.StatusInternalServerError, "internal_error", "批量删除账号失败")
					return
				}
				skipped++
				continue
			}
			cleanup()
			s.pool.Remove(acc.ID)
			s.egress.set(acc.ID, nil)
			if s.stateWriter != nil {
				s.stateWriter.forget(acc.ID)
			}
			s.invalidateQuotaCache(acc.ID)
			affected++
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"action":   action,
		"affected": affected,
		"skipped":  skipped,
		"accounts": views,
	})
}

func (s *Server) handleGetAccountDetail(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !keyFromRequest(r).Permissions.AllowsAccount(id) {
		writeError(w, 403, "key_permission_denied", "无权查看此账号")
		return
	}
	account, err := s.store.GetAccount(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "account not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to read account")
		return
	}

	nowUTC := time.Now().UTC()
	traffic24h, err := s.store.AccountTrafficSingle(r.Context(), id, nowUTC.Add(-24*time.Hour))
	if err != nil {
		log.Printf("admin: account detail %s 24h traffic: %v", id, err)
	}
	traffic7d, err := s.store.AccountTrafficSingle(r.Context(), id, nowUTC.Add(-7*24*time.Hour))
	if err != nil {
		log.Printf("admin: account detail %s 7d traffic: %v", id, err)
	}
	recentLogs, err := s.store.ListRequests(r.Context(), store.RequestLogFilter{
		AccountID: id,
		Limit:     10,
	})
	if err != nil {
		log.Printf("admin: account detail %s recent logs: %v", id, err)
		recentLogs = nil
	}
	recentViews := make([]map[string]any, 0, len(recentLogs))
	for _, entry := range recentLogs {
		recentViews = append(recentViews, requestView(entry))
	}
	checkins, err := s.store.ListCheckinRecords(r.Context(), id, 10)
	if err != nil {
		log.Printf("admin: account detail %s checkin records: %v", id, err)
		checkins = []store.CheckinRecord{}
	}

	payload := map[string]any{
		"account":         s.buildAccountView(account),
		"traffic_24h":     traffic24h,
		"traffic_7d":      traffic7d,
		"recent_requests": recentViews,
		"checkin_history": checkins,
	}
	if cachedQuota := s.cachedAccountQuota(account); cachedQuota != nil && account.HasCredential && s.quotaSupported(account.Provider) {
		cachedQuota.Limits = s.limitsFor(r.Context(), account)
		payload["cached_quota"] = cachedQuota
	}
	writeJSON(w, http.StatusOK, payload)
}
