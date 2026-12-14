package api

import (
	"context"
	"fmt"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/provider/workbuddy"
	"github.com/relaypool/relaypool/internal/store"
)

// credentialLoadTimeout bounds a credential read. It is short because the load
// happens on the request path and the read is a single indexed row lookup.
const credentialLoadTimeout = 3 * time.Second

// credentialSource adapts the store to the executor's CredentialSource.
//
// The decode step deliberately goes through the ADAPTER rather than parsing the
// blob here: each provider owns its own credential schema, and the store must
// be able to round-trip a blob it does not understand. Centralizing the parse
// in the gateway would mean every new channel required a gateway change.
type credentialSource struct {
	store       *store.Store
	registry    *provider.Registry
	OnRefreshed func(string)
	OnRevoked   func(provider.Credential, uint64)
}

func (s *Server) requestCredentials() credentialSource {
	return credentialSource{store: s.store, registry: s.registry, OnRefreshed: s.pool.ResetCredentialHealth, OnRevoked: s.recordCredentialRevocation}
}

// CredentialFor loads and decodes an account's credential.
func (c credentialSource) CredentialFor(accountID string) (provider.Credential, error) {
	// 定时保活自行刷新，读取时不再刷新一次，避免同一令牌连续轮换。
	return c.ReadCredential(context.Background(), accountID)
}

func (c credentialSource) ReadCredential(ctx context.Context, accountID string) (provider.Credential, error) {
	return c.loadCredential(ctx, accountID, false)
}

// 请求中的刷新继承客户端取消信号，不让断开的请求继续等待上游。
func (c credentialSource) CredentialForContext(parent context.Context, accountID string) (provider.Credential, error) {
	return c.loadCredential(parent, accountID, true)
}

func (c credentialSource) loadCredential(parent context.Context, accountID string, refresh bool) (provider.Credential, error) {
	return c.loadCredentialWithPolicy(parent, accountID, refresh, false)
}

