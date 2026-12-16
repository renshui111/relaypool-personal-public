package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

// Aggregate statistics for the console overview.
//
// WHY THIS LIVES IN store RATHER THAN THE API LAYER: the numbers are computed by
// SQLite over request_logs, and doing it here keeps one place responsible for
// how a "success" or a "token" is counted. The API layer only shapes the result
// for the wire.
//
// Every aggregate is computed over a WINDOW, because a lifetime total is not
// actionable: an operator needs to know whether the last hour looks healthy,
// not what happened since install.

// StatsWindow is the time range an aggregate covers.
type StatsWindow struct {
	// Since is the inclusive lower bound. A zero value means "no lower bound",
	// which the API layer maps to the maximum retention.
	Since time.Time
	// Label is echoed back so the console can title the card.
	Label string
}

// SummaryTotals is the headline row of numbers.
type SummaryTotals struct {
	Requests   int64   `json:"requests"`
	Successes  int64   `json:"successes"`
	Failures   int64   `json:"failures"`
	InFlight   int64   `json:"in_flight"`
	SuccessPct float64 `json:"success_pct"`

	// Latency percentiles in milliseconds. Percentiles rather than an average
	// because an average hides the tail that users actually feel.
	LatencyP50     float64 `json:"latency_p50_ms"`
	LatencyP95     float64 `json:"latency_p95_ms"`
	LatencyAvg     float64 `json:"latency_avg_ms"`
	TTFBAvg        float64 `json:"ttfb_avg_ms"`
	LatencySamples int64   `json:"latency_samples"`
	TTFBSamples    int64   `json:"ttfb_samples"`

	// Token totals. Reported separately from the request count because a model
	// can answer without reporting usage, so a zero here is not "no traffic".
	PromptTokens     int64 `json:"prompt_tokens"`
	CompletionTokens int64 `json:"completion_tokens"`
	TotalTokens      int64 `json:"total_tokens"`
	// TokensReported counts rows that actually carried a token count, so the
	// console can distinguish "0 tokens" from "the upstream never told us".
	TokensReported int64 `json:"tokens_reported"`

	// Aggregated input cache telemetry matching the per-account cache fields.
	CachedTokens      int64 `json:"cached_input_tokens"`
	SampleInputTokens int64 `json:"cache_sample_input_tokens"`
	CacheSamples      int64 `json:"cache_samples"`

	// Failover & prompt-armor telemetry derived from attempt_count & armor_preset.
	FailoverRequests  int64 `json:"failover_requests"`
	FailoverRecovered int64 `json:"failover_recovered"`
	ExtraAttempts     int64 `json:"extra_attempts"`
	ArmorRequests     int64 `json:"armor_requests"`

	Credits float64 `json:"credits"`
	// 日期范围来自同一次汇总，空列表不虚构起止时间。
	OldestRequestAt string `json:"oldest_request_at,omitempty"`
	NewestRequestAt string `json:"newest_request_at,omitempty"`
}

// PrevSummaryTotals summarizes the immediately preceding equal-length window
// so the console can compute period-over-period deltas without extra requests.
type PrevSummaryTotals struct {
	Requests   int64   `json:"requests"`
	Successes  int64   `json:"successes"`
	Failures   int64   `json:"failures"`
	SuccessPct float64 `json:"success_pct"`

	LatencyAvg     float64 `json:"latency_avg_ms"`
	LatencySamples int64   `json:"latency_samples"`
	TTFBAvg        float64 `json:"ttfb_avg_ms"`
	TTFBSamples    int64   `json:"ttfb_samples"`

	TotalTokens       int64 `json:"total_tokens"`
	TokensReported    int64 `json:"tokens_reported"`
	CachedTokens      int64 `json:"cached_input_tokens"`
	SampleInputTokens int64 `json:"cache_sample_input_tokens"`
	CacheSamples      int64 `json:"cache_samples"`

	FailoverRequests  int64 `json:"failover_requests"`
	FailoverRecovered int64 `json:"failover_recovered"`
	ExtraAttempts     int64 `json:"extra_attempts"`
	ArmorRequests     int64 `json:"armor_requests"`
}

// Bucket is one point on a time series.
type Bucket struct {
	// Start is the bucket's inclusive lower bound (UTC).
	Start time.Time `json:"start"`
	// Label is the pre-formatted axis label (e.g. "12:00" or "09-30").
	Label string `json:"label"`

	Requests  int64 `json:"requests"`
	Successes int64 `json:"successes"`
	Failures  int64 `json:"failures"`
	InFlight  int64 `json:"in_flight"`

	PromptTokens     int64 `json:"prompt_tokens"`
	CompletionTokens int64 `json:"completion_tokens"`
	TotalTokens      int64 `json:"total_tokens"`

	AvgLatencyMs   float64 `json:"avg_latency_ms"`
	LatencySamples int64   `json:"latency_samples"`
	AvgTTFBMs      float64 `json:"avg_ttfb_ms"`
	TTFBSamples    int64   `json:"ttfb_samples"`
	TokensReported int64   `json:"tokens_reported"`
}

