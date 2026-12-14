package workbuddy

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
)

func (*Client) NeedsRefresh(c provider.Credential) bool {
	return c.Field("refresh_token") != "" && !c.ExpiresAt.IsZero() && time.Until(c.ExpiresAt) < 10*time.Minute
}
func (c *Client) NeedsCheckinRefresh(v provider.Credential) bool { return c.NeedsRefresh(v) }
func (c *Client) NeedsQuotaRefresh(v provider.Credential) bool   { return c.NeedsRefresh(v) }

// AdoptRotation permits one read of a concurrent writer's committed result.
// Never try a historical token, another account, or a credential from disk
// outside the pool. The caller still has to authenticate with the new token.
func AdoptRotation(old, current provider.Credential) bool {
	return old.Provider == Family && current.Provider == Family &&
		old.AccountID != "" && current.AccountID == old.AccountID && current.Region == old.Region &&
		old.Field("uid") != "" && old.Field("uid") == current.Field("uid") &&
		old.Field("enterprise_id") == current.Field("enterprise_id") &&
		old.Field("domain") == current.Field("domain") &&
		current.Field("access_token") != "" && current.Field("access_token") != old.Field("access_token") &&
		current.Field("refresh_token") != "" && current.Field("refresh_token") != old.Field("refresh_token") &&
		(current.ExpiresAt.IsZero() || current.ExpiresAt.After(time.Now()))
}

func RejectedRenewal(err error) bool {
	f, ok := provider.AsFailure(err)
	return ok && (f.Status == http.StatusUnauthorized || f.Code == "12153")
}

// RevokedAndUnusable requires a specific issuer signal and independent
// evidence that the access token can no longer be used.
func RevokedAndUnusable(c provider.Credential, err error, catalogDenied bool, now time.Time) bool {
	f, ok := provider.AsFailure(err)
	return c.Provider == Family && ok && f.Code == "12153" && f.Type == "refresh_revoked" &&
		(f.Status == http.StatusUnauthorized || f.Status == http.StatusOK) &&
		(catalogDenied || (!c.ExpiresAt.IsZero() && !c.ExpiresAt.After(now)))
}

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
	// Nickname edits and expiry normalization must not split one rotation.
	raw, _ := json.Marshal([]string{input.Domain, input.UID, input.EnterpriseID, input.AccessToken, input.RefreshToken})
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
			value := prior.value
			value.Nickname = input.Nickname
			return value.toProvider(v.AccountID), nil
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
	if RejectedRenewal(err) {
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
