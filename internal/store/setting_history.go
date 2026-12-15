package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

const SettingHistoryLimit = 10

var (
	ErrSettingChanged  = errors.New("store: setting changed since last read")
	ErrSnapshotInvalid = errors.New("store: invalid setting snapshot")
)

// SettingRevision intentionally excludes the snapshot, which can contain private text.
type SettingRevision struct {
	Seq     int64  `json:"revision"`
	SavedAt string `json:"saved_at"`
	Action  string `json:"action"`
	Digest  string `json:"snapshot_sha256"`
}

// SetSettingWithHistory checks the exact database value under the SQLite writer
// lock. The public export format of the previous state need not equal that value.
func (s *Store) SetSettingWithHistory(ctx context.Context, key, expectedHash, value, snapshot, action string) error {
	return s.SaveSettingRevision(ctx, key, expectedHash, value, snapshot, action, SettingActor{})
}

func (s *Store) SaveSettingRevision(ctx context.Context, key, expectedHash, value, snapshot, action string, actor SettingActor) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var old, hash string
	err = tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, key).Scan(&old)
	if err == nil {
		hash = checksumOf(old)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if hash != expectedHash {
		return ErrSettingChanged
	}
	if hash != "" && old == value {
		return nil
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	digest := checksumOf(snapshot)
	sealed, err := s.encryptSecret("history:"+key+":"+digest, snapshot)
	if err != nil {
		return err
	}
	var seq int64
	if err = tx.QueryRowContext(ctx, `INSERT INTO setting_history(setting_key,saved_at,action,digest,snapshot)
		VALUES(?,?,?,?,?) RETURNING seq`, key, now, action, digest, sealed).Scan(&seq); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO settings(key,value,updated_at) VALUES(?,?,?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`, key, value, now); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM setting_history WHERE setting_key=? AND seq IN
		(SELECT seq FROM setting_history WHERE setting_key=? ORDER BY seq DESC LIMIT -1 OFFSET ?)`, key, key, SettingHistoryLimit); err != nil {
		return err
	}
	after := checksumOf(value)
	if _, err = tx.ExecContext(ctx, `INSERT INTO setting_audit(seq,setting_key,saved_at,action,actor_id,request_id,restored_from,before_digest,after_digest)
   VALUES(?,?,?,?,?,?,?,?,?)`, seq, key, now, action, actor.ID, actor.RequestID, actor.RestoredFrom, hash, after); err != nil {
		return err
	}
	// RETURNING alone does not reflect AFTER triggers. Verify both final rows
	// inside the transaction so even a silently ignored write is rolled back.
	var verified bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM setting_history h JOIN settings s ON s.key=h.setting_key
		JOIN setting_audit a ON a.seq=h.seq AND a.setting_key=h.setting_key AND a.action=h.action AND a.saved_at=h.saved_at
		WHERE a.actor_id=? AND a.request_id=? AND a.restored_from=? AND a.before_digest=? AND a.after_digest=?
		AND h.seq=? AND h.setting_key=? AND h.saved_at=? AND h.action=? AND h.digest=?
		AND h.snapshot=? AND s.value=? AND s.updated_at=h.saved_at
	) AND (SELECT count(*) FROM setting_history WHERE setting_key=?) <= ?`,
		actor.ID, actor.RequestID, actor.RestoredFrom, hash, after, seq, key, now, action, digest, sealed, value, key, SettingHistoryLimit).Scan(&verified)
	if err != nil {
		return err
	}
	if !verified {
		return errors.New("store: setting or snapshot did not match after write")
	}
	return tx.Commit()
}

func (s *Store) SettingHistory(ctx context.Context, key string) ([]SettingRevision, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT seq,saved_at,action,digest FROM setting_history
		WHERE setting_key=? ORDER BY seq DESC LIMIT ?`, key, SettingHistoryLimit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := []SettingRevision{}
	for rows.Next() {
		var entry SettingRevision
		if err := rows.Scan(&entry.Seq, &entry.SavedAt, &entry.Action, &entry.Digest); err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

func (s *Store) SettingSnapshot(ctx context.Context, key string, seq int64) (string, error) {
	var digest, sealed string
	err := s.db.QueryRowContext(ctx, `SELECT digest,snapshot FROM setting_history WHERE setting_key=? AND seq=?`, key, seq).Scan(&digest, &sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	text, err := s.decryptSecret("history:"+key+":"+digest, sealed)
	if err != nil || checksumOf(text) != digest {
		return "", ErrSnapshotInvalid
	}
	return text, nil
}
