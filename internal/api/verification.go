package api

import (
	"context"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/relaypool/relaypool/internal/pool"
	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/store"
)

func (s *Server) handleVerification(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	perm := keyFromRequest(r).Permissions
	if !perm.AllowsAccount(id) {
		writeError(w, 403, "forbidden", "无权查看此账号")
		return
	}
	item, ok := s.pool.ByID(id)
	if !ok {
		writeError(w, 404, "not_found", "账号不存在")
		return
	}
	if r.Method == http.MethodPut {
		var input struct {
			Stream   bool   `json:"stream"`
			Enabled  *bool  `json:"enabled"`
			Model    string `json:"model"`
			Interval int    `json:"interval_minutes"`
		}
		if err := decodeJSONBody(w, r, &input, 4096); err != nil || input.Enabled == nil {
			writeError(w, 400, "invalid_request", "请指定是否启用")
			return
		}
		var plan *store.VerificationPlan
		if *input.Enabled {
			model := strings.TrimSpace(input.Model)
			if prefix, native, qualified := strings.Cut(model, "/"); qualified && !slices.Contains(item.Models, model) && s.registry.Has(prefix) {
				if prefix != item.Provider {
					writeError(w, 400, "invalid_request", "模型所属渠道与账号不一致")
					return
				}
				model = native
			}
			if model == "" || model == "auto" || model == "cn" || model == "global" || len(model) > 256 || strings.ContainsAny(model, "*\r\n\x00") || input.Interval < 15 || input.Interval > 10080 {
				writeError(w, 400, "invalid_request", "请指定具体模型和 15 至 10080 分钟的间隔")
				return
			}
			if provider.MediaOnlyModel(item.Provider, model) {
				writeError(w, 400, "invalid_request", "媒体模型不能作为定时验证目标")
				return
			}
			if !s.keyAllowsModel(perm, model, item.Provider) {
				writeError(w, 403, "forbidden", "无权验证该模型")
				return
			}
			plan = &store.VerificationPlan{Stream: input.Stream, Model: model, Interval: input.Interval, NextRun: time.Now().Add(time.Duration(input.Interval) * time.Minute).Unix(), Binding: item.Binding}
		}
		if err := s.store.SetVerificationPlan(r.Context(), id, plan); err != nil {
			writeError(w, 500, "internal_error", "保存验证计划失败，请刷新")
			return
		}
	}
	plan, history, err := s.store.VerificationDetails(r.Context(), id, item.Binding)
	if err != nil {
		writeError(w, 500, "internal_error", "读取验证记录失败")
		return
	}
	if !perm.AllModels {
		if plan != nil && !s.keyAllowsModel(perm, plan.Model, item.Provider) {
			plan = nil
		}
		filtered := history[:0]
		for _, v := range history {
			if s.keyAllowsModel(perm, v.Model, item.Provider) {
				filtered = append(filtered, v)
			}
		}
		history = filtered
	}
	latest := []store.Verification{}
	seen := map[[2]string]bool{}
	for _, v := range history {
		k := [2]string{v.Model, v.Capability}
		if v.Current && !seen[k] && v.Status != "skipped" && v.TestedAt >= time.Now().Add(-7*24*time.Hour).Unix() {
			latest = append(latest, v)
			seen[k] = true
		}
	}
	// A read-only snapshot never initiates a billable probe or reveals hidden models.
	state := "unverified"
	for _, v := range latest {
		if v.Capability == "chat" || v.Capability == "stream" {
			if v.Status == "success" {
				state = "recent_success"
				break
			}
			state = "recent_failure"
		}
	}
	if item.AccountDownUntil().After(time.Now()) {
		state = "cooldown"
	}
	if item.Ready != nil && !*item.Ready {
		state = "not_ready"
	}
	if s.scheduler != nil && s.scheduler.CatalogDenied(id, item.Binding) {
		state = "catalog_auth_failed"
	}
	if item.CredentialRevoked {
		state = "credential_revoked"
	}
	if !item.Enabled {
		state = "disabled"
	}
	writeJSON(w, 200, map[string]any{"plan": plan, "history": history, "capabilities": latest, "availability": state})
}

type verificationBindingKey struct{}
type probeKindKey struct{}

func (s *Server) verifyAccount(ctx context.Context, item pool.Item, model, source string, stream bool) accountTestResult {
	start := time.Now()
	r := s.probeAccount(context.WithValue(ctx, verificationBindingKey{}, item.Binding), item, model, source == "manual", stream)
	r.LatencyMS = time.Since(start).Milliseconds()
	if current, ok := s.pool.ByID(item.ID); !ok || current.RuntimeEpoch != item.RuntimeEpoch || current.Binding != item.Binding {
		r.Status = "skipped"
		r.Recovered = false
		r.Kind = "replaced"
		r.Message = "账号或凭证已更换，请重新测试"
		return r
	}
	if r.Kind == "" && r.Status != "success" {
		r.Kind = r.Status
	}
	if key, ok := ctx.Value(keyPermissionsContextKey{}).(store.APIKey); ok && !key.Permissions.AllowsAccount(item.ID) {
		return r
	}
	if s.store != nil && ctx.Err() == nil {
		err := s.store.RecordVerification(ctx, item.ID, item.Binding, store.Verification{Capability: r.Capability, Stream: stream, TestedAt: start.Unix(), Source: source, Model: r.Model, Status: r.Status, Kind: r.Kind, Latency: r.LatencyMS, Recovered: r.Recovered})
		if err != nil {
			log.Printf("verification: cannot record result for %s: %v", item.ID, err)
		}
	}
	return r
}

func (s *Server) verifyDue(ctx context.Context) {
	// Serialize with manual batches and release between accounts.
	for n := 0; n < 50 && ctx.Err() == nil; n++ {
		if !s.accountTestMu.TryLock() {
			return
		}
		more := s.verifyNext(ctx)
		s.accountTestMu.Unlock()
		if !more {
			return
		}
	}
}
func (s *Server) verifyNext(ctx context.Context) bool {
	now := time.Now()
	plan, err := s.store.ClaimVerification(ctx, now)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("verification: claim: %v", err)
		}
		return false
	}
	if plan == nil {
		return false
	}
	item, ok := s.pool.ByID(plan.AccountID)
	if !ok || item.Binding != plan.Binding {
		return true
	}
	if !item.Enabled || item.CredentialRevoked || item.LastKind == pool.KindAuth || item.LastKind == pool.KindNotReady || s.pool.RetryAfter(item, plan.Model) > 0 || (!item.QuotaExpiresAt.IsZero() && !item.QuotaExpiresAt.After(now)) {
		return true
	}
	s.verifyAccount(ctx, item, plan.Model, "scheduled", plan.Stream)
	return true
}
