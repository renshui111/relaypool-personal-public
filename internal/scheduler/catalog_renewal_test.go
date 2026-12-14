package scheduler

import (
	"context"
	"github.com/relaypool/relaypool/internal/provider"
	"testing"
	"time"
)

type catalogRenewProvider struct {
	*fakeProvider
	seen string
}

type rejectedCatalog struct {
	*fakeProvider
	status  int
	queries int
}

func (p *rejectedCatalog) FetchCatalog(ctx context.Context, c provider.Credential) ([]provider.ModelInfo, error) {
	p.queries++
	if c.Field("access_token") == "refreshed" {
		return []provider.ModelInfo{{NativeModel: "sample"}}, nil
	}
	return nil, &provider.Failure{Status: p.status}
}

func TestCatalogAdoptsAlreadyCommittedRotation(t *testing.T) {
	h := newHarness(t, time.Now(), account("a"))
	p := &rejectedCatalog{fakeProvider: h.provider, status: 401}
	cred := provider.Credential{AccountID: "a", Provider: "workbuddy", Region: "cn", Fields: map[string]string{"uid": "u", "access_token": "old", "refresh_token": "r"}}
	latest := cred
	latest.Fields = map[string]string{"uid": "u", "access_token": "refreshed", "refresh_token": "next"}
	h.creds.byID["a"] = latest
	models, got, err := h.scheduler.RetryRejectedCatalog(t.Context(), p, cred, 0, &provider.Failure{Status: 401})
	_, _, calls := p.counts()
	if err != nil || len(models) != 1 || got.Field("access_token") != "refreshed" || calls != 0 || p.queries != 1 {
		t.Fatal("should use new pair once without renewal", err)
	}
}
func TestCatalogRecoveryOnEarlyRejection(t *testing.T) {
	for _, mode := range []string{"recover", "missing", "denied", "busy", "persist-failure", "disabled", "rate-bound", "new-login"} {
		t.Run(mode, func(t *testing.T) {
			h := newHarness(t, time.Now(), account("a"))
			adapter := &rejectedCatalog{fakeProvider: h.provider, status: 401}
			if mode == "denied" {
				adapter.status = 403
			}
			if mode == "busy" {
				adapter.status = 429
			}
			h.scheduler.registry.Register(adapter)
			h.scheduler.opts.KeepaliveEnabled = mode != "disabled"
			src := &rewardSavingAccounts{fakeAccounts: h.accounts, creds: h.creds, failure: mode == "persist-failure"}
			h.scheduler.accounts = src
			cred := h.creds.byID["a"]
			if mode != "missing" {
				cred.Fields["refresh_token"] = "rt"
			}
			cred.ExpiresAt = time.Now().Add(time.Hour)
			h.creds.byID["a"] = cred
			h.scheduler.refreshCatalogs(t.Context())
			if mode == "rate-bound" || mode == "new-login" {
				if mode == "new-login" {
					cred.Fields["refresh_token"] = "new"
				}
				h.creds.byID["a"] = cred
				h.scheduler.refreshCatalogs(t.Context())
			}
			_, _, calls := h.provider.counts()
			wantRefresh, wantQueries := 0, 1
			switch mode {
			case "recover":
				wantRefresh, wantQueries = 1, 2
			case "rate-bound":
				wantRefresh, wantQueries = 1, 3
			case "new-login":
				wantRefresh, wantQueries = 2, 4
			case "persist-failure":
				wantRefresh = 1
			}
			if calls != wantRefresh || adapter.queries != wantQueries {
				t.Fatalf("refresh=%d queries=%d", calls, adapter.queries)
			}
		})
	}
}

