package scheduler

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
)

type sweepProbe struct {
	*fakeProvider
	run func(context.Context, string)
}

func (p *sweepProbe) FetchCatalog(ctx context.Context, c provider.Credential) ([]provider.ModelInfo, error) {
	p.run(ctx, c.AccountID)
	return nil, ctx.Err()
}
func (p *sweepProbe) Refresh(ctx context.Context, c provider.Credential) (provider.Credential, error) {
	p.run(ctx, c.AccountID)
	return c, ctx.Err()
}

func sweepFixture(families, size int, run func(context.Context, string)) *Scheduler {
	r := provider.NewRegistry()
	a := newFakeAccounts()
	creds := newFakeCreds()
	for i := 0; i < families; i++ {
		p := &sweepProbe{newFakeProvider(), run}
		p.family = fmt.Sprintf("p%d", i)
		r.Register(p)
		for j := 0; j < size; j++ {
			id := fmt.Sprintf("%s-%d", p.family, j)
			a.accounts = append(a.accounts, AccountRef{ID: id, Provider: p.family, Enabled: true})
			creds.byID[id] = provider.Credential{Provider: p.family, AccountID: id, Raw: []byte("test")}
		}
	}
	return New(r, a, creds, Options{})
}

func TestSweepSlowChannelDoesNotBlockPeers(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan string, 16)
	release := make(chan struct{})
	s := sweepFixture(6, 2, func(ctx context.Context, id string) {
		started <- id
		select {
		case <-release:
		case <-ctx.Done():
		}
	})
	done := make(chan struct{})
	go func() { defer close(done); s.refreshCatalogs(ctx) }()
	first := map[string]bool{}
	for range 4 {
		select {
		case id := <-started:
			if id[3:] != "0" || first[id] {
				t.Fatalf("out of order or duplicate %s", id)
			}
			first[id] = true
		case <-time.After(time.Second):
			t.Fatalf("only started %v while blocked", first)
		}
	}
	select {
	case id := <-started:
		t.Fatalf("exceeded worker bound: %s", id)
	case <-time.After(30 * time.Millisecond):
	}
	close(release)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("queue did not drain")
	}
	if len(started) != 8 {
		t.Fatalf("missing jobs: %d", len(started))
	}
}

func TestSweepSerializesCatalogAndKeepaliveAndCancelsQueue(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan string, 10)
	s := sweepFixture(1, 4, func(ctx context.Context, id string) { started <- id; <-ctx.Done() })
	done := make(chan struct{}, 2)
	go func() { s.refreshCatalogs(ctx); done <- struct{}{} }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("no catalog")
	}
	go func() { s.runKeepalive(ctx); done <- struct{}{} }()
	select {
	case id := <-started:
		t.Errorf("overlapping upstream job: %s", id)
	case <-time.After(50 * time.Millisecond):
	}
	cancel()
	for range 2 {
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("cancellation did not stop queue")
		}
	}
	if len(started) != 0 {
		t.Fatal("started queued work after cancellation")
	}
}

func BenchmarkCatalogSweepEightProviders(b *testing.B) {
	s := sweepFixture(8, 4, func(context.Context, string) { time.Sleep(2 * time.Millisecond) })
	b.ResetTimer()
	for b.Loop() {
		s.refreshCatalogs(b.Context())
	}
}

func TestSweepRechecksQueuedAccountAndPreservesOrder(t *testing.T) {
	var order []string
	current := true
	s := sweepFixture(1, 3, func(_ context.Context, id string) { order = append(order, id); current = false })
	s.opts.Current = func(a AccountRef) bool { return current || a.ID != "p0-1" }
	s.refreshCatalogs(t.Context())
	if fmt.Sprint(order) != "[p0-0 p0-2]" {
		t.Fatalf("disabled or unordered: %v", order)
	}
}
