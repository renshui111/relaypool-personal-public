package api

import (
	"context"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/relaypool/relaypool/internal/modelid"
	"github.com/relaypool/relaypool/internal/pool"
	"github.com/relaypool/relaypool/internal/store"
)

// Stats windows the console can request, as (label, duration, bucket duration).
//
// The bucket width is chosen per window so the chart keeps a readable number of
// points: a 24h window at 1-minute resolution would be 1440 points, which is
// both slow to render and impossible to read.
var statsWindows = map[string]struct {
	Duration time.Duration
	Bucket   time.Duration
	Buckets  int
	Label    string
}{
	"1h":    {Duration: time.Hour, Bucket: time.Minute, Buckets: 60, Label: "1 小时"},
	"6h":    {Duration: 6 * time.Hour, Bucket: 15 * time.Minute, Buckets: 24, Label: "6 小时"},
	"today": {Label: "今日"},
	"24h":   {Duration: 24 * time.Hour, Bucket: time.Hour, Buckets: 24, Label: "24 小时"},
	"7d":    {Duration: 7 * 24 * time.Hour, Bucket: 6 * time.Hour, Buckets: 28, Label: "7 天"},
	"30d":   {Duration: 30 * 24 * time.Hour, Bucket: 24 * time.Hour, Buckets: 30, Label: "30 天"},
	"all":   {Buckets: 30, Label: "全部"},
}

var statsWindowOrder = []string{"1h", "6h", "today", "24h", "7d", "30d", "all"}

// defaultStatsWindow is used when the request omits one.
const defaultStatsWindow = "24h"

type resolvedStatsQuery struct {
	key       string
	specLabel string
	since     time.Time
	prevSince time.Time
	prevUntil time.Time
	buckets   int
	bucketDur time.Duration
	filter    store.StatsFilter
}

func resolveStatsQuery(r *http.Request) (resolvedStatsQuery, string) {
	q := r.URL.Query()
	key := strings.ToLower(strings.TrimSpace(q.Get("window")))
	if key == "" {
		key = defaultStatsWindow
	}
	spec, ok := statsWindows[key]
	if !ok {
		return resolvedStatsQuery{}, "window must be one of 1h, 6h, today, 24h, 7d, 30d, all"
	}

	// Allow the caller to shrink the bucket count for a small screen, but keep
	// it inside a range that still produces a meaningful chart.
	buckets := spec.Buckets
	customBuckets := false
	if raw := strings.TrimSpace(q.Get("buckets")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 4 && n <= 240 {
			buckets = n
			customBuckets = true
		}
	}

	var since, prevSince, prevUntil time.Time
	var bucketDur time.Duration
	nowUTC := time.Now().UTC()
	switch key {
	case "today":
		nowLocal := time.Now()
		startLocal := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, nowLocal.Location())
		since = startLocal.UTC()
		span := nowUTC.Sub(since)
		if span > 0 {
			prevStartLocal := startLocal.AddDate(0, 0, -1)
			prevSince = prevStartLocal.UTC()
			prevUntil = prevSince.Add(span)
		}
		if span < time.Minute {
			span = time.Minute
		}
		if !customBuckets {
			if span < 24*time.Minute {
				buckets = int(span/time.Minute) + 1
				if buckets < 6 {
					buckets = 6
				}
				bucketDur = time.Minute
			} else {
				buckets = 24
				bucketDur = ((span + time.Duration(buckets) - 1) / time.Duration(buckets)).Truncate(time.Second) + time.Second
			}
		} else {
			bucketDur = ((span + time.Duration(buckets) - 1) / time.Duration(buckets)).Truncate(time.Second) + time.Second
		}
	case "all":
		if buckets <= 0 {
			buckets = 30
		}
		// Zero since + zero bucketDur signals OverviewStatsFiltered to compute
		// dynamic span coverage from the oldest log entry.
	default:
		since = nowUTC.Add(-spec.Duration)
		// 缩减图表分段时仍覆盖整个窗口，不能只显示末尾几分钟。
		bucketDur = spec.Duration / time.Duration(buckets)
	}

	filter := store.StatsFilter{
		Provider:  strings.TrimSpace(q.Get("provider")),
		AccountID: strings.TrimSpace(q.Get("account_id")),
	}
	return resolvedStatsQuery{
		key:       key,
		specLabel: spec.Label,
		since:     since,
		prevSince: prevSince,
		prevUntil: prevUntil,
		buckets:   buckets,
		bucketDur: bucketDur,
		filter:    filter,
	}, ""
}

