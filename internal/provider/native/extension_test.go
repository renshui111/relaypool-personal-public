package native

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"github.com/relaypool/relaypool/internal/provider"
	"io"
	"net/http"
	"strings"
	"testing"
)

type fakeExtension func(*http.Request) (*http.Response, error)

func (f fakeExtension) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func extensionResponse(body string) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{"Content-Type": {"application/json"}}}, nil
}
func TestSubscriptionReadAndMedia(t *testing.T) {
	for _, family := range []string{"codex", "claude"} {
		t.Run(family, func(t *testing.T) {
			c := NewSubscription(family, Config{})
			cred, e := c.DecodeCredential(marshal(map[string]string{"access_token": "fake", "account_id": "test"}))
			if e != nil {
				t.Fatal(e)
			}
			c.http.Transport = fakeExtension(func(r *http.Request) (*http.Response, error) {
				if r.Header.Get("Authorization") != "Bearer fake" {
					t.Fatal("auth")
				}
				switch r.URL.Path {
				case "/backend-api/codex/models":
					if r.URL.Query().Get("client_version") == "" {
						t.Fatal("missing version")
					}
					return extensionResponse(`{"models":[{"slug":"gpt-demo","input_modalities":["image"]},{"slug":"hidden","visibility":"hide"}]}`)
				case "/backend-api/wham/usage":
					return extensionResponse(`{"rate_limit":{"primary_window":{"used_percent":80,"reset_after_seconds":3600},"secondary_window":{"used_percent":105}},"credits":{"balance":"3.5"}}`)
				case "/api/oauth/usage":
					return extensionResponse(`{"five_hour":{"utilization":80,"resets_at":"2030-01-01T13:10:21Z"},"seven_day_opus":{"utilization":0}}`)
				case "/backend-api/codex/responses":
					b, _ := io.ReadAll(r.Body)
					if !strings.Contains(string(b), "image_generation") || !strings.Contains(string(b), "input_image") {
						t.Fatal(string(b))
					}
					res, _ := extensionResponse("data: " + `{"type":"response.completed","response":{"output":[{"type":"image_generation_call","result":"YWJj"}]}}` + "\n")
					res.Header.Set("Content-Type", "text/event-stream")
					return res, nil
				}
				t.Fatal(r.URL)
				return nil, nil
			})
			q, e := c.FetchQuota(t.Context(), cred)
			if e != nil || q.State != "ok" || len(q.Amounts) != 2 || *q.Amounts[0].Remaining != 20 || q.Amounts[0].ResetAt.IsZero() {
				t.Fatal(q, e)
			}
			if family == "codex" {
				m, e := c.FetchCatalog(t.Context(), cred)
				if e != nil || len(m) != 1 || !m[0].Images {
					t.Fatal(m, e)
				}
				v, e := c.GenerateMedia(t.Context(), cred, provider.MediaRequest{Kind: "image", Model: "gpt-demo", Operation: "edits", Params: map[string]json.RawMessage{"prompt": marshal("test"), "images": json.RawMessage(`[{"image_url":"https://example.org/demo"}]`)}})
				if e != nil || len(v.Data) != 1 || v.Data[0].Base64 != "YWJj" {
					t.Fatal(v, e)
				}
			}
		})
	}
}
func TestCloudAuthentication(t *testing.T) {
	for _, mode := range []string{"bedrock", "vertex"} {
		t.Run(mode, func(t *testing.T) {
			c := NewClaude(Config{})
			fields := map[string]any{"mode": "bedrock", "location": "us-east-1", "api_key": "bed-key"}
			if mode == "vertex" {
				c = NewGemini(Config{})
				k, e := rsa.GenerateKey(rand.Reader, 2048)
				if e != nil {
					t.Fatal(e)
				}
				b, _ := x509.MarshalPKCS8PrivateKey(k)
				fields = map[string]any{"type": "service_account", "private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: b})), "location": "global", "client_email": "fake@sample.iam.gserviceaccount.com", "project_id": "test", "token_uri": "https://example.org"}
			}
			fields["models"] = []string{"demo"}
			cred, e := c.DecodeCredential(marshal(fields))
			if e != nil {
				t.Fatal(e)
			}
			fields["base_url"] = "https://example.org"
			if _, e = c.DecodeCredential(marshal(fields)); e == nil {
				t.Fatal("accepted cloud redirect")
			}
			c.http.Transport = fakeExtension(func(r *http.Request) (*http.Response, error) {
				if r.URL.String() == googleToken {
					if len(strings.Split(r.FormValue("assertion"), ".")) != 3 {
						t.Fatal("missing JWT")
					}
					return extensionResponse(`{"access_token":"vertex-key"}`)
				}
				if mode == "vertex" && (r.URL.Host != "aiplatform.googleapis.com" || r.Header.Get("Authorization") != "Bearer vertex-key") {
					t.Fatal(r.URL)
				}
				if mode == "bedrock" && (r.URL.String() != "https://bedrock-runtime.us-east-1.amazonaws.com/anthropic/v1/messages" || r.Header.Get("Authorization") != "Bearer bed-key") {
					t.Fatal(r.URL)
				}
				return extensionResponse("{}")
			})
			res, e := c.request(t.Context(), cred, "POST", cred.Field("base_url")+"/messages", nil, false)
			if e != nil {
				t.Fatal(e)
			}
			res.Body.Close()
		})
	}
}
func TestCloudBedrockIAM(t *testing.T) {
	c := NewClaude(Config{})
	cred, e := c.DecodeCredential([]byte(`{"mode":"bedrock","location":"us-west-2","aws_access_key_id":"test-id","aws_secret_access_key":"test-secret","aws_session_token":"session","models":["demo"]}`))
	if e != nil {
		t.Fatal(e)
	}
	r, _ := http.NewRequest("POST", cred.Field("base_url")+"/messages", nil)
	if e = signBedrock(t.Context(), cred, r, nil); e != nil || !strings.Contains(r.Header.Get("Authorization"), "/us-west-2/bedrock/aws4_request") || r.Header.Get("X-Amz-Security-Token") != "session" {
		t.Fatal(e)
	}
	r.URL.Host = "example.org"
	if signBedrock(t.Context(), cred, r, nil) == nil {
		t.Fatal("signed arbitrary endpoint")
	}
}
