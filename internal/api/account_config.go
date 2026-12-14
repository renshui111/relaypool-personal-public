package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/relaypool/relaypool/internal/pool"
	"github.com/relaypool/relaypool/internal/store"
)

func validAccountQuotaScope(scope string) bool {
	return scope == "" || scope == "shared" || scope == "account" || scope == "model"
}

// 修改调度配置后同步号池，健康状态由号池保留，不被管理请求覆盖。
func (s *Server) handlePatchAccount(w http.ResponseWriter, r *http.Request) {
	s.accountMu.Lock()
	defer s.accountMu.Unlock()
	account, err := s.store.GetAccount(r.Context(), r.PathValue("id"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, 404, "not_found", "账号不存在")
		} else {
			writeError(w, 500, "internal_error", "读取账号失败")
		}
		return
	}
	var req struct {
		Name           *string    `json:"name"`
		MaxInflight    *int       `json:"max_inflight"`
		Priority       *int       `json:"priority"`
		Weight         *int       `json:"weight"`
		QuotaScope     *string    `json:"quota_scope"`
		QuotaGroup     *string    `json:"quota_group"`
		QuotaExpiresAt *time.Time `json:"quota_expires_at"`
		AutoCheckin    *bool      `json:"auto_checkin"`
		DropSystem     *bool      `json:"drop_system_prompt"`
	}
	if err := decodeJSONBody(w, r, &req, 1<<16); err != nil {
		writeError(w, 400, "invalid_request", "请求 JSON 无效")
		return
	}
	if req.Name != nil {
		account.Name = strings.TrimSpace(*req.Name)
		if account.Name == "" {
			writeError(w, 400, "invalid_request", "账号名称不能为空")
			return
		}
		if err := validateAccountName(account.Name); err != nil {
			writeError(w, 400, "invalid_request", err.Error())
			return
		}
	}
	if req.MaxInflight != nil {
		account.MaxInflight = *req.MaxInflight
	}
	if req.Priority != nil {
		account.Priority = *req.Priority
	}
	if req.Weight != nil {
		account.Weight = *req.Weight
	}
	if req.QuotaScope != nil {
		account.QuotaScope = *req.QuotaScope
	} else if account.QuotaScope == "" {
		account.QuotaScope = "shared"
	}
	if req.QuotaGroup != nil {
		account.QuotaGroup = strings.TrimSpace(*req.QuotaGroup)
	}
	if req.QuotaExpiresAt != nil {
		account.QuotaExpiresAt = *req.QuotaExpiresAt
	}
	if len(account.QuotaGroup) > 128 {
		writeError(w, 400, "invalid_request", "额度组名称不能超过 128 字节")
		return
	}
	if req.AutoCheckin != nil {
		if *req.AutoCheckin && !accountCheckinCapability(account).Supported {
			writeError(w, 400, "unsupported_checkin", accountCheckinCapability(account).Note)
			return
		}
		account.AutoCheckin = *req.AutoCheckin
	}
	if req.DropSystem != nil {
		account.DropSystemPrompt = *req.DropSystem
	}
	if account.MaxInflight < 0 || account.Weight < 1 || account.Weight > 1000000 || account.QuotaScope == "" || !validAccountQuotaScope(account.QuotaScope) {
		writeError(w, 400, "invalid_request", "并发上限须为非负数，权重须为正数，额度范围须为 shared、account 或 model")
		return
	}
	if err := s.store.UpdateAccount(r.Context(), account); err != nil {
		writeError(w, 500, "internal_error", "保存账号配置失败")
		return
	}
	s.pool.Upsert(s.accountPoolItem(account))
	writeJSON(w, http.StatusOK, s.buildAccountView(account))
}

// handleClearAccountCooldown 主动解除账号或其中单个模型的冷却与连续退避状态。
func (s *Server) handleClearAccountCooldown(w http.ResponseWriter, r *http.Request) {
	s.accountMu.Lock()
	defer s.accountMu.Unlock()
	id := r.PathValue("id")
	account, err := s.store.GetAccount(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, 404, "not_found", "账号不存在")
		} else {
			writeError(w, 500, "internal_error", "读取账号失败")
		}
		return
	}
	var req struct {
		Model string `json:"model"`
	}
	if r.Body != nil {
		limited := http.MaxBytesReader(w, r.Body, 1<<14)
		raw, readErr := io.ReadAll(limited)
		if readErr != nil {
			writeError(w, 400, "invalid_request", "请求体读取失败")
			return
		}
		if trimmed := strings.TrimSpace(string(raw)); trimmed != "" {
			dec := json.NewDecoder(strings.NewReader(trimmed))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&req); err != nil {
				writeError(w, 400, "invalid_request", "请求 JSON 无效")
				return
			}
		}
	}
	model := strings.TrimSpace(req.Model)
	if len(model) > 256 {
		writeError(w, 400, "invalid_request", "模型名称过长")
		return
	}
	s.pool.ClearCooldown(id, model)
	if item, ok := s.pool.ByID(id); ok {
		s.persistAccountState(item)
	}
	if refreshed, err := s.store.GetAccount(r.Context(), id); err == nil {
		account = refreshed
	}
	writeJSON(w, http.StatusOK, s.buildAccountView(account))
}

