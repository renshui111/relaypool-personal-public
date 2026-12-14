package compatible

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
)

func TestGatewayNativeRoutes(t *testing.T) {
	for _, tc := range []struct{ family, base, model, path, header string }{
		{"opencode-zen", "/inference/v1", "muse-ember-1.1-free", "/inference/openai/v1/responses", "Authorization"},
		{"opencode-go", "/inference/go/v1", "muse-spark-1.3-contributor", "/inference/go/openai/v1/responses", "Authorization"},
		{"opencode-zen", "/zen/v1", "muse-wonder-1.0", "/zen/v1/responses", "Authorization"},
		{"opencode-go", "/zen/go/v1", "muse-spark-1.2-contributor", "/zen/go/v1/responses", "Authorization"},
		{"opencode-go", "/inference/go/openai/v1", "muse-ember-1.1-free", "/inference/go/openai/v1/responses", "Authorization"},
		{"opencode-zen", "/inference/v1", "claude-test", "/inference/anthropic/v1/messages", "x-api-key"},
		{"opencode-zen", "/inference/v1", "gpt-test", "/inference/openai/v1/responses", "Authorization"},
		{"opencode-zen", "/inference/v1", "gemini-test", "/inference/google/v1beta/models/gemini-test:generateContent", "x-goog-api-key"},
		{"opencode-go", "/inference/go/v1", "minimax-m3", "/inference/go/anthropic/v1/messages", "x-api-key"},
		{"opencode-go", "/inference/go/v1", "grok-test", "/inference/go/openai/v1/responses", "Authorization"},
		{"opencode-go", "/inference/go/v1", "gemini-test", "/inference/go/google/v1beta/models/gemini-test:generateContent", "x-goog-api-key"},
		{"command-code", "/provider/v1", "claude-test", "/provider/v1/messages", "x-api-key"},
		{"antigravity", "/antigravity", "claude-test", "/antigravity/v1/messages", "x-api-key"},
		{"antigravity", "/antigravity", "gemini-test", "/antigravity/v1beta/models/gemini-test:generateContent", "x-goog-api-key"},
	} {
		t.Run(tc.family+"/"+tc.model, func(t *testing.T) {
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if strings.HasPrefix(tc.model, "muse-") && body["model"] != tc.model {
					t.Error("Muse model lost during conversion")
				}
				path := tc.path
				stream := body["stream"] == true || r.URL.Query().Get("alt") == "sse"
				if stream {
					w.Header().Set("Content-Type", "text/event-stream")
					path = strings.Replace(path, ":generateContent", ":streamGenerateContent", 1)
				}
				auth := "test-key"
				if tc.header == "Authorization" {
					auth = "Bearer " + auth
				}
				if r.URL.Path != path || r.Header.Get(tc.header) != auth {
					t.Error("unexpected endpoint or authorization", r.URL.Path)
				}
				var output string
				switch tc.header {
				case "x-api-key":
					output = `{"type":"message","content":[{"type":"text","text":"ack"}],"stop_reason":"end_turn"}`
					if stream {
						output = "data: " + `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ack"}}` + "\n\ndata: " + `{"type":"message_stop"}` + "\n\n"
					}
				case "Authorization":
					output = `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"ack"}]}]}`
					if stream {
						output = "data: " + `{"type":"response.output_text.delta","delta":"ack"}` + "\n\ndata: " + `{"type":"response.completed","response":{"status":"completed"}}` + "\n\n"
					}
				default:
					output = `{"candidates":[{"content":{"parts":[{"text":"ack"}]},"finishReason":"STOP"}]}`
					if stream {
						output = "data: " + output + "\n\n"
					}
				}
				io.WriteString(w, output)
			}))
			defer up.Close()
			c := NewFor(tc.family, up.URL+tc.base, Config{Timeout: time.Second})
			cred, err := c.DecodeCredential([]byte(`{"api_key":"test-key","models":["` + tc.model + `"]}`))
			if err != nil {
				t.Fatal(err)
			}
			initialBase := cred.Field("base_url")
			req := &provider.ChatRequest{Model: tc.model, Messages: []provider.Message{{Role: "user", Content: json.RawMessage(`"test"`)}}}
			r, err := c.ChatNonStream(t.Context(), cred, req)
			if err != nil || r.Message.ContentText() != "ack" {
				t.Fatal(err)
			}
			stream, err := c.ChatStream(t.Context(), cred, req)
			if err != nil {
				t.Fatal(err)
			}
			defer stream.Close()
			raw, err := io.ReadAll(stream.Body)
			if err != nil || !strings.Contains(string(raw), "ack") || !strings.Contains(string(raw), "[DONE]") {
				t.Fatal(err, string(raw))
			}
			if cred.Field("base_url") != initialBase {
				t.Fatal("base URL mutated")
			}
		})
	}
}

