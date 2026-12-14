package store

import (
	"context"
	"errors"
	"testing"
)

func TestRuntimeBatchIsolationAndRollback(t *testing.T) {
	s := openTestStore(t)
	ctx := t.Context()
	for _, id := range []string{"a", "b", "c"} {
		if _, err := s.CreateAccount(ctx, Account{ID: id, Name: id, Region: "cn", Provider: "workbuddy"}); err != nil {
			t.Fatal(err)
		}
	}
	entries := []RuntimeUpdate{{"a", AccountRuntime{LastError: "one"}}, {"b", AccountRuntime{Binding: 1, LastError: "stale"}}, {"deleted", AccountRuntime{LastError: "missing"}}, {"c", AccountRuntime{LastError: "three"}}}
	check := func(id, want string) {
		t.Helper()
		a, err := s.GetAccount(ctx, id)
		if err != nil || a.LastError != want {
			t.Fatalf("%s: %q %v", id, a.LastError, err)
		}
	}
	if err := s.FlushPoolRuntime(ctx, entries); err != nil {
		t.Fatal(err)
	}
	check("a", "one")
	check("b", "")
	check("c", "three")
	if err := s.UpdatePoolRuntime(ctx, "b", entries[1].State); !errors.Is(err, ErrNotFound) {
		t.Fatal("stale single update not reported")
	}
	if _, err := s.db.ExecContext(ctx, `CREATE TRIGGER stop_batch BEFORE UPDATE ON accounts WHEN new.id='c' BEGIN SELECT RAISE(ABORT,'test failure'); END`); err != nil {
		t.Fatal(err)
	}
	entries[0].State.LastError = "should roll back"
	if err := s.FlushPoolRuntime(ctx, entries); err == nil {
		t.Fatal("missing rollback error")
	} else if row, ok := errors.AsType[*RuntimeRowError](err); !ok || row.Index != 3 {
		t.Fatalf("constraint failure not attributed to correct row: %v", err)
	}
	check("a", "one")
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.FlushPoolRuntime(cancelled, entries); err == nil {
		t.Fatal("ignored cancellation")
	}
	check("a", "one")
}
