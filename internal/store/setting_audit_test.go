package store

import (
	"errors"
	"testing"
)

func TestSettingAuditAtomicAndVerified(t *testing.T) {
	s, ctx := openTestStore(t), t.Context()
	if _, err := s.db.Exec(`CREATE TRIGGER ignore_audit BEFORE INSERT ON setting_audit BEGIN SELECT RAISE(IGNORE); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSettingWithHistory(ctx, "demo", "", "new", "old", "edit"); err == nil {
		t.Fatal("missing audit accepted")
	}
	if _, err := s.GetSetting(ctx, "demo"); !errors.Is(err, ErrSettingNotFound) {
		t.Fatal(err)
	}
	if h, err := s.SettingHistory(ctx, "demo"); len(h) != 0 || err != nil {
		t.Fatal(h, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER ignore_audit`); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSettingWithHistory(ctx, "demo", "", "new", "old", "edit"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSetting(ctx, "demo", "bad"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.NewerSetting(ctx, "demo", ""); !errors.Is(err, ErrSnapshotInvalid) {
		t.Fatal("loaded unaudited value", err)
	}
}
