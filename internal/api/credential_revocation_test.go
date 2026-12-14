package api

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/relaypool/relaypool/internal/pool"
	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/provider/workbuddy"
	"github.com/relaypool/relaypool/internal/store"
)

type revokedAdapter struct {
	*stubProvider
	catalog, refresh int
}

func (a *revokedAdapter) NeedsRefresh(c provider.Credential) bool {
	return workbuddy.New(workbuddy.Config{}).NeedsRefresh(c)
}

func TestExpiredCredentialRejectedOnceOnRequest(t *testing.T) {
	s := newTestServerNoAdapter(t)
	seedCredential(t, s.store, "expired", "workbuddy")
	adapter := &revokedAdapter{stubProvider: &stubProvider{family: "workbuddy"}}
	s.registry.Register(adapter)
	raw := []byte(`{"access_token":"a","refresh_token":"r","uid":"u","expires_at":1}`)
	if err := s.store.ReplaceCredential(t.Context(), store.Credential{AccountID: "expired", Payload: raw, Format: workbuddy.CredentialFormat}); err != nil {
		t.Fatal(err)
	}
	s.reloadAccounts()
	for range 2 {
		if _, err := s.requestCredentials().CredentialForContext(t.Context(), "expired"); err == nil {
			t.Fatal("revoked credential admitted")
		}
	}
	item, _ := s.pool.ByID("expired")
	if adapter.refresh != 1 || !item.CredentialRevoked {
		t.Fatal("repeated renewal after confirmed revocation", adapter.refresh)
	}
}

func (a *revokedAdapter) DecodeCredential(raw []byte) (provider.Credential, error) {
	return workbuddy.New(workbuddy.Config{}).DecodeCredential(raw)
}
func (a *revokedAdapter) FetchCatalog(context.Context, provider.Credential) ([]provider.ModelInfo, error) {
	a.catalog++
	return nil, &provider.Failure{Status: 401}
}
func (a *revokedAdapter) Refresh(context.Context, provider.Credential) (provider.Credential, error) {
	a.refresh++
	return provider.Credential{}, &provider.Failure{Status: 401, Code: "12153", Type: "refresh_revoked"}
}

func TestRevocationStopsSchedulingUntilBrowserReauthorization(t *testing.T) {
	s := newTestServerNoAdapter(t)
	ctx := t.Context()
	const id = "acc_test"
	seedCredential(t, s.store, id, "workbuddy")
	adapter := &revokedAdapter{stubProvider: &stubProvider{family: "workbuddy"}}
	s.registry.Register(adapter)
	old := []byte(`{"access_token":"old","refresh_token":"r","uid":"user","domain":"www.codebuddy.cn"}`)
	if err := s.store.ReplaceCredential(ctx, store.Credential{AccountID: id, Payload: old, Format: workbuddy.CredentialFormat, AuthType: "oauth"}); err != nil {
		t.Fatal(err)
	}
	s.reloadAccounts()
	before, err := s.store.GetAccount(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		callComplete(t, s, "GET", "/admin/accounts/"+id+"/inspect/catalog", "")
	}
	if adapter.catalog != 1 || adapter.refresh != 1 {
		t.Fatalf("repeated requests: %d %d", adapter.catalog, adapter.refresh)
	}
	a, err := s.store.GetAccount(ctx, id)
	if err != nil || !a.CredentialRevoked || !a.Enabled || !a.HasCredential || !a.CredentialUpdatedAt.Equal(before.CredentialUpdatedAt) {
		t.Fatal("credential flag changed account or payload metadata", err)
	}
	for _, path := range []string{"/admin/accounts", "/admin/accounts/" + id + "/inspect/verification"} {
		r := callComplete(t, s, "GET", path, "")
		if !strings.Contains(r.Body.String(), "credential_revoked") {
			t.Fatal("revocation missing from " + path)
		}
	}
	s.pool.ClearCooldown(id, "")
	s.pool.MarkOK(id, "sample")
	if s.pool.Acquire(id) || s.pool.AcquireTarget(id, "sample", true).OK || s.pool.PickRoute(pool.RouteQuery{}).OK {
		t.Fatal("revoked credential still routable")
	}
	jobs, err := s.store.ListJobAccounts(ctx)
	if err != nil || len(jobs) != 0 {
		t.Fatal("refresh or check-in still scheduled", err)
	}
	// Recreate the pool from persistent storage and complete an in-place login.
	s.pool.Remove(id)
	s.reloadAccounts()
	if s.pool.Acquire(id) {
		t.Fatal("reloaded revoked account admitted")
	}
	req := httptest.NewRequest("POST", "/", nil)
	fresh, err := s.saveWorkBuddyLogin(req, pendingLogin{account: a}, workbuddy.Credential{AccessToken: "fresh", RefreshToken: "new", UID: "user", Domain: "www.codebuddy.cn"})
	if err != nil || fresh.CredentialRevoked || fresh.Runtime.Binding == a.Runtime.Binding {
		t.Fatal("new login not restored", err)
	}
	s.recordCredentialRevocation(provider.Credential{Provider: "workbuddy", AccountID: id, Raw: old}, a.Runtime.Binding)
	s.pool.MergeModelsForBinding(id, a.Runtime.Binding, []string{"stale"})
	item, ok := s.pool.ByID(id)
	if !ok || item.CredentialRevoked || len(item.Models) != 0 || !s.pool.Acquire(id) {
		t.Fatal("old response disrupted fresh login")
	}
	s.pool.Release(id)
	jobs, err = s.store.ListJobAccounts(ctx)
	if err != nil || len(jobs) != 1 || jobs[0].Binding != fresh.Runtime.Binding {
		t.Fatal("new credential not scheduled", err)
	}
}
