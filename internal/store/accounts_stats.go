package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// AccountTrafficStat summarizes gateway request performance for a single account
// over a requested time window.
type AccountTrafficStat struct {
	Requests               int64    `json:"requests"`
	Completed              int64    `json:"completed"`
	Successes              int64    `json:"successes"`
	Failures               int64    `json:"failures"`
	InFlight               int64    `json:"in_flight"`
	SuccessPct             *float64 `json:"success_pct,omitempty"`
	TotalTokens            int64    `json:"total_tokens"`
	TokensReported         int64    `json:"tokens_reported"`
	CachedInputTokens      int64    `json:"cached_input_tokens"`
	CacheSampleInputTokens int64    `json:"cache_sample_input_tokens"`
	CacheSamples           int64    `json:"cache_samples"`
	FailoverRequests       int64    `json:"failover_requests"`
	AvgLatencyMs           *float64 `json:"avg_latency_ms,omitempty"`
	AvgTTFBMs              *float64 `json:"avg_ttfb_ms,omitempty"`
	LastUsedAt             string   `json:"last_used_at,omitempty"`
}

const accountTrafficSelectExpr = `
       COUNT(*),
       COALESCE(SUM(CASE WHEN status = 'ok' THEN 1 ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN status = 'error' THEN 1 ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN status = 'streaming' THEN 1 ELSE 0 END), 0),
       COALESCE(SUM(total_tokens), 0),
       COALESCE(SUM(CASE WHEN total_tokens IS NOT NULL THEN 1 ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN cached_input_tokens IS NOT NULL AND cache_sample_input_tokens IS NOT NULL AND cache_sample_input_tokens > 0 THEN cached_input_tokens ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN cached_input_tokens IS NOT NULL AND cache_sample_input_tokens IS NOT NULL AND cache_sample_input_tokens > 0 THEN cache_sample_input_tokens ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN cached_input_tokens IS NOT NULL AND cache_sample_input_tokens IS NOT NULL AND cache_sample_input_tokens > 0 THEN 1 ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN attempt_count > 1 THEN 1 ELSE 0 END), 0),
       AVG(latency_ms),
       AVG(ttfb_ms),
       COALESCE(MAX(created_at), '')`

func finalizeAccountTrafficStat(stat *AccountTrafficStat, avgLat, avgTTFB sql.NullFloat64) {
	stat.Completed = stat.Successes + stat.Failures
	if stat.Completed > 0 {
		pct := float64(stat.Successes) / float64(stat.Completed) * 100
		stat.SuccessPct = &pct
	}
	if avgLat.Valid {
		v := avgLat.Float64
		stat.AvgLatencyMs = &v
	}
	if avgTTFB.Valid {
		v := avgTTFB.Float64
		stat.AvgTTFBMs = &v
	}
}

// AccountTrafficSummaries computes per-account traffic telemetry since `since`
// (zero means all time) using a single SQL aggregation pass.
func (s *Store) AccountTrafficSummaries(ctx context.Context, since time.Time) (map[string]AccountTrafficStat, error) {
	where, args := windowClause(since, time.Now().UTC().Add(time.Nanosecond), "account_id IS NOT NULL", "account_id <> ''")
	rows, err := s.db.QueryContext(ctx, `SELECT account_id,`+accountTrafficSelectExpr+` FROM request_logs`+where+` GROUP BY account_id`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: account traffic summaries: %w", err)
	}
	defer rows.Close()

	out := map[string]AccountTrafficStat{}
	for rows.Next() {
		var (
			accountID string
			stat      AccountTrafficStat
			avgLat    sql.NullFloat64
			avgTTFB   sql.NullFloat64
		)
		if err := rows.Scan(
			&accountID,
			&stat.Requests,
			&stat.Successes,
			&stat.Failures,
			&stat.InFlight,
			&stat.TotalTokens,
			&stat.TokensReported,
			&stat.CachedInputTokens,
			&stat.CacheSampleInputTokens,
			&stat.CacheSamples,
			&stat.FailoverRequests,
			&avgLat,
			&avgTTFB,
			&stat.LastUsedAt,
		); err != nil {
			return nil, fmt.Errorf("store: scan account traffic summary: %w", err)
		}
		finalizeAccountTrafficStat(&stat, avgLat, avgTTFB)
		out[accountID] = stat
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate account traffic summaries: %w", err)
	}
	return out, nil
}

// AccountTrafficSingle computes traffic telemetry for a single account using
// the request_logs_account_created composite index.
func (s *Store) AccountTrafficSingle(ctx context.Context, accountID string, since time.Time) (AccountTrafficStat, error) {
	where, args := windowClause(since, time.Now().UTC().Add(time.Nanosecond), "account_id = ?")
	args = append(args, accountID)
	row := s.db.QueryRowContext(ctx, `SELECT`+accountTrafficSelectExpr+` FROM request_logs`+where, args...)
	var (
		stat    AccountTrafficStat
		avgLat  sql.NullFloat64
		avgTTFB sql.NullFloat64
	)
	if err := row.Scan(
		&stat.Requests,
		&stat.Successes,
		&stat.Failures,
		&stat.InFlight,
		&stat.TotalTokens,
		&stat.TokensReported,
		&stat.CachedInputTokens,
		&stat.CacheSampleInputTokens,
		&stat.CacheSamples,
		&stat.FailoverRequests,
		&avgLat,
		&avgTTFB,
		&stat.LastUsedAt,
	); err != nil {
		return AccountTrafficStat{}, fmt.Errorf("store: account traffic %s: %w", accountID, err)
	}
	finalizeAccountTrafficStat(&stat, avgLat, avgTTFB)
	return stat, nil
}