func orderedStatsWindows() []map[string]any {
	ordered := make([]map[string]any, 0, len(statsWindowOrder))
	for _, name := range statsWindowOrder {
		wSpec := statsWindows[name]
		bucketStr := wSpec.Bucket.String()
		if wSpec.Bucket == 0 {
			bucketStr = "auto"
		}
		ordered = append(ordered, map[string]any{
			"key": name, "label": wSpec.Label, "bucket": bucketStr,
		})
	}
	return ordered
}

func (s *Server) buildStatsPayload(
	req resolvedStatsQuery,
	stats *store.Stats,
	poolItems []pool.Item,
	strategy string,
	accountMeta map[string]store.Account,
	hasCredentialKnown bool,
) map[string]any {
	stats.Window = req.key

	// The stored aggregate cannot know how many accounts exist NOW: the log only
	// records account IDs that appeared in some request, so a DELETED account
	// keeps inflating the count forever (a live deployment reported 8 while 3
	// existed). The pool is the authoritative tally, so it overrides. The
	// "unattributed" bucket is not a channel and has no accounts of its own.
	liveAccounts := map[string]int64{}
	for _, item := range poolItems {
		liveAccounts[item.Provider]++
	}
	for i := range stats.Provider {
		if stats.Provider[i].Provider == store.UnattributedProvider {
			stats.Provider[i].Accounts = 0
			continue
		}
		stats.Provider[i].Accounts = liveAccounts[stats.Provider[i].Provider]
	}

	modelRoutes := s.buildModelRoutes(stats, req.filter, poolItems, strategy, accountMeta, hasCredentialKnown)
	diagnostics := buildOverviewDiagnostics(req.filter, stats, modelRoutes, poolItems, accountMeta, hasCredentialKnown)

	payload := map[string]any{
		"window":       req.key,
		"window_label": req.specLabel,
		"filter":       req.filter,
		"since":        stats.Since,
		"until":        stats.Until,
		"bucket":       stats.Bucketed,
		"windows":      orderedStatsWindows(),
		"summary":      stats.Summary,
		"series":       stats.Series,
		"models":       stats.Models,
		"providers":    stats.Provider,
		"accounts":     stats.Accounts,
		"model_accounts": stats.ModelAccounts,
		"model_routes": modelRoutes,
		"errors":       stats.Errors,
		"diagnostics":  diagnostics,
		// 请求日志是可清理的记录，不是永久用量账本。
		"retention_days":  s.cfg.Logging.RetentionDays,
		"logging_enabled": s.cfg.Logging.RequestLogEnabled,
		// Live pool state, so the overview does not need a second call for the
		// account cards it already shows.
		"health": s.liveHealth(req.filter, poolItems, strategy, accountMeta, hasCredentialKnown),
	}
	if stats.PrevSummary != nil {
		payload["prev_summary"] = stats.PrevSummary
	}
	return payload
}

// handleStats reports the aggregated overview numbers.
//
// Everything the overview page needs arrives in one response so the cards and
// their chart cannot disagree: computing them from separate requests would let
// a request land between two of them and produce a total that does not match
// the series it is drawn next to.
func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	req, errMsg := resolveStatsQuery(r)
	if errMsg != "" {
		writeError(w, http.StatusBadRequest, "invalid_request", errMsg)
		return
	}
	stats, err := s.store.OverviewStatsFilteredWithPrev(r.Context(), req.since, req.buckets, req.bucketDur, req.filter, req.prevSince, req.prevUntil)
	if err != nil {
		log.Printf("admin: stats: %v", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to compute statistics")
		return
	}

	poolItems := s.pool.Items()
	strategy := s.pool.Strategy()
	accountMeta, hasCredentialKnown := s.loadAccountSnapshot(r.Context())
	writeJSON(w, http.StatusOK, s.buildStatsPayload(req, stats, poolItems, strategy, accountMeta, hasCredentialKnown))
}

