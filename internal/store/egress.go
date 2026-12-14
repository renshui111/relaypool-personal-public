package store

import (
	"context"
	"errors"
	"strings"
)

// The account ID is authenticated with the ciphertext. A broken entry is
// returned as a blocked route, never silently treated as an unbound account.
type AccountEgress struct {
	ID, Provider string
	ProxyURL     string `json:"-"`
}

func (s *Store) ListAccountEgress(ctx context.Context) ([]AccountEgress, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT a.id,a.provider,e.proxy_secret FROM account_egress e JOIN accounts a ON a.id=e.account_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []AccountEgress
	for rows.Next() {
		var entry AccountEgress
		var sealed string
		if err := rows.Scan(&entry.ID, &entry.Provider, &sealed); err != nil {
			return nil, err
		}
		if strings.HasPrefix(sealed, secretPrefix) {
			if raw, err := s.decryptSecret("egress:"+entry.ID, sealed); err == nil {
				entry.ProxyURL = raw
			}
		}
		result = append(result, entry)
	}
	return result, rows.Err()
}

func (s *Store) SetAccountEgress(ctx context.Context, id, raw string) error {
	if raw == "" {
		_, err := s.db.ExecContext(ctx, "DELETE FROM account_egress WHERE account_id=?", id)
		return err
	}
	if !s.CredentialsEncrypted() {
		return errors.New("账号出口需要启用凭证加密")
	}
	sealed, err := s.encryptSecret("egress:"+id, raw)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO account_egress(account_id,proxy_secret) VALUES(?,?)
 ON CONFLICT(account_id) DO UPDATE SET proxy_secret=excluded.proxy_secret`, id, sealed)
	return err
}
