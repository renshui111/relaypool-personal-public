package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/relaypool/relaypool/internal/pool"
	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/store"
)

type limitSamples struct {
	epoch, binding uint64
	reports        []provider.LimitReport
}

func (s *Server) captureLimits(item pool.Item, r provider.LimitReport) {
	s.inspectionMu.Lock()
	defer s.inspectionMu.Unlock()
	current, ok := s.pool.RuntimeRef(item.ID)
	if !ok || current.RuntimeEpoch != item.RuntimeEpoch || current.Binding != item.Binding || len(r.Model) > 256 {
		return
	}
	if item.Provider == "codex" || item.Provider == "claude" {
		var plan []provider.QuotaAmount
		for _, v := range r.Windows {
			if v.Unit == "%" {
				plan = append(plan, v)
			}
		}
		s.pool.ObserveWindows(item, true, r.ObservedAt, quotaWindows(plan))
	}
	if s.observedLimits == nil {
		s.observedLimits = map[string]limitSamples{}
	}
	old := s.observedLimits[item.ID]
	reports := []provider.LimitReport{r}
	if old.epoch == item.RuntimeEpoch && old.binding == item.Binding {
		for _, prev := range old.reports {
			if prev.Model == r.Model {
				if prev.ObservedAt.After(r.ObservedAt) {
					return
				}
				continue
			}
			if len(reports) < 8 {
				reports = append(reports, prev)
			}
		}
	}
	s.observedLimits[item.ID] = limitSamples{item.RuntimeEpoch, item.Binding, reports}
}

func (s *Server) limitsFor(ctx context.Context, account store.Account) []provider.LimitReport {
	key, restricted := ctx.Value(keyPermissionsContextKey{}).(store.APIKey)
	if restricted && !key.Permissions.AllowsAccount(account.ID) {
		return nil
	}
	s.inspectionMu.Lock()
	samples := s.observedLimits[account.ID]
	s.inspectionMu.Unlock()
	if samples.binding != account.Runtime.Binding || len(samples.reports) == 0 {
		return nil
	}
	current, ok := s.pool.RuntimeRef(account.ID)
	if !ok || current.RuntimeEpoch != samples.epoch || current.Binding != samples.binding {
		return nil
	}
	now := time.Now()
	var reports []provider.LimitReport
	for _, r := range samples.reports {
		if restricted && !s.keyAllowsModel(key.Permissions, r.Model, account.Provider) {
			continue
		}
		if !r.RetryAt.After(now) {
			r.RetryAt = time.Time{}
		}
		windows := []provider.QuotaAmount{}
		for _, w := range r.Windows {
			expiry := w.ResetAt
			if expiry.IsZero() {
				expiry = r.ObservedAt.Add(5 * time.Minute)
			}
			if now.Before(expiry) {
				windows = append(windows, w)
			}
		}
		r.Windows = windows
		if len(windows) > 0 || !r.RetryAt.IsZero() {
			reports = append(reports, r)
		}
	}
	return reports
}

func quotaWindows(values []provider.QuotaAmount) []pool.Window {
	var out []pool.Window
	for _, v := range values {
		if v.ResetAt.IsZero() || v.Total == nil || *v.Total <= 0 {
			continue
		}
		var used float64
		if v.Used != nil {
			used = *v.Used
		} else if v.Remaining != nil {
			used = *v.Total - *v.Remaining
		} else {
			continue
		}
		out = append(out, pool.Window{Label: v.Label, Used: used / *v.Total * 100, Until: v.ResetAt})
	}
	return out
}
func (s *Server) handleDiagnosis(w http.ResponseWriter, r *http.Request) {
	model := strings.TrimSpace(r.URL.Query().Get("model"))
	if model == "" || len(model) > 256 {
		writeError(w, 400, "invalid_request", "请输入型号")
		return
	}
	native, family := s.modelRoute(model)
	allowed, ok := s.permittedRouteAccounts(w, r, native, family)
	if !ok {
		return
	}
	rows := s.pool.Diagnose(pool.RouteQuery{PublicModel: native, ProviderFilter: family, AllowedAccounts: allowed})
	writeJSON(w, 200, map[string]any{"model": native, "strategy": s.pool.Strategy(), "accounts": rows})
}
