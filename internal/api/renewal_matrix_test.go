package api

import (
	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/provider/native"
	"github.com/relaypool/relaypool/internal/store"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestRenewalMatrix(t *testing.T) {
	s := newTestServerNoAdapter(t)
	entries := s.providerEntries()
	if len(entries) != 54 {
		t.Fatalf("review renewal support for all %d channels", len(entries))
	}
	for _, entry := range entries {
		family := entry["id"].(string)
		adapter, e := s.registry.Lookup(family)
		if e != nil {
			t.Fatal(e)
		}
		for _, region := range entry["regions"].([]string) {
			for _, auth := range entry["auth_types"].([]string) {
				t.Run(family+"/"+region+"/"+auth, func(t *testing.T) {
					sample := sampleCredential(family, auth, region, entry)
					due := time.Now().Add(7 * time.Minute)
					if auth == "oauth" {
						sample["refresh_token"] = "drt-test"
						sample["client_id"] = "sample"
						sample["expires_at"] = due.Unix()
						switch family {
						case "codearts", "officeace":
							delete(sample, "credential_kind")
							sample["security_token"] = "test"
							sample["dpop_private_jwk"] = map[string]string{"kty": "EC"}
							sample["access_key"] = "ak"
							sample["secret_key"] = "sk"
							sample["expires_at"] = due.Format(time.RFC3339)
						}
					}
					cred, e := adapter.DecodeCredential(mustJSON(sample))
					if e != nil {
						t.Fatal(e)
					}
					check := func(want, quota, claim bool) {
						t.Helper()
						p, ok := adapter.(provider.RefreshPolicy)
						if (ok && p.NeedsRefresh(cred)) != want {
							t.Fatal("chat/catalog", want, cred.ExpiresAt)
						}
						q, ok := adapter.(provider.QuotaRefreshPolicy)
						if (ok && q.NeedsQuotaRefresh(cred)) != quota {
							t.Fatal("quota", quota)
						}
						k, ok := adapter.(provider.CheckinRefreshPolicy)
						if (ok && k.NeedsCheckinRefresh(cred)) != claim {
							t.Fatal("checkin", claim)
						}
					}
					if auth == "api_key" {
						check(false, false, false)
						return
					}
					switch family {
					case "workbuddy", "codearts":
						check(true, true, true)
					case "officeace":
						check(false, true, true)
					case "qoder", "trae":
						check(true, false, true)
					case "trae-intl":
						check(true, false, false)
					case "gemini", "grok", "antigravity", "codex", "claude":
						check(true, true, false)
					default:
						t.Fatal("unclassified login")
					}
					if family == "officeace" {
						cred.Fields["sts_expires_at"] = time.Now().Add(time.Hour).Format(time.RFC3339)
					}
					cred.ExpiresAt = time.Now().Add(time.Hour)
					check(false, false, false)
					cred.ExpiresAt = due
					cred.Fields["sts_expires_at"] = due.Format(time.RFC3339)
					delete(cred.Fields, "refresh_token")
					check(false, false, false)
				})
			}
		}
	}
}
func TestRenewalSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "renew.db")
	var calls atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Write([]byte(`{"access_token":"fresh","refresh_token":"rotated","expires_in":3600}`))
	}))
	defer up.Close()
	for i := 0; i < 2; i++ {
		db, e := store.Open(t.Context(), path)
		if e != nil {
			t.Fatal(e)
		}
		if i == 0 {
			seedCredential(t, db, "demo", "codex")
			if e = db.UpsertCredential(t.Context(), store.Credential{AccountID: "demo", Format: "codex-oauth-v1", Payload: []byte(`{"account_id":"a","access_token":"old","refresh_token":"original","expires_at":12345}`)}); e != nil {
				t.Fatal(e)
			}
		}
		reg := provider.NewRegistry()
		reg.Register(native.NewCodex(native.Config{TokenURL: up.URL}))
		src := credentialSource{store: db, registry: reg}
		v, e := src.CredentialForContext(t.Context(), "demo")
		if e != nil || v.Field("refresh_token") != "rotated" || v.Field("access_token") != "fresh" || calls.Load() != 1 {
			t.Fatal("refresh persistence", i, e, calls.Load())
		}
		if e = db.Close(); e != nil {
			t.Fatal(e)
		}
	}
}
