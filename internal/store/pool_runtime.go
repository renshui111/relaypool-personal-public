package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	sqlite3 "modernc.org/sqlite/lib"
)

// AccountRuntime 只包含健康状态，绝不保存凭证或运行中的并发计数。
type AccountRuntime struct {
	Binding        uint64               `json:"binding,omitempty"`
	DownUntil      time.Time            `json:"-"`
	LastError      string               `json:"-"`
	LastKind       string               `json:"-"`
	BackoffLevel   int                  `json:"backoff_level,omitempty"`
	GroupDownUntil time.Time            `json:"group_cooldown,omitempty"`
	ModelDownUntil map[string]time.Time `json:"model_cooldowns,omitempty"`
	ModelBackoff   map[string]int       `json:"model_backoff,omitempty"`
	ModelLastKind  map[string]string    `json:"model_last_kind,omitempty"`
	ProvenModels   []string             `json:"proven_models,omitempty"`
}

func validQuotaScope(scope string) bool {
	return scope == "shared" || scope == "account" || scope == "model"
}

const runtimeUpdateSQL = `UPDATE accounts SET cooldown_until=?, last_error=?, last_error_kind=?, status=?, pool_runtime=?, updated_at=? WHERE id=? AND coalesce(json_extract(nullif(pool_runtime,''),'$.binding'),0)=?`

// RuntimeUpdate is a version-guarded snapshot, never a credential write.
type RuntimeUpdate struct {
	ID    string
	State AccountRuntime
}

func (update RuntimeUpdate) args() ([]any, error) {
	state := update.State
	raw, err := json.Marshal(state)
	if err != nil {
		return nil, fmt.Errorf("编码号池状态：%w", err)
	}
	status := "ready"
	at := time.Now()
	if state.DownUntil.After(at) || state.GroupDownUntil.After(at) {
		status = "cooldown"
	}
	return []any{formatTime(state.DownUntil), state.LastError, state.LastKind, status, string(raw), now(), update.ID, state.Binding}, nil
}

func (s *Store) UpdatePoolRuntime(ctx context.Context, id string, state AccountRuntime) error {
	args, err := (RuntimeUpdate{id, state}).args()
	if err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx, runtimeUpdateSQL, args...)
	if err != nil {
		return fmt.Errorf("保存账号 %s 的号池状态：%w", id, err)
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return fmt.Errorf("账号 %s：%w", id, ErrNotFound)
	}
	return nil
}

// RuntimeRowError identifies a deterministic, row-specific failure in a
// rolled-back batch. Busy, cancellation and transaction errors stay batch-wide.
type RuntimeRowError struct {
	Index int
	Err   error
}

func (e *RuntimeRowError) Error() string { return e.Err.Error() }
func (e *RuntimeRowError) Unwrap() error { return e.Err }

// FlushPoolRuntime commits one bounded batch. Deletions and replaced credentials
// match zero rows by design, so they cannot roll back other accounts' updates.
func (s *Store) FlushPoolRuntime(ctx context.Context, updates []RuntimeUpdate) error {
	if len(updates) == 0 {
		return nil
	}
	if len(updates) == 1 {
		err := s.UpdatePoolRuntime(ctx, updates[0].ID, updates[0].State)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		return err
	}
	// Serialize outside the transaction so readers wait only for SQL work.
	args := make([][]any, len(updates))
	for i, u := range updates {
		values, err := u.args()
		if err != nil {
			return &RuntimeRowError{Index: i, Err: err}
		}
		args[i] = values
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, runtimeUpdateSQL)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for i, values := range args {
		if _, err := stmt.ExecContext(ctx, values...); err != nil {
			var dbErr interface{ Code() int }
			if errors.As(err, &dbErr) && dbErr.Code()&0xff == sqlite3.SQLITE_CONSTRAINT {
				return &RuntimeRowError{Index: i, Err: err}
			}
			return err
		}
	}
	return tx.Commit()
}