// ModelStat is one row of the popular-model ranking.
type ModelStat struct {
	Model string `json:"model"`
	// Provider is the channel that served it, when unambiguous.
	Provider       string  `json:"provider"`
	Requests       int64   `json:"requests"`
	Successes      int64   `json:"successes"`
	Failures       int64   `json:"failures"`
	InFlight       int64   `json:"in_flight"`
	SuccessPct     float64 `json:"success_pct"`
	AvgLatencyMs   float64 `json:"avg_latency_ms"`
	TotalTokens    int64   `json:"total_tokens"`
	LatencySamples int64   `json:"latency_samples"`
}

// ProviderStat is one row of the per-channel breakdown.
type ProviderStat struct {
	Provider     string  `json:"provider"`
	Requests     int64   `json:"requests"`
	Successes    int64   `json:"successes"`
	Failures     int64   `json:"failures"`
	InFlight     int64   `json:"in_flight"`
	SuccessPct   float64 `json:"success_pct"`
	AvgLatencyMs float64 `json:"avg_latency_ms"`
	Accounts     int64   `json:"accounts"`
}

// ErrorStat is one row of the error composition breakdown.
type ErrorStat struct {
	// Kind is the classified failure kind (quota, rate_limit, auth, ...).
	// An empty kind means the row was an error with no classification, which is
	// reported as "unknown" rather than dropped.
	Kind         string  `json:"kind"`
	Count        int64   `json:"count"`
	Share        float64 `json:"share"`
	SampleCode   string  `json:"sample_code"`
	SampleDetail string  `json:"sample_detail"`
}

// AccountStat attributes each request once, to the final recorded account.
type AccountStat struct {
	AccountID         string `json:"account_id"`
	Requests          int64  `json:"requests"`
	Successes         int64  `json:"successes"`
	Failures          int64  `json:"failures"`
	PromptTokens      int64  `json:"prompt_tokens"`
	CompletionTokens  int64  `json:"completion_tokens"`
	TotalTokens       int64  `json:"total_tokens"`
	TokensReported    int64  `json:"tokens_reported"`
	CachedTokens      int64  `json:"cached_tokens"`
	SampleInputTokens int64  `json:"sample_input_tokens"`
	CacheSamples      int64  `json:"cache_samples"`
}

// StatsFilter narrows overview statistics to a specific channel or account.
type StatsFilter struct {
	Provider  string `json:"provider,omitempty"`
	AccountID string `json:"account_id,omitempty"`
}

// ModelAccountStat summarizes per-(model, account) traffic, latency and cache
// telemetry inside a window.
type ModelAccountStat struct {
	Model             string  `json:"model"`
	AccountID         string  `json:"account_id"`
	Provider          string  `json:"provider"`
	Requests          int64   `json:"requests"`
	Successes         int64   `json:"successes"`
	Failures          int64   `json:"failures"`
	InFlight          int64   `json:"in_flight"`
	SuccessPct        float64 `json:"success_pct"`
	LatencyAvg        float64 `json:"latency_avg_ms"`
	LatencySamples    int64   `json:"latency_samples"`
	TTFBAvg           float64 `json:"ttfb_avg_ms"`
	TTFBSamples       int64   `json:"ttfb_samples"`
	TotalTokens       int64   `json:"total_tokens"`
	TokensReported    int64   `json:"tokens_reported"`
	CachedTokens      int64   `json:"cached_input_tokens"`
	SampleInputTokens int64   `json:"cache_sample_input_tokens"`
	CacheSamples      int64   `json:"cache_samples"`
}

// Stats is the whole overview payload.
type Stats struct {
	Window        string             `json:"window"`
	Filter        StatsFilter        `json:"filter,omitempty"`
	Since         time.Time          `json:"since"`
	Until         time.Time          `json:"until"`
	Bucketed      string             `json:"bucket"`
	Summary       SummaryTotals      `json:"summary"`
	PrevSummary   *PrevSummaryTotals `json:"prev_summary,omitempty"`
	Series        []Bucket           `json:"series"`
	Models        []ModelStat        `json:"models"`
	Provider      []ProviderStat     `json:"providers"`
	Accounts      []AccountStat      `json:"accounts"`
	ModelAccounts []ModelAccountStat `json:"model_accounts"`
	Errors        []ErrorStat        `json:"errors"`
}

// OverviewStats computes every overview aggregate in one call.
//
// One call and one window rather than several endpoints: the console renders
// them together, and letting them drift apart across separate requests would
// show a summary that disagrees with its own chart.
func (s *Store) OverviewStats(ctx context.Context, since time.Time, buckets int, bucketDur time.Duration) (*Stats, error) {
	return s.OverviewStatsFiltered(ctx, since, buckets, bucketDur, StatsFilter{})
}

// OverviewSnapshotResult holds both window aggregates and matching recent logs
// captured inside one read-only SQLite snapshot transaction.
type OverviewSnapshotResult struct {
	Stats  *Stats
	Recent []RequestLog
}

// OverviewStatsFiltered computes overview aggregates in one read transaction with optional provider/account scoping.
func (s *Store) OverviewStatsFiltered(ctx context.Context, since time.Time, buckets int, bucketDur time.Duration, filter StatsFilter) (*Stats, error) {
	return s.OverviewStatsFilteredWithPrev(ctx, since, buckets, bucketDur, filter, time.Time{}, time.Time{})
}

