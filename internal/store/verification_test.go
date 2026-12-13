package store

import (
	"path/filepath"
	"testing"
	"time"
)

func TestVerificationReopenClaimAndCascade(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "verify.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a, err := s.CreateAccount(ctx, Account{Provider: "cline", Region: "global", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Hour)
	if err := s.UpdatePoolRuntime(ctx, a.ID, AccountRuntime{DownUntil: deadline, ProvenModels: []string{"old"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordVerification(ctx, a.ID, 0, Verification{Stream: true, Model: "old", Status: "success", Source: "manual"}); err != nil {
		t.Fatal(err)
	}
	if err := s.ReplaceCredential(ctx, Credential{AccountID: a.ID, Format: "test", Payload: []byte(`{"api_key":"synthetic"}`)}); err != nil {
		t.Fatal(err)
	}
	plan := &VerificationPlan{Binding: 1, Model: "new", Interval: 60, NextRun: time.Now().Unix() - 1, Stream: true}
	if err := s.SetVerificationPlan(ctx, a.ID, plan); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	current, err := reopened.GetAccount(ctx, a.ID)
	if err != nil || current.Runtime.Binding != 1 || len(current.Runtime.ProvenModels) > 0 || current.CooldownUntil.Before(time.Now()) {
		t.Fatal("lost binding or cooldown", current.Runtime, err)
	}
	p, h, err := reopened.VerificationDetails(ctx, a.ID, 1)
	if err != nil || p == nil || !p.Stream || len(h) != 1 || !h[0].Stream || h[0].Current {
		t.Fatal(p, h, err)
	}
	claims := make(chan bool, 8)
	for range 8 {
		go func() {
			got, e := reopened.ClaimVerification(ctx, time.Now())
			if e != nil {
				t.Error(e)
			}
			claims <- got != nil && got.Stream && got.Model == "new" && got.Binding == 1
		}()
	}
	count := 0
	for range 8 {
		if <-claims {
			count++
		}
	}
	if count != 1 {
		t.Fatal("concurrent claims", count)
	}
	if err := reopened.DeleteAccount(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	p, h, err = reopened.VerificationDetails(ctx, a.ID, 1)
	if err != nil || p != nil || len(h) != 0 {
		t.Fatal("orphaned plan or history", err)
	}
}