func (s *Server) loadAccountSnapshot(ctx context.Context) (map[string]store.Account, bool) {
	accountMeta := map[string]store.Account{}
	if s.store == nil {
		return accountMeta, false
	}
	qCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	list, err := s.store.ListAccounts(qCtx)
	if err != nil {
		return accountMeta, false
	}
	for _, a := range list {
		accountMeta[a.ID] = a
	}
	return accountMeta, true
}

type modelAliasVariant struct {
	Provider      string `json:"provider"`
	NativeModel   string `json:"native_model"`
	RoutableModel string `json:"routable_model"`
}

type modelRouteNode struct {
	AccountID         string   `json:"account_id"`
	AccountName       string   `json:"account_name"`
	Provider          string   `json:"provider"`
	Region            string   `json:"region"`
	NativeModel       string   `json:"native_model"`
	NativeAliases     []string `json:"native_aliases,omitempty"`
	RoutableModel     string   `json:"routable_model"`
	Proven            bool     `json:"proven"`
	Historical        bool     `json:"historical,omitempty"`
	Enabled           bool     `json:"enabled"`
	State             string   `json:"state"`
	Tier              int      `json:"tier"`
	Primary           bool     `json:"primary"`
	Priority          int      `json:"priority"`
	Weight            int      `json:"weight"`
	WeightShare       float64  `json:"weight_share"`
	InFlight          int      `json:"in_flight"`
	MaxInflight       int      `json:"max_inflight"`
	RetryAfterSeconds int      `json:"retry_after_seconds,omitempty"`
	ModelLastKind     string   `json:"model_last_kind,omitempty"`
	Requests          int64    `json:"requests"`
	Successes         int64    `json:"successes"`
	Failures          int64    `json:"failures"`
	StreamInFlight    int64    `json:"in_flight_requests"`
	SuccessPct        float64  `json:"success_pct"`
	LatencyAvg        float64  `json:"latency_avg_ms"`
	LatencySamples    int64    `json:"latency_samples"`
	TTFBAvg           float64  `json:"ttfb_avg_ms"`
	TTFBSamples       int64    `json:"ttfb_samples"`
	TotalTokens       int64    `json:"total_tokens"`
	TokensReported    int64    `json:"tokens_reported"`
	CachedTokens      int64    `json:"cached_input_tokens"`
	SampleInputTokens int64    `json:"cache_sample_input_tokens"`
	CacheSamples      int64    `json:"cache_samples"`
}

type modelRoute struct {
	Model             string              `json:"model"`
	DisplayName       string              `json:"display_name"`
	ChatModel         string              `json:"chat_model"`
	CategoryID        string              `json:"category_id"`
	CategoryLabel     string              `json:"category_label"`
	CategoryOrder     int                 `json:"category_order"`
	Subcategory       string              `json:"subcategory"`
	Providers         []string            `json:"providers"`
	Aliases           []string            `json:"aliases"`
	Variants          []modelAliasVariant `json:"variants"`
	AccountsTotal     int                 `json:"accounts_total"`
	AccountsReady     int                 `json:"accounts_ready"`
	AccountsCool      int                 `json:"accounts_cooling"`
	Requests          int64               `json:"requests"`
	Successes         int64               `json:"successes"`
	Failures          int64               `json:"failures"`
	InFlight          int64               `json:"in_flight"`
	SuccessPct        float64             `json:"success_pct"`
	LatencyAvg        float64             `json:"latency_avg_ms"`
	LatencySamples    int64               `json:"latency_samples"`
	TTFBAvg           float64             `json:"ttfb_avg_ms"`
	TTFBSamples       int64               `json:"ttfb_samples"`
	TotalTokens       int64               `json:"total_tokens"`
	TokensReported    int64               `json:"tokens_reported"`
	CachedTokens      int64               `json:"cached_input_tokens"`
	SampleInputTokens int64               `json:"cache_sample_input_tokens"`
	CacheSamples      int64               `json:"cache_samples"`
	Matches           []*modelRouteNode   `json:"matches"`
}