func (p *catalogRenewProvider) NeedsRefresh(c provider.Credential) bool {
	return c.Field("access_token") == "at"
}
func (p *catalogRenewProvider) FetchCatalog(ctx context.Context, c provider.Credential) ([]provider.ModelInfo, error) {
	p.seen = string(c.Raw)
	return p.fakeProvider.FetchCatalog(ctx, c)
}
func TestCatalogRenewal(t *testing.T) {
	for _, mode := range []string{"due", "failed-save", "replaced", "disabled", "fresh", "due-then-catalog"} {
		t.Run(mode, func(t *testing.T) {
			now := time.Now()
			a := account("a")
			a.Provider = "codearts"
			a.CredentialExpiresAt = now.Add(8 * time.Minute)
			if mode == "fresh" {
				a.CredentialExpiresAt = now.Add(time.Hour)
			}
			if mode == "disabled" {
				a.Enabled = false
			}
			h := newHarness(t, now, a)
			h.provider.family = "codearts"
			adapter := &catalogRenewProvider{fakeProvider: h.provider}
			h.scheduler.registry.Register(adapter)
			cred := h.creds.byID["a"]
			cred.Provider = a.Provider
			cred.ExpiresAt = a.CredentialExpiresAt
			h.creds.byID["a"] = cred
			src := &rewardSavingAccounts{fakeAccounts: h.accounts, creds: h.creds, failure: mode == "failed-save", replacement: mode == "replaced"}
			h.scheduler.accounts = src
			if mode == "fresh" || mode == "disabled" || mode == "due-then-catalog" {
				h.scheduler.renewShortTokens(t.Context())
			}
			if mode != "fresh" {
				h.scheduler.refreshCatalogs(t.Context())
			}
			count, _, refreshes := h.provider.counts()
			if mode == "fresh" || mode == "disabled" {
				if count+refreshes != 0 {
					t.Fatal(count, refreshes)
				}
				return
			}
			if refreshes != 1 {
				t.Fatal(refreshes)
			}
			if mode == "failed-save" {
				if count != 0 {
					t.Fatal("used obsolete token")
				}
				return
			}
			want := `{"access_token":"refreshed"}`
			if mode == "replaced" {
				want = `{"access_token":"user-replaced"}`
			}
			if !src.saved || adapter.seen != want {
				t.Fatal(mode, adapter.seen)
			}
		})
	}
}
func TestCatalogDenialExpiresAndFollowsBinding(t *testing.T) {
	h := newHarness(t, time.Now(), account("a"))
	s := h.scheduler
	now := time.Now()
	s.now = func() time.Time { return now }
	s.RecordCatalogStatus("a", 2, &provider.Failure{Status: 401})
	if !s.CatalogDenied("a", 2) || s.CatalogDenied("a", 3) {
		t.Fatal("wrong credential binding")
	}
	s.RecordCatalogStatus("a", 1, nil)
	s.RecordCatalogStatus("a", 1, &provider.Failure{Status: 401})
	if !s.CatalogDenied("a", 2) {
		t.Fatal("stale response cleared current failure")
	}
	now = now.Add(time.Hour)
	if s.CatalogDenied("a", 2) {
		t.Fatal("stale auth result")
	}
	s.RecordCatalogStatus("a", 2, &provider.Failure{Status: 401})
	s.RecordCatalogStatus("a", 2, nil)
	if s.CatalogDenied("a", 2) {
		t.Fatal("recovered")
	}
	s.RecordCatalogStatus("a", 2, &provider.Failure{Status: 401, Code: "workbuddy_issuer_denied"})
	s.RecordCatalogStatus("a", 2, &provider.Failure{Status: 401})
	if s.CatalogRenewalReason("a", 2) != "issuer_denied" || s.CatalogRenewalReason("a", 3) != "" {
		t.Fatal("wrong renewal evidence")
	}
	s.RecordCatalogStatus("a", 2, nil)
	if s.CatalogRenewalReason("a", 2) != "" {
		t.Fatal("stale renewal evidence")
	}
	s.RecordCatalogStatus("a", 2, &provider.Failure{Status: 401, Code: "12153"})
	if s.CatalogRenewalReason("a", 2) != "refresh_12153" {
		t.Fatal("misclassified ambiguous renewal denial")
	}
}

func TestRevokeOnlyWhenBothTokensUnavailable(t *testing.T) {
	now := time.Now()
	h := newHarness(t, now, account("a"))
	cred := h.creds.byID["a"]
	n := 0
	h.scheduler.opts.OnRevoked = func(c provider.Credential, b uint64) {
		if b != 9 || c.AccountID != "a" {
			t.Fatal("wrong binding")
		}
		n++
	}
	for _, f := range []*provider.Failure{
		{Status: 500, Code: "12153", Type: "refresh_revoked"},
		{Status: 401}, {Status: 403}, {Status: 429}, {Status: 500}, {Status: 401, Code: "12153"}, {Status: 401, Code: "12153", Type: "token_format"},
	} {
		h.scheduler.noteRevocation(cred, 9, f, true)
	}
	revoked := &provider.Failure{Status: 401, Code: "12153", Type: "refresh_revoked"}
	h.scheduler.noteRevocation(cred, 9, revoked, false)
	cred.ExpiresAt = now.Add(time.Minute)
	h.scheduler.noteRevocation(cred, 9, revoked, false)
	if n != 0 {
		t.Fatal("premature revocation")
	}
	h.scheduler.noteRevocation(cred, 9, revoked, true)
	cred.ExpiresAt = now.Add(-time.Minute)
	h.scheduler.noteRevocation(cred, 9, revoked, false)
	cred.Provider = "other"
	h.scheduler.noteRevocation(cred, 9, revoked, true)
	if n != 2 {
		t.Fatal("unexpected total", n)
	}
}
