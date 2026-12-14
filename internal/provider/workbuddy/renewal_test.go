package workbuddy

import (
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
)

func TestIssuerRenewalAfterCNRejection(t *testing.T) {
	c := New(Config{})
	calls := 0
	c.http.Transport = checkinBusinessTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "POST" || r.URL.Scheme != "https" || r.URL.Path != pathTokenRefresh || r.Header.Get("X-Refresh-Token") != "original" {
			t.Fatal("wrong renewal request")
		}
		if calls == 1 {
			if r.URL.Host != "copilot.tencent.com" || r.Header.Get("Authorization") != "" {
				t.Fatal("wrong primary")
			}
			return &http.Response{StatusCode: 401, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("<html>401 Authorization Required</html>"))}, nil
		}
		if r.URL.Host != "www.codebuddy.cn" || r.Header.Get("Authorization") != "Bearer current" {
			t.Fatal("wrong issuer")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"code":0,"data":{"accessToken":"issued","refreshToken":"next","createdAt":1900000000000,"expiresIn":3600,"refreshExpiresIn":7200}}`))}, nil
	})
	input := Credential{AccessToken: "current", RefreshToken: "original", UID: "user", Domain: "www.codebuddy.cn", ExpiresAt: time.Now().Add(time.Hour).Unix()}.toProvider("id")
	for range 2 {
		out, err := c.Refresh(t.Context(), input)
		if err != nil {
			t.Fatal(err)
		}
		v, err := DecodeCredential(out.Raw)
		if err != nil || v.RefreshToken != "next" || v.AccessToken != "issued" || v.ExpiresAt != 1900003600 || v.RefreshExpiresAt != 1900007200 || out.AccountID != "id" {
			t.Fatal("bad rotated pair")
		}
	}
	if calls != 2 {
		t.Fatal("unexpected replay", calls)
	}
}

func TestRenewalRejectionBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, domain, body string
		status, expected   int
	}{
		{"both denied", "www.codebuddy.cn", "<html>secret</html>", 401, 2},
		{"generic json", "www.codebuddy.cn", `{"code":401,"message":"Unauthorized"}`, 401, 2},
		{"business error", "www.codebuddy.cn", `{"code":12999,"message":"secret"}`, 401, 1},
		{"international", "www.workbuddy.ai", "", 401, 1},
		{"untrusted", "www.codebuddy.cn.example.com", "", 401, 1},
		{"session gone", "www.codebuddy.cn", `{"code":12153,"message":"secret"}`, 401, 1},
		{"invalid grant", "www.codebuddy.cn", `{"error":"invalid_grant"}`, 401, 1},
		{"forbidden", "www.codebuddy.cn", "secret", 403, 1},
		{"throttle", "www.codebuddy.cn", "secret", 429, 1},
		{"ambiguous", "www.codebuddy.cn", "secret", 502, 1},
		{"malformed success", "www.codebuddy.cn", "secret", 200, 1},
		{"redirect", "www.codebuddy.cn", "secret", 307, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := New(Config{})
			calls := 0
			c.http.Transport = checkinBusinessTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Header.Get("Authorization") != "" || (r.URL.Host != "copilot.tencent.com" && r.URL.Host != "www.workbuddy.ai" && r.URL.Host != "www.codebuddy.cn") {
					t.Fatal("expired bearer or unexpected host")
				}
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Location": {"https://example.com"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})
			cred := Credential{AccessToken: "expired", RefreshToken: "initial", Domain: tc.domain, UID: "u", ExpiresAt: 1}
			check := func() {
				out, err := c.Refresh(t.Context(), cred.toProvider("a"))
				if err == nil || len(out.Raw) > 0 || strings.Contains(err.Error(), "secret") {
					t.Fatal("unsafe renewal result")
				}
				if tc.status == 401 {
					want := map[string]string{"both denied": "workbuddy_issuer_denied", "generic json": "workbuddy_issuer_denied", "business error": "workbuddy_refresh_denied", "invalid grant": "workbuddy_invalid_grant", "session gone": "12153"}[tc.name]
					if f, ok := provider.AsFailure(err); !ok || f.Code != want || f.Body != "" {
						t.Fatal("incorrect denial category")
					}
				}
			}
			check()
			if tc.status == 401 {
				check()
				if calls != tc.expected {
					t.Fatal("denial not cached")
				}
				cred.RefreshToken = "replacement"
				check()
				if calls != 2*tc.expected {
					t.Fatal("replacement still blocked")
				}
			} else if calls != tc.expected {
				t.Fatal("unexpected retry")
			}
		})
	}
}

func TestRenewalDenialDetails(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{`{"code":12153,"msg":"private-value"}`, "refresh_12153"},
		{`{"code":"12153","message":"invalid_grant: refresh token revoked private-value"}`, "refresh_revoked"},
		{`{"code":12153,"error":"invalid_grant","error_description":"Offline user session not found private-value"}`, "session_missing"},
		{`{"code":12153,"msg":"refresh token failed:10000:token format error private-value"}`, "token_format"},
		{`{"code":12153,"msg":"invalid_grant: Token is not active private-value"}`, "token_inactive"},
		{`{"code":12153,"msg":"refresh token expired private-value"}`, "refresh_expired"},
		{`{"code":12153,"error":"invalid_grant"}`, "invalid_grant"},
	} {
		for _, status := range []int{401, 200} {
			c := New(Config{})
			calls := 0
			c.http.Transport = checkinBusinessTransport(func(*http.Request) (*http.Response, error) {
				calls++
				return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})
			for _, name := range []string{"old", "renamed"} {
				_, err := c.Refresh(t.Context(), Credential{UID: "u", Nickname: name, AccessToken: "current", RefreshToken: "refresh", Domain: "www.codebuddy.cn"}.toProvider("a"))
				f, ok := provider.AsFailure(err)
				if !ok || f.Code != "12153" || f.Type != tc.want || f.Body != "" || strings.Contains(err.Error(), "private-value") {
					t.Fatalf("wrong denial for %s / %d", tc.want, status)
				}
			}
			if calls != 1 {
				t.Fatal("retried a rejected credential")
			}
		}
	}
	for _, body := range []string{`{"request_id":12153}`, `<html>12153</html>`, `{"msg":"reference 12153"}`} {
		if renewalDenial(401, body) != nil {
			t.Fatal("unrelated text taken as rejection")
		}
	}
}

func TestAdoptRotationIdentity(t *testing.T) {
	prev := Credential{UID: "user", EnterpriseID: "tenant", Domain: "www.codebuddy.cn", AccessToken: "old", RefreshToken: "old-r"}.toProvider("a")
	fresh := func() provider.Credential {
		return Credential{UID: "user", EnterpriseID: "tenant", Domain: "www.codebuddy.cn", AccessToken: "new", RefreshToken: "new-r"}.toProvider("a")
	}
	if !AdoptRotation(prev, fresh()) {
		t.Fatal("same account pair ignored")
	}
	for _, edit := range []func(*provider.Credential){
		func(v *provider.Credential) { v.AccountID = "b" },
		func(v *provider.Credential) { v.Provider = "other" },
		func(v *provider.Credential) { v.Region = provider.RegionGlobal },
		func(v *provider.Credential) { v.Fields["uid"] = "other" },
		func(v *provider.Credential) { v.Fields["enterprise_id"] = "other" },
		func(v *provider.Credential) { v.Fields["domain"] = "other" },
		func(v *provider.Credential) { v.Fields["access_token"] = "old" },
		func(v *provider.Credential) { v.Fields["refresh_token"] = "old-r" },
		func(v *provider.Credential) { v.ExpiresAt = time.Now().Add(-time.Hour) },
	} {
		v := fresh()
		edit(&v)
		if AdoptRotation(prev, v) {
			t.Fatal("unverified rotation")
		}
	}
}

func TestRenewalExpiryHints(t *testing.T) {
	jwt := "header." + base64.RawURLEncoding.EncodeToString([]byte(`{"exp":1900000100}`)) + ".sig"
	got, err := decodeTokenData([]byte(`{"accessToken":"`+jwt+`","refreshToken":"`+jwt+`"}`), time.Now())
	if err != nil || got.ExpiresAt != 1900000100 || got.RefreshExpiresAt != 1900000100 {
		t.Fatal("missing token hints")
	}
	got, err = decodeTokenData([]byte(`{"access_token":"`+jwt+`","expires_in":20,"refresh_expires_in":30}`), time.Unix(1900000000, 0))
	if err != nil || got.ExpiresAt != 1900000020 || got.RefreshExpiresAt != 1900000030 {
		t.Fatal("relative expiry ignored")
	}
	c := New(Config{})
	c.http.Transport = checkinBusinessTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"access_token":"new"}`))}, nil
	})
	out, err := c.Refresh(t.Context(), Credential{AccessToken: "a", RefreshToken: "r", UID: "uid", ExpiresAt: 1900000020, RefreshExpiresAt: 1900000030}.toProvider("id"))
	saved, _ := DecodeCredential(out.Raw)
	if err != nil || saved.ExpiresAt != 1900000020 || saved.RefreshExpiresAt != 1900000030 || saved.RefreshToken != "r" {
		t.Fatal("lost metadata on partial response")
	}
}

func TestConcurrentRenewalByRegion(t *testing.T) {
	for _, domain := range []string{"codebuddy.cn", "workbuddy.ai"} {
		t.Run(domain, func(t *testing.T) {
			c := New(Config{})
			var calls atomic.Int32
			c.http.Transport = checkinBusinessTransport(func(r *http.Request) (*http.Response, error) {
				calls.Add(1)
				time.Sleep(15 * time.Millisecond)
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"access_token":"renewed","refresh_token":"rotated","expires_in":3600}`))}, nil
			})
			cred, e := c.DecodeCredential([]byte(`{"access_token":"old","refresh_token":"initial","uid":"user","domain":"` + domain + `"}`))
			if e != nil {
				t.Fatal(e)
			}
			done := make(chan bool, 20)
			for range 20 {
				go func() {
					v, e := c.Refresh(t.Context(), cred)
					done <- e == nil && v.Field("access_token") == "renewed" && v.Field("refresh_token") == "rotated" && v.Region == cred.Region && time.Until(v.ExpiresAt) > 50*time.Minute
				}()
			}
			for range 20 {
				if !<-done {
					t.Error("renewal failed")
				}
			}
			if calls.Load() != 1 {
				t.Fatal(calls.Load())
			}
		})
	}
}