func modelRouteStateRank(state string) int {
	switch state {
	case "ready":
		return 0
	case "catalog_pending":
		return 1
	case "saturated":
		return 2
	case "model_cooldown":
		return 3
	case "cooldown":
		return 4
	case "offline":
		return 5
	case "disabled":
		return 6
	default:
		return 7
	}
}

func liveNodeState(item pool.Item, hasCred bool, native string, catalogPending bool, now time.Time) (string, int, string) {
	canonNative := pool.CanonicalModelID(native)
	modelLastKind := item.ModelLastKind[canonNative]
	if !item.Enabled {
		return "disabled", 0, modelLastKind
	}
	if !hasCred || (item.Ready != nil && !*item.Ready) || item.LastKind == pool.KindAuth || item.LastKind == pool.KindNotReady {
		return "offline", 0, modelLastKind
	}
	if item.AccountDownUntil().After(now) {
		sec := int(item.AccountDownUntil().Sub(now).Seconds())
		if sec < 1 {
			sec = 1
		}
		return "cooldown", sec, modelLastKind
	}
	if until, ok := item.ModelDownUntil[canonNative]; ok && until.After(now) {
		sec := int(until.Sub(now).Seconds())
		if sec < 1 {
			sec = 1
		}
		return "model_cooldown", sec, modelLastKind
	}
	if item.MaxInflight > 0 && item.InFlight >= item.MaxInflight {
		return "saturated", 0, modelLastKind
	}
	if catalogPending {
		return "catalog_pending", 0, modelLastKind
	}
	return "ready", 0, modelLastKind
}

type modelRouteBuilder struct {
	now                time.Time
	filter             store.StatsFilter
	strategy           string
	accountMeta        map[string]store.Account
	hasCredentialKnown bool
	poolByID           map[string]pool.Item
	itemCredOK         map[string]bool
	itemDisplayName    map[string]string
	routesMap          map[string]*modelRoute
	nodeMap            map[string]map[string]*modelRouteNode
	provSets           map[string]map[string]struct{}
	aliasSets          map[string]map[string]struct{}
	variantMaps        map[string]map[string]modelAliasVariant
}

func newModelRouteBuilder(filter store.StatsFilter, poolItems []pool.Item, strategy string, accountMeta map[string]store.Account, hasCredentialKnown bool) *modelRouteBuilder {
	b := &modelRouteBuilder{
		now:                time.Now(),
		filter:             filter,
		strategy:           strategy,
		accountMeta:        accountMeta,
		hasCredentialKnown: hasCredentialKnown,
		poolByID:           make(map[string]pool.Item, len(poolItems)),
		itemCredOK:         make(map[string]bool, len(poolItems)),
		itemDisplayName:    make(map[string]string, len(poolItems)),
		routesMap:          map[string]*modelRoute{},
		nodeMap:            map[string]map[string]*modelRouteNode{},
		provSets:           map[string]map[string]struct{}{},
		aliasSets:          map[string]map[string]struct{}{},
		variantMaps:        map[string]map[string]modelAliasVariant{},
	}
	for _, item := range poolItems {
		b.poolByID[item.ID] = item
		meta, hasMeta := accountMeta[item.ID]
		displayName := item.Name
		if displayName == "" && hasMeta {
			displayName = meta.Name
		}
		if displayName == "" {
			displayName = item.ID
		}
		b.itemDisplayName[item.ID] = displayName
		hasCred := true
		if hasCredentialKnown && hasMeta {
			hasCred = meta.HasCredential
		}
		b.itemCredOK[item.ID] = hasCred
	}
	return b
}

