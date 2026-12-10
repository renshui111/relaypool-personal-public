package api

import (
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/relaypool/relaypool/internal/buildinfo"
	"github.com/relaypool/relaypool/internal/pool"
	"github.com/relaypool/relaypool/internal/store"
)

type overviewDiagnostic struct {
	Severity  string `json:"severity"` // critical | warn | info | ok
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Detail    string `json:"detail"`
	AccountID string `json:"account_id,omitempty"`
	Provider  string `json:"provider,omitempty"`
	Model     string `json:"model,omitempty"`
}

func diagnosticSeverityRank(sev string) int {
	switch sev {
	case "critical":
		return 0
	case "warn":
		return 1
	case "info":
		return 2
	case "ok":
		return 3
	default:
		return 4
	}
}

func buildOverviewDiagnostics(
	filter store.StatsFilter,
	stats *store.Stats,
	modelRoutes []*modelRoute,
	poolItems []pool.Item,
	accountMeta map[string]store.Account,
	hasCredentialKnown bool,
) []overviewDiagnostic {
	now := time.Now()
	out := make([]overviewDiagnostic, 0, 8)

	for _, item := range poolItems {
		if !item.Enabled {
			continue
		}
		if filter.Provider != "" && item.Provider != filter.Provider {
			continue
		}
		if filter.AccountID != "" && item.ID != filter.AccountID {
			continue
		}
		meta, hasMeta := accountMeta[item.ID]
		name := item.Name
		if name == "" && hasMeta {
			name = meta.Name
		}
		if name == "" {
			name = item.ID
		}

		hasCred := !hasCredentialKnown || !hasMeta || meta.HasCredential
		if !hasCred {
			out = append(out, overviewDiagnostic{
				Severity:  "critical",
				Kind:      "missing_credential",
				Title:     name + " 缺少凭证",
				Detail:    "补充凭证后才能参与调度。",
				AccountID: item.ID,
				Provider:  item.Provider,
			})
			continue
		}

		if (item.Ready != nil && !*item.Ready) || item.LastKind == pool.KindAuth || item.LastKind == pool.KindNotReady {
			detail := "最近验证异常，请检查登录态或密钥。"
			if item.LastError != "" {
				detail = item.LastError
			}
			out = append(out, overviewDiagnostic{
				Severity:  "critical",
				Kind:      "auth_failed",
				Title:     name + " 鉴权或节点就绪异常",
				Detail:    detail,
				AccountID: item.ID,
				Provider:  item.Provider,
			})
		} else if hasMeta && meta.AuthType == "oauth" && !meta.CredentialExpiresAt.IsZero() {
			rem := meta.CredentialExpiresAt.Sub(now)
			if rem <= 0 {
				out = append(out, overviewDiagnostic{
					Severity:  "critical",
					Kind:      "credential_expiring",
					Title:     name + " OAuth 凭证已到期",
					Detail:    "请尝试刷新或原地重新授权以防请求中断。",
					AccountID: item.ID,
					Provider:  item.Provider,
				})
			} else if rem <= 30*time.Minute {
				mins := int(rem.Minutes())
				if mins < 1 {
					mins = 1
				}
				out = append(out, overviewDiagnostic{
					Severity:  "warn",
					Kind:      "credential_expiring",
					Title:     name + " OAuth 凭证即将到期",
					Detail:    fmt.Sprintf("预计 %d 分钟后到期，将在调用或保活时自动续期。", mins),
					AccountID: item.ID,
					Provider:  item.Provider,
				})
			}
		}

		if downUntil := item.AccountDownUntil(); downUntil.After(now) {
			sec := int(downUntil.Sub(now).Seconds())
			if sec < 1 {
				sec = 1
			}
			out = append(out, overviewDiagnostic{
				Severity:  "warn",
				Kind:      "account_cooldown",
				Title:     name + " 处于整号冷却",
				Detail:    fmt.Sprintf("预计 %d 秒后恢复尝试。", sec),
				AccountID: item.ID,
				Provider:  item.Provider,
			})
		} else {
			activeModelCools := 0
			for _, until := range item.ModelDownUntil {
				if until.After(now) {
					activeModelCools++
				}
			}
			if activeModelCools > 0 {
				out = append(out, overviewDiagnostic{
					Severity:  "info",
					Kind:      "model_cooldown",
					Title:     fmt.Sprintf("%s 有 %d 个模型处于局部冷却", name, activeModelCools),
					Detail:    "账号其余模型仍可正常调度，也可手动解除冷却。",
					AccountID: item.ID,
					Provider:  item.Provider,
				})
			}
		}

		if item.MaxInflight > 0 && item.InFlight >= item.MaxInflight {
			out = append(out, overviewDiagnostic{
				Severity:  "warn",
				Kind:      "concurrency_saturated",
				Title:     name + " 并发槽位已满",
				Detail:    fmt.Sprintf("当前在途 %d / %d，新请求将优先调度到其他节点。", item.InFlight, item.MaxInflight),
				AccountID: item.ID,
				Provider:  item.Provider,
			})
		}

		if len(item.Models) == 0 {
			out = append(out, overviewDiagnostic{
				Severity:  "warn",
				Kind:      "empty_catalog",
				Title:     name + " 暂无模型目录",
				Detail:    "请在账号详情刷新目录或手动补充可用模型。",
				AccountID: item.ID,
				Provider:  item.Provider,
			})
		}
	}

	if stats != nil {
		for _, ps := range stats.Provider {
			if ps.Provider == "" || ps.Provider == store.UnattributedProvider {
				continue
			}
			completed := ps.Successes + ps.Failures
			if completed >= 5 && ps.SuccessPct < 75 {
				out = append(out, overviewDiagnostic{
					Severity: "warn",
					Kind:     "provider_degraded",
					Title:    fmt.Sprintf("渠道 %s 成功率偏低 (%.1f%%)", ps.Provider, ps.SuccessPct),
					Detail:   fmt.Sprintf("窗口内完成 %d 次，失败 %d 次，建议结合请求日志排查。", completed, ps.Failures),
					Provider: ps.Provider,
				})
			}
		}

		for _, mr := range modelRoutes {
			completed := mr.Successes + mr.Failures
			if completed >= 5 && mr.SuccessPct < 75 {
				label := mr.DisplayName
				if label == "" {
					label = mr.Model
				}
				out = append(out, overviewDiagnostic{
					Severity: "warn",
					Kind:     "model_degraded",
					Title:    fmt.Sprintf("模型 %s 成功率偏低 (%.1f%%)", label, mr.SuccessPct),
					Detail:   fmt.Sprintf("窗口内完成 %d 次，失败 %d 次。", completed, mr.Failures),
					Model:    mr.Model,
				})
			}
		}

		if stats.Summary.FailoverRecovered > 0 {
			out = append(out, overviewDiagnostic{
				Severity: "ok",
				Kind:     "failover_rescued",
				Title:    fmt.Sprintf("故障换号成功兜底 %d 次请求", stats.Summary.FailoverRecovered),
				Detail:   fmt.Sprintf("窗口内共触发 %d 次多节点换号尝试（追加重试 %d 次）。", stats.Summary.FailoverRequests, stats.Summary.ExtraAttempts),
			})
		}
	}

	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := diagnosticSeverityRank(out[i].Severity), diagnosticSeverityRank(out[j].Severity)
		if ri != rj {
			return ri < rj
		}
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		if out[i].AccountID != out[j].AccountID {
			return out[i].AccountID < out[j].AccountID
		}
		return out[i].Model < out[j].Model
	})
	if len(out) > 24 {
		out = out[:24]
	}
	return out
}