func TestTypeSafeSystemOne(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Error("missing auth")
		}
		if r.URL.Path == "/v1/models" {
			io.WriteString(w, `{"models":[{"name":"jev-latest"}]}`)
			return
		}
		var body map[string]any
		if r.URL.Path != "/v1/systemone" || json.NewDecoder(r.Body).Decode(&body) != nil || body["model"] != "jev-latest" {
			t.Error("invalid request")
		}
		if body["state"] == "bad" {
			io.WriteString(w, `{"model":"jev","answers":{"test":{"type":"noul","noul":3}}}`)
			return
		}
		io.WriteString(w, `{"model":"jev","answers":{"test":{"type":"noul","noul":0.85}},"usage":{"input_tokens":3,"output_tokens":1}}`)
	}))
	defer up.Close()
	c := NewFor("typesafe", up.URL+"/v1", Config{Timeout: time.Second})
	cred, _ := c.DecodeCredential([]byte(`{"api_key":"test-key"}`))
	models, err := c.FetchCatalog(t.Context(), cred)
	if err != nil || len(models) != 1 || models[0].NativeModel != "jev-latest" {
		t.Fatal(models, err)
	}
	req := &provider.ChatRequest{Model: "jev-latest", Messages: []provider.Message{{Role: "user"}}}
	for _, state := range []string{"bad", "ok"} {
		req.Messages[0].Content, _ = json.Marshal(`{"state":"` + state + `","model":"ignored","questions":{"test":{"type":"noul","instructions":"Is this OK?"}}}`)
		r, err := c.ChatNonStream(t.Context(), cred, req)
		if state == "bad" {
			if err == nil {
				t.Fatal("accepted invalid probability")
			}
			continue
		}
		if err != nil || r.Usage.TotalTokens != 4 || !strings.Contains(r.Message.ContentText(), "0.85") {
			t.Fatal(err)
		}
	}
	stream, err := c.ChatStream(t.Context(), cred, req)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	raw, err := io.ReadAll(stream.Body)
	if err != nil || !strings.Contains(string(raw), "0.85") || !strings.Contains(string(raw), "[DONE]") {
		t.Fatal(err)
	}
	req.Messages[0].Content = json.RawMessage(`"hello"`)
	if _, err := c.ChatNonStream(t.Context(), cred, req); err == nil {
		t.Fatal("accepted plain chat")
	}
}

func TestProtocolCatalogFilter(t *testing.T) {
	catalog := `{"data":[{"id":"gpt-demo","api":{"responses":{}},"modalities":{"input":["text","image/png"],"output":["text"]},"limit":{"context":8192,"output":256},"capabilities":{"reasoning":{"supported":true},"tools":{"supported":true}}},{"id":"image-only","api":{"images":{}}},{"id":"jev","api":{"systemone":{}}},{"id":"claude-new","api":{"responses":{}}}]}`
	models, err := decodeCatalog(strings.NewReader(catalog), "opencode-zen")
	if err != nil || len(models) != 1 || models[0].ContextWindow != 8192 || !models[0].Images || !models[0].Tools || !models[0].Reasoning {
		t.Fatal(err, models)
	}
	models, err = decodeCatalog(strings.NewReader(`{"data":[{"id":"claude-test","supported_endpoints":["/messages"]},{"id":"x","supported_endpoints":["/responses"]}]}`), "command-code")
	if err != nil || len(models) != 1 || models[0].NativeModel != "claude-test" {
		t.Fatal(err, models)
	}
}
