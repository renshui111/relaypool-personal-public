package native

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

type assistTransport func(*http.Request) (*http.Response, error)

func (f assistTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGoogleAssistModelsAndQuota(t *testing.T) {
	c := NewGemini(Config{})
	c.http.Transport = assistTransport(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || r.URL.String() != codeAssistBase+":retrieveUserQuota" || r.Header.Get("Authorization") != "Bearer synthetic" || string(b) != `{"project":"project-test"}` {
			t.Fatal("invalid quota request")
		}
		body := `{"buckets":[{"modelId":"gemini-b","remainingFraction":0,"resetTime":"2030-01-01T01:02:03Z"},{"modelId":"gemini-a","remainingFraction":0.7},{"modelId":"gemini-a"},{"modelId":"other"},{"remainingFraction":1}]}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	})
	cred := testCredential(t, c, map[string]any{"access_token": "synthetic", "project_id": "project-test", "mode": "code_assist"})
	models, e := c.FetchCatalog(t.Context(), cred)
	if e != nil || len(models) != 2 || models[0].NativeModel != "gemini-a" {
		t.Fatal(e, models)
	}
	q, e := c.FetchQuota(t.Context(), cred)
	if e != nil || q.State != "ok" || len(q.Amounts) != 2 || *q.Amounts[0].Remaining != 0 || q.Amounts[0].ResetAt.IsZero() || *q.Amounts[1].Remaining != 70 {
		t.Fatal("wrong quota", e)
	}
	key := testCredential(t, c, map[string]any{"api_key": "test"})
	if q, e = c.FetchQuota(t.Context(), key); e != nil || q.State != "unsupported" {
		t.Fatal("probed API key")
	}
}
