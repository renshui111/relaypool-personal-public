package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"time"
)

// 刷新结果仅能替换本次读取的旧凭证；事务内比较明文，写回仍使用随机密文。
func (s *Store) ReplaceCredentialIfUnchanged(ctx context.Context, previous []byte, c Credential) (bool, error) {
	// The issuer may already have invalidated the old refresh token. Only
	// finish this bounded local compare-and-swap after a client disconnect.
	if c.Format == "workbuddy-oauth-v1" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var stored []byte
	if err := tx.QueryRowContext(ctx, "SELECT payload FROM account_credentials WHERE account_id=?", c.AccountID).Scan(&stored); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	plain, err := s.decryptCredential(c.AccountID, stored)
	if err != nil {
		return false, err
	}
	if !bytes.Equal(plain, previous) {
		return false, nil
	}
	payload, err := s.encryptCredential(c.AccountID, c.Payload)
	if err != nil {
		return false, err
	}
	stamp := now()
	if _, err := tx.ExecContext(ctx, "UPDATE account_credentials SET payload=?,format=?,updated_at=?,revoked=0 WHERE account_id=?", payload, c.Format, stamp, c.AccountID); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE credential_metadata SET expires_at=?,updated_at=? WHERE account_id=?", formatTime(c.ExpiresAt), stamp, c.AccountID); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// MarkCredentialRevoked only affects the exact stored version that was rejected.
// It never disables the account or changes the credential and its update time.
func (s *Store) MarkCredentialRevoked(ctx context.Context, id string, previous []byte, binding uint64) (bool, error) {
	if len(previous) == 0 {
		return false, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var stored []byte
	err = tx.QueryRowContext(ctx, `SELECT c.payload FROM account_credentials c JOIN accounts a ON a.id=c.account_id
WHERE c.account_id=? AND c.revoked=0 AND a.provider='workbuddy'
AND coalesce(json_extract(nullif(a.pool_runtime,''),'$.binding'),0)=?`, id, binding).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	plain, err := s.decryptCredential(id, stored)
	if err != nil || !bytes.Equal(previous, plain) {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE account_credentials SET revoked=1 WHERE account_id=?", id); err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}
