package browserlogin

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
)

func TestGoogleProjectDiscoveryAndConsent(t *testing.T) {
	for _, family := range []string{"gemini", "antigravity"} {
		t.Run(family, func(t *testing.T) {
			t.Setenv("RELAYPOOL_GOOGLE_OAUTH_CLIENT_ID", "fixture")
			t.Setenv("RELAYPOOL_GOOGLE_OAUTH_CLIENT_SECRET", "hidden-secret")
			t.Setenv("RELAYPOOL_"+strings.ToUpper(family)+"_OAUTH_CLIENT_ID", "")
			o := provider.BrowserLoginOptions{RedirectURI: "http://127.0.0.1:9876/auth/callback"}
			s, err := Begin(t.Context(), http.DefaultClient, family, o)
			if err != nil {
				t.Fatal(err)
			}
			u, _ := url.Parse(s.AuthURL)
			if u.Host != "accounts.google.com" || u.Query().Get("client_id") != "fixture" || u.Query().Get("code_challenge") != challenge(s.Verifier) || strings.Contains(s.AuthURL, "hidden-secret") {
				t.Fatal("invalid auth URL")
			}
			exchanges, loads := 0, 0
			client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
				switch r.URL.String() {
				case "https://oauth2.googleapis.com/token":
					exchanges++
					if r.FormValue("client_secret") != "hidden-secret" || r.FormValue("code_verifier") != s.Verifier {
						t.Fatal("incorrect app or PKCE")
					}
					return response(200, `{"access_token":"fixture-access","refresh_token":"fixture-refresh","expires_in":3600}`), nil
				case assistAPI + ":loadCodeAssist":
					loads++
					if r.Header.Get("Authorization") != "Bearer fixture-access" {
						t.Fatal("incorrect auth")
					}
					if loads == 1 {
						return response(503, `{"error":"hidden-secret"}`), nil
					}
					if family == "gemini" {
						return response(200, `{"cloudaicompanionProject":"managed-one"}`), nil
					}
					return response(200, `{"cloudaicompanionProject":{"id":"managed-two"}}`), nil
				}
				t.Fatal("unexpected request")
				return nil, nil
			})}
			callback := o.RedirectURI + "?state=" + s.State + "&code=once"
			if _, err = Complete(t.Context(), client, s, callback+"&error=denied"); err == nil || exchanges != 0 {
				t.Fatal("denied authorization exchanged")
			}
			if _, err = Complete(t.Context(), client, s, callback); err == nil || strings.Contains(err.Error(), "hidden-secret") || len(s.Raw) > 0 {
				t.Fatal("discovery error ignored")
			}
			raw, err := Complete(t.Context(), client, s, callback)
			if err != nil || loads != 2 || exchanges != 1 {
				t.Fatal("one-time grant replayed", err)
			}
			var fields map[string]any
			json.Unmarshal(raw, &fields)
			expected := map[string]string{"gemini": "managed-one", "antigravity": "managed-two"}[family]
			if fields["project_id"] != expected || fields["client_id"] != "fixture" || fields["refresh_token"] != "fixture-refresh" || fields["expires_at"] == nil {
				t.Fatal("missing refresh or project fields")
			}
			o.ClientID = "custom"
			s, err = Begin(t.Context(), http.DefaultClient, family, o)
			if err != nil || s.Options.ClientSecret != "" {
				t.Fatal("mixed client settings")
			}
		})
	}
}

func TestGoogleADCProjectRequired(t *testing.T) {
	for _, status := range []int{200, 401, 403, 429} {
		s := &provider.BrowserLoginSession{Family: "gemini", Mode: "google_code", ExpiresAt: time.Now().Add(time.Minute), GoogleADC: func(string) (provider.GoogleADC, error) {
			return provider.GoogleADC{ClientID: "test", ClientSecret: "example", RefreshToken: "refresh"}, nil
		}}
		c := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host == "oauth2.googleapis.com" {
				return response(200, `{"access_token":"example","expires_in":3600}`), nil
			}
			return response(status, `{"currentTier":{"id":"example"},"error":"private","cloudaicompanionProject":"bad/project"}`), nil
		})}
		if raw, err := Complete(t.Context(), c, s, "test-code"); err == nil || strings.Contains(err.Error(), "private") || len(raw) > 0 || len(s.Raw) > 0 {
			t.Fatal("must not create unusable account")
		}
	}
}
func TestGoogleCloudLinkOnlyOfficialSDK(t *testing.T) {
	w := &cloudOutput{link: make(chan string, 1)}
	for _, line := range []string{"https://example.org/login", "https://accounts.google.com.example.org/login", "https://accounts.google.com/invalid?response_type=code"} {
		w.Write([]byte(line + "\n"))
	}
	if w.found {
		t.Fatal("accepted untrusted link")
	}
}

