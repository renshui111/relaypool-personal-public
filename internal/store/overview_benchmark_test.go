package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func BenchmarkOverview30K(b *testing.B) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(b.TempDir(), "benchmark.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer st.Close()
	since := time.Now().UTC().Truncate(time.Hour).Add(-24 * time.Hour)
	_, err = st.db.ExecContext(ctx, `WITH RECURSIVE n(i) AS (VALUES(0) UNION ALL SELECT i+1 FROM n WHERE i<29999)
 INSERT INTO request_logs(id,created_at,status,account_id,provider,mapped_model,latency_ms,total_tokens)
 SELECT printf('req%d',i),strftime('%Y-%m-%dT%H:%M:%S',?,printf('+%d seconds',i+1))||'.123456Z',
 CASE WHEN i%10=0 THEN 'error' ELSE 'ok' END,printf('account%d',i%8),'fixture',printf('model%d',i%5),
 (i*7919)%10000,100 FROM n`, formatTime(since))
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		result, err := st.OverviewStats(ctx, since, 24, time.Hour)
		if err != nil || result.Summary.Requests != 30000 {
			b.Fatalf("incorrect overview: %v", err)
		}
	}
}