// handleOverview serves the entire overview console payload (readiness probe,
// live account snapshot, window statistics, recent calls, diagnostics, and
// optional static metadata) in one atomic HTTP round-trip.
func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	req, errMsg := resolveStatsQuery(r)
	if errMsg != "" {
		writeError(w, http.StatusBadRequest, "invalid_request", errMsg)
		return
	}
	q := r.URL.Query()
	recentLimit := 8
	if raw := strings.TrimSpace(q.Get("recent_limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			if n < 1 {
				n = 1
			} else if n > 50 {
				n = 50
			}
			recentLimit = n
		}
	}
	includeStatic := strings.TrimSpace(q.Get("include_static")) != "0"

	accounts, err := s.store.ListAccounts(r.Context())
	if err != nil {
		log.Printf("admin: overview list accounts: %v", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to load accounts")
		return
	}
	accountMeta := make(map[string]store.Account, len(accounts))
	for _, a := range accounts {
		accountMeta[a.ID] = a
	}

	snap, err := s.store.OverviewSnapshot(r.Context(), req.since, req.buckets, req.bucketDur, req.filter, req.prevSince, req.prevUntil, recentLimit)
	if err != nil {
		log.Printf("admin: overview snapshot: %v", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to compute overview snapshot")
		return
	}

	poolItems := s.pool.Items()
	strategy := s.pool.Strategy()

	recentViews := make([]map[string]any, 0, len(snap.Recent))
	for _, l := range snap.Recent {
		recentViews = append(recentViews, requestView(l))
	}

	payload := map[string]any{
		"ready": map[string]any{
			"ok":      true,
			"service": "relaypool",
		},
		"accounts": s.buildAccountViews(accounts, poolItems),
		"recent":   recentViews,
		"stats":    s.buildStatsPayload(req, snap.Stats, poolItems, strategy, accountMeta, true),
	}

	if includeStatic {
		payload["version"] = map[string]any{
			"version":  buildinfo.Version,
			"commit":   buildinfo.Commit,
			"built_at": buildinfo.BuiltAt,
			"go":       buildinfo.GoVersion(),
		}
		payload["key_armor"] = s.keyArmorState(r)
		payload["schedule"] = s.checkinScheduleView()

		s.armorMu.Lock()
		armorInfo := map[string]any{
			"enabled":  false,
			"default":  "",
			"families": []string{},
			"count":    0,
		}
		if s.armor != nil {
			presets := s.armor.List()
			armorInfo["enabled"] = len(presets) > 0
			armorInfo["default"] = s.armor.Default()
			armorInfo["families"] = s.armor.Families()
			armorInfo["count"] = len(presets)
		}
		s.armorMu.Unlock()
		payload["armor"] = armorInfo
	}

	writeJSON(w, http.StatusOK, payload)
}
