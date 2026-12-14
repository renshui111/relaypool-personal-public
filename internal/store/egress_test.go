package store

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestEgressAuthenticatedStorage(t *testing.T) {
	ctx := t.Context()
	st, err := OpenWithCredentialKey(ctx, filepath.Join(t.TempDir(), "egress.db"), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for _, id := range []string{"a", "b"} {
		if _, err := st.CreateAccount(ctx, Account{ID: id, Provider: "workbuddy", Name: id, Region: "cn"}); err != nil {
			t.Fatal(err)
		}
		if err := st.SetAccountEgress(ctx, id, "http://user:privatevalue@localhost:1200"); err != nil {
			t.Fatal(err)
		}
	}
	var secret string
	if err := st.db.QueryRowContext(ctx, "SELECT proxy_secret FROM account_egress WHERE account_id='a'").Scan(&secret); err != nil || strings.Contains(secret, "privatevalue") || !strings.HasPrefix(secret, secretPrefix) {
		t.Fatal("plaintext or missing binding")
	}
	if _, err := st.db.ExecContext(ctx, "UPDATE account_egress SET proxy_secret=CASE WHEN account_id='a' THEN 'invalid' ELSE ? END", secret); err != nil {
		t.Fatal(err)
	}
	rows, err := st.ListAccountEgress(ctx)
	if err != nil || len(rows) != 2 || rows[0].ProxyURL != "" || rows[1].ProxyURL != "" {
		t.Fatal("corrupt or swapped ciphertext must leave a blocked route")
	}
}
