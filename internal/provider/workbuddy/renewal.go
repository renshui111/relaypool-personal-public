package workbuddy

import (
	"context"
	"crypto/sha256"
	"net/http"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
)

func (*Client) NeedsRefresh(c provider.Credential) bool {
	return c.Field("refresh_token") != "" && !c.ExpiresAt.IsZero() && time.Until(c.ExpiresAt) < 10*time.Minute
}
func (c *Client) NeedsCheckinRefresh(v provider.Credential) bool { return c.NeedsRefresh(v) }
func (c *Client) NeedsQuotaRefresh(v provider.Credential) bool   { return c.NeedsRefresh(v) }

type renewal struct {
	done  chan struct{}
	value Credential
	err   error
	until time.Time
}

// A single rotating refresh token may be observed concurrently by billing,
// catalog and inference requests. A rejected pair also needs a cooldown:
// otherwise each near-expiry check and incoming request resubmits it.
func (c *Client) Refresh(ctx context.Context, v provider.Credential) (provider.Credential, error) {
	if ctx.Err() != nil {
		return provider.Credential{}, ctx.Err()
	}
	input, err := c.decodeCredential(v)
	if err != nil {
		return provider.Credential{}, err
	}
	if input.RefreshToken == "" {
		return provider.Credential{}, provider.ErrUnsupported
	}
	raw, err := input.Encode()
	if err != nil {
		return provider.Credential{}, err
	}
	key := sha256.Sum256(raw)
	c.renewMu.Lock()
	if c.renewals == nil {
		c.renewals = make(map[[32]byte]*renewal)
	}
	now := time.Now()
	var victim [32]byte
	var earliest time.Time
	for k, r := range c.renewals {
		if r.until.IsZero() {
			continue
		}
		if !now.Before(r.until) {
			delete(c.renewals, k)
			continue
		}
		if earliest.IsZero() || r.until.Before(earliest) {
			victim, earliest = k, r.until
		}
	}
	if prior := c.renewals[key]; prior != nil {
		c.renewMu.Unlock()
		select {
		case <-ctx.Done():
			return provider.Credential{}, ctx.Err()
		case <-prior.done:
			if prior.err != nil {
				return provider.Credential{}, prior.err
			}
			return prior.value.toProvider(v.AccountID), nil
		}
	}
	if len(c.renewals) >= 256 && !earliest.IsZero() {
		delete(c.renewals, victim)
	}
	r := &renewal{done: make(chan struct{})}
	c.renewals[key] = r
	c.renewMu.Unlock()
	result, err := c.refreshToken(ctx, v)
	if err == nil {
		r.value, err = c.decodeCredential(result)
	}
	c.renewMu.Lock()
	r.err = err
	if f, ok := provider.AsFailure(err); ok && (f.Status == http.StatusUnauthorized || f.Code == "12153") {
		r.until = time.Now().Add(time.Hour)
	} else if err != nil {
		delete(c.renewals, key)
	} else {
		r.until = time.Now().Add(2 * time.Minute)
	}
	close(r.done)
	c.renewMu.Unlock()
	return result, err
}
