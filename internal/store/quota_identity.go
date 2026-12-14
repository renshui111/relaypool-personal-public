package store

import (
	"context"
	"crypto/sha256"
	"time"
)

// QuotaIdentity verifies the route, binding and credential in one read.
// Keep decrypted bytes local and out of both the cache and display data.
func (s *Store) QuotaIdentity(ctx context.Context, a Account) ([32]byte, time.Time, error) {
	var payload []byte
	var stamp string
	err := s.db.QueryRowContext(ctx, `SELECT c.payload,c.updated_at
 FROM account_credentials c JOIN accounts a ON a.id=c.account_id
 WHERE c.account_id=? AND c.revoked=0 AND a.provider=? AND a.provider_region=?
 AND coalesce(json_extract(nullif(a.pool_runtime,''),'$.binding'),0)=?`,
		a.ID, a.Provider, a.Region, a.Runtime.Binding).Scan(&payload, &stamp)
	if err != nil {
		return [32]byte{}, time.Time{}, err
	}
	plain, err := s.decryptCredential(a.ID, payload)
	if err != nil {
		return [32]byte{}, time.Time{}, err
	}
	return sha256.Sum256(plain), parseTime(stamp), nil
}
