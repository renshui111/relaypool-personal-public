package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"
)

type VideoJob struct {
	AccountID, KeyID, Model, UpstreamID, Operation string
	Binding                                        uint64
}

func (s *Store) SaveVideoJob(ctx context.Context, j VideoJob) (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	id := "video_" + hex.EncodeToString(raw)
	now := time.Now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "DELETE FROM video_jobs WHERE expires_at<=?", now.Unix()); err != nil {
		return "", err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO video_jobs(id,api_key_id,account_id,binding,model,upstream_id,expires_at,operation)
 SELECT ?,?,id,?,?,?,?,? FROM accounts WHERE id=? AND coalesce(json_extract(nullif(pool_runtime,''),'$.binding'),0)=?`, id, j.KeyID, j.Binding, j.Model, j.UpstreamID, now.Add(24*time.Hour).Unix(), j.Operation, j.AccountID, j.Binding)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return "", ErrNotFound
	}
	return id, tx.Commit()
}

func (s *Store) VideoJob(ctx context.Context, id, keyID string) (VideoJob, error) {
	var j VideoJob
	err := s.db.QueryRowContext(ctx, `SELECT account_id,api_key_id,binding,model,upstream_id,operation FROM video_jobs WHERE id=? AND api_key_id=? AND expires_at>?`, id, keyID, time.Now().Unix()).Scan(&j.AccountID, &j.KeyID, &j.Binding, &j.Model, &j.UpstreamID, &j.Operation)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return j, err
}