func (b *modelRouteBuilder) ensureRoute(tax modelid.Taxonomy) *modelRoute {
	if r := b.routesMap[tax.CoreID]; r != nil {
		return r
	}
	r := &modelRoute{
		Model:         tax.CoreID,
		DisplayName:   tax.DisplayName,
		ChatModel:     tax.RoutableID,
		CategoryID:    tax.CategoryID,
		CategoryLabel: tax.CategoryLabel,
		CategoryOrder: tax.CategoryOrder,
		Subcategory:   tax.Subcategory,
		Providers:     []string{},
		Aliases:       []string{},
		Variants:      []modelAliasVariant{},
		Matches:       []*modelRouteNode{},
	}
	b.routesMap[tax.CoreID] = r
	b.nodeMap[tax.CoreID] = map[string]*modelRouteNode{}
	b.provSets[tax.CoreID] = map[string]struct{}{}
	b.aliasSets[tax.CoreID] = map[string]struct{}{}
	b.variantMaps[tax.CoreID] = map[string]modelAliasVariant{}
	return r
}

func (b *modelRouteBuilder) recordVariant(coreID, provider, native, routable string) {
	if native == "" {
		return
	}
	b.aliasSets[coreID][native] = struct{}{}
	pKey := provider
	if pKey == "" {
		pKey = store.UnattributedProvider
	}
	vKey := pKey + "|" + native
	if _, exists := b.variantMaps[coreID][vKey]; exists {
		return
	}
	if routable == "" {
		routable = modelid.Analyze(provider, native).RoutableID
	}
	b.variantMaps[coreID][vKey] = modelAliasVariant{
		Provider:      pKey,
		NativeModel:   native,
		RoutableModel: routable,
	}
}

func (b *modelRouteBuilder) collectPoolNodes(poolItems []pool.Item) {
	for _, item := range poolItems {
		if b.filter.Provider != "" && item.Provider != b.filter.Provider {
			continue
		}
		if b.filter.AccountID != "" && item.ID != b.filter.AccountID {
			continue
		}
		provenSet := map[string]bool{}
		for _, pm := range item.ProvenModels {
			provenSet[pool.CanonicalModelID(pm)] = true
		}
		hasCred := b.itemCredOK[item.ID]
		displayName := b.itemDisplayName[item.ID]

		for _, native := range item.Models {
			if strings.TrimSpace(native) == "" {
				continue
			}
			tax := modelid.Analyze(item.Provider, native)
			if tax.CoreID == "" {
				continue
			}
			r := b.ensureRoute(tax)
			if item.Provider != "" {
				b.provSets[tax.CoreID][item.Provider] = struct{}{}
			}
			b.recordVariant(tax.CoreID, item.Provider, native, tax.RoutableID)
			b.upsertPoolNode(r, item, tax, native, displayName, hasCred, provenSet[pool.CanonicalModelID(native)])
		}
	}
}

func (b *modelRouteBuilder) upsertPoolNode(r *modelRoute, item pool.Item, tax modelid.Taxonomy, native, displayName string, hasCred, proven bool) {
	state, retrySec, modelLastKind := liveNodeState(item, hasCred, native, false, b.now)
	if existing := b.nodeMap[tax.CoreID][item.ID]; existing != nil {
		mergeNodeAlias(existing, native)
		if proven {
			existing.Proven = true
		}
		// Prefer the healthiest (and shortest-cooldown) alias when one account exposes duplicates.
		curRank, candRank := modelRouteStateRank(existing.State), modelRouteStateRank(state)
		if candRank < curRank || (candRank == curRank && state == "model_cooldown" && retrySec > 0 && (existing.RetryAfterSeconds == 0 || retrySec < existing.RetryAfterSeconds)) {
			existing.State = state
			existing.RetryAfterSeconds = retrySec
			existing.ModelLastKind = modelLastKind
			existing.NativeModel = native
			existing.RoutableModel = tax.RoutableID
		}
		return
	}
	node := &modelRouteNode{
		AccountID:         item.ID,
		AccountName:       displayName,
		Provider:          item.Provider,
		Region:            item.Region,
		NativeModel:       native,
		RoutableModel:     tax.RoutableID,
		Proven:            proven,
		Enabled:           item.Enabled,
		State:             state,
		Priority:          item.Priority,
		Weight:            item.Weight,
		InFlight:          item.InFlight,
		MaxInflight:       item.MaxInflight,
		RetryAfterSeconds: retrySec,
		ModelLastKind:     modelLastKind,
	}
	b.nodeMap[tax.CoreID][item.ID] = node
	r.Matches = append(r.Matches, node)
}

