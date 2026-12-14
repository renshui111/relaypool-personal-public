package pool

import (
	"fmt"
	"testing"
	"time"
)

func TestHealthWriteOnlyOnChange(t *testing.T) {
	p := New(StrategyRoundRobin)
	p.Upsert(item("a"))
	var seen []Item
	p.SetObserver(func(i Item) { seen = append(seen, i) })
	p.MarkOK("a", "model")
	before, _ := p.ByID("a")
	for range 100 {
		p.MarkOK("a", "model")
	}
	current, _ := p.ByID("a")
	if len(seen) != 1 || current.StateVersion != before.StateVersion+100 {
		t.Fatalf("writes=%d version=%d", len(seen), current.StateVersion)
	}
	p.MarkClassified("a", Classified{Kind: KindRateLimit, Model: "model", Cooldown: time.Minute}, 3)
	p.MarkAttemptOK(before, "model")
	current, _ = p.ByID("a")
	if len(seen) != 2 || current.ModelDownUntil["model"].IsZero() {
		t.Fatal("late success cleared a newer cooldown")
	}
	p.MarkOK("a", "model")
	p.MarkOK("a", "second")
	if len(seen) != 4 || len(seen[2].ModelDownUntil) != 0 || len(seen[3].ProvenModels) != 2 {
		t.Fatal("missed recovery or newly proven model")
	}
}

func BenchmarkHealthRepeatedOK(b *testing.B) {
	p := New(StrategyRoundRobin)
	a := item("a")
	a.Models = make([]string, 1024)
	for i := range a.Models {
		a.Models[i] = fmt.Sprintf("model-%d", i)
	}
	p.Upsert(a)
	p.SetObserver(func(Item) {})
	p.MarkOK("a", "model-1000")
	b.ReportAllocs()
	for b.Loop() {
		p.MarkOK("a", "model-1000")
	}
}
