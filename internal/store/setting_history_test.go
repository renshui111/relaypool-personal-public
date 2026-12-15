package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestSettingHistoryAtomicityAndConcurrentWrite(t *testing.T) {
	s, ctx := openTestStore(t), t.Context()
	if err := s.SetSetting(ctx, "demo", "old"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSettingWithHistory(ctx, "demo", "", "new", "snapshot", "change"); !errors.Is(err, ErrSettingChanged) {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `CREATE TRIGGER reject_write BEFORE UPDATE ON settings BEGIN SELECT RAISE(ABORT,'fixture'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSettingWithHistory(ctx, "demo", checksumOf("old"), "new", "snapshot", "change"); err == nil {
		t.Fatal("expected transaction failure")
	}
	if history, err := s.SettingHistory(ctx, "demo"); err != nil || len(history) != 0 {
		t.Fatal(history, err)
	}
	if got, err := s.GetSetting(ctx, "demo"); err != nil || got != "old" {
		t.Fatal(got, err)
	}
}

func TestSettingHistoryRetentionAndIntegrity(t *testing.T) {
	s, ctx := openTestStore(t), t.Context()
	var hash string
	for i := 0; i < SettingHistoryLimit+2; i++ {
		value := fmt.Sprint(i)
		if err := s.SetSettingWithHistory(ctx, "demo", hash, value, "backup-"+value, "change"); err != nil {
			t.Fatal(err)
		}
		hash = checksumOf(value)
		if err := s.SetSettingWithHistory(ctx, "demo", hash, value, "duplicate", "change"); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := s.SettingHistory(ctx, "demo")
	if err != nil || len(entries) != SettingHistoryLimit || entries[0].Seq != SettingHistoryLimit+2 {
		t.Fatal(entries, err)
	}
	if _, err := s.SettingSnapshot(ctx, "demo", 1); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := s.SettingSnapshot(ctx, "other", 3); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if got, err := s.SettingSnapshot(ctx, "demo", 3); err != nil || got != "backup-2" {
		t.Fatal(got, err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE setting_history SET snapshot='different' WHERE seq=3`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SettingSnapshot(ctx, "demo", 3); !errors.Is(err, ErrSnapshotInvalid) {
		t.Fatal(err)
	}
}

func TestSettingHistoryEncryptedSnapshot(t *testing.T) {
	ctx := t.Context()
	s, err := OpenWithCredentialKey(ctx, filepath.Join(t.TempDir(), "db"), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err = s.SetSettingWithHistory(ctx, "demo", "", "new", "private-text", "change"); err != nil {
		t.Fatal(err)
	}
	var raw string
	if err = s.db.QueryRowContext(ctx, `SELECT snapshot FROM setting_history`).Scan(&raw); err != nil || strings.Contains(raw, "private-text") || !strings.HasPrefix(raw, secretPrefix) {
		t.Fatal("snapshot not encrypted", err)
	}
	if got, err := s.SettingSnapshot(ctx, "demo", 1); err != nil || got != "private-text" {
		t.Fatal(err)
	}
}

func TestSettingHistoryCompetingInstances(t *testing.T) {
	ctx := t.Context()
	first := openTestStore(t)
	second, err := Open(ctx, first.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	start, done := make(chan struct{}), make(chan error, 2)
	for index, instance := range []*Store{first, second} {
		go func() {
			<-start
			done <- instance.SetSettingWithHistory(ctx, "demo", "", fmt.Sprint(index), "original", "change")
		}()
	}
	close(start)
	a, b := <-done, <-done
	if !((a == nil && errors.Is(b, ErrSettingChanged)) || (b == nil && errors.Is(a, ErrSettingChanged))) {
		t.Fatalf("expected one commit and one conflict, got %v and %v", a, b)
	}
	history, err := second.SettingHistory(ctx, "demo")
	if err != nil || len(history) != 1 {
		t.Fatal(history, err)
	}
}

func TestSettingHistoryDetectsSilentWriteFailure(t *testing.T) {
	for name, trigger := range map[string]string{
		"ignored backup":  `BEFORE INSERT ON setting_history BEGIN SELECT RAISE(IGNORE); END`,
		"changed backup":  `AFTER INSERT ON setting_history BEGIN UPDATE setting_history SET snapshot='corrupt' WHERE seq=NEW.seq; END`,
		"ignored setting": `BEFORE UPDATE ON settings BEGIN SELECT RAISE(IGNORE); END`,
		"changed setting": `AFTER UPDATE ON settings BEGIN UPDATE settings SET value='corrupt' WHERE key=NEW.key; END`,
	} {
		t.Run(name, func(t *testing.T) {
			s, ctx := openTestStore(t), t.Context()
			if err := s.SetSetting(ctx, "demo", "old"); err != nil {
				t.Fatal(err)
			}
			if _, err := s.db.ExecContext(ctx, `CREATE TRIGGER silent_failure `+trigger); err != nil {
				t.Fatal(err)
			}
			if err := s.SetSettingWithHistory(ctx, "demo", checksumOf("old"), "new", "snapshot", "change"); err == nil {
				t.Fatal("reported success despite silent write failure")
			}
			if got, err := s.GetSetting(ctx, "demo"); err != nil || got != "old" {
				t.Fatal(got, err)
			}
			if history, err := s.SettingHistory(ctx, "demo"); err != nil || len(history) != 0 {
				t.Fatal(history, err)
			}
		})
	}
}

func TestSettingHistoryPruneFailureRollsBack(t *testing.T) {
	s, ctx := openTestStore(t), t.Context()
	var old, hash string
	for i := range SettingHistoryLimit {
		value := fmt.Sprint(i)
		if err := s.SetSettingWithHistory(ctx, "demo", hash, value, old, "change"); err != nil {
			t.Fatal(err)
		}
		old, hash = value, checksumOf(value)
	}
	if _, err := s.db.ExecContext(ctx, `CREATE TRIGGER keep_old BEFORE DELETE ON setting_history BEGIN SELECT RAISE(IGNORE); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSettingWithHistory(ctx, "demo", hash, "another", old, "change"); err == nil {
		t.Fatal("reported success despite retention failure")
	}
	if value, err := s.GetSetting(ctx, "demo"); err != nil || value != old {
		t.Fatal(value, err)
	}
	if h, err := s.SettingHistory(ctx, "demo"); err != nil || len(h) != SettingHistoryLimit || h[0].Seq != SettingHistoryLimit || h[len(h)-1].Seq != 1 {
		t.Fatal(h, err)
	}
}
