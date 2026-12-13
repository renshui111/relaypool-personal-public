package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type VerificationPlan struct {
	Stream    bool   `json:"stream"`
	AccountID string `json:"-"`
	Binding   uint64 `json:"-"`
	Model     string `json:"model"`
	Interval  int    `json:"interval_minutes"`
	NextRun   int64  `json:"next_run"`
}
type Verification struct {
	Capability string `json:"capability"`
	Stream     bool   `json:"stream"`
	TestedAt   int64  `json:"tested_at"`
	Source     string `json:"source"`
	Model      string `json:"model"`
	Status     string `json:"status"`
	Kind       string `json:"kind,omitempty"`
	Latency    int64  `json:"latency_ms"`
	Recovered  bool   `json:"recovered"`
	Current    bool   `json:"current"`
}

func (s *Store) SetVerificationPlan(ctx context.Context, id string, plan *VerificationPlan) error {
	if plan == nil {
		_, err := s.db.ExecContext(ctx, "DELETE FROM verification_plans WHERE account_id=?", id)
		return err
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO verification_plans(account_id,model,interval_minutes,next_run,binding,stream)
 SELECT id,?,?,?,?,? FROM accounts WHERE id=? AND coalesce(json_extract(nullif(pool_runtime,''),'$.binding'),0)=?
 ON CONFLICT(account_id) DO UPDATE SET model=excluded.model,interval_minutes=excluded.interval_minutes,next_run=excluded.next_run,binding=excluded.binding,stream=excluded.stream`, plan.Model, plan.Interval, plan.NextRun, plan.Binding, plan.Stream, id, plan.Binding)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) VerificationDetails(ctx context.Context, id string, binding uint64) (*VerificationPlan, []Verification, error) {
	plan := &VerificationPlan{}
	err := s.db.QueryRowContext(ctx, "SELECT model,interval_minutes,next_run,binding,stream FROM verification_plans WHERE account_id=? AND binding=?", id, binding).Scan(&plan.Model, &plan.Interval, &plan.NextRun, &plan.Binding, &plan.Stream)
	if errors.Is(err, sql.ErrNoRows) {
		plan = nil
	} else if err != nil {
		return nil, nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT capability,tested_at,source,model,status,kind,latency_ms,recovered,stream,binding=? FROM verification_history WHERE account_id=? ORDER BY seq DESC LIMIT 50`, binding, id)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	history := []Verification{}
	for rows.Next() {
		var v Verification
		if err := rows.Scan(&v.Capability, &v.TestedAt, &v.Source, &v.Model, &v.Status, &v.Kind, &v.Latency, &v.Recovered, &v.Stream, &v.Current); err != nil {
			return nil, nil, err
		}
		history = append(history, v)
	}
	return plan, history, rows.Err()
}

// Store structured results only. No prompts, response text, keys or upstream errors.
func (s *Store) RecordVerification(ctx context.Context, id string, binding uint64, v Verification) error {
	return s.RecordMediaVerification(ctx, id, binding, v, "")
}
func (s *Store) RecordMediaVerification(ctx context.Context, id string, binding uint64, v Verification, videoID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if videoID != "" {
		result, e := tx.ExecContext(ctx, "UPDATE video_jobs SET verified=1 WHERE id=? AND account_id=? AND binding=? AND verified=0", videoID, id, binding)
		if e != nil {
			return e
		}
		if n, e := result.RowsAffected(); e != nil || n == 0 {
			return e
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO verification_history(account_id,binding,tested_at,source,model,status,kind,latency_ms,recovered,stream,capability) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, id, binding, v.TestedAt, v.Source, v.Model, v.Status, v.Kind, v.Latency, v.Recovered, v.Stream, v.Capability)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM verification_history WHERE account_id=? AND seq IN (SELECT seq FROM verification_history WHERE account_id=? ORDER BY seq DESC LIMIT -1 OFFSET 50)`, id, id); err != nil {
		return err
	}
	return tx.Commit()
}

// Claim one due account before issuing a request. Missed intervals never trigger catch-up bursts.
func (s *Store) ClaimVerification(ctx context.Context, now time.Time) (*VerificationPlan, error) {
	var p VerificationPlan
	err := s.db.QueryRowContext(ctx, `UPDATE verification_plans SET next_run=?+60*interval_minutes WHERE account_id=(
 SELECT account_id FROM verification_plans WHERE next_run<=? ORDER BY next_run,account_id LIMIT 1)
 RETURNING account_id,model,interval_minutes,next_run,binding,stream`, now.Unix(), now.Unix()).Scan(&p.AccountID, &p.Model, &p.Interval, &p.NextRun, &p.Binding, &p.Stream)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &p, err
}
