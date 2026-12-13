package native

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func TestRenewalOAuthExchange(t *testing.T) {
	for _, family := range []string{"claude", "codex", "gemini", "grok", "antigravity"} {
		t.Run(family, func(t *testing.T) {
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var grant, refresh, client string
				if family == "claude" {
					var fields map[string]string
					if json.NewDecoder(r.Body).Decode(&fields) != nil {
						t.Error("json")
					}
					grant, refresh, client = fields["grant_type"], fields["refresh_token"], fields["client_id"]
				} else {
					grant, refresh, client = r.FormValue("grant_type"), r.FormValue("refresh_token"), r.FormValue("client_id")
				}
				if r.Method != "POST" || grant != "refresh_token" || refresh != "first" || client != "fixture" {
					t.Error("request")
				}
				w.Header().Set("Content-Type", "application/json")
				w.Write([]byte(`{"access_token":"new","refresh_token":"second","expires_in":3600}`))
			}))
			defer up.Close()
			c := NewSubscription(family, Config{TokenURL: up.URL})
			m := map[string]any{"client_id": "fixture", "access_token": "old", "refresh_token": "first", "expires_at": strconv.FormatInt(time.Now().Add(6*time.Minute).UnixMilli(), 10), "account_id": "account", "project_id": "project", "models": []string{"demo"}}
			if family == "gemini" {
				m["mode"] = "code_assist"
			}
			if family == "antigravity" || family == "grok" {
				m["mode"] = family
			}
			original, e := c.DecodeCredential(marshal(m))
			if e != nil || !c.NeedsRefresh(original) {
				t.Fatal(e)
			}
			out, e := c.Refresh(t.Context(), original)
			if e != nil {
				t.Fatal(e)
			}
			reloaded, e := NewSubscription(family, Config{}).DecodeCredential(out.Raw)
			if e != nil || c.NeedsRefresh(reloaded) || reloaded.Field("refresh_token") != "second" || reloaded.Field("access_token") != "new" || time.Until(reloaded.ExpiresAt) < 50*time.Minute || reloaded.Field("models") != original.Field("models") {
				t.Fatal("round trip", e)
			}
		})
	}
}
