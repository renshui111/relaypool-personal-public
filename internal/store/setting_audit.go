package store

import (
	"context"
	"database/sql"
	"errors"
)

type SettingActor struct {
	ID           string `json:"actor_id"`
	RequestID    string `json:"request_id"`
	RestoredFrom int64  `json:"restored_from,omitempty"`
}

// Audit events intentionally outlive snapshot retention. No values, names of
// presets, bearer tokens or request bodies are recorded.
type SettingEvent struct {
	SettingActor
	Seq     int64  `json:"revision"`
	SavedAt string `json:"saved_at"`
	Action  string `json:"action"`
	Before  string `json:"before_sha256"`
	After   string `json:"after_sha256"`
}

func (s *Store) SettingAudit(ctx context.Context, key string, before int64, limit int) ([]SettingEvent, error) {
	if limit < 1 || limit > 100 || before < 0 {
		return nil, errors.New("invalid audit pagination")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT seq,saved_at,action,actor_id,request_id,restored_from,before_digest,after_digest
 FROM setting_audit WHERE setting_key=? AND (?=0 OR seq<?) ORDER BY seq DESC LIMIT ?`, key, before, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []SettingEvent{}
	for rows.Next() {
		var e SettingEvent
		if err := rows.Scan(&e.Seq, &e.SavedAt, &e.Action, &e.ID, &e.RequestID, &e.RestoredFrom, &e.Before, &e.After); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, rows.Err()
}

// VerifiedSetting reads the value and the last recorded digest at the same
// instant. Settings predating the audit migration have no digest to compare.
func (s *Store) VerifiedSetting(ctx context.Context, key string) (string, error) {
	var value, digest sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT (SELECT value FROM settings WHERE key=?),
 (SELECT after_digest FROM setting_audit WHERE setting_key=? ORDER BY seq DESC LIMIT 1)`, key, key).Scan(&value, &digest)
	if err != nil {
		return "", err
	}
	if digest.Valid && (!value.Valid || checksumOf(value.String) != digest.String) {
		return "", ErrSnapshotInvalid
	}
	if !value.Valid {
		return "", ErrSettingNotFound
	}
	return value.String, nil
}

// Read the small audit head first, not a potentially multi-MiB setting every
// tick. On a miss, match the value and current audit head in one SQL snapshot.
func (s *Store) NewerSetting(ctx context.Context, key, known string) (string, string, error) {
	var digest, raw string
	err := s.db.QueryRowContext(ctx, `SELECT after_digest FROM setting_audit WHERE setting_key=? ORDER BY seq DESC LIMIT 1`, key).Scan(&digest)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && digest == known) {
		return "", known, nil
	}
	if err != nil {
		return "", known, err
	}
	err = s.db.QueryRowContext(ctx, `SELECT a.after_digest,s.value FROM setting_audit a JOIN settings s ON a.setting_key=s.key
 WHERE a.setting_key=? ORDER BY a.seq DESC LIMIT 1`, key).Scan(&digest, &raw)
	if err != nil {
		return "", known, err
	}
	if checksumOf(raw) != digest {
		return "", known, ErrSnapshotInvalid
	}
	return raw, digest, nil
}