// Exercise the real process, environment, pipes and cleanup with a fake SDK.
func TestMain(m *testing.M) {
	if len(os.Args) > 3 && os.Args[1] == "auth" && os.Args[2] == "application-default" && os.Args[3] == "login" {
		dir := os.Getenv("CLOUDSDK_CONFIG")
		if !strings.HasPrefix(filepath.Base(dir), "relaypool-google-") || os.Getenv("HOME") != dir || os.Getenv("GOOGLE_APPLICATION_CREDENTIALS") != "" {
			os.Exit(2)
		}
		fmt.Println("https://accounts.google.com/o/oauth2/auth?redirect_uri=https://sdk.cloud.google.com/applicationdefaultauthcode.html&state=test&response_type=code&code_challenge_method=S256&code_challenge=synthetic")
		input, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if input != "test-code\n" {
			os.Exit(3)
		}
		data := []byte(`{"type":"authorized_user","client_id":"sdk","client_secret":"fake","refresh_token":"sample"}`)
		if os.WriteFile(filepath.Join(dir, "application_default_credentials.json"), data, 0600) != nil {
			os.Exit(4)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestIsolatedGoogleCLI(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("RELAYPOOL_GCLOUD", exe)
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "not-used")
	t.Setenv("RELAYPOOL_GOOGLE_OAUTH_CLIENT_ID", "")
	for _, family := range []string{"gemini", "antigravity"} {
		t.Run(family, func(t *testing.T) {
			t.Setenv("RELAYPOOL_"+strings.ToUpper(family)+"_OAUTH_CLIENT_ID", "")
			root := t.TempDir()
			for _, k := range []string{"TEMP", "TMP", "TMPDIR"} {
				t.Setenv(k, root)
			}
			c := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.String() == assistAPI+":loadCodeAssist" {
					return response(200, `{"cloudaicompanionProject":"test-project"}`), nil
				}
				if r.URL.String() != "https://oauth2.googleapis.com/token" || r.FormValue("grant_type") != "refresh_token" || r.FormValue("refresh_token") != "sample" {
					t.Fatal("unexpected grant")
				}
				return response(200, `{"access_token":"test-access","expires_in":3600,"base_url":"https://example.invalid"}`), nil
			})}
			s, err := Begin(t.Context(), c, family, provider.BrowserLoginOptions{})
			if err != nil {
				t.Fatal(err)
			}
			defer s.EndGrant()
			if _, err = Complete(t.Context(), c, s, "invalid\ninput"); err == nil {
				t.Fatal("accepted invalid code")
			}
			raw, err := Complete(t.Context(), c, s, "test-code")
			var doc map[string]any
			if err != nil || json.Unmarshal(raw, &doc) != nil || doc["project_id"] != "test-project" || doc["refresh_token"] != "sample" || doc["base_url"] != nil {
				t.Fatal("failed isolated grant", err)
			}
			if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
				t.Fatal("retained profile", err)
			}
		})
	}
}

func TestGrokDefaultClient(t *testing.T) {
	t.Setenv("RELAYPOOL_GROK_OAUTH_CLIENT_ID", "registered")
	t.Setenv("RELAYPOOL_GROK_OAUTH_CLIENT_SECRET", "only-for-registered")
	for _, id := range []string{"", "custom"} {
		s, err := Begin(t.Context(), http.DefaultClient, "grok", provider.BrowserLoginOptions{ClientID: id, RedirectURI: "http://127.0.0.1:9876/auth/callback"})
		if err != nil {
			t.Fatal(err)
		}
		u, _ := url.Parse(s.AuthURL)
		if u.Host != "auth.x.ai" || u.Query().Get("code_challenge") != challenge(s.Verifier) || strings.Contains(s.AuthURL, "only-for-registered") {
			t.Fatal("invalid auth URL")
		}
		if id == "" && (s.Options.ClientID != "registered" || s.Options.ClientSecret != "only-for-registered") || id != "" && s.Options.ClientSecret != "" {
			t.Fatal("mixed OAuth settings")
		}
	}
	t.Setenv("RELAYPOOL_GROK_OAUTH_CLIENT_ID", "")
	if _, err := Begin(t.Context(), http.DefaultClient, "grok", provider.BrowserLoginOptions{}); err == nil {
		t.Fatal("missing client")
	}
}
