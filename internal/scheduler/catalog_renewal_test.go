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