// OverviewStatsFilteredWithPrev computes all overview aggregates in a single streaming
// table/index scan over request_logs and optionally computes prev_summary for an
// explicit previous period (e.g. yesterday same elapsed hours for "today"). When
// prevSince/prevUntil are zero and since is bounded, the immediately preceding
// equal-length span is used automatically.
func (s *Store) OverviewStatsFilteredWithPrev(ctx context.Context, since time.Time, buckets int, bucketDur time.Duration, filter StatsFilter, prevSince, prevUntil time.Time) (*Stats, error) {
	snap, err := s.overviewSnapshot(ctx, since, buckets, bucketDur, filter, prevSince, prevUntil, 0)
	if err != nil {
		return nil, err
	}
	return snap.Stats, nil
}

// OverviewSnapshot computes full overview aggregates plus recent request rows
// inside a single read-only SQLite transaction.
func (s *Store) OverviewSnapshot(ctx context.Context, since time.Time, buckets int, bucketDur time.Duration, filter StatsFilter, prevSince, prevUntil time.Time, recentLimit int) (*OverviewSnapshotResult, error) {
	if recentLimit <= 0 {
		recentLimit = 8
	}
	return s.overviewSnapshot(ctx, since, buckets, bucketDur, filter, prevSince, prevUntil, recentLimit)
}