func mergeNodeAlias(node *modelRouteNode, native string) {
	if strings.EqualFold(node.NativeModel, native) {
		return
	}
	if len(node.NativeAliases) == 0 {
		node.NativeAliases = []string{node.NativeModel}
	}
	for _, a := range node.NativeAliases {
		if a == native {
			return
		}
	}
	node.NativeAliases = append(node.NativeAliases, native)
}

func (b *modelRouteBuilder) attachTraffic(stats *store.Stats) {
	if stats == nil {
		return
	}
	for _, ma := range stats.ModelAccounts {
		tax := modelid.Analyze(ma.Provider, ma.Model)
		if tax.CoreID == "" {
			continue
		}
		r := b.ensureRoute(tax)
		if ma.Provider != "" {
			b.provSets[tax.CoreID][ma.Provider] = struct{}{}
		}
		b.recordVariant(tax.CoreID, ma.Provider, ma.Model, tax.RoutableID)
		addRouteStats(r, ma)

		accKey := ma.AccountID
		if accKey == "" {
			accKey = "__unattributed__"
		}
		node := b.nodeMap[tax.CoreID][accKey]
		if node == nil {
			node = b.buildHistoricalOrDynamicNode(ma, tax)
			b.nodeMap[tax.CoreID][accKey] = node
			r.Matches = append(r.Matches, node)
		}
		addNodeStats(node, ma)
	}
}

func (b *modelRouteBuilder) buildHistoricalOrDynamicNode(ma store.ModelAccountStat, tax modelid.Taxonomy) *modelRouteNode {
	liveItem, inPool := b.poolByID[ma.AccountID]
	if inPool && len(liveItem.Models) == 0 && (b.filter.Provider == "" || liveItem.Provider == b.filter.Provider) && (b.filter.AccountID == "" || liveItem.ID == b.filter.AccountID) {
		state, retrySec, modelLastKind := liveNodeState(liveItem, b.itemCredOK[liveItem.ID], ma.Model, true, b.now)
		return &modelRouteNode{
			AccountID:         liveItem.ID,
			AccountName:       b.itemDisplayName[liveItem.ID],
			Provider:          liveItem.Provider,
			Region:            liveItem.Region,
			NativeModel:       ma.Model,
			RoutableModel:     tax.RoutableID,
			Enabled:           liveItem.Enabled,
			State:             state,
			Priority:          liveItem.Priority,
			Weight:            liveItem.Weight,
			InFlight:          liveItem.InFlight,
			MaxInflight:       liveItem.MaxInflight,
			RetryAfterSeconds: retrySec,
			ModelLastKind:     modelLastKind,
		}
	}
	accName := ma.AccountID
	if meta, ok := b.accountMeta[ma.AccountID]; ok && meta.Name != "" {
		accName = meta.Name
	}
	if accName == "" {
		accName = "未分配账号"
	}
	prov := ma.Provider
	if prov == "" {
		prov = store.UnattributedProvider
	}
	return &modelRouteNode{
		AccountID:     ma.AccountID,
		AccountName:   accName,
		Provider:      prov,
		NativeModel:   ma.Model,
		RoutableModel: tax.RoutableID,
		Historical:    true,
		State:         "historical",
	}
}

func addRouteStats(r *modelRoute, ma store.ModelAccountStat) {
	if samp := r.LatencySamples + ma.LatencySamples; samp > 0 {
		r.LatencyAvg = (r.LatencyAvg*float64(r.LatencySamples) + ma.LatencyAvg*float64(ma.LatencySamples)) / float64(samp)
	}
	r.LatencySamples += ma.LatencySamples
	if samp := r.TTFBSamples + ma.TTFBSamples; samp > 0 {
		r.TTFBAvg = (r.TTFBAvg*float64(r.TTFBSamples) + ma.TTFBAvg*float64(ma.TTFBSamples)) / float64(samp)
	}
	r.TTFBSamples += ma.TTFBSamples
	r.Requests += ma.Requests
	r.Successes += ma.Successes
	r.Failures += ma.Failures
	r.InFlight += ma.InFlight
	r.TotalTokens += ma.TotalTokens
	r.TokensReported += ma.TokensReported
	r.CachedTokens += ma.CachedTokens
	r.SampleInputTokens += ma.SampleInputTokens
	r.CacheSamples += ma.CacheSamples
}

