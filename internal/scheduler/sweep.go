package scheduler

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
)

// All automatic catalog and renewal sweeps share the same limit. Never
// reserve a worker slot for a family already doing network I/O.
const sweepLimit = 4

type sweepGate struct {
	ready *sync.Cond
	busy  map[string]bool
}

func newSweepGate() sweepGate {
	return sweepGate{ready: sync.NewCond(&sync.Mutex{}), busy: make(map[string]bool)}
}

type familyQueue struct {
	family   string
	accounts []AccountRef
}

// Rotate after each account so a large provider cannot monopolize a slot.
// The gate protects both the local queues and the cross-sweep reservations.
// No credential or network work runs under its lock.
func (s *Scheduler) runSweep(ctx context.Context, eligible func(AccountRef) bool, run func(context.Context, AccountRef)) {
	var queues []*familyQueue
	byFamily := make(map[string]*familyQueue)
	for _, a := range s.jobAccounts(ctx) {
		if ctx.Err() != nil {
			return
		}
		if !a.Enabled || (eligible != nil && !eligible(a)) {
			continue
		}
		q := byFamily[a.Provider]
		if q == nil {
			q = &familyQueue{family: a.Provider}
			byFamily[a.Provider] = q
			queues = append(queues, q)
		}
		q.accounts = append(q.accounts, a)
	}
	if len(queues) == 0 {
		return
	}
	gate := &s.gate
	stop := context.AfterFunc(ctx, func() {
		gate.ready.L.Lock()
		gate.ready.Broadcast()
		gate.ready.L.Unlock()
	})
	defer stop()
	next := func() (AccountRef, bool) {
		gate.ready.L.Lock()
		defer gate.ready.L.Unlock()
		for ctx.Err() == nil && len(queues) > 0 {
			if len(gate.busy) < sweepLimit {
				for i, q := range queues {
					if gate.busy[q.family] {
						continue
					}
					gate.busy[q.family] = true
					a := q.accounts[0]
					q.accounts = q.accounts[1:]
					queues = append(queues[:i], queues[i+1:]...)
					if len(q.accounts) > 0 {
						queues = append(queues, q)
					}
					return a, true
				}
			}
			gate.ready.Wait()
		}
		return AccountRef{}, false
	}
	var wg sync.WaitGroup
	for range min(sweepLimit, len(queues)) {
		wg.Go(func() {
			for {
				a, ok := next()
				if !ok {
					return
				}
				if ctx.Err() == nil && (s.opts.Current == nil || s.opts.Current(a)) {
					run(ctx, a)
				}
				gate.ready.L.Lock()
				delete(gate.busy, a.Provider)
				gate.ready.Broadcast()
				gate.ready.L.Unlock()
			}
		})
	}
	wg.Wait()
}

func (s *Scheduler) jobAccounts(ctx context.Context) []AccountRef {
	if ctx.Err() != nil {
		return nil
	}
	if src, ok := s.accounts.(interface {
		SchedulableAccountsContext(context.Context) []AccountRef
	}); ok {
		return src.SchedulableAccountsContext(ctx)
	}
	return s.accounts.SchedulableAccounts()
}

// Keep the scheduler's read-only semantics even when the request-time
// credential source also implements automatic renewal.
func (s *Scheduler) readCredential(ctx context.Context, id string) (provider.Credential, error) {
	if err := ctx.Err(); err != nil {
		return provider.Credential{}, err
	}
	if src, ok := s.creds.(interface {
		ReadCredential(context.Context, string) (provider.Credential, error)
	}); ok {
		return src.ReadCredential(ctx, id)
	}
	return s.creds.CredentialFor(id)
}

// Session checks are independent of model availability and credential
// revocation. Do not mark a browser account unusable on network failure.
type sessionCheck struct {
	binding uint64
	at      time.Time
	state   string
}

func (s *Scheduler) recordSessionCheck(a AccountRef, err error) {
	if s.opts.Current != nil && !s.opts.Current(a) {
		return
	}
	state := "ready"
	if errors.Is(err, provider.ErrNotReady) {
		state = "not_ready"
	} else if err != nil {
		state = "error"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessionChecks == nil {
		s.sessionChecks = make(map[string]sessionCheck)
	}
	now := s.now()
	if _, exists := s.sessionChecks[a.ID]; !exists && len(s.sessionChecks) >= 2048 {
		for id, v := range s.sessionChecks {
			if now.Sub(v.at) >= 25*time.Hour {
				delete(s.sessionChecks, id)
			}
		}
		if len(s.sessionChecks) >= 2048 {
			return
		}
	}
	s.sessionChecks[a.ID] = sessionCheck{a.Binding, now, state}
}

func (s *Scheduler) LastSessionCheck(id string, binding uint64) (string, time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	v, ok := s.sessionChecks[id]
	if !ok || v.binding != binding || now.Sub(v.at) >= 25*time.Hour {
		return "", time.Time{}
	}
	return v.state, v.at
}
