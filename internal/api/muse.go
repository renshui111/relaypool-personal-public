package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/provider/muse"
)

// Only an interactive login may create a local browser profile reference.
func decodeImportedCredential(p provider.Provider, raw []byte) (provider.Credential, error) {
	cred, err := p.DecodeCredential(raw)
	if cred.Field("muse_mode") != "" || cred.Field("muse_profile") != "" {
		return provider.Credential{}, errors.New("内置 Muse 账号请使用浏览器授权")
	}
	return cred, err
}

// A network retry after a successful login should still see the committed
// account, including when an existing account was reauthorized.
func (s *Server) replyCompletedMuseLogin(w http.ResponseWriter, ctx context.Context, id string) bool {
	target, ok := s.completedLoginAccount(id)
	if !ok {
		return false
	}
	a, err := s.store.GetAccount(ctx, target)
	if err != nil || (a.Provider != "muse-code" && a.Provider != "muse-app") || !a.Enabled || !a.HasCredential || a.AuthType != "oauth" {
		return false
	}
	writeJSON(w, 200, map[string]any{"status": loginDone, "account": s.buildAccountView(a)})
	return true
}

// Call only after the replacement/deletion transaction has committed.
func (s *Server) museProfileCleanup(ctx context.Context, id string) func() {
	noop := func() {}
	item, ok := s.pool.ByID(id)
	if !ok || item.Provider != "muse-app" {
		return noop
	}
	// Routed clients share this profile owner. Cleanup must also work for a damaged proxy binding.
	p, _ := s.registry.Lookup("muse-app")
	c, ok := p.(*muse.Client)
	if !ok {
		return noop
	}
	old, err := s.store.GetCredential(ctx, id)
	if err != nil {
		return noop
	}
	cred, err := c.DecodeCredential(old.Payload)
	if err != nil || cred.Field("muse_profile") == "" {
		return noop
	}
	return func() { c.Forget(cred.Field("muse_profile")) }
}
