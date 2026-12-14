package api

import (
	"context"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/relaypool/relaypool/internal/config"
	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/store"
)

type quotaDecodeProbe struct {
	*inspectionProvider
	decoded atomic.Int32
}

func (p *quotaDecodeProbe) DecodeCredential(raw []byte) (provider.Credential, error) {
	p.decoded.Add(1)
	return p.stubProvider.DecodeCredential(raw)
}

func TestQuotaConcurrentDecodeAndCache(t *testing.T) {
	_, s := newTestServer(t, newStubProvider())
	p := &quotaDecodeProbe{inspectionProvider: &inspectionProvider{stubProvider: newStubProvider()}}
	s.registry.Register(p)
	a, err := s.store.GetAccount(t.Context(), "acc_test")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			if got := s.inspectAccountQuota(t.Context(), a, true); got.State != "ok" {
				t.Error(got.State)
			}
		})
	}
	wg.Wait()
	if p.decoded.Load() != 1 || p.calls.Load() != 1 {
		t.Fatalf("decoded %d times for %d requests", p.decoded.Load(), p.calls.Load())
	}
}

func TestQuotaCancelledLeaderDoesNotPoisonNextRequest(t *testing.T) {
	_, s := newTestServer(t, newStubProvider())
	a, err := s.store.GetAccount(t.Context(), "acc_test")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := &inspectionProvider{stubProvider: newStubProvider()}
	p.quota = func(ctx context.Context, _ provider.Credential) (provider.QuotaSnapshot, error) {
		if p.calls.Add(1) == 1 {
			cancel()
			return provider.QuotaSnapshot{}, ctx.Err()
		}
		return provider.QuotaSnapshot{State: "ok"}, nil
	}
	s.registry.Register(p)
	s.inspectAccountQuota(ctx, a, false)
	if got := s.inspectAccountQuota(t.Context(), a, false); got.State != "ok" || p.calls.Load() != 2 {
		t.Fatalf("after cancellation state=%s calls=%d", got.State, p.calls.Load())
	}
}

func TestQuotaReplacedInFlightStaysOutOfOverview(t *testing.T) {
	_, s := newTestServer(t, newStubProvider())
	a, err := s.store.GetAccount(t.Context(), "acc_test")
	if err != nil {
		t.Fatal(err)
	}
	p := &inspectionProvider{stubProvider: newStubProvider()}
	p.quota = func(ctx context.Context, _ provider.Credential) (provider.QuotaSnapshot, error) {
		if err := s.store.UpsertCredential(ctx, store.Credential{AccountID: a.ID, Format: "test", Payload: []byte("replacement")}); err != nil {
			t.Fatal(err)
		}
		return provider.QuotaSnapshot{State: "ok"}, nil
	}
	s.registry.Register(p)
	if got := s.inspectAccountQuota(t.Context(), a, false); got.State != "unknown" {
		t.Error(got.State)
	}
	if s.cachedAccountQuota(a) != nil {
		t.Fatal("old balance published before checking latest credential")
	}
}

func BenchmarkQuotaCacheHit(b *testing.B) {
	st, err := store.Open(b.Context(), filepath.Join(b.TempDir(), "bench.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer st.Close()
	a := accountFixture("bench")
	if _, err = st.CreateAccount(b.Context(), a); err != nil {
		b.Fatal(err)
	}
	if err = st.UpsertCredential(b.Context(), store.Credential{AccountID: a.ID, Format: "test", Payload: []byte("test")}); err != nil {
		b.Fatal(err)
	}
	s := New(Options{Config: config.Default(), Store: st, APIKey: "rp_test"})
	defer s.Close()
	s.pool.Upsert(poolItem(a.ID, a.Provider))
	s.registry.Register(&inspectionProvider{stubProvider: newStubProvider()})
	a, err = st.GetAccount(b.Context(), a.ID)
	if err != nil {
		b.Fatal(err)
	}
	if got := s.inspectAccountQuota(b.Context(), a, false); got.State != "ok" {
		b.Fatal(got.State)
	}
	s.quotaCache[a.ID].expires = time.Now().Add(time.Hour)
	b.ReportAllocs()
	for b.Loop() {
		if got := s.inspectAccountQuota(b.Context(), a, false); got.State != "ok" {
			b.Fatal(got.State)
		}
	}
}

func TestQuotaRotationReusesVerifiedBalanceForPendingBatch(t *testing.T) {
	_, s := newTestServer(t, newStubProvider())
	if err := s.store.UpsertCredential(t.Context(), store.Credential{AccountID: "acc_test", Format: "test", Payload: []byte(`{"access_token":"old","expired":"yes"}`)}); err != nil {
		t.Fatal(err)
	}
	a, err := s.store.GetAccount(t.Context(), "acc_test")
	if err != nil {
		t.Fatal(err)
	}
	p := &quotaRenewProvider{reloadProvider: &reloadProvider{stubProvider: newStubProvider()}}
	p.refresh = func(context.Context, provider.Credential) (provider.Credential, error) {
		return provider.Credential{Raw: []byte(`{"access_token":"new"}`), Fields: map[string]string{"access_token": "new"}}, nil
	}
	s.registry.Register(p)
	if got := s.inspectAccountQuota(t.Context(), a, false); got.State != "ok" || p.calls != 1 || p.seen != "new" {
		t.Fatal("did not load new token")
	}
	p.seen = ""
	if got := s.inspectAccountQuota(t.Context(), a, false); got.State != "ok" || p.seen != "" || p.calls != 1 {
		t.Fatal("queued account duplicated upstream call after rotation")
	}
	current, err := s.store.GetAccount(t.Context(), a.ID)
	if err != nil || s.cachedAccountQuota(current) == nil {
		t.Fatal("new credential has no quota")
	}
	current.Runtime.Binding++
	if s.cachedAccountQuota(current) != nil {
		t.Fatal("quota visible to a different binding")
	}
}

func TestQuotaSourceDeadlineCapsCache(t *testing.T) {
	_, s := newTestServer(t, newStubProvider())
	a, err := s.store.GetAccount(t.Context(), "acc_test")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Minute).UTC()
	expires := time.Now().Add(3 * time.Second)
	p := &inspectionProvider{stubProvider: newStubProvider()}
	p.quota = func(context.Context, provider.Credential) (provider.QuotaSnapshot, error) {
		return provider.QuotaSnapshot{State: "ok", CheckedAt: at, ValidUntil: expires}, nil
	}
	s.registry.Register(p)
	result := s.inspectAccountQuota(t.Context(), a, false)
	if !result.CheckedAt.Equal(at) {
		t.Fatal("source time overwritten")
	}
	s.inspectionMu.Lock()
	defer s.inspectionMu.Unlock()
	e := s.quotaCache[a.ID]
	if e == nil || !e.expires.Equal(expires) || e.validFor(a, expires) {
		t.Fatal("cache outlived measurement")
	}
}
