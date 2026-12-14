package api

import (
	"context"
	"crypto/sha256"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/store"
)

const quotaCacheLimit = 2048

type quotaCacheEntry struct {
	family, region   string
	binding          uint64
	initial, updated time.Time
	fingerprint      [32]byte
	value            provider.QuotaSnapshot
	expires          time.Time
	done             chan struct{}
}

func (e *quotaCacheEntry) validFor(a store.Account, now time.Time) bool {
	return e != nil && e.done == nil && e.expires.After(now) && a.HasCredential && !a.CredentialRevoked &&
		e.family == a.Provider && e.region == a.Region && e.binding == a.Runtime.Binding &&
		!e.updated.IsZero()
}

func (s *Server) cachedAccountQuota(a store.Account) *provider.QuotaSnapshot {
	s.inspectionMu.Lock()
	defer s.inspectionMu.Unlock()
	e := s.quotaCache[a.ID]
	if !e.validFor(a, time.Now()) || !e.updated.Equal(a.CredentialUpdatedAt) {
		return nil
	}
	v := e.value
	return &v
}

func quotaChanged() provider.QuotaSnapshot {
	return provider.QuotaSnapshot{State: "unknown", Message: "账号凭证已变化，请重新查询额度"}
}

func quotaCancelled() provider.QuotaSnapshot {
	return provider.QuotaSnapshot{State: "error", Message: "额度查询已取消"}
}

// Reserve the account before decoding or renewing. Only the leader can
// publish. Waiters retry a cancelled flight with their own deadlines.
func (s *Server) queryQuota(ctx context.Context, a store.Account, force bool) provider.QuotaSnapshot {
	for ctx.Err() == nil {
		s.inspectionMu.Lock()
		e := s.quotaCache[a.ID]
		if e != nil && e.done != nil {
			done := e.done
			s.inspectionMu.Unlock()
			select {
			case <-done:
				// Share a failed read/renewal only among callers already
				// waiting on that identity. A later request can retry.
				if e.expires.IsZero() && e.value.State == "error" && e.initial.Equal(a.CredentialUpdatedAt) &&
					e.family == a.Provider && e.region == a.Region && e.binding == a.Runtime.Binding {
					return e.value
				}
				continue
			case <-ctx.Done():
				return quotaCancelled()
			}
		}
		now := time.Now()
		// A renewal by the leader changes updated_at. Followers from the
		// same initial snapshot can still use the validated new balance.
		if e.validFor(a, now) && (e.updated.Equal(a.CredentialUpdatedAt) || e.initial.Equal(a.CredentialUpdatedAt)) &&
			(!force || now.Sub(e.value.CheckedAt) < 5*time.Second) {
			s.inspectionMu.Unlock()
			// A batch may have waited for a worker since ListAccounts. Check
			// the actual credential even if the snapshot's timestamp still matches.
			sum, stamp, err := s.store.QuotaIdentity(ctx, a)
			s.inspectionMu.Lock()
			current := s.quotaCache[a.ID] == e
			s.inspectionMu.Unlock()
			if ctx.Err() != nil {
				return quotaCancelled()
			}
			if !current || err != nil || sum != e.fingerprint || !stamp.Equal(e.updated) {
				return quotaChanged()
			}
			return e.value
		}
		if s.quotaCache == nil {
			s.quotaCache = make(map[string]*quotaCacheEntry)
		}
		if e == nil && len(s.quotaCache) >= quotaCacheLimit {
			for id, other := range s.quotaCache {
				if other.done == nil {
					delete(s.quotaCache, id)
					break
				}
			}
			if len(s.quotaCache) >= quotaCacheLimit {
				s.inspectionMu.Unlock()
				return provider.QuotaSnapshot{State: "error", Message: "额度查询较多，请稍后刷新"}
			}
		}
		e = &quotaCacheEntry{family: a.Provider, region: a.Region, binding: a.Runtime.Binding, initial: a.CredentialUpdatedAt, done: make(chan struct{})}
		s.quotaCache[a.ID] = e
		s.inspectionMu.Unlock()
		return s.fillQuota(ctx, a, e)
	}
	return quotaCancelled()
}

func (s *Server) fillQuota(ctx context.Context, a store.Account, e *quotaCacheEntry) (result provider.QuotaSnapshot) {
	// Always wake waiters, including after cancellation or an adapter panic.
	// Cancellation and identity changes never populate the negative cache.
	publish := false
	defer func() {
		s.inspectionMu.Lock()
		defer s.inspectionMu.Unlock()
		if s.quotaCache[a.ID] != e {
			result = quotaChanged()
		} else if !publish || ctx.Err() != nil {
			delete(s.quotaCache, a.ID)
			if ctx.Err() != nil {
				result = quotaCancelled()
			} else {
				e.value = result
			}
		} else {
			ttl := time.Minute
			if result.State != "ok" {
				ttl = 15 * time.Second
			}
			e.value = result
			e.expires = time.Now().Add(ttl)
			if !result.ValidUntil.IsZero() && result.ValidUntil.Before(e.expires) {
				e.expires = result.ValidUntil
			}
		}
		close(e.done)
		e.done = nil
	}()
	ctx = context.WithValue(ctx, verificationBindingKey{}, a.Runtime.Binding)
	source := credentialSource{store: s.store, registry: s.registry, OnRevoked: s.recordCredentialRevocation}
	cred, err := source.loadCredentialWithPolicy(ctx, a.ID, true, true)
	if err != nil {
		if a.AuthType == "api_key" {
			return provider.QuotaSnapshot{State: "error", Message: "无法读取 API 凭证，请核对密钥和地区后重新导入"}
		}
		return provider.QuotaSnapshot{State: "error", Message: "无法读取或续期积分登录态，请检查网络，持续失败时请重新进行浏览器授权"}
	}
	if cred.Provider != a.Provider || (cred.Region != "" && string(cred.Region) != a.Region) {
		return quotaChanged()
	}
	adapter, _ := s.registry.LookupForAccount(a.Provider, a.ID)
	quota, ok := adapter.(provider.QuotaProvider)
	if !ok {
		return provider.QuotaSnapshot{State: "error", Message: "账号出口不可用"}
	}
	expected := sha256.Sum256(cred.Raw)
	value, err := quota.FetchQuota(ctx, cred)
	if ctx.Err() != nil {
		return quotaCancelled()
	}
	if err != nil {
		value = provider.QuotaSnapshot{State: "error", Message: inspectionProblem(err, "额度")}
	}
	if value.ValidUntil.IsZero() || value.CheckedAt.IsZero() {
		value.CheckedAt = time.Now().UTC()
	}
	sum, stamp, err := s.store.QuotaIdentity(ctx, a)
	if err != nil || sum != expected {
		return quotaChanged()
	}
	e.fingerprint, e.updated = sum, stamp
	publish = true
	return value
}