func addNodeStats(node *modelRouteNode, ma store.ModelAccountStat) {
	if samp := node.LatencySamples + ma.LatencySamples; samp > 0 {
		node.LatencyAvg = (node.LatencyAvg*float64(node.LatencySamples) + ma.LatencyAvg*float64(ma.LatencySamples)) / float64(samp)
	}
	node.LatencySamples += ma.LatencySamples
	if samp := node.TTFBSamples + ma.TTFBSamples; samp > 0 {
		node.TTFBAvg = (node.TTFBAvg*float64(node.TTFBSamples) + ma.TTFBAvg*float64(ma.TTFBSamples)) / float64(samp)
	}
	node.TTFBSamples += ma.TTFBSamples
	node.Requests += ma.Requests
	node.Successes += ma.Successes
	node.Failures += ma.Failures
	node.StreamInFlight += ma.InFlight
	node.TotalTokens += ma.TotalTokens
	node.TokensReported += ma.TokensReported
	node.CachedTokens += ma.CachedTokens
	node.SampleInputTokens += ma.SampleInputTokens
	node.CacheSamples += ma.CacheSamples
	if completed := node.Successes + node.Failures; completed > 0 {
		node.SuccessPct = float64(node.Successes) / float64(completed) * 100
	}
}

func (b *modelRouteBuilder) finalize() []*modelRoute {
	out := make([]*modelRoute, 0, len(b.routesMap))
	for modelID, r := range b.routesMap {
		if completed := r.Successes + r.Failures; completed > 0 {
			r.SuccessPct = float64(r.Successes) / float64(completed) * 100
		}
		for p := range b.provSets[modelID] {
			r.Providers = append(r.Providers, p)
		}
		sort.Strings(r.Providers)

		for al := range b.aliasSets[modelID] {
			r.Aliases = append(r.Aliases, al)
		}
		sort.Strings(r.Aliases)

		for _, v := range b.variantMaps[modelID] {
			r.Variants = append(r.Variants, v)
		}
		sort.Slice(r.Variants, func(i, j int) bool {
			if r.Variants[i].Provider != r.Variants[j].Provider {
				return r.Variants[i].Provider < r.Variants[j].Provider
			}
			return r.Variants[i].NativeModel < r.Variants[j].NativeModel
		})

		sortRouteMatches(r.Matches)
		for _, node := range r.Matches {
			if !node.Historical && node.Enabled && node.RoutableModel != "" {
				r.ChatModel = node.RoutableModel
				break
			}
		}
		assignRouteTiersAndShares(r, b.strategy)
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Requests != out[j].Requests {
			return out[i].Requests > out[j].Requests
		}
		if out[i].AccountsReady != out[j].AccountsReady {
			return out[i].AccountsReady > out[j].AccountsReady
		}
		if out[i].AccountsTotal != out[j].AccountsTotal {
			return out[i].AccountsTotal > out[j].AccountsTotal
		}
		return out[i].Model < out[j].Model
	})
	return out
}

func sortRouteMatches(matches []*modelRouteNode) {
	sort.SliceStable(matches, func(i, j int) bool {
		a, b := matches[i], matches[j]
		ra, rb := modelRouteStateRank(a.State), modelRouteStateRank(b.State)
		if ra != rb {
			return ra < rb
		}
		if a.Priority != b.Priority {
			return a.Priority > b.Priority
		}
		if a.Weight != b.Weight {
			return a.Weight > b.Weight
		}
		if a.Requests != b.Requests {
			return a.Requests > b.Requests
		}
		return a.AccountName < b.AccountName
	})
}

