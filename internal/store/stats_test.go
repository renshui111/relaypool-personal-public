package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// openTestStore opens a store on a temporary database.
//
// This package previously had no tests at all (its coverage came indirectly
// through the API layer), so the helper lives here rather than being imported.
func openTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(context.Background(), filepath.Join(t.TempDir(), "relaypool.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// seedRequest inserts one finalized request row directly, so the aggregates can
// be tested without driving the whole HTTP path.
func seedRequest(t *testing.T, s *Store, r RequestLog) {
	t.Helper()
	ctx := context.Background()
	if err := s.StartRequest(ctx, r); err != nil {
		t.Fatalf("start request: %v", err)
	}
	r.FinishedAt = time.Now().UTC()
	if err := s.FinishRequest(ctx, r); err != nil {
		t.Fatalf("finish request: %v", err)
	}
}

func intp(v int) *int { return &v }

// The summary must count successes, failures and tokens correctly, and must
// report a success percentage rather than a raw ratio.
func TestOverviewStatsSummary(t *testing.T) {
	st := openTestStore(t)
	ctx := t.Context()

	// 3 successes, 2 failures, with known latencies and token counts.
	seedRequest(t, st, RequestLog{
		ID: "req_ok_1", Status: StatusOK, Protocol: "chat.completions",
		RequestedModel: "glm-5.3", MappedModel: "glm-5.3", Provider: "workbuddy", AccountID: "acc_a",
		LatencyMs: intp(100), TotalTokens: intp(1000), PromptTokens: intp(900), CompletionTokens: intp(100),
	})
	seedRequest(t, st, RequestLog{
		ID: "req_ok_2", Status: StatusOK, Protocol: "chat.completions",
		RequestedModel: "glm-5.3", MappedModel: "glm-5.3", Provider: "workbuddy", AccountID: "acc_a",
		LatencyMs: intp(200), TotalTokens: intp(2000), PromptTokens: intp(1800), CompletionTokens: intp(200),
	})
	seedRequest(t, st, RequestLog{
		ID: "req_ok_3", Status: StatusOK, Protocol: "chat.completions",
		RequestedModel: "deepseek-v4", MappedModel: "deepseek-v4", Provider: "workbuddy", AccountID: "acc_b",
		LatencyMs: intp(300), TotalTokens: intp(3000),
	})
	seedRequest(t, st, RequestLog{
		ID: "req_err_1", Status: StatusError, Protocol: "chat.completions",
		RequestedModel: "glm-5.3", MappedModel: "glm-5.3", Provider: "workbuddy", AccountID: "acc_b",
		LatencyMs: intp(400), ErrorKind: "rate_limit", ErrorCode: "429",
	})
	seedRequest(t, st, RequestLog{
		ID: "req_err_2", Status: StatusError, Protocol: "chat.completions",
		RequestedModel: "kimi-k3", MappedModel: "kimi-k3", Provider: "workbuddy", AccountID: "acc_b",
		LatencyMs: intp(500), ErrorKind: "invalid_request", ErrorCode: "400",
	})

	since := time.Now().UTC().Add(-time.Hour)
	stats, err := st.OverviewStats(ctx, since, 24, time.Hour)
	if err != nil {
		t.Fatalf("overview stats: %v", err)
	}

	s := stats.Summary
	if s.Requests != 5 {
		t.Errorf("requests=%d, want 5", s.Requests)
	}
	if s.Successes != 3 {
		t.Errorf("successes=%d, want 3", s.Successes)
	}
	if s.Failures != 2 {
		t.Errorf("failures=%d, want 2", s.Failures)
	}
	if got := s.SuccessPct; got < 59.9 || got > 60.1 {
		t.Errorf("success_pct=%.2f, want 60", got)
	}
	if s.TotalTokens != 6000 {
		t.Errorf("total_tokens=%d, want 6000", s.TotalTokens)
	}
	// Only 3 of 5 rows reported usage; the console needs that to avoid reading
	// "0 tokens" as "no traffic".
	if s.TokensReported != 3 {
		t.Errorf("tokens_reported=%d, want 3", s.TokensReported)
	}
	if s.LatencyAvg < 299.9 || s.LatencyAvg > 300.1 {
		t.Errorf("latency_avg=%.2f, want 300", s.LatencyAvg)
	}
	// Sorted latencies are 100,200,300,400,500 -> p50=300, p95=500.
	if s.LatencyP50 < 299.9 || s.LatencyP50 > 300.1 {
		t.Errorf("latency_p50=%.2f, want 300", s.LatencyP50)
	}
	if s.LatencyP95 < 499.9 || s.LatencyP95 > 500.1 {
		t.Errorf("latency_p95=%.2f, want 500", s.LatencyP95)
	}
}

// The window must actually exclude older rows: an aggregate that silently
// ignores its own time range is worse than no aggregate.
func TestOverviewStatsHonoursTheWindow(t *testing.T) {
	st := openTestStore(t)
	ctx := t.Context()

	// One row inside the window, one inserted with an explicitly old timestamp.
	seedRequest(t, st, RequestLog{
		ID: "req_now", Status: StatusOK, Protocol: "chat.completions",
		RequestedModel: "glm-5.3", MappedModel: "glm-5.3", Provider: "workbuddy",
		LatencyMs: intp(100), TotalTokens: intp(10),
	})
	old := time.Now().UTC().Add(-72 * time.Hour)
	if _, err := st.db.ExecContext(ctx, `UPDATE request_logs SET created_at = ? WHERE id = 'req_now'`, formatTime(old)); err != nil {
		t.Fatalf("backdate: %v", err)
	}

	recent, err := st.OverviewStats(ctx, time.Now().UTC().Add(-time.Hour), 24, time.Hour)
	if err != nil {
		t.Fatalf("recent stats: %v", err)
	}
	if recent.Summary.Requests != 0 {
		t.Errorf("a 1h window counted %d requests, want 0 (the row is 72h old)", recent.Summary.Requests)
	}

	wide, err := st.OverviewStats(ctx, time.Now().UTC().Add(-7*24*time.Hour), 24, time.Hour)
	if err != nil {
		t.Fatalf("wide stats: %v", err)
	}
	if wide.Summary.Requests != 1 {
		t.Errorf("a 7d window counted %d requests, want 1", wide.Summary.Requests)
	}
}

// An empty database must produce zeroes and empty arrays, never null: the
// console iterates these and a null would throw.
func TestOverviewStatsOnEmptyDatabase(t *testing.T) {
	st := openTestStore(t)

	stats, err := st.OverviewStats(t.Context(), time.Now().UTC().Add(-time.Hour), 24, time.Hour)
	if err != nil {
		t.Fatalf("overview stats: %v", err)
	}
	if stats.Summary.Requests != 0 || stats.Summary.TotalTokens != 0 {
		t.Errorf("empty summary is not zeroed: %+v", stats.Summary)
	}
	if stats.Series == nil || stats.Models == nil || stats.Provider == nil || stats.Errors == nil {
		t.Errorf("aggregates must be empty slices, not null: series=%v models=%v providers=%v errors=%v",
			stats.Series, stats.Models, stats.Provider, stats.Errors)
	}
	if len(stats.Series) == 0 {
		t.Errorf("the series must always cover the full bucket grid so the chart has an x-axis")
	}
}

// The series must contain every bucket in the range, including empty ones, or
// the chart silently compresses quiet periods and misrepresents the shape.
func TestOverviewStatsSeriesIsContiguous(t *testing.T) {
	st := openTestStore(t)

	seedRequest(t, st, RequestLog{
		ID: "req_s", Status: StatusOK, Protocol: "chat.completions",
		RequestedModel: "glm-5.3", MappedModel: "glm-5.3", Provider: "workbuddy",
		LatencyMs: intp(50), TotalTokens: intp(7),
	})

	const buckets = 12
	stats, err := st.OverviewStats(t.Context(), time.Now().UTC().Add(-time.Hour), buckets, 5*time.Minute)
	if err != nil {
		t.Fatalf("overview stats: %v", err)
	}
	if len(stats.Series) != buckets {
		t.Fatalf("series has %d buckets, want %d", len(stats.Series), buckets)
	}
	// Buckets must be evenly spaced and monotonically increasing.
	for i := 1; i < len(stats.Series); i++ {
		gap := stats.Series[i].Start.Sub(stats.Series[i-1].Start)
		if gap != 5*time.Minute {
			t.Errorf("bucket %d is %s after the previous one, want 5m", i, gap)
		}
		if stats.Series[i].Label == "" {
			t.Errorf("bucket %d has no label", i)
		}
	}
	// The single request must land in exactly one bucket.
	var counted int64
	for _, b := range stats.Series {
		counted += b.Requests
	}
	if counted != 1 {
		t.Errorf("buckets total %d requests, want 1", counted)
	}
}

// Errors must be grouped by classified kind, which is the axis an operator
// reasons about (it matches the scheduler's decision table).
func TestOverviewStatsErrorComposition(t *testing.T) {
	st := openTestStore(t)

	for i := 0; i < 3; i++ {
		seedRequest(t, st, RequestLog{
			ID: "req_er_" + string(rune('a'+i)), Status: StatusError, Protocol: "chat.completions",
			RequestedModel: "glm-5.3", MappedModel: "glm-5.3", Provider: "workbuddy",
			ErrorKind: "quota", ErrorCode: "403", ErrorMessage: "额度不足",
		})
	}
	seedRequest(t, st, RequestLog{
		ID: "req_er_x", Status: StatusError, Protocol: "chat.completions",
		RequestedModel: "glm-5.3", MappedModel: "glm-5.3", Provider: "workbuddy",
		ErrorKind: "rate_limit", ErrorCode: "429",
	})

	stats, err := st.OverviewStats(t.Context(), time.Now().UTC().Add(-time.Hour), 6, 10*time.Minute)
	if err != nil {
		t.Fatalf("overview stats: %v", err)
	}
	if len(stats.Errors) != 2 {
		t.Fatalf("error kinds=%d, want 2: %+v", len(stats.Errors), stats.Errors)
	}
	// Sorted by count desc, so quota (3) leads.
	if stats.Errors[0].Kind != "quota" || stats.Errors[0].Count != 3 {
		t.Errorf("first error row = %+v, want quota x3", stats.Errors[0])
	}
	if got := stats.Errors[0].Share; got < 74.9 || got > 75.1 {
		t.Errorf("quota share=%.2f, want 75", got)
	}
	if stats.Errors[1].Kind != "rate_limit" {
		t.Errorf("second error row = %+v, want rate_limit", stats.Errors[1])
	}
}

// A failure with no classification must be reported as "unknown" rather than
// dropped, or the error card would under-report the failure total.
func TestOverviewStatsUnclassifiedErrorIsReported(t *testing.T) {
	st := openTestStore(t)

	seedRequest(t, st, RequestLog{
		ID: "req_unclassified", Status: StatusError, Protocol: "chat.completions",
		RequestedModel: "glm-5.3", MappedModel: "glm-5.3", Provider: "workbuddy",
	})

	stats, err := st.OverviewStats(t.Context(), time.Now().UTC().Add(-time.Hour), 6, 10*time.Minute)
	if err != nil {
		t.Fatalf("overview stats: %v", err)
	}
	if len(stats.Errors) != 1 || stats.Errors[0].Kind != "unknown" {
		t.Errorf("an unclassified failure must appear as 'unknown': %+v", stats.Errors)
	}
}

// The model ranking must merge per-provider rows and rank by volume.
func TestOverviewStatsModelRanking(t *testing.T) {
	st := openTestStore(t)

	// glm-5.3 served by two providers -> must appear once, ranked first.
	seedRequest(t, st, RequestLog{
		ID: "req_m1", Status: StatusOK, Protocol: "chat.completions",
		RequestedModel: "glm-5.3", MappedModel: "glm-5.3", Provider: "workbuddy",
		LatencyMs: intp(100),
	})
	seedRequest(t, st, RequestLog{
		ID: "req_m2", Status: StatusOK, Protocol: "chat.completions",
		RequestedModel: "glm-5.3", MappedModel: "glm-5.3", Provider: "qoder",
		LatencyMs: intp(300),
	})
	seedRequest(t, st, RequestLog{
		ID: "req_m3", Status: StatusOK, Protocol: "chat.completions",
		RequestedModel: "kimi-k3", MappedModel: "kimi-k3", Provider: "workbuddy",
		LatencyMs: intp(500),
	})

	stats, err := st.OverviewStats(t.Context(), time.Now().UTC().Add(-time.Hour), 6, 10*time.Minute)
	if err != nil {
		t.Fatalf("overview stats: %v", err)
	}
	if len(stats.Models) != 2 {
		t.Fatalf("models=%d, want 2 (per-provider rows merged): %+v", len(stats.Models), stats.Models)
	}
	top := stats.Models[0]
	if top.Model != "glm-5.3" {
		t.Errorf("top model=%q, want glm-5.3 (2 requests vs 1)", top.Model)
	}
	if top.Requests != 2 {
		t.Errorf("top model requests=%d, want 2", top.Requests)
	}
	// Dominant provider breaks the 1-1 tie; both have 1, so it is alphabetical.
	if top.Provider == "" {
		t.Errorf("top model has no provider attributed: %+v", top)
	}
}

// A request that never reached the upstream must still be attributed to the
// model the client ASKED for, since mapped_model stays empty.
func TestOverviewStatsUsesRequestedModelWhenUnmapped(t *testing.T) {
	st := openTestStore(t)

	seedRequest(t, st, RequestLog{
		ID: "req_nomap", Status: StatusError, Protocol: "chat.completions",
		RequestedModel: "glm-5.3", MappedModel: "", Provider: "workbuddy",
		ErrorKind: "unavailable",
	})

	stats, err := st.OverviewStats(t.Context(), time.Now().UTC().Add(-time.Hour), 6, 10*time.Minute)
	if err != nil {
		t.Fatalf("overview stats: %v", err)
	}
	if len(stats.Models) != 1 || stats.Models[0].Model != "glm-5.3" {
		t.Errorf("an unmapped request must fall back to requested_model: %+v", stats.Models)
	}
}

func TestOverviewStatsFilteredAndAllTimeDynamicSpan(t *testing.T) {
	st := openTestStore(t)
	ctx := t.Context()

	seedRequest(t, st, RequestLog{
		ID: "req_old45", Status: StatusOK, Protocol: "messages",
		AccountID: "acc_wb", Provider: "workbuddy",
		RequestedModel: "claude-sonnet-4.5", MappedModel: "claude-sonnet-4.5",
		LatencyMs: intp(400), TTFBMs: intp(120), TotalTokens: intp(80),
	})
	old := time.Now().UTC().Add(-45 * 24 * time.Hour)
	if _, err := st.db.ExecContext(ctx, `UPDATE request_logs SET created_at = ? WHERE id = 'req_old45'`, formatTime(old)); err != nil {
		t.Fatalf("backdate: %v", err)
	}
	seedRequest(t, st, RequestLog{
		ID: "req_recent_wb", Status: StatusOK, Protocol: "messages",
		AccountID: "acc_wb", Provider: "workbuddy",
		RequestedModel: "claude-sonnet-4.5", MappedModel: "claude-sonnet-4.5",
		LatencyMs: intp(300), TTFBMs: intp(90), TotalTokens: intp(40),
	})
	seedRequest(t, st, RequestLog{
		ID: "req_recent_qd", Status: StatusError, Protocol: "messages",
		AccountID: "acc_qd", Provider: "qoder",
		RequestedModel: "claude-sonnet-4.5", MappedModel: "claude-sonnet-4.5",
		ErrorKind: "rate_limit", ErrorCode: "429",
		LatencyMs: intp(200), TTFBMs: intp(180), TotalTokens: intp(10),
	})

	all, err := st.OverviewStatsFiltered(ctx, time.Time{}, 30, 0, StatsFilter{})
	if err != nil {
		t.Fatalf("all-time stats: %v", err)
	}
	if all.Summary.Requests != 3 {
		t.Fatalf("expected 3 total requests across 45d history, got %d", all.Summary.Requests)
	}
	var bucketSum int64
	for _, b := range all.Series {
		bucketSum += b.Requests
	}
	if bucketSum != 3 {
		t.Fatalf("all-time dynamic series sum=%d, want 3 (old request missed)", bucketSum)
	}
	if len(all.ModelAccounts) != 2 {
		t.Fatalf("expected 2 model_accounts cross rows, got %+v", all.ModelAccounts)
	}

	qd, err := st.OverviewStatsFiltered(ctx, time.Time{}, 30, 0, StatsFilter{Provider: "qoder"})
	if err != nil {
		t.Fatalf("filtered stats: %v", err)
	}
	if qd.Summary.Requests != 1 || qd.Summary.Failures != 1 || len(qd.Accounts) != 1 || qd.Accounts[0].AccountID != "acc_qd" {
		t.Fatalf("unexpected qoder filtered stats: %+v", qd)
	}
}

func TestOverviewSummaryCachePrevSummaryAndUTF8Errors(t *testing.T) {
	st := openTestStore(t)
	ctx := t.Context()

	now := time.Now().UTC()
	cached := int64(300)
	sampleIn := int64(500)
	// Previous 1h window row (90 min ago).
	seedRequest(t, st, RequestLog{
		ID: "req_prev_1", Status: StatusOK, Protocol: "chat.completions",
		Provider: "workbuddy", AccountID: "acc_1", RequestedModel: "glm-5.2", MappedModel: "glm-5.2",
		LatencyMs: intp(200), TotalTokens: intp(100), CachedInputTokens: &cached, CacheSampleInputTokens: &sampleIn,
	})
	if _, err := st.db.ExecContext(ctx, `UPDATE request_logs SET created_at = ? WHERE id = 'req_prev_1'`, formatTime(now.Add(-90*time.Minute))); err != nil {
		t.Fatalf("backdate prev: %v", err)
	}

	// Current 1h window: 1 ok with cache + 2 errors (latest error carries long CJK detail & code 503).
	seedRequest(t, st, RequestLog{
		ID: "req_cur_ok", Status: StatusOK, Protocol: "chat.completions",
		Provider: "workbuddy", AccountID: "acc_1", RequestedModel: "glm-5.2", MappedModel: "glm-5.2",
		LatencyMs: intp(100), TotalTokens: intp(400), CachedInputTokens: &cached, CacheSampleInputTokens: &sampleIn,
	})
	seedRequest(t, st, RequestLog{
		ID: "req_cur_err_old", Status: StatusError, Protocol: "chat.completions",
		Provider: "workbuddy", AccountID: "acc_1", RequestedModel: "glm-5.2", MappedModel: "glm-5.2",
		ErrorKind: "unavailable", ErrorCode: "999", ErrorMessage: "旧错误消息", LatencyMs: intp(50),
	})
	if _, err := st.db.ExecContext(ctx, `UPDATE request_logs SET created_at = ? WHERE id = 'req_cur_err_old'`, formatTime(now.Add(-10*time.Minute))); err != nil {
		t.Fatalf("backdate old err: %v", err)
	}
	longCJK := strings.Repeat("中文错误信息边界测试", 25) // 250 runes > 160 limit
	seedRequest(t, st, RequestLog{
		ID: "req_cur_err_new", Status: StatusError, Protocol: "chat.completions",
		Provider: "workbuddy", AccountID: "acc_1", RequestedModel: "glm-5.2", MappedModel: "glm-5.2",
		ErrorKind: "unavailable", ErrorCode: "503", ErrorMessage: longCJK, LatencyMs: intp(60),
	})

	res, err := st.OverviewStatsFiltered(ctx, now.Add(-time.Hour), 12, 5*time.Minute, StatsFilter{})
	if err != nil {
		t.Fatalf("overview stats: %v", err)
	}
	if res.Summary.CachedTokens != 300 || res.Summary.SampleInputTokens != 500 || res.Summary.CacheSamples != 1 {
		t.Fatalf("unexpected summary cache totals: %+v", res.Summary)
	}
	if res.PrevSummary == nil || res.PrevSummary.Requests != 1 || res.PrevSummary.TotalTokens != 100 || res.PrevSummary.CachedTokens != 300 {
		t.Fatalf("unexpected prev_summary: %+v", res.PrevSummary)
	}
	if len(res.Errors) != 1 || res.Errors[0].SampleCode != "503" {
		t.Fatalf("expected paired latest error code 503, got %+v", res.Errors)
	}
	if !utf8.ValidString(res.Errors[0].SampleDetail) || len([]rune(res.Errors[0].SampleDetail)) != 161 {
		t.Fatalf("expected valid UTF-8 160-rune+ellipsis truncation, valid=%v runes=%d", utf8.ValidString(res.Errors[0].SampleDetail), len([]rune(res.Errors[0].SampleDetail)))
	}
	if len(res.ModelAccounts) == 0 || res.ModelAccounts[0].CachedTokens != 300 || res.ModelAccounts[0].SampleInputTokens != 500 || res.ModelAccounts[0].CacheSamples != 1 {
		t.Fatalf("expected ModelAccounts cache telemetry, got %+v", res.ModelAccounts)
	}
}

func TestParseTimeFastMatchesStandardAndExplicitPrevWindow(t *testing.T) {
	samples := []string{
		"2026-12-10T04:20:00Z",
		"2026-12-10T04:20:00.1Z",
		"2026-12-10T04:20:00.123456Z",
		"2024-02-29T23:59:59.987654321Z",
		"2026-12-10T04:20:00+00:00",
	}
	for _, s := range samples {
		if got, want := parseTimeFast(s), parseTime(s); !got.Equal(want) {
			t.Fatalf("parseTimeFast(%q)=%v, want %v", s, got, want)
		}
	}
	if !parseTimeFast("2025-02-29T00:00:00Z").IsZero() {
		t.Fatal("invalid non-leap Feb 29 should return zero time")
	}

	st := openTestStore(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Second)
	todayStart := now.Add(-4 * time.Hour)
	yestStart := todayStart.Add(-24 * time.Hour)

	// Yesterday morning (within yesterday's matching 4h elapsed window): MUST be included.
	seedRequest(t, st, RequestLog{ID: "yest_am", Status: StatusOK, Protocol: "chat.completions", RequestedModel: "glm-5.2", MappedModel: "glm-5.2"})
	// Yesterday evening (outside yesterday's first 4h elapsed window): MUST be excluded.
	seedRequest(t, st, RequestLog{ID: "yest_pm", Status: StatusOK, Protocol: "chat.completions", RequestedModel: "glm-5.2", MappedModel: "glm-5.2"})
	_, _ = st.db.ExecContext(ctx, `UPDATE request_logs SET created_at=? WHERE id='yest_am'`, formatTime(yestStart.Add(2*time.Hour)))
	_, _ = st.db.ExecContext(ctx, `UPDATE request_logs SET created_at=? WHERE id='yest_pm'`, formatTime(yestStart.Add(10*time.Hour)))

	res, err := st.OverviewStatsFilteredWithPrev(ctx, todayStart, 24, 10*time.Minute, StatsFilter{}, yestStart, yestStart.Add(4*time.Hour))
	if err != nil {
		t.Fatalf("OverviewStatsFilteredWithPrev: %v", err)
	}
	if res.PrevSummary == nil || res.PrevSummary.Requests != 1 {
		t.Fatalf("expected yesterday matching 4h window to count 1 request, got %+v", res.PrevSummary)
	}
}

func TestParseTimeFastBytesFailoverArmorAndOverviewSnapshot(t *testing.T) {
	for _, s := range []string{"2026-12-10T04:20:00Z", "2026-12-10T04:20:00.123456Z", "2024-02-29T23:59:59.5Z"} {
		if got, want := parseTimeFastBytes([]byte(s)), parseTime(s); !got.Equal(want) {
			t.Fatalf("parseTimeFastBytes(%q)=%v, want %v", s, got, want)
		}
	}

	st := openTestStore(t)
	ctx := t.Context()
	seedRequest(t, st, RequestLog{
		ID: "snap_wb_ok_failover", Status: StatusOK, Protocol: "chat.completions",
		Provider: "workbuddy", AccountID: "acc_wb", RequestedModel: "glm-5.2", MappedModel: "glm-5.2",
		AttemptCount: 3, ArmorPreset: "glm-default",
	})
	seedRequest(t, st, RequestLog{
		ID: "snap_wb_err_failover", Status: StatusError, Protocol: "chat.completions",
		Provider: "workbuddy", AccountID: "acc_wb", RequestedModel: "glm-5.2", MappedModel: "glm-5.2",
		AttemptCount: 2, ErrorKind: "rate_limit", ErrorCode: "429",
	})
	seedRequest(t, st, RequestLog{
		ID: "snap_qd_ok", Status: StatusOK, Protocol: "chat.completions",
		Provider: "qoder", AccountID: "acc_qd", RequestedModel: "glm-5.2", MappedModel: "glm-5.2",
		AttemptCount: 1,
	})

	snap, err := st.OverviewSnapshot(ctx, time.Now().UTC().Add(-time.Hour), 12, 5*time.Minute, StatsFilter{Provider: "workbuddy"}, time.Time{}, time.Time{}, 5)
	if err != nil {
		t.Fatalf("OverviewSnapshot: %v", err)
	}
	s := snap.Stats.Summary
	if s.Requests != 2 || s.FailoverRequests != 2 || s.FailoverRecovered != 1 || s.ExtraAttempts != 3 || s.ArmorRequests != 1 {
		t.Fatalf("unexpected failover/armor telemetry: %+v", s)
	}
	if len(snap.Recent) != 2 || snap.Recent[0].Provider != "workbuddy" || snap.Recent[1].Provider != "workbuddy" {
		t.Fatalf("expected provider-filtered recent rows in snapshot, got %+v", snap.Recent)
	}
}
