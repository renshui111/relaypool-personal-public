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

func (r overviewReader) scanOverviewWindow(ctx context.Context, stats *Stats, seriesStart time.Time, buckets int, width time.Duration) error {
	series := make([]Bucket, buckets)
	for i := range series {
		series[i].Start = seriesStart.Add(time.Duration(i) * width)
		series[i].Label = bucketLabel(series[i].Start, width)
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

	type maKey struct {
		model, accountID, provider string
	}
	type maAcc struct {
		stat            ModelAccountStat
		latSum, ttfbSum float64
	}
	type provAcc struct {
		stat       ProviderStat
		latSum     float64
		latSamples int64
		accounts   map[string]struct{}
	}
	type errAcc struct {
		stat     ErrorStat
		bestTime time.Time
		bestID   string
	}

	maMap := map[maKey]*maAcc{}
	provMap := map[string]*provAcc{}
	accMap := map[string]*AccountStat{}
	errMap := map[string]*errAcc{}

	// Intern recurring low-cardinality symbols so struct keys share single strings.
	internPool := make(map[string]string, 64)
	intern := func(s string) string {
		if s == "" {
			return ""
		}
		if cached, ok := internPool[s]; ok {
			return cached
		}
		internPool[s] = s
		return s
	}

	latSums := make([]float64, buckets)
	ttfbSums := make([]float64, buckets)
	latencies := make([]float64, 0, 256)

	var (
		sumLat, sumTTFB        float64
		oldestTime, newestTime time.Time
		oldestRaw, newestRaw   string
	)

	for rows.Next() {
		var (
			id, createdAt, status, provider, accountID, model string
			errKind, errCode, errMsg                          string
			attemptCount, hasArmor                            int64
			latMs, ttfbMs, credits                            sqlNullFloat
			promptTok, compTok, totTok, cachedTok, cacheIn    sqlNullInt
		)
		if err := rows.Scan(
			&id, &createdAt, &status, &provider, &accountID, &model,
			&attemptCount, &hasArmor,
			&latMs, &ttfbMs, &promptTok, &compTok, &totTok, &credits,
			&cachedTok, &cacheIn, &errKind, &errCode, &errMsg,
		); err != nil {
			return fmt.Errorf("store: scan overview row: %w", err)
		}

		t := parseTimeFast(createdAt)
		if !t.IsZero() {
			if oldestTime.IsZero() || t.Before(oldestTime) {
				oldestTime = t
				oldestRaw = createdAt
			}
			if newestTime.IsZero() || t.After(newestTime) {
				newestTime = t
				newestRaw = createdAt
			}
		}

		isOK := status == StatusOK
		isErr := !isOK && status == StatusError
		isStream := !isOK && !isErr && status == StatusStreaming

		// Summary
		sum := &stats.Summary
		sum.Requests++
		switch {
		case isOK:
			sum.Successes++
		case isErr:
			sum.Failures++
		case isStream:
			sum.InFlight++
		}
		if attemptCount > 1 {
			sum.FailoverRequests++
			sum.ExtraAttempts += attemptCount - 1
			if isOK {
				sum.FailoverRecovered++
			}
		}
		if hasArmor != 0 {
			sum.ArmorRequests++
		}
		if latMs.Valid {
			sum.LatencySamples++
			sumLat += latMs.Float64
			latencies = append(latencies, latMs.Float64)
		}
		if ttfbMs.Valid {
			sum.TTFBSamples++
			sumTTFB += ttfbMs.Float64
		}
		if promptTok.Valid {
			sum.PromptTokens += promptTok.Int64
		}
		if compTok.Valid {
			sum.CompletionTokens += compTok.Int64
		}
		if totTok.Valid {
			sum.TokensReported++
			sum.TotalTokens += totTok.Int64
		}
		if cachedTok.Valid {
			sum.CacheSamples++
			sum.CachedTokens += cachedTok.Int64
		}
		if cacheIn.Valid {
			sum.SampleInputTokens += cacheIn.Int64
		}
		if credits.Valid {
			sum.Credits += credits.Float64
		}

		// Series bucket
		if !t.IsZero() && !t.Before(seriesStart) && t.Before(stop) {
			idx := int(t.Sub(seriesStart) / width)
			if idx < 0 {
				idx = 0
			} else if idx >= buckets {
				idx = buckets - 1
			}
			b := &series[idx]
			b.Requests++
			switch {
			case isOK:
				b.Successes++
			case isErr:
				b.Failures++
			case isStream:
				b.InFlight++
			}
			if promptTok.Valid {
				b.PromptTokens += promptTok.Int64
			}
			if compTok.Valid {
				b.CompletionTokens += compTok.Int64
			}
			if totTok.Valid {
				b.TokensReported++
				b.TotalTokens += totTok.Int64
			}
			if latMs.Valid {
				b.LatencySamples++
				latSums[idx] += latMs.Float64
			}
			if ttfbMs.Valid {
				b.TTFBSamples++
				ttfbSums[idx] += ttfbMs.Float64
			}
		}

		provider = intern(provider)
		accountID = intern(accountID)
		model = intern(model)

		// ModelAccount stats
		if model != "" {
			mk := maKey{model: model, accountID: accountID, provider: provider}
			ma := maMap[mk]
			if ma == nil {
				ma = &maAcc{stat: ModelAccountStat{Model: model, AccountID: accountID, Provider: provider}}
				maMap[mk] = ma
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
			if latMs.Valid {
				ma.stat.LatencySamples++
				ma.latSum += latMs.Float64
			}
			if ttfbMs.Valid {
				ma.stat.TTFBSamples++
				ma.ttfbSum += ttfbMs.Float64
			}
			if totTok.Valid {
				ma.stat.TokensReported++
				ma.stat.TotalTokens += totTok.Int64
			}
			if cachedTok.Valid {
				ma.stat.CacheSamples++
				ma.stat.CachedTokens += cachedTok.Int64
			}
			if cacheIn.Valid {
				ma.stat.SampleInputTokens += cacheIn.Int64
			}
		}

		// Provider stats
		provKey := provider
		if provKey == "" {
			provKey = UnattributedProvider
		}
		pa := provMap[provKey]
		if pa == nil {
			pa = &provAcc{stat: ProviderStat{Provider: provKey}, accounts: map[string]struct{}{}}
			provMap[provKey] = pa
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
		if latMs.Valid {
			pa.latSum += latMs.Float64
			pa.latSamples++
		}
		if accountID != "" {
			pa.accounts[accountID] = struct{}{}
		}

		// Account stats
		acc := accMap[accountID]
		if acc == nil {
			acc = &AccountStat{AccountID: accountID}
			accMap[accountID] = acc
		}
		acc.Requests++
		switch {
		case isOK:
			acc.Successes++
		case isErr:
			acc.Failures++
		}
		if promptTok.Valid {
			acc.PromptTokens += promptTok.Int64
		}
		if compTok.Valid {
			acc.CompletionTokens += compTok.Int64
		}
		if totTok.Valid {
			acc.TokensReported++
			acc.TotalTokens += totTok.Int64
		}
		if cachedTok.Valid {
			acc.CacheSamples++
			acc.CachedTokens += cachedTok.Int64
		}
		if cacheIn.Valid {
			acc.SampleInputTokens += cacheIn.Int64
		}

		// Error stats
		if isErr {
			ek := intern(errKind)
			if ek == "" {
				ek = "unknown"
			}
			ea := errMap[ek]
			if ea == nil {
				ea = &errAcc{stat: ErrorStat{Kind: ek}}
				errMap[ek] = ea
			}
			ea.stat.Count++
			if ea.stat.Count == 1 || t.After(ea.bestTime) || (t.Equal(ea.bestTime) && id > ea.bestID) {
				ea.bestTime = t
				ea.bestID = id
				ea.stat.SampleCode = errCode
				ea.stat.SampleDetail = errMsg
			}
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("store: iterate overview window: %w", err)
	}

	// Finalize Summary
	sum := &stats.Summary
	if completed := sum.Successes + sum.Failures; completed > 0 {
		sum.SuccessPct = float64(sum.Successes) / float64(completed) * 100
	}
	if sum.LatencySamples > 0 {
		sum.LatencyAvg = sumLat / float64(sum.LatencySamples)
		slices.Sort(latencies)
		n := len(latencies)
		p50Idx := int(0.50*float64(n-1) + 0.5)
		p95Idx := int(0.95*float64(n-1) + 0.5)
		if p50Idx >= n {
			p50Idx = n - 1
		}
		if p95Idx >= n {
			p95Idx = n - 1
		}
		sum.LatencyP50 = latencies[p50Idx]
		sum.LatencyP95 = latencies[p95Idx]
	}
	if sum.TTFBSamples > 0 {
		sum.TTFBAvg = sumTTFB / float64(sum.TTFBSamples)
	}
	if oldestRaw != "" {
		sum.OldestRequestAt = strings.TrimSuffix(oldestRaw, "Z") + "Z"
	}
	if newestRaw != "" {
		sum.NewestRequestAt = strings.TrimSuffix(newestRaw, "Z") + "Z"
	}

	// Finalize Series
	for i := range series {
		if series[i].LatencySamples > 0 {
			series[i].AvgLatencyMs = latSums[i] / float64(series[i].LatencySamples)
		}
		if series[i].TTFBSamples > 0 {
			series[i].AvgTTFBMs = ttfbSums[i] / float64(series[i].TTFBSamples)
		}
	}
	stats.Series = series

	// Finalize ModelAccounts & Models
	mas := make([]ModelAccountStat, 0, len(maMap))
	for _, ma := range maMap {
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

	// Finalize Providers
	provs := make([]ProviderStat, 0, len(provMap))
	for _, pa := range provMap {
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

	// Finalize Accounts
	accs := make([]AccountStat, 0, len(accMap))
	for _, a := range accMap {
		accs = append(accs, *a)
	}
	sort.Slice(accs, func(i, j int) bool {
		if accs[i].Requests != accs[j].Requests {
			return accs[i].Requests > accs[j].Requests
		}
		return accs[i].AccountID < accs[j].AccountID
	})
	stats.Accounts = accs

	// Finalize Errors with paired latest sample and rune-safe truncation
	errs := make([]ErrorStat, 0, len(errMap))
	totalErrs := stats.Summary.Failures
	for _, ea := range errMap {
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
	return nil
}

func (r overviewReader) accountStats(ctx context.Context) ([]AccountStat, error) {
	where, args := r.window(r.since, r.until.Add(time.Nanosecond))
	rows, err := r.tx.QueryContext(ctx, `SELECT COALESCE(account_id,''), COUNT(*),
		COALESCE(SUM(status='ok'),0), COALESCE(SUM(status='error'),0),
		COALESCE(SUM(prompt_tokens),0), COALESCE(SUM(completion_tokens),0), COALESCE(SUM(total_tokens),0), COUNT(total_tokens),
		COALESCE(SUM(cached_input_tokens),0), COALESCE(SUM(cache_sample_input_tokens),0), COUNT(cached_input_tokens)
		FROM request_logs`+where+` GROUP BY COALESCE(account_id,'') ORDER BY COUNT(*) DESC, account_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AccountStat{}
	for rows.Next() {
		var a AccountStat
		if err := rows.Scan(&a.AccountID, &a.Requests, &a.Successes, &a.Failures,
			&a.PromptTokens, &a.CompletionTokens, &a.TotalTokens, &a.TokensReported,
			&a.CachedTokens, &a.SampleInputTokens, &a.CacheSamples); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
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

// Log timestamps are UTC RFC3339Nano with variable fractional precision. The
// index narrows the search to whole seconds. Within the two boundary seconds
// compare the fractional digits without the trailing Z (e.g. .1 precedes .11).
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

func (r overviewReader) summaryTotals(ctx context.Context) (*SummaryTotals, error) {
	where, args := r.window(r.since, r.until.Add(time.Nanosecond))

	var (
		out                                                                                  SummaryTotals
		avgLat, avgTTFB                                                                      sqlNullFloat
		totalTok, promptTok, compTok, tokensReported, cachedTok, cacheIn, cacheSamples       sqlNullInt
		failoverReq, failoverRec, extraAttempts, armorReq                                    sqlNullInt
		credits                                                                              sqlNullFloat
	)

	// Reuse the latency sample count when selecting percentile ranks in this snapshot.
	query := `
WITH rows_in_window AS (
  SELECT status, latency_ms, ttfb_ms, total_tokens, prompt_tokens, completion_tokens,
         cached_input_tokens, cache_sample_input_tokens, attempt_count, armor_preset, credits, created_at
  FROM request_logs` + where + `
)
SELECT
  COUNT(*),
  SUM(CASE WHEN status = 'ok' THEN 1 ELSE 0 END),
  SUM(CASE WHEN status = 'error' THEN 1 ELSE 0 END),
  SUM(CASE WHEN status = 'streaming' THEN 1 ELSE 0 END),
  AVG(latency_ms),
  AVG(ttfb_ms), COUNT(latency_ms), COUNT(ttfb_ms),
  SUM(total_tokens),
  SUM(prompt_tokens),
  SUM(completion_tokens),
  SUM(CASE WHEN total_tokens IS NOT NULL THEN 1 ELSE 0 END),
  SUM(cached_input_tokens),
  SUM(cache_sample_input_tokens),
  COUNT(cached_input_tokens),
  SUM(CASE WHEN attempt_count > 1 THEN 1 ELSE 0 END),
  SUM(CASE WHEN attempt_count > 1 AND status = 'ok' THEN 1 ELSE 0 END),
  SUM(CASE WHEN attempt_count > 1 THEN attempt_count - 1 ELSE 0 END),
  SUM(CASE WHEN armor_preset <> '' THEN 1 ELSE 0 END),
  SUM(credits), COALESCE(MIN(rtrim(created_at,'Z')) || 'Z',''), COALESCE(MAX(rtrim(created_at,'Z')) || 'Z','')
FROM rows_in_window`

	var (
		requests, successes, failures, inFlight sqlNullInt
	)
	if err := r.tx.QueryRowContext(ctx, query, args...).Scan(
		&requests, &successes, &failures, &inFlight,
		&avgLat, &avgTTFB, &out.LatencySamples, &out.TTFBSamples,
		&totalTok, &promptTok, &compTok, &tokensReported,
		&cachedTok, &cacheIn, &cacheSamples,
		&failoverReq, &failoverRec, &extraAttempts, &armorReq,
		&credits, &out.OldestRequestAt, &out.NewestRequestAt,
	); err != nil {
		return nil, fmt.Errorf("store: summary totals: %w", err)
	}

	out.Requests = requests.Int64
	out.Successes = successes.Int64
	out.Failures = failures.Int64
	out.InFlight = inFlight.Int64
	if completed := out.Successes + out.Failures; completed > 0 {
		// 正在生成的请求尚无最终结果，不能提前算成功或加入成功率分母。
		out.SuccessPct = float64(out.Successes) / float64(completed) * 100
	}
	out.LatencyAvg = avgLat.Float64
	out.TTFBAvg = avgTTFB.Float64
	out.TotalTokens = totalTok.Int64
	out.PromptTokens = promptTok.Int64
	out.CompletionTokens = compTok.Int64
	out.TokensReported = tokensReported.Int64
	out.CachedTokens = cachedTok.Int64
	out.SampleInputTokens = cacheIn.Int64
	out.CacheSamples = cacheSamples.Int64
	out.FailoverRequests = failoverReq.Int64
	out.FailoverRecovered = failoverRec.Int64
	out.ExtraAttempts = extraAttempts.Int64
	out.ArmorRequests = armorReq.Int64
	out.Credits = credits.Float64

	// Percentiles need a second pass with an ordering, so they are fetched only
	// when there is something to order.
	p50, p95, err := r.latencyPercentiles(ctx, out.LatencySamples)
	if err != nil {
		return nil, err
	}
	out.LatencyP50 = p50
	out.LatencyP95 = p95

	return &out, nil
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

// latencyPercentiles computes p50/p95 with nearest-rank selection.
//
// The offset trick avoids a window function so it also works on the oldest
// SQLite the pure-Go driver might be paired with. NULL latencies are excluded:
// a streaming row still in flight has no latency yet, and counting it as zero
// would drag the percentile down misleadingly.
func (r overviewReader) latencyPercentiles(ctx context.Context, total int64) (p50, p95 float64, err error) {
	where, args := r.window(r.since, r.until.Add(time.Nanosecond), "latency_ms IS NOT NULL")

	if total == 0 {
		return 0, 0, nil
	}

	// nearest-rank: for a sorted list of N values, the p-th percentile is the
	// element at index round(p * (N-1)).
	//
	// The earlier form was `int64(p * float64(total))`, which is off by one at
	// every fraction and badly wrong on small samples: with N=4 and p=0.5 it
	// selected index 2 (the 3rd value) instead of index 1, and with N=2 it made
	// p50 and p95 the SAME element, so the median carried no information at all.
	// Adding 0.5 rounds to nearest, which is what "nearest-rank" names.
	pick := func(fraction float64) (float64, error) {
		offset := int64(fraction*float64(total-1) + 0.5)
		if offset >= total {
			offset = total - 1
		}
		if offset < 0 {
			offset = 0
		}
		q := `SELECT latency_ms FROM request_logs` + where +
			` ORDER BY latency_ms LIMIT 1 OFFSET ?`
		var v sqlNullFloat
		if err := r.tx.QueryRowContext(ctx, q, append(args, offset)...).Scan(&v); err != nil {
			return 0, fmt.Errorf("store: latency percentile: %w", err)
		}
		return v.Float64, nil
	}

	if p50, err = pick(0.50); err != nil {
		return 0, 0, err
	}
	if p95, err = pick(0.95); err != nil {
		return 0, 0, err
	}
	return p50, p95, nil
}

// Aggregate directly over one indexed window scan and bucket in memory,
// eliminating per-bucket SQL round-trips while keeping nanosecond boundaries exact.
func (r overviewReader) seriesBuckets(ctx context.Context, buckets int, width time.Duration, requests int64) ([]Bucket, error) {
	if buckets <= 0 {
		buckets = 24
	}
	if width <= 0 {
		width = time.Hour
	}
	start := r.since
	if start.IsZero() {
		start = r.until.Add(-time.Duration(buckets) * width)
	}
	out := make([]Bucket, buckets)
	for i := range out {
		out[i].Start = start.Add(time.Duration(i) * width)
		out[i].Label = bucketLabel(out[i].Start, width)
	}
	stop := r.until.Add(time.Nanosecond)
	if requests == 0 || !start.Before(stop) {
		return out, nil
	}

	where, args := r.window(start, stop)
	rows, err := r.tx.QueryContext(ctx, `SELECT created_at, status, prompt_tokens, completion_tokens, total_tokens, latency_ms, ttfb_ms FROM request_logs`+where, args...)
	if err != nil {
		return nil, fmt.Errorf("store: overview series: %w", err)
	}
	defer rows.Close()

	latSums := make([]float64, buckets)
	ttfbSums := make([]float64, buckets)

	for rows.Next() {
		var (
			createdAt, status          string
			promptTok, compTok, totTok sqlNullInt
			latMs, ttfbMs              sqlNullFloat
		)
		if err := rows.Scan(&createdAt, &status, &promptTok, &compTok, &totTok, &latMs, &ttfbMs); err != nil {
			return nil, fmt.Errorf("store: scan overview series: %w", err)
		}
		t := parseTimeFast(createdAt)
		if t.IsZero() || t.Before(start) || !t.Before(stop) {
			continue
		}
		idx := int(t.Sub(start) / width)
		if idx < 0 {
			continue
		}
		if idx >= buckets {
			idx = buckets - 1
		}
		b := &out[idx]
		b.Requests++
		switch status {
		case StatusOK:
			b.Successes++
		case StatusError:
			b.Failures++
		case StatusStreaming:
			b.InFlight++
		}
		if promptTok.Valid {
			b.PromptTokens += promptTok.Int64
		}
		if compTok.Valid {
			b.CompletionTokens += compTok.Int64
		}
		if totTok.Valid {
			b.TotalTokens += totTok.Int64
			b.TokensReported++
		}
		if latMs.Valid {
			b.LatencySamples++
			latSums[idx] += latMs.Float64
		}
		if ttfbMs.Valid {
			b.TTFBSamples++
			ttfbSums[idx] += ttfbMs.Float64
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate overview series: %w", err)
	}
	for i := range out {
		if out[i].LatencySamples > 0 {
			out[i].AvgLatencyMs = latSums[i] / float64(out[i].LatencySamples)
		}
		if out[i].TTFBSamples > 0 {
			out[i].AvgTTFBMs = ttfbSums[i] / float64(out[i].TTFBSamples)
		}
	}
	return out, nil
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

func (r overviewReader) modelStats(ctx context.Context) ([]ModelStat, error) {
	// Group by the RESOLVED model: the upstream's own ID is the truth when it
	// reported one, falling back to what the client asked for. A request that
	// never reached the upstream has only the latter, and dropping those rows
	// would hide the failures.
	//
	// The window predicate is built separately because it must reference the
	// base column names, which are not visible through the CTE's alias.
	where, args := r.window(r.since, r.until.Add(time.Nanosecond))
	query := `
WITH rows_in_window AS (
  SELECT COALESCE(NULLIF(mapped_model, ''), requested_model) AS model,
         provider, status, latency_ms, total_tokens
  FROM request_logs` + where + `
)
SELECT model, provider, COUNT(*),
       SUM(CASE WHEN status = 'ok' THEN 1 ELSE 0 END),
       SUM(CASE WHEN status = 'error' THEN 1 ELSE 0 END),
       SUM(CASE WHEN status = 'streaming' THEN 1 ELSE 0 END),
       AVG(latency_ms), SUM(total_tokens), COUNT(latency_ms)
FROM rows_in_window
WHERE model <> ''
GROUP BY model, provider
ORDER BY COUNT(*) DESC`

	rows, err := r.tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: model stats: %w", err)
	}
	defer rows.Close()

	// Rows are grouped by (model, provider); the console ranks by model, so
	// per-provider rows are merged and the dominant provider kept.
	type merged struct {
		stat      ModelStat
		providers map[string]int64
	}
	byModel := map[string]*merged{}
	var order []string

	for rows.Next() {
		var (
			model, provider                    string
			requests, successes                sqlNullInt
			failures, inflight, latencySamples sqlNullInt
			avgLat                             sqlNullFloat
			tokens                             sqlNullInt
		)
		if err := rows.Scan(&model, &provider, &requests, &successes, &failures, &inflight, &avgLat, &tokens, &latencySamples); err != nil {
			return nil, fmt.Errorf("store: scan model stat: %w", err)
		}
		m := byModel[model]
		if m == nil {
			m = &merged{stat: ModelStat{Model: model}, providers: map[string]int64{}}
			byModel[model] = m
			order = append(order, model)
		}
		// 合并渠道时按实际延迟样本加权，未完成请求不当作零延迟。
		if samples := m.stat.LatencySamples + latencySamples.Int64; samples > 0 {
			m.stat.AvgLatencyMs = (m.stat.AvgLatencyMs*float64(m.stat.LatencySamples) + avgLat.Float64*float64(latencySamples.Int64)) / float64(samples)
		}
		m.stat.LatencySamples += latencySamples.Int64
		m.stat.Requests += requests.Int64
		m.stat.Successes += successes.Int64
		m.stat.Failures += failures.Int64
		m.stat.InFlight += inflight.Int64
		m.stat.TotalTokens += tokens.Int64
		if provider != "" {
			m.providers[provider] += requests.Int64
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate model stats: %w", err)
	}

	out := make([]ModelStat, 0, len(order))
	for _, name := range order {
		m := byModel[name]
		if completed := m.stat.Successes + m.stat.Failures; completed > 0 {
			m.stat.SuccessPct = float64(m.stat.Successes) / float64(completed) * 100
		}
		// Report the provider that carried most of this model's traffic.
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
	return out, nil
}

func (r overviewReader) modelAccountStats(ctx context.Context) ([]ModelAccountStat, error) {
	where, args := r.window(r.since, r.until.Add(time.Nanosecond))
	query := `
WITH rows_in_window AS (
  SELECT COALESCE(NULLIF(mapped_model, ''), requested_model) AS model,
         COALESCE(account_id, '') AS account_id,
         COALESCE(provider, '') AS provider,
         status, latency_ms, ttfb_ms, total_tokens
  FROM request_logs` + where + `
)
SELECT model, account_id, provider, COUNT(*),
       COALESCE(SUM(status = 'ok'), 0),
       COALESCE(SUM(status = 'error'), 0),
       COALESCE(SUM(status = 'streaming'), 0),
       AVG(latency_ms), COUNT(latency_ms),
       AVG(ttfb_ms), COUNT(ttfb_ms),
       COALESCE(SUM(total_tokens), 0), COUNT(total_tokens)
FROM rows_in_window
WHERE model <> ''
GROUP BY model, account_id, provider
ORDER BY COUNT(*) DESC, model, account_id`

	rows, err := r.tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: model account stats: %w", err)
	}
	defer rows.Close()

	out := []ModelAccountStat{}
	for rows.Next() {
		var (
			m                ModelAccountStat
			avgLat, avgTTFB  sqlNullFloat
			latSamp, ttfbSam sqlNullInt
			totTok, tokRep   sqlNullInt
		)
		if err := rows.Scan(&m.Model, &m.AccountID, &m.Provider, &m.Requests,
			&m.Successes, &m.Failures, &m.InFlight,
			&avgLat, &latSamp, &avgTTFB, &ttfbSam,
			&totTok, &tokRep); err != nil {
			return nil, fmt.Errorf("store: scan model account stat: %w", err)
		}
		m.LatencyAvg = avgLat.Float64
		m.LatencySamples = latSamp.Int64
		m.TTFBAvg = avgTTFB.Float64
		m.TTFBSamples = ttfbSam.Int64
		m.TotalTokens = totTok.Int64
		m.TokensReported = tokRep.Int64
		if completed := m.Successes + m.Failures; completed > 0 {
			m.SuccessPct = float64(m.Successes) / float64(completed) * 100
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate model account stats: %w", err)
	}
	return out, nil
}

// UnattributedProvider is the bucket for requests that failed before an account
// was chosen, so they carry no provider.
//
// WHY THE BUCKET EXISTS: filtering those rows out (the earlier behaviour) made
// the panel silently under-report. On a real deployment the summary read 53
// requests while the provider rows summed to 22 -- 58% of the traffic simply was
// not shown anywhere, and an operator had no way to see that the missing share
// was "no account was available". The card answers "where did the traffic go",
// so it must account for all of it.
const UnattributedProvider = "unattributed"

// providerStats breaks requests down by channel.
//
// The account count is deliberately NOT taken from the log: `COUNT(DISTINCT
// account_id)` counts IDs that ever APPEARED in a log row, so it only grows as
// accounts are deleted (a live deployment reported 8 while 3 existed). The
// caller overrides that field from the live pool; see handleStats.
func (r overviewReader) providerStats(ctx context.Context) ([]ProviderStat, error) {
	where, args := r.window(r.since, r.until.Add(time.Nanosecond))

	rows, err := r.tx.QueryContext(ctx, `
SELECT CASE WHEN provider IS NULL OR provider = '' THEN '`+UnattributedProvider+`' ELSE provider END AS chan,
       COUNT(*),
       SUM(CASE WHEN status = 'ok' THEN 1 ELSE 0 END),
       SUM(CASE WHEN status = 'error' THEN 1 ELSE 0 END),
       SUM(CASE WHEN status = 'streaming' THEN 1 ELSE 0 END),
       AVG(latency_ms),
       COUNT(DISTINCT NULLIF(account_id, ''))
FROM request_logs`+where+`
GROUP BY chan
ORDER BY COUNT(*) DESC`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: provider stats: %w", err)
	}
	defer rows.Close()

	var out []ProviderStat
	for rows.Next() {
		var (
			p                            ProviderStat
			requests, successes          sqlNullInt
			failures, accounts, inflight sqlNullInt
			avgLat                       sqlNullFloat
		)
		if err := rows.Scan(&p.Provider, &requests, &successes, &failures, &inflight, &avgLat, &accounts); err != nil {
			return nil, fmt.Errorf("store: scan provider stat: %w", err)
		}
		p.Requests = requests.Int64
		p.Successes = successes.Int64
		p.Failures = failures.Int64
		p.InFlight = inflight.Int64
		p.AvgLatencyMs = avgLat.Float64
		p.Accounts = accounts.Int64
		if completed := p.Successes + p.Failures; completed > 0 {
			p.SuccessPct = float64(p.Successes) / float64(completed) * 100
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate provider stats: %w", err)
	}
	if out == nil {
		out = []ProviderStat{}
	}
	return out, nil
}

// errorStats breaks failures down by classified kind.
//
// The kind, not the code, is the useful axis: it maps onto the scheduler's own
// decision table, so "22 invalid_request" tells an operator the requests are
// malformed while "13 rate_limit" says the pool is being throttled.
func (r overviewReader) errorStats(ctx context.Context) ([]ErrorStat, error) {
	where, args := r.window(r.since, r.until.Add(time.Nanosecond), "status = 'error'")

	rows, err := r.tx.QueryContext(ctx, `
WITH grouped AS (
  SELECT COALESCE(NULLIF(error_kind,''), 'unknown') AS kind,
         COALESCE(error_code, '') AS code,
         COALESCE(error_message, '') AS msg,
         COUNT(*) OVER (PARTITION BY COALESCE(NULLIF(error_kind,''), 'unknown')) AS cnt,
         ROW_NUMBER() OVER (PARTITION BY COALESCE(NULLIF(error_kind,''), 'unknown') ORDER BY created_at DESC, id DESC) AS rn
  FROM request_logs`+where+`
)
SELECT kind, cnt, code, msg
FROM grouped
WHERE rn = 1
ORDER BY cnt DESC, kind`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: error stats: %w", err)
	}
	defer rows.Close()

	var (
		out   []ErrorStat
		total int64
	)
	for rows.Next() {
		var e ErrorStat
		if err := rows.Scan(&e.Kind, &e.Count, &e.SampleCode, &e.SampleDetail); err != nil {
			return nil, fmt.Errorf("store: scan error stat: %w", err)
		}
		out = append(out, e)
		total += e.Count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate error stats: %w", err)
	}
	// Share is relative to failures, not to all requests: the card answers
	// "of the failures, what is the composition".
	for i := range out {
		if total > 0 {
			out[i].Share = float64(out[i].Count) / float64(total) * 100
		}
		// UTF-8 safe rune truncation so CJK characters are never split mid-rune.
		runes := []rune(out[i].SampleDetail)
		if len(runes) > 160 {
			out[i].SampleDetail = string(runes[:160]) + "…"
		}
	}
	if out == nil {
		out = []ErrorStat{}
	}
	return out, nil
}