func assignRouteTiersAndShares(r *modelRoute, strategy string) {
	priorities := make([]int, 0, len(r.Matches))
	seenP := map[int]bool{}
	for _, node := range r.Matches {
		if node.Historical {
			continue
		}
		r.AccountsTotal++
		if node.State == "ready" {
			r.AccountsReady++
		} else if node.State == "cooldown" || node.State == "model_cooldown" {
			r.AccountsCool++
		}
		if node.Enabled && !seenP[node.Priority] {
			seenP[node.Priority] = true
			priorities = append(priorities, node.Priority)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(priorities)))
	tierMap := map[int]int{}
	for idx, pri := range priorities {
		tierMap[pri] = idx + 1
	}

	var primaryReady []*modelRouteNode
	highestReadyTier := 0
	for _, node := range r.Matches {
		if node.Historical || !node.Enabled {
			continue
		}
		node.Tier = tierMap[node.Priority]
		if node.State == "ready" && (highestReadyTier == 0 || node.Tier < highestReadyTier) {
			highestReadyTier = node.Tier
		}
	}
	for _, node := range r.Matches {
		if !node.Historical && node.Enabled && node.State == "ready" && node.Tier == highestReadyTier {
			node.Primary = true
			primaryReady = append(primaryReady, node)
		}
	}
	if len(primaryReady) == 0 {
		return
	}
	if strategy == pool.StrategyFillFirst {
		primaryReady[0].WeightShare = 100
		return
	}
	if strategy == pool.StrategyRoundRobin {
		share := 100.0 / float64(len(primaryReady))
		for _, node := range primaryReady {
			node.WeightShare = share
		}
		return
	}
	var totalW int64
	for _, node := range primaryReady {
		w := max(int64(node.Weight), 1)
		totalW += w
	}
	for _, node := range primaryReady {
		w := max(int64(node.Weight), 1)
		node.WeightShare = float64(w) / float64(totalW) * 100
	}
}

func (s *Server) buildModelRoutes(stats *store.Stats, filter store.StatsFilter, poolItems []pool.Item, strategy string, accountMeta map[string]store.Account, hasCredentialKnown bool) []*modelRoute {
	b := newModelRouteBuilder(filter, poolItems, strategy, accountMeta, hasCredentialKnown)
	b.collectPoolNodes(poolItems)
	b.attachTraffic(stats)
	return b.finalize()
}

// liveHealth summarizes the in-memory pool for the overview.
//
// It reads the pool rather than the database for the same reason the account
// list does: cooldowns and in-flight counts change every second, and the stored
// copy lags by the state writer's flush interval.
func (s *Server) liveHealth(filter store.StatsFilter, items []pool.Item, strategy string, accountMeta map[string]store.Account, hasCredentialKnown bool) map[string]any {
	now := time.Now()

	var total, enabled, ready, cooling, modelCooling, offline, inFlight int
	models := map[string]struct{}{}
	coreModels := map[string]struct{}{}
	providerAccounts := map[string]int{}

	for _, item := range items {
		if filter.Provider != "" && item.Provider != filter.Provider {
			continue
		}
		if filter.AccountID != "" && item.ID != filter.AccountID {
			continue
		}
		total++
		if !item.Enabled {
			continue
		}
		enabled++
		inFlight += item.InFlight
		for _, m := range item.Models {
			if m != "" {
				models[m] = struct{}{}
				if core := modelid.Analyze(item.Provider, m).CoreID; core != "" {
					coreModels[core] = struct{}{}
				}
			}
		}
		providerAccounts[item.Provider]++
		hasCred := !hasCredentialKnown || accountMeta[item.ID].HasCredential
		switch {
		case !hasCred || (item.Ready != nil && !*item.Ready) || item.LastKind == pool.KindAuth || item.LastKind == pool.KindNotReady:
			offline++
		case item.AccountDownUntil().After(now):
			cooling++
		default:
			ready++
			for _, until := range item.ModelDownUntil {
				if until.After(now) {
					modelCooling++
					break
				}
			}
		}
	}

	return map[string]any{
		"accounts_total":         total,
		"accounts_enabled":       enabled,
		"accounts_ready":         ready,
		"accounts_cooling":       cooling,
		"accounts_model_cooling": modelCooling,
		"accounts_offline":       offline,
		"in_flight":              inFlight,
		"models":                 len(models),
		"core_models":            len(coreModels),
		"providers":              providerAccounts,
		"routing":                strategy,
		"session_affinity":       s.sessions.Stats(),
	}
}