// handlePutAccountModels 更新账号手动配置的型号清单，并同步已有加密凭证中的 models 字段。
func (s *Server) handlePutAccountModels(w http.ResponseWriter, r *http.Request) {
	s.accountMu.Lock()
	defer s.accountMu.Unlock()
	id := r.PathValue("id")
	account, err := s.store.GetAccount(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, 404, "not_found", "账号不存在")
		} else {
			writeError(w, 500, "internal_error", "读取账号失败")
		}
		return
	}
	var req struct {
		Models []string `json:"models"`
	}
	if err := decodeJSONBody(w, r, &req, 1<<17); err != nil {
		writeError(w, 400, "invalid_request", "请求 JSON 无效")
		return
	}
	if len(req.Models) > 256 {
		writeError(w, 400, "invalid_request", "单个账号最多配置 256 个型号")
		return
	}
	cleaned := make([]string, 0, len(req.Models))
	seen := map[string]struct{}{}
	for _, m := range req.Models {
		trimmed := strings.TrimSpace(m)
		if trimmed == "" {
			continue
		}
		if len(trimmed) > 256 || strings.ContainsAny(trimmed, "\r\n\x00") {
			writeError(w, 400, "invalid_request", "型号名称包含无效字符或超过长度限制")
			return
		}
		key := pool.CanonicalModelID(trimmed)
		if key == "" {
			continue
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		cleaned = append(cleaned, trimmed)
	}

	if s.store != nil && account.Provider != "workbuddy" {
		if record, err := s.store.GetCredential(r.Context(), id); err == nil && len(record.Payload) > 0 {
			var obj map[string]any
			if json.Unmarshal(record.Payload, &obj) == nil && obj != nil {
				if account.Provider == "muse-app" && obj["muse_mode"] == "muse-app" {
					writeError(w, 400, "invalid_request", "内置 Muse App 使用固定的对话、图片和视频型号")
					return
				}
				if account.Provider == "muse-code" && obj["muse_mode"] == "muse-code" {
					obj["muse_auto_models"] = len(cleaned) == 0
				}
				if len(cleaned) > 0 {
					obj["models"] = cleaned
				} else {
					delete(obj, "models")
				}
				updated, marshalErr := json.Marshal(obj)
				if marshalErr != nil {
					writeError(w, 500, "internal_error", "编码凭证模型清单失败")
					return
				}
				adapter, lookupErr := s.registry.Lookup(account.Provider)
				if lookupErr != nil {
					writeError(w, 400, "invalid_request", "渠道尚未接入适配器")
					return
				}
				decoded, decodeErr := adapter.DecodeCredential(updated)
				if decodeErr != nil {
					writeError(w, 400, "invalid_request", decodeErr.Error())
					return
				}
				if err := s.store.UpsertCredential(r.Context(), store.Credential{
					AccountID:    id,
					RemoteUID:    account.RemoteUID,
					Format:       record.Format,
					Payload:      updated,
					Nickname:     record.Nickname,
					Domain:       record.Domain,
					EnterpriseID: record.EnterpriseID,
					AuthType:     record.AuthType,
					ExpiresAt:    decoded.ExpiresAt,
				}); err != nil {
					writeError(w, 500, "internal_error", "保存模型清单失败")
					return
				}
			}
		}
	}
	s.pool.SetConfiguredModels(id, cleaned)
	writeJSON(w, http.StatusOK, s.buildAccountView(account))
}

func (s *Server) poolRoutingView() map[string]any {
	return map[string]any{
		"strategy": s.pool.Strategy(), "threshold": s.pool.Threshold(),
		"strategies": []map[string]string{
			{"id": pool.StrategyAdaptive, "label": "质量加权", "description": "综合最近成功率、响应等待、实时并发与账号权重，保留低频恢复机会"},
			{"id": pool.StrategyRoundRobin, "label": "均匀轮询", "description": "同优先级账号依次轮流处理请求"},
			{"id": pool.StrategyWeightedRoundRobin, "label": "平滑加权轮询", "description": "按账号权重比例平滑分配请求，不突发挤占高权重号"},
			{"id": pool.StrategyFillFirst, "label": "优先高权重", "description": "优先填满权重最高的可用账号，满载或冷却后再落到下一号"},
		},
		"session_enabled":  s.cfg.Session.Enabled,
		"session_affinity": s.sessions.Stats(),
	}
}

func (s *Server) handleGetPoolRouting(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.poolRoutingView())
}

func (s *Server) handlePutPoolRouting(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Threshold *int   `json:"threshold"`
		Strategy  string `json:"strategy"`
	}
	if err := decodeJSONBody(w, r, &req, 1<<12); err != nil {
		writeError(w, 400, "invalid_request", "请求 JSON 无效")
		return
	}
	strategy := strings.ToLower(strings.TrimSpace(req.Strategy))
	switch strategy {
	case pool.StrategyRoundRobin, pool.StrategyWeightedRoundRobin, pool.StrategyFillFirst, pool.StrategyAdaptive:
	default:
		writeError(w, 400, "invalid_request", "不支持该调度策略")
		return
	}
	s.accountMu.Lock()
	defer s.accountMu.Unlock()
	threshold := s.pool.Threshold()
	if req.Threshold != nil {
		threshold = *req.Threshold
	}
	if threshold < 0 || threshold > 100 {
		writeError(w, 400, "invalid_request", "停调阈值须为 0 至 100 的整数")
		return
	}
	stored := strategy
	if threshold > 0 {
		stored += ":" + strconv.Itoa(threshold)
	}
	if s.store != nil {
		if err := s.store.SetSetting(r.Context(), store.SettingPoolRouting, stored); err != nil {
			writeError(w, 500, "internal_error", "保存路由策略失败")
			return
		}
	}
	s.pool.SetThreshold(threshold)
	s.pool.SetStrategy(strategy)
	writeJSON(w, http.StatusOK, s.poolRoutingView())
}