func (c credentialSource) loadCredentialWithPolicy(parent context.Context, accountID string, refresh, quota bool) (provider.Credential, error) {
	if c.store == nil {
		return provider.Credential{}, errString("no credential store configured")
	}
	// The pool holds no credential data, so a short timeout here cannot stall
	// scheduling; the read is a single indexed row lookup.
	ctx, cancel := context.WithTimeout(parent, credentialLoadTimeout)
	defer cancel()

	// 账号路由字段随凭证一次读取，不在每个请求里反序列化完整健康历史。
	record, err := c.store.GetCredential(ctx, accountID)
	if err != nil {
		return provider.Credential{}, err
	}
	if record.Revoked {
		return provider.Credential{}, fmt.Errorf("%w: 当前凭证已撤销，请重新授权", provider.ErrNotReady)
	}
	if binding, ok := parent.Value(verificationBindingKey{}).(uint64); ok {
		account, err := c.store.GetAccount(ctx, accountID)
		if err != nil || account.Runtime.Binding != binding {
			return provider.Credential{}, fmt.Errorf("验证期间凭证已更换")
		}
	}
	adapter, err := c.registry.LookupForAccount(record.Provider, accountID)
	if err != nil {
		return provider.Credential{}, err
	}
	cred, err := adapter.DecodeCredential(record.Payload)
	if err != nil {
		return provider.Credential{}, err
	}
	cred, err = normalizeLoadedCredential(record, cred)
	if err != nil {
		return provider.Credential{}, err
	}
	needsRefresh := false
	if policy, ok := adapter.(provider.RefreshPolicy); ok {
		needsRefresh = policy.NeedsRefresh(cred)
	}
	if quota {
		policy, ok := adapter.(provider.QuotaRefreshPolicy)
		needsRefresh = ok && policy.NeedsQuotaRefresh(cred)
	}
	if refresh && needsRefresh {
		refreshCtx, stop := context.WithTimeout(parent, 30*time.Second)
		defer stop()
		// Refresh may reuse its input buffer; compare the original persisted
		// bytes, not memory the adapter was allowed to modify.
		previous := append([]byte(nil), record.Payload...)
		var binding uint64
		checkRevocation := c.OnRevoked != nil && cred.Provider == workbuddy.Family && !cred.ExpiresAt.IsZero() && !cred.ExpiresAt.After(time.Now())
		if checkRevocation {
			account, e := c.store.GetAccount(refreshCtx, accountID)
			if e != nil || !account.CredentialUpdatedAt.Equal(record.UpdatedAt) {
				return provider.Credential{}, fmt.Errorf("凭证读取失败或已更换，请重试")
			}
			binding = account.Runtime.Binding
		}
		updated, err := adapter.Refresh(refreshCtx, cred)
		if err != nil {
			if cred.Provider == workbuddy.Family && workbuddy.RejectedRenewal(err) && refreshCtx.Err() == nil {
				// Reload once with renewal disabled, including the binding check.
				if latest, e := c.loadCredential(refreshCtx, accountID, false); e == nil && workbuddy.AdoptRotation(cred, latest) {
					return latest, nil
				}
				if checkRevocation && workbuddy.RevokedAndUnusable(cred, err, false, time.Now()) {
					cred.Raw = previous
					c.OnRevoked(cred, binding)
				}
			}
			return provider.Credential{}, err
		}
		if len(updated.Raw) == 0 {
			return provider.Credential{}, fmt.Errorf("续期结果为空，未更新凭证")
		}
		updatedRecord := record
		updatedRecord.Payload = updated.Raw
		updated, err = normalizeLoadedCredential(updatedRecord, updated)
		if err != nil {
			return provider.Credential{}, err
		}
		saved, err := c.store.ReplaceCredentialIfUnchanged(refreshCtx, previous, store.Credential{AccountID: accountID, Format: record.Format, Payload: updated.Raw, ExpiresAt: updated.ExpiresAt})
		if err != nil {
			return provider.Credential{}, err
		}
		if saved {
			if c.OnRefreshed != nil {
				c.OnRefreshed(accountID)
			}
			return updated, nil
		}
		// 用户在刷新过程中替换了凭证，使用数据库里的新值，禁止覆盖。
		latest, err := c.store.GetCredential(refreshCtx, accountID)
		if err != nil {
			return provider.Credential{}, err
		}
		if binding, ok := parent.Value(verificationBindingKey{}).(uint64); ok {
			account, e := c.store.GetAccount(refreshCtx, accountID)
			if e != nil || account.Runtime.Binding != binding {
				return provider.Credential{}, fmt.Errorf("验证期间凭证已更换")
			}
		}
		if latest.Revoked || latest.Provider != record.Provider || latest.Region != record.Region {
			return provider.Credential{}, fmt.Errorf("账号渠道或地区已变化，请重新发起请求")
		}
		cred, err = adapter.DecodeCredential(latest.Payload)
		if err != nil {
			return provider.Credential{}, err
		}
		return normalizeLoadedCredential(latest, cred)
	}
	return cred, nil
}

// Apply the same identity checks after initial decode, refresh, and a reload
// caused by concurrent credential replacement. Adapters need not fill Raw or
// AccountID, but a conflicting provider or region must never be accepted.
func normalizeLoadedCredential(record store.Credential, cred provider.Credential) (provider.Credential, error) {
	if cred.Provider != "" && cred.Provider != record.Provider {
		return provider.Credential{}, fmt.Errorf("凭证渠道与账号配置不一致")
	}
	if cred.Region != "" && string(cred.Region) != record.Region {
		return provider.Credential{}, fmt.Errorf("凭证地区与账号配置不一致")
	}
	cred.AccountID = record.AccountID
	cred.Provider = record.Provider
	cred.Raw = record.Payload
	return cred, nil
}
