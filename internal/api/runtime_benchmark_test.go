package api

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/relaypool/relaypool/internal/pool"
	"github.com/relaypool/relaypool/internal/store"
)

func BenchmarkRuntimeBurst(b *testing.B) {
	st, err := store.Open(b.Context(), filepath.Join(b.TempDir(), "runtime.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer st.Close()
	w := newStateWriter(st)
	items := make([]pool.Item, 64)
	for i := range items {
		id := fmt.Sprintf("runtime-%d", i)
		if _, err := st.CreateAccount(b.Context(), accountFixture(id)); err != nil {
			b.Fatal(err)
		}
		items[i] = pool.Item{ID: id, LastKind: "rate_limit", ProvenModels: []string{"model-1"}}
	}
	b.ReportAllocs()
	for b.Loop() {
		for i := range items {
			items[i].BackoffLevel++
			w.observe(items[i])
		}
		w.flush(b.Context())
		if len(w.pending) != 0 {
			b.Fatal("incomplete batch")
		}
	}
	a, err := st.GetAccount(b.Context(), items[0].ID)
	if err != nil || a.Runtime.BackoffLevel != items[0].BackoffLevel {
		b.Fatal("snapshot mismatch")
	}
}
