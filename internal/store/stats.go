package store

import (
	"context"
	"database/sql"
	"fmt"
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

	Credits float64 `json:"credits"`
	// 日期范围来自同一次汇总，空列表不虚构起止时间。
	OldestRequestAt string `json:"oldest_request_at,omitempty"`
	NewestRequestAt string `json:"newest_request_at,omitempty"`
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

// ModelAccountStat summarizes per-(model, account) traffic and latency inside a window.
type ModelAccountStat struct {
	Model          string  `json:"model"`
	AccountID      string  `json:"account_id"`
	Provider       string  `json:"provider"`
	Requests       int64   `json:"requests"`
	Successes      int64   `json:"successes"`
	Failures       int64   `json:"failures"`
	InFlight       int64   `json:"in_flight"`
	SuccessPct     float64 `json:"success_pct"`
	LatencyAvg     float64 `json:"latency_avg_ms"`
	LatencySamples int64   `json:"latency_samples"`
	TTFBAvg        float64 `json:"ttfb_avg_ms"`
	TTFBSamples    int64   `json:"ttfb_samples"`
	TotalTokens    int64   `json:"total_tokens"`
	TokensReported int64   `json:"tokens_reported"`
}

// Stats is the whole overview payload.
type Stats struct {
	Window        string             `json:"window"`
	Filter        StatsFilter        `json:"filter,omitempty"`
	Since         time.Time          `json:"since"`
	Until         time.Time          `json:"until"`
	Bucketed      string             `json:"bucket"`
	Summary       SummaryTotals      `json:"summary"`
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

// OverviewStatsFiltered computes overview aggregates in one read transaction with optional provider/account scoping.
func (s *Store) OverviewStatsFiltered(ctx context.Context, since time.Time, buckets int, bucketDur time.Duration, filter StatsFilter) (*Stats, error) {
	filter.Provider = strings.TrimSpace(filter.Provider)
	filter.AccountID = strings.TrimSpace(filter.AccountID)

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	until := time.Now().UTC()
	reader := overviewReader{tx: tx, since: since, until: until, filter: filter}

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

	summary, err := reader.summaryTotals(ctx)
	if err != nil {
		return nil, err
	}
	stats.Summary = *summary

	seriesReader := reader
	seriesBucketsCount := buckets
	seriesWidth := bucketDur
	if since.IsZero() && bucketDur <= 0 {
		if seriesBucketsCount <= 0 {
			seriesBucketsCount = 30
		}
		if summary.Requests > 0 {
			if oldest := parseTime(summary.OldestRequestAt); !oldest.IsZero() && oldest.Before(until) {
				span := until.Sub(oldest)
				if span <= time.Duration(seriesBucketsCount)*time.Minute {
					seriesWidth = time.Minute
				} else {
					seriesWidth = ((span + time.Duration(seriesBucketsCount) - 1) / time.Duration(seriesBucketsCount)).Truncate(time.Second) + time.Second
				}
			}
		}
		if seriesWidth <= 0 {
			seriesWidth = time.Hour
		}
		seriesStart := until.Add(-time.Duration(seriesBucketsCount) * seriesWidth)
		seriesReader.since = seriesStart
		stats.Since = seriesStart
		stats.Bucketed = seriesWidth.String()
	}

	series, err := seriesReader.seriesBuckets(ctx, seriesBucketsCount, seriesWidth, summary.Requests)
	if err != nil {
		return nil, err
	}
	stats.Series = series

	models, err := reader.modelStats(ctx)
	if err != nil {
		return nil, err
	}
	stats.Models = models

	providers, err := reader.providerStats(ctx)
	if err != nil {
		return nil, err
	}
	stats.Provider = providers
	stats.Accounts, err = reader.accountStats(ctx)
	if err != nil {
		return nil, err
	}
	stats.ModelAccounts, err = reader.modelAccountStats(ctx)
	if err != nil {
		return nil, err
	}

	errs, err := reader.errorStats(ctx)
	if err != nil {
		return nil, err
	}
	stats.Errors = errs

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return stats, nil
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
		out                                          SummaryTotals
		avgLat, avgTTFB                              sqlNullFloat
		totalTok, promptTok, compTok, tokensReported sqlNullInt
		credits                                      sqlNullFloat
	)

	// Reuse the latency sample count when selecting percentile ranks in this snapshot.
	query := `
WITH rows_in_window AS (
  SELECT status, latency_ms, ttfb_ms, total_tokens, prompt_tokens, completion_tokens, credits, created_at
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
  SUM(credits), COALESCE(MIN(rtrim(created_at,'Z')) || 'Z',''), COALESCE(MAX(rtrim(created_at,'Z')) || 'Z','')
FROM rows_in_window`

	var (
		requests, successes, failures, inFlight sqlNullInt
	)
	if err := r.tx.QueryRowContext(ctx, query, args...).Scan(
		&requests, &successes, &failures, &inFlight,
		&avgLat, &avgTTFB, &out.LatencySamples, &out.TTFBSamples, &totalTok, &promptTok, &compTok, &tokensReported, &credits,
		&out.OldestRequestAt, &out.NewestRequestAt,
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

// Aggregate directly over indexed intervals so only one result per occupied
// or empty bucket crosses the SQL driver, regardless of the number of requests.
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
	stop := r.until.Add(time.Nanosecond)
	var stmt *sql.Stmt
	for i := range out {
		b := &out[i]
		b.Start = start.Add(time.Duration(i) * width)
		b.Label = bucketLabel(b.Start, width)
		if requests == 0 || !b.Start.Before(stop) {
			continue
		}
		end := b.Start.Add(width)
		if i == buckets-1 || end.After(stop) {
			end = stop
		}
		where, args := r.window(b.Start, end)
		if stmt == nil {
			var err error
			stmt, err = r.tx.PrepareContext(ctx, `SELECT COUNT(*),
				COALESCE(SUM(status='ok'),0), COALESCE(SUM(status='error'),0), COALESCE(SUM(status='streaming'),0),
				COALESCE(SUM(prompt_tokens),0), COALESCE(SUM(completion_tokens),0), COALESCE(SUM(total_tokens),0),
				COUNT(total_tokens), COUNT(latency_ms), COALESCE(AVG(latency_ms),0),
				COUNT(ttfb_ms), COALESCE(AVG(ttfb_ms),0)
				FROM request_logs`+where)
			if err != nil {
				return nil, err
			}
			defer stmt.Close()
		}
		if err := stmt.QueryRowContext(ctx, args...).Scan(&b.Requests, &b.Successes, &b.Failures, &b.InFlight, &b.PromptTokens,
			&b.CompletionTokens, &b.TotalTokens, &b.TokensReported, &b.LatencySamples, &b.AvgLatencyMs,
			&b.TTFBSamples, &b.AvgTTFBMs); err != nil {
			return nil, fmt.Errorf("store: overview bucket: %w", err)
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
SELECT COALESCE(NULLIF(error_kind,''), 'unknown'), COUNT(*),
       COALESCE(MAX(error_code),''), COALESCE(MAX(error_message),'')
FROM request_logs`+where+`
GROUP BY COALESCE(NULLIF(error_kind,''), 'unknown')
ORDER BY COUNT(*) DESC`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: error stats: %w", err)
	}
	defer rows.Close()

	type row struct {
		stat ErrorStat
	}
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
		// Keep the sample message short enough for a table cell.
		if len(out[i].SampleDetail) > 160 {
			out[i].SampleDetail = out[i].SampleDetail[:160] + "…"
		}
	}
	if out == nil {
		out = []ErrorStat{}
	}
	return out, nil
}
