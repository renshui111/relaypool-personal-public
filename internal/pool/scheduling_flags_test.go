package pool

import (
	"fmt"
	"testing"
	"time"
)

func TestRevokedAccountFallbackAndRevision(t *testing.T) {
	p := New(StrategyRoundRobin)
	for _, id := range []string{"a", "b"} {
		p.Upsert(Item{ID: id, Enabled: true, Binding: 2, Provider: "workbuddy", AutoCheckin: true})
	}
	original, _ := p.ByID("a")
	p.ResetCredentialHealth("a")
	if p.MarkCredentialRevoked("a", 2, original.CredentialRevision, original.RuntimeEpoch) {
		t.Fatal("revoked a new revision")
	}
	current, _ := p.ByID("a")
	if !p.MarkCredentialRevoked("a", 2, current.CredentialRevision, current.RuntimeEpoch) {
		t.Fatal("not revoked")
	}
	p.Upsert(current)
	p.MarkAttemptOK(current, "sample")
	q := RouteQuery{PreferAccount: "a"}
	if pick := p.PickRoute(q); !pick.OK || pick.Item.ID != "b" {
		t.Fatal("sticky session did not fail over")
	}
	if flags := p.SchedulingFlags(); len(flags) != 2 || flags[0].Enabled || !flags[1].Enabled {
		t.Fatal("bad flags")
	}
	if diag := p.Diagnose(q); len(diag) != 2 || diag[0].Reason != "credential_revoked" {
		t.Fatal("missing diagnostic", diag)
	}
	p.Remove("a")
	p.Upsert(current)
	if p.MarkCredentialRevoked("a", 2, current.CredentialRevision, current.RuntimeEpoch) {
		t.Fatal("revoked recreated account")
	}
}

func BenchmarkSchedulerSnapshot(b *testing.B) {
	p := New(StrategyRoundRobin)
	for i := range 500 {
		it := Item{ID: fmt.Sprintf("a-%04d", i), Enabled: true, Models: make([]string, 40), ProvenModels: make([]string, 12), ModelDownUntil: map[string]time.Time{"sample": time.Now()}}
		p.Upsert(it)
	}
	b.Run("full", func(b *testing.B) {
		for b.Loop() {
			_ = p.Items()
		}
	})
	b.Run("flags", func(b *testing.B) {
		for b.Loop() {
			_ = p.SchedulingFlags()
		}
	})
}
