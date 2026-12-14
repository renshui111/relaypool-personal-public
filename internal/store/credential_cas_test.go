package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestCredentialRefreshCannotOverwriteReplacement(t *testing.T) {
	ctx := context.Background()
	s, err := OpenWithCredentialKey(ctx, filepath.Join(t.TempDir(), "test.db"), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	account, err := s.CreateAccount(ctx, Account{Name: "test", Provider: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	old := []byte(`{"access_token":"old"}`)
	newValue := []byte(`{"access_token":"user-new"}`)
	if err := s.UpsertCredential(ctx, Credential{AccountID: account.ID, Format: "test", Payload: old}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertCredential(ctx, Credential{AccountID: account.ID, Format: "test", Payload: newValue}); err != nil {
		t.Fatal(err)
	}
	updated, err := s.ReplaceCredentialIfUnchanged(ctx, old, Credential{AccountID: account.ID, Format: "test", Payload: []byte(`{"access_token":"stale-refresh"}`)})
	if err != nil || updated {
		t.Fatal("旧刷新结果覆盖新凭证")
	}
	current, err := s.GetCredential(ctx, account.ID)
	if err != nil || string(current.Payload) != string(newValue) {
		t.Fatal("凭证变化")
	}
	updated, err = s.ReplaceCredentialIfUnchanged(ctx, newValue, Credential{AccountID: account.ID, Format: "test", Payload: []byte(`{"access_token":"fresh"}`)})
	if err != nil || !updated {
		t.Fatal("合法刷新失败")
	}
	current, _ = s.GetCredential(ctx, account.ID)
	if string(current.Payload) != `{"access_token":"fresh"}` {
		t.Fatal("加密更新无法还原")
	}
}

func TestWorkBuddyRotationSurvivesDisconnectAndRespectsReplacement(t *testing.T) {
	ctx := t.Context()
	s, err := OpenWithCredentialKey(ctx, filepath.Join(t.TempDir(), "test.db"), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a, err := s.CreateAccount(ctx, Account{Name: "test", Provider: "workbuddy"})
	if err != nil {
		t.Fatal(err)
	}
	c := Credential{AccountID: a.ID, Format: "workbuddy-oauth-v1", Payload: []byte(`{"refresh_token":"old"}`)}
	if err := s.UpsertCredential(ctx, c); err != nil {
		t.Fatal(err)
	}
	previous := c.Payload
	c.Payload = []byte(`{"refresh_token":"rotated"}`)
	disconnected, cancel := context.WithCancel(ctx)
	cancel()
	if ok, err := s.ReplaceCredentialIfUnchanged(disconnected, previous, c); !ok || err != nil {
		t.Fatal("lost completed rotation", err)
	}
	if ok, err := s.ReplaceCredentialIfUnchanged(disconnected, previous, Credential{AccountID: a.ID, Format: c.Format, Payload: previous}); ok || err != nil {
		t.Fatal("stale write", err)
	}
	stored, err := s.GetCredential(ctx, a.ID)
	if err != nil || string(stored.Payload) != string(c.Payload) {
		t.Fatal("wrong stored token")
	}
}

func TestRevocationComparesEncryptedPayloadAndBinding(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "revoked.db")
	key := make([]byte, 32)
	s, err := OpenWithCredentialKey(ctx, path, key)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a, err := s.CreateAccount(ctx, Account{Name: "sample", Provider: "workbuddy"})
	if err != nil {
		t.Fatal(err)
	}
	c := Credential{AccountID: a.ID, Format: "workbuddy-oauth-v1", Payload: []byte(`{"refresh_token":"test"}`)}
	if err := s.ReplaceCredential(ctx, c); err != nil {
		t.Fatal(err)
	}
	a, err = s.GetAccount(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		raw     []byte
		binding uint64
		want    bool
	}{
		{c.Payload, a.Runtime.Binding - 1, false}, {[]byte("different"), a.Runtime.Binding, false}, {c.Payload, a.Runtime.Binding, true}, {c.Payload, a.Runtime.Binding, false},
	} {
		ok, e := s.MarkCredentialRevoked(ctx, a.ID, tc.raw, tc.binding)
		if e != nil || ok != tc.want {
			t.Fatal("bad CAS result", ok, e)
		}
	}
	if err := s.UpsertCredential(ctx, c); err != nil {
		t.Fatal(err)
	}
	other, err := OpenWithCredentialKey(ctx, path, key)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	got, err := other.GetCredential(ctx, a.ID)
	if err != nil || !got.Revoked || string(got.Payload) != string(c.Payload) {
		t.Fatal("revocation lost on reopening", err)
	}
}
