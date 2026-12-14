package store

import (
	"database/sql"
	"testing"
)

// Build an actual v22 schema without editing the global migration list.
func TestRequestDiagnosticsUpgrade(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if _, err = db.ExecContext(ctx, `CREATE TABLE schema_migrations(filename TEXT PRIMARY KEY,checksum TEXT NOT NULL,applied_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for _, m := range migrations {
		if m.filename == "023_request_diagnostics.sql" {
			break
		}
		if err := s.applyMigration(ctx, m, checksumOf(m.sql)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.StartRequest(ctx, RequestLog{ID: "legacy", RequestedModel: "before", Status: StatusOK}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := s.migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := s.ListRequests(ctx, RequestLogFilter{})
	if err != nil || len(rows) != 1 || rows[0].ReplyState != "" || rows[0].RouteTrace != "" || rows[0].RequestedModel != "before" {
		t.Fatalf("legacy log lost or misclassified: %+v %v", rows, err)
	}
}
