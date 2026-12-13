package workbuddy

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/relaypool/relaypool/internal/provider"
)

// WorkBuddy chooses its own host. Stub the HTTP transport instead of allowing
// arbitrary endpoint overrides in production credentials.
func TestWorkBuddyChatRoundTripByRegion(t *testing.T) {
	for domain, base := range map[string]string{DomainCN: ChatBaseCN, DomainGlobal: ChatBaseGlobal} {
		t.Run(domain, func(t *testing.T) {
			c := New(Config{})
			cred, err := c.DecodeCredential([]byte(`{"account":{"uid":"sample-user"},"auth":{"access_token":"test-only","refresh_token":"must-not-send","domain":"` + domain + `"}}`))
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			transport := checkinBusinessTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				defer r.Body.Close()
				if r.Method != "POST" || r.URL.String() != strings.TrimSuffix(base, "/")+pathChat {
					t.Fatal("unexpected route", r.URL.Path)
				}
				if r.Header.Get("Authorization") != "Bearer test-only" || r.Header.Get("X-User-Id") != "sample-user" || r.Header.Get("X-Refresh-Token") != "" {
					t.Fatal("unexpected credential headers")
				}
				var request struct {
					Model  string
					Stream bool
				}
				if json.NewDecoder(r.Body).Decode(&request) != nil || !request.Stream || request.Model != "fixture-model" {
					t.Fatalf("unexpected payload %+v", request)
				}
				const response = `data: {"id":"fixture","choices":[{"index":0,"delta":{"role":"assistant","content":"OK"},"finish_reason":null}]}

data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":4,"completion_tokens":2,"total_tokens":6}}

data: [DONE]

`
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}, "X-Ratelimit-Remaining-Requests": {"0"}}, Body: io.NopCloser(strings.NewReader(response))}, nil
			})
			c.http.Transport = transport
			c.streamer.Transport = transport
			req := &provider.ChatRequest{Model: "fixture-model", Messages: []provider.Message{{Role: "user", Content: json.RawMessage(`"hello"`)}}}
			observed := 0
			ctx := provider.WithLimitObserver(context.Background(), func(report provider.LimitReport) {
				if len(report.Windows) != 1 || *report.Windows[0].Remaining != 0 {
					t.Error("lost request limit")
				}
				observed++
			})
			out, err := c.ChatNonStream(ctx, cred, req)
			if err != nil {
				t.Fatal(err)
			}
			if out.Message.ContentText() != "OK" || out.Usage.TotalTokens != 6 {
				t.Error("non-stream text or usage lost")
			}
			stream, err := c.ChatStream(ctx, cred, req)
			if err != nil {
				t.Fatal(err)
			}
			defer stream.Close()
			raw, err := io.ReadAll(stream.Body)
			if err != nil || !strings.Contains(string(raw), `"content":"OK"`) || !strings.Contains(string(raw), `"total_tokens":6`) || strings.Count(string(raw), "[DONE]") != 1 || calls != 2 || observed != 2 {
				t.Fatal("stream round trip", err, string(raw), calls)
			}
		})
	}
}