func (s *Store) overviewSnapshot(ctx context.Context, since time.Time, buckets int, bucketDur time.Duration, filter StatsFilter, prevSince, prevUntil time.Time, recentLimit int) (*OverviewSnapshotResult, error) {
	filter.Provider = strings.TrimSpace(filter.Provider)
	filter.AccountID = strings.TrimSpace(filter.AccountID)

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	until := time.Now().UTC()
	reader := overviewReader{tx: tx, since: since, until: until, filter: filter}

	if buckets <= 0 {
		buckets = 24
	}
	if since.IsZero() && bucketDur <= 0 && buckets == 24 {
		buckets = 30
	}

	stats := &Stats{
		Filter:        filter,
		Since:         since,
		Until:         until,
		Bucketed:      bucketDur.String(),
		Series:        []Bucket{},
		Models:        []ModelStat{},
		Provider:      []ProviderStat{},
		Accounts:      []AccountStat{},
		ModelAccounts: []ModelAccountStat{},
		Errors:        []ErrorStat{},
	}

	seriesBucketsCount := buckets
	seriesWidth := bucketDur
	seriesStart := since

	if since.IsZero() && bucketDur <= 0 {
		whereAll, argsAll := reader.window(time.Time{}, until.Add(time.Nanosecond))
		var totalRows int64
		var oldestRaw string
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(MIN(rtrim(created_at,'Z')) || 'Z','') FROM request_logs`+whereAll, argsAll...).Scan(&totalRows, &oldestRaw); err != nil {
			return nil, fmt.Errorf("store: all-window bounds: %w", err)
		}
		if seriesWidth <= 0 {
			seriesWidth = time.Hour
		}
		if totalRows > 0 {
			if oldest := parseTimeFast(oldestRaw); !oldest.IsZero() && oldest.Before(until) {
				span := until.Sub(oldest)
				if span <= time.Duration(seriesBucketsCount)*time.Minute {
					seriesWidth = time.Minute
				} else {
					seriesWidth = ((span + time.Duration(seriesBucketsCount) - 1) / time.Duration(seriesBucketsCount)).Truncate(time.Second) + time.Second
				}
			}
		}
		seriesStart = until.Add(-time.Duration(seriesBucketsCount) * seriesWidth)
		stats.Since = seriesStart
		stats.Bucketed = seriesWidth.String()
		if totalRows == 0 {
			series := make([]Bucket, seriesBucketsCount)
			for i := range series {
				series[i].Start = seriesStart.Add(time.Duration(i) * seriesWidth)
				series[i].Label = bucketLabel(series[i].Start, seriesWidth)
			}
			stats.Series = series
			var recent []RequestLog
			if recentLimit > 0 {
				recent, err = listRequests(ctx, tx, RequestLogFilter{Provider: filter.Provider, AccountID: filter.AccountID, Limit: recentLimit})
				if err != nil {
					return nil, err
				}
			}
			if err := tx.Commit(); err != nil {
				return nil, err
			}
			return &OverviewSnapshotResult{Stats: stats, Recent: recent}, nil
		}
	} else {
		if seriesWidth <= 0 {
			seriesWidth = time.Hour
		}
		if seriesStart.IsZero() {
			seriesStart = until.Add(-time.Duration(seriesBucketsCount) * seriesWidth)
		}
	}

	if err := reader.scanOverviewWindow(ctx, stats, seriesStart, seriesBucketsCount, seriesWidth); err != nil {
		return nil, err
	}

	if prevSince.IsZero() && !since.IsZero() && until.After(since) {
		span := until.Sub(since)
		prevSince = since.Add(-span)
		prevUntil = since.Add(-time.Nanosecond)
	}
	if !prevSince.IsZero() && prevUntil.After(prevSince) {
		prevReader := overviewReader{
			tx:     tx,
			since:  prevSince,
			until:  prevUntil,
			filter: filter,
		}
		prev, err := prevReader.prevSummaryTotals(ctx)
		if err != nil {
			return nil, err
		}
		if prev != nil && prev.Requests > 0 {
			stats.PrevSummary = prev
		}
	}

	var recent []RequestLog
	if recentLimit > 0 {
		recent, err = listRequests(ctx, tx, RequestLogFilter{Provider: filter.Provider, AccountID: filter.AccountID, Limit: recentLimit})
		if err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &OverviewSnapshotResult{Stats: stats, Recent: recent}, nil
}

// parseTimeFastBytes parses canonical UTC RFC3339Nano timestamps from byte slices.
func parseTimeFastBytes(raw []byte) time.Time {
	return parseTimeFast(string(raw))
}

// parseTimeFast parses canonical UTC RFC3339Nano strings without heap allocations
// on the hot scan path, falling back to parseTime for legacy layouts.
func parseTimeFast(raw string) time.Time {
	s := strings.TrimSpace(raw)
	n := len(s)
	if n >= 20 && s[4] == '-' && s[7] == '-' && s[10] == 'T' && s[13] == ':' && s[16] == ':' && s[n-1] == 'Z' {
		y, okY := parseDigits4(s[0:4])
		mon, okMon := parseDigits2(s[5:7])
		day, okD := parseDigits2(s[8:10])
		hour, okH := parseDigits2(s[11:13])
		min, okMin := parseDigits2(s[14:16])
		sec, okSec := parseDigits2(s[17:19])
		if okY && okMon && okD && okH && okMin && okSec &&
			mon >= 1 && mon <= 12 && day >= 1 && day <= 31 &&
			hour <= 23 && min <= 59 && sec <= 59 {
			nsec := 0
			okFrac := true
			if n > 20 {
				if s[19] != '.' || n-21 < 1 || n-21 > 9 {
					okFrac = false
				} else {
					mul := 100_000_000
					for i := 20; i < n-1; i++ {
						c := s[i]
						if c < '0' || c > '9' {
							okFrac = false
							break
						}
						nsec += int(c-'0') * mul
						mul /= 10
					}
				}
			}
			if okFrac {
				t := time.Date(y, time.Month(mon), day, hour, min, sec, nsec, time.UTC)
				if int(t.Month()) == mon && t.Day() == day {
					return t
				}
			}
		}
	}
	return parseTime(raw)
}

func parseDigits2(s string) (int, bool) {
	if len(s) != 2 || s[0] < '0' || s[0] > '9' || s[1] < '0' || s[1] > '9' {
		return 0, false
	}
	return int(s[0]-'0')*10 + int(s[1]-'0'), true
}

func parseDigits4(s string) (int, bool) {
	a, ok1 := parseDigits2(s[0:2])
	b, ok2 := parseDigits2(s[2:4])
	if !ok1 || !ok2 {
		return 0, false
	}
	return a*100 + b, true
}

type overviewMAKey struct {
	model, accountID, provider string
}

type overviewMAAcc struct {
	stat            ModelAccountStat
	latSum, ttfbSum float64
}

type overviewProvAcc struct {
	stat       ProviderStat
	latSum     float64
	latSamples int64
	accounts   map[string]struct{}
}

type overviewErrAcc struct {
	stat     ErrorStat
	bestTime time.Time
	bestID   string
}

type overviewRow struct {
	id, createdAt, status, provider, accountID, model string
	errKind, errCode, errMsg                          string
	attemptCount, hasArmor                            int64
	latMs, ttfbMs, credits                            sqlNullFloat
	promptTok, compTok, totTok, cachedTok, cacheIn    sqlNullInt
}

type overviewAcc struct {
	seriesStart, stop     time.Time
	buckets               int
	width                 time.Duration
	series                []Bucket
	latSums, ttfbSums     []float64
	latencies             []float64
	sumLat, sumTTFB       float64
	oldestTime, newestTime time.Time
	oldestRaw, newestRaw  string
	maMap                 map[overviewMAKey]*overviewMAAcc
	provMap               map[string]*overviewProvAcc
	accMap                map[string]*AccountStat
	errMap                map[string]*overviewErrAcc
	internPool            map[string]string
}

func newOverviewAcc(seriesStart, stop time.Time, buckets int, width time.Duration) *overviewAcc {
	series := make([]Bucket, buckets)
	for i := range series {
		series[i].Start = seriesStart.Add(time.Duration(i) * width)
		series[i].Label = bucketLabel(series[i].Start, width)
	}
	return &overviewAcc{
		seriesStart: seriesStart,
		stop:        stop,
		buckets:     buckets,
		width:       width,
		series:      series,
		latSums:     make([]float64, buckets),
		ttfbSums:    make([]float64, buckets),
		latencies:   make([]float64, 0, 256),
		maMap:       map[overviewMAKey]*overviewMAAcc{},
		provMap:     map[string]*overviewProvAcc{},
		accMap:      map[string]*AccountStat{},
		errMap:      map[string]*overviewErrAcc{},
		internPool:  make(map[string]string, 64),
	}
}

func (a *overviewAcc) intern(s string) string {
	if s == "" {
		return ""
	}
	if cached, ok := a.internPool[s]; ok {
		return cached
	}
	a.internPool[s] = s
	return s
}

func (a *overviewAcc) addRow(sum *SummaryTotals, row overviewRow) {
	t := parseTimeFast(row.createdAt)
	if !t.IsZero() {
		if a.oldestTime.IsZero() || t.Before(a.oldestTime) {
			a.oldestTime = t
			a.oldestRaw = row.createdAt
		}
		if a.newestTime.IsZero() || t.After(a.newestTime) {
			a.newestTime = t
			a.newestRaw = row.createdAt
		}
	}

	isOK := row.status == StatusOK
	isErr := !isOK && row.status == StatusError
	isStream := !isOK && !isErr && row.status == StatusStreaming

	a.addSummary(sum, row, isOK, isErr, isStream)
	a.addBucket(t, row, isOK, isErr, isStream)

	provider := a.intern(row.provider)
	accountID := a.intern(row.accountID)
	model := a.intern(row.model)

	a.addModelAccount(model, accountID, provider, row, isOK, isErr, isStream)
	a.addProvider(provider, accountID, row, isOK, isErr, isStream)
	a.addAccount(accountID, row, isOK, isErr)
	if isErr {
		a.addError(t, row)
	}
}

func (a *overviewAcc) addSummary(sum *SummaryTotals, row overviewRow, isOK, isErr, isStream bool) {
	sum.Requests++
	switch {
	case isOK:
		sum.Successes++
	case isErr:
		sum.Failures++
	case isStream:
		sum.InFlight++
	}
	if row.attemptCount > 1 {
		sum.FailoverRequests++
		sum.ExtraAttempts += row.attemptCount - 1
		if isOK {
			sum.FailoverRecovered++
		}
	}
	if row.hasArmor != 0 {
		sum.ArmorRequests++
	}
	if row.latMs.Valid {
		sum.LatencySamples++
		a.sumLat += row.latMs.Float64
		a.latencies = append(a.latencies, row.latMs.Float64)
	}
	if row.ttfbMs.Valid {
		sum.TTFBSamples++
		a.sumTTFB += row.ttfbMs.Float64
	}
	if row.promptTok.Valid {
		sum.PromptTokens += row.promptTok.Int64
	}
	if row.compTok.Valid {
		sum.CompletionTokens += row.compTok.Int64
	}
	if row.totTok.Valid {
		sum.TokensReported++
		sum.TotalTokens += row.totTok.Int64
	}
	if row.cachedTok.Valid {
		sum.CacheSamples++
		sum.CachedTokens += row.cachedTok.Int64
	}
	if row.cacheIn.Valid {
		sum.SampleInputTokens += row.cacheIn.Int64
	}
	if row.credits.Valid {
		sum.Credits += row.credits.Float64
	}
}

func (a *overviewAcc) addBucket(t time.Time, row overviewRow, isOK, isErr, isStream bool) {
	if t.IsZero() || t.Before(a.seriesStart) || !t.Before(a.stop) {
		return
	}
	idx := int(t.Sub(a.seriesStart) / a.width)
	if idx < 0 {
		idx = 0
	} else if idx >= a.buckets {
		idx = a.buckets - 1
	}
	b := &a.series[idx]
	b.Requests++
	switch {
	case isOK:
		b.Successes++
	case isErr:
		b.Failures++
	case isStream:
		b.InFlight++
	}
	if row.promptTok.Valid {
		b.PromptTokens += row.promptTok.Int64
	}
	if row.compTok.Valid {
		b.CompletionTokens += row.compTok.Int64
	}
	if row.totTok.Valid {
		b.TokensReported++
		b.TotalTokens += row.totTok.Int64
	}
	if row.latMs.Valid {
		b.LatencySamples++
		a.latSums[idx] += row.latMs.Float64
	}
	if row.ttfbMs.Valid {
		b.TTFBSamples++
		a.ttfbSums[idx] += row.ttfbMs.Float64
	}
}

func (a *overviewAcc) addModelAccount(model, accountID, provider string, row overviewRow, isOK, isErr, isStream bool) {
	if model == "" {
		return
	}
	mk := overviewMAKey{model: model, accountID: accountID, provider: provider}
	ma := a.maMap[mk]
	if ma == nil {
		ma = &overviewMAAcc{stat: ModelAccountStat{Model: model, AccountID: accountID, Provider: provider}}
		a.maMap[mk] = ma
	}
	ma.stat.Requests++
	switch {
	case isOK:
		ma.stat.Successes++
	case isErr:
		ma.stat.Failures++
	case isStream:
		ma.stat.InFlight++
	}
	if row.latMs.Valid {
		ma.stat.LatencySamples++
		ma.latSum += row.latMs.Float64
	}
	if row.ttfbMs.Valid {
		ma.stat.TTFBSamples++
		ma.ttfbSum += row.ttfbMs.Float64
	}
	if row.totTok.Valid {
		ma.stat.TokensReported++
		ma.stat.TotalTokens += row.totTok.Int64
	}
	if row.cachedTok.Valid {
		ma.stat.CacheSamples++
		ma.stat.CachedTokens += row.cachedTok.Int64
	}
	if row.cacheIn.Valid {
		ma.stat.SampleInputTokens += row.cacheIn.Int64
	}
}

func (a *overviewAcc) addProvider(provider, accountID string, row overviewRow, isOK, isErr, isStream bool) {
	provKey := provider
	if provKey == "" {
		provKey = UnattributedProvider
	}
	pa := a.provMap[provKey]
	if pa == nil {
		pa = &overviewProvAcc{stat: ProviderStat{Provider: provKey}, accounts: map[string]struct{}{}}
		a.provMap[provKey] = pa
	}
	pa.stat.Requests++
	switch {
	case isOK:
		pa.stat.Successes++
	case isErr:
		pa.stat.Failures++
	case isStream:
		pa.stat.InFlight++
	}
	if row.latMs.Valid {
		pa.latSum += row.latMs.Float64
		pa.latSamples++
	}
	if accountID != "" {
		pa.accounts[accountID] = struct{}{}
	}
}

func (a *overviewAcc) addAccount(accountID string, row overviewRow, isOK, isErr bool) {
	acc := a.accMap[accountID]
	if acc == nil {
		acc = &AccountStat{AccountID: accountID}
		a.accMap[accountID] = acc
	}
	acc.Requests++
	switch {
	case isOK:
		acc.Successes++
	case isErr:
		acc.Failures++
	}
	if row.promptTok.Valid {
		acc.PromptTokens += row.promptTok.Int64
	}
	if row.compTok.Valid {
		acc.CompletionTokens += row.compTok.Int64
	}
	if row.totTok.Valid {
		acc.TokensReported++
		acc.TotalTokens += row.totTok.Int64
	}
	if row.cachedTok.Valid {
		acc.CacheSamples++
		acc.CachedTokens += row.cachedTok.Int64
	}
	if row.cacheIn.Valid {
		acc.SampleInputTokens += row.cacheIn.Int64
	}
}

func (a *overviewAcc) addError(t time.Time, row overviewRow) {
	ek := a.intern(row.errKind)
	if ek == "" {
		ek = "unknown"
	}
	ea := a.errMap[ek]
	if ea == nil {
		ea = &overviewErrAcc{stat: ErrorStat{Kind: ek}}
		a.errMap[ek] = ea
	}
	ea.stat.Count++
	if ea.stat.Count == 1 || t.After(ea.bestTime) || (t.Equal(ea.bestTime) && row.id > ea.bestID) {
		ea.bestTime = t
		ea.bestID = row.id
		ea.stat.SampleCode = row.errCode
		ea.stat.SampleDetail = row.errMsg
	}
}

func (a *overviewAcc) finalize(stats *Stats) {
	sum := &stats.Summary
	if completed := sum.Successes + sum.Failures; completed > 0 {
		sum.SuccessPct = float64(sum.Successes) / float64(completed) * 100
	}
	if sum.LatencySamples > 0 {
		sum.LatencyAvg = a.sumLat / float64(sum.LatencySamples)
		sum.LatencyP50, sum.LatencyP95 = nearestRankPercentiles(a.latencies)
	}
	if sum.TTFBSamples > 0 {
		sum.TTFBAvg = a.sumTTFB / float64(sum.TTFBSamples)
	}
	if a.oldestRaw != "" {
		sum.OldestRequestAt = strings.TrimSuffix(a.oldestRaw, "Z") + "Z"
	}
	if a.newestRaw != "" {
		sum.NewestRequestAt = strings.TrimSuffix(a.newestRaw, "Z") + "Z"
	}

	for i := range a.series {
		if a.series[i].LatencySamples > 0 {
			a.series[i].AvgLatencyMs = a.latSums[i] / float64(a.series[i].LatencySamples)
		}
		if a.series[i].TTFBSamples > 0 {
			a.series[i].AvgTTFBMs = a.ttfbSums[i] / float64(a.series[i].TTFBSamples)
		}
	}
	stats.Series = a.series

	mas := make([]ModelAccountStat, 0, len(a.maMap))
	for _, ma := range a.maMap {
		if completed := ma.stat.Successes + ma.stat.Failures; completed > 0 {
			ma.stat.SuccessPct = float64(ma.stat.Successes) / float64(completed) * 100
		}
		if ma.stat.LatencySamples > 0 {
			ma.stat.LatencyAvg = ma.latSum / float64(ma.stat.LatencySamples)
		}
		if ma.stat.TTFBSamples > 0 {
			ma.stat.TTFBAvg = ma.ttfbSum / float64(ma.stat.TTFBSamples)
		}
		mas = append(mas, ma.stat)
	}
	sort.Slice(mas, func(i, j int) bool {
		if mas[i].Requests != mas[j].Requests {
			return mas[i].Requests > mas[j].Requests
		}
		if mas[i].Model != mas[j].Model {
			return mas[i].Model < mas[j].Model
		}
		if mas[i].AccountID != mas[j].AccountID {
			return mas[i].AccountID < mas[j].AccountID
		}
		return mas[i].Provider < mas[j].Provider
	})
	stats.ModelAccounts = mas
	stats.Models = modelStatsFromAccounts(mas)

	provs := make([]ProviderStat, 0, len(a.provMap))
	for _, pa := range a.provMap {
		if completed := pa.stat.Successes + pa.stat.Failures; completed > 0 {
			pa.stat.SuccessPct = float64(pa.stat.Successes) / float64(completed) * 100
		}
		if pa.latSamples > 0 {
			pa.stat.AvgLatencyMs = pa.latSum / float64(pa.latSamples)
		}
		pa.stat.Accounts = int64(len(pa.accounts))
		provs = append(provs, pa.stat)
	}
	sort.Slice(provs, func(i, j int) bool {
		if provs[i].Requests != provs[j].Requests {
			return provs[i].Requests > provs[j].Requests
		}
		return provs[i].Provider < provs[j].Provider
	})
	stats.Provider = provs

	accs := make([]AccountStat, 0, len(a.accMap))
	for _, acc := range a.accMap {
		accs = append(accs, *acc)
	}
	sort.Slice(accs, func(i, j int) bool {
		if accs[i].Requests != accs[j].Requests {
			return accs[i].Requests > accs[j].Requests
		}
		return accs[i].AccountID < accs[j].AccountID
	})
	stats.Accounts = accs

	errs := make([]ErrorStat, 0, len(a.errMap))
	totalErrs := stats.Summary.Failures
	for _, ea := range a.errMap {
		if totalErrs > 0 {
			ea.stat.Share = float64(ea.stat.Count) / float64(totalErrs) * 100
		}
		runes := []rune(ea.stat.SampleDetail)
		if len(runes) > 160 {
			ea.stat.SampleDetail = string(runes[:160]) + "…"
		}
		errs = append(errs, ea.stat)
	}
	sort.Slice(errs, func(i, j int) bool {
		if errs[i].Count != errs[j].Count {
			return errs[i].Count > errs[j].Count
		}
		return errs[i].Kind < errs[j].Kind
	})
	stats.Errors = errs
}

func nearestRankPercentiles(latencies []float64) (p50, p95 float64) {
	n := len(latencies)
	if n == 0 {
		return 0, 0
	}
	slices.Sort(latencies)
	pick := func(fraction float64) float64 {
		idx := int(fraction*float64(n-1) + 0.5)
		if idx >= n {
			idx = n - 1
		}
		return latencies[idx]
	}
	return pick(0.50), pick(0.95)
}

func (r overviewReader) scanOverviewWindow(ctx context.Context, stats *Stats, seriesStart time.Time, buckets int, width time.Duration) error {
	if buckets <= 0 {
		buckets = 24
	}
	if width <= 0 {
		width = time.Hour
	}
	if seriesStart.IsZero() {
		seriesStart = r.until.Add(-time.Duration(buckets) * width)
	}
	stop := r.until.Add(time.Nanosecond)
	where, args := r.window(r.since, stop)

	rows, err := r.tx.QueryContext(ctx, `SELECT id, created_at, status,
		COALESCE(provider,''), COALESCE(account_id,''),
		COALESCE(NULLIF(mapped_model,''), COALESCE(requested_model,'')),
		attempt_count, CASE WHEN armor_preset <> '' THEN 1 ELSE 0 END,
		latency_ms, ttfb_ms, prompt_tokens, completion_tokens, total_tokens, credits,
		cached_input_tokens, cache_sample_input_tokens,
		COALESCE(error_kind,''), COALESCE(error_code,''), COALESCE(error_message,'')
		FROM request_logs`+where, args...)
	if err != nil {
		return fmt.Errorf("store: scan overview window: %w", err)
	}
	defer rows.Close()

	acc := newOverviewAcc(seriesStart, stop, buckets, width)
	for rows.Next() {
		var row overviewRow
		if err := rows.Scan(
			&row.id, &row.createdAt, &row.status, &row.provider, &row.accountID, &row.model,
			&row.attemptCount, &row.hasArmor,
			&row.latMs, &row.ttfbMs, &row.promptTok, &row.compTok, &row.totTok, &row.credits,
			&row.cachedTok, &row.cacheIn, &row.errKind, &row.errCode, &row.errMsg,
		); err != nil {
			return fmt.Errorf("store: scan overview row: %w", err)
		}
		acc.addRow(&stats.Summary, row)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("store: iterate overview window: %w", err)
	}

	acc.finalize(stats)
	return nil
}

type overviewReader struct {
	tx           *sql.Tx
	since, until time.Time
	filter       StatsFilter
}

func (r overviewReader) window(start, end time.Time, extra ...string) (string, []any) {
	clauses := append([]string{}, extra...)
	where, args := windowClause(start, end, clauses...)
	if r.filter.Provider != "" {
		if r.filter.Provider == UnattributedProvider {
			where += " AND (provider IS NULL OR provider = '')"
		} else {
			where += " AND provider = ?"
			args = append(args, r.filter.Provider)
		}
	}
	if r.filter.AccountID != "" {
		where += " AND account_id = ?"
		args = append(args, r.filter.AccountID)
	}
	return where, args
}

// windowClause builds the SQLite UTC timestamp range predicate.
// Log timestamps are UTC RFC3339Nano with variable fractional precision.
func windowClause(start, end time.Time, extra ...string) (string, []any) {
	const second = "2006-01-02T15:04:05"
	var conditions []string
	var args []any
	if !start.IsZero() {
		start = start.UTC()
		conditions = append(conditions, "created_at >= ? AND (created_at >= ? OR rtrim(created_at,'Z') >= ?)")
		args = append(args, start.Format(second), start.Add(time.Second).Format(second), strings.TrimSuffix(formatTime(start), "Z"))
	}
	end = end.UTC()
	conditions = append(conditions, "created_at < ? AND (created_at < ? OR rtrim(created_at,'Z') < ?)")
	args = append(args, end.Add(time.Second).Format(second), end.Format(second), strings.TrimSuffix(formatTime(end), "Z"))
	return " WHERE " + strings.Join(append(conditions, extra...), " AND "), args
}

func (r overviewReader) prevSummaryTotals(ctx context.Context) (*PrevSummaryTotals, error) {
	where, args := r.window(r.since, r.until.Add(time.Nanosecond))
	query := `
SELECT
  COUNT(*),
  COALESCE(SUM(status = 'ok'), 0),
  COALESCE(SUM(status = 'error'), 0),
  AVG(latency_ms), COUNT(latency_ms),
  AVG(ttfb_ms), COUNT(ttfb_ms),
  COALESCE(SUM(total_tokens), 0), COUNT(total_tokens),
  COALESCE(SUM(cached_input_tokens), 0), COALESCE(SUM(cache_sample_input_tokens), 0), COUNT(cached_input_tokens),
  COALESCE(SUM(attempt_count > 1), 0),
  COALESCE(SUM(attempt_count > 1 AND status = 'ok'), 0),
  COALESCE(SUM(CASE WHEN attempt_count > 1 THEN attempt_count - 1 ELSE 0 END), 0),
  COALESCE(SUM(armor_preset <> ''), 0)
FROM request_logs` + where

	var (
		out                                                  PrevSummaryTotals
		avgLat, avgTTFB                                      sqlNullFloat
		latSamp, ttfbSamp, tok, tokRep, cached, cIn, cSample sqlNullInt
		fReq, fRec, eAtt, aReq                               sqlNullInt
	)
	if err := r.tx.QueryRowContext(ctx, query, args...).Scan(
		&out.Requests, &out.Successes, &out.Failures,
		&avgLat, &latSamp, &avgTTFB, &ttfbSamp,
		&tok, &tokRep, &cached, &cIn, &cSample,
		&fReq, &fRec, &eAtt, &aReq,
	); err != nil {
		return nil, fmt.Errorf("store: prev summary totals: %w", err)
	}
	out.LatencyAvg = avgLat.Float64
	out.LatencySamples = latSamp.Int64
	out.TTFBAvg = avgTTFB.Float64
	out.TTFBSamples = ttfbSamp.Int64
	out.TotalTokens = tok.Int64
	out.TokensReported = tokRep.Int64
	out.CachedTokens = cached.Int64
	out.SampleInputTokens = cIn.Int64
	out.CacheSamples = cSample.Int64
	out.FailoverRequests = fReq.Int64
	out.FailoverRecovered = fRec.Int64
	out.ExtraAttempts = eAtt.Int64
	out.ArmorRequests = aReq.Int64
	if completed := out.Successes + out.Failures; completed > 0 {
		out.SuccessPct = float64(out.Successes) / float64(completed) * 100
	}
	return &out, nil
}

// bucketLabel renders an axis label sized to the bucket width.
func bucketLabel(t time.Time, dur time.Duration) string {
	switch {
	case dur >= 24*time.Hour:
		return t.Format("01-02")
	case dur >= time.Hour:
		return t.Format("01-02 15:04")
	default:
		return t.Format("15:04")
	}
}

// modelStatsFromAccounts derives per-model ranking from already-fetched
// ModelAccountStat rows so OverviewStatsFiltered avoids a duplicate scan.
func modelStatsFromAccounts(mas []ModelAccountStat) []ModelStat {
	type merged struct {
		stat      ModelStat
		providers map[string]int64
	}
	byModel := map[string]*merged{}
	order := make([]string, 0, len(mas))
	for _, ma := range mas {
		if ma.Model == "" {
			continue
		}
		m := byModel[ma.Model]
		if m == nil {
			m = &merged{stat: ModelStat{Model: ma.Model}, providers: map[string]int64{}}
			byModel[ma.Model] = m
			order = append(order, ma.Model)
		}
		if samples := m.stat.LatencySamples + ma.LatencySamples; samples > 0 {
			m.stat.AvgLatencyMs = (m.stat.AvgLatencyMs*float64(m.stat.LatencySamples) + ma.LatencyAvg*float64(ma.LatencySamples)) / float64(samples)
		}
		m.stat.LatencySamples += ma.LatencySamples
		m.stat.Requests += ma.Requests
		m.stat.Successes += ma.Successes
		m.stat.Failures += ma.Failures
		m.stat.InFlight += ma.InFlight
		m.stat.TotalTokens += ma.TotalTokens
		if ma.Provider != "" {
			m.providers[ma.Provider] += ma.Requests
		}
	}
	out := make([]ModelStat, 0, len(order))
	for _, name := range order {
		m := byModel[name]
		if completed := m.stat.Successes + m.stat.Failures; completed > 0 {
			m.stat.SuccessPct = float64(m.stat.Successes) / float64(completed) * 100
		}
		var best string
		var bestN int64
		for p, n := range m.providers {
			if n > bestN || (n == bestN && p < best) {
				best, bestN = p, n
			}
		}
		m.stat.Provider = best
		out = append(out, m.stat)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Requests != out[j].Requests {
			return out[i].Requests > out[j].Requests
		}
		return out[i].Model < out[j].Model
	})
	return out
}

// UnattributedProvider is the bucket for requests that failed before an account
// was chosen, so they carry no provider.
const UnattributedProvider = "unattributed"
