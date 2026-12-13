//go:build sdkfixtures

package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Opt-in wire compatibility check against the Vercel AI SDK's Apache-2.0
// test data. Only JSON data from a pinned commit is read. All authenticated
// calls go to a local test server using a synthetic key.
const vercelFixtures = "https://raw.githubusercontent.com/vercel/ai/2c6308e770ace7cbce9d83e953e123571b5119ba/packages/"

func fetchSDKSample(t *testing.T, path string, streaming bool) []byte {
	t.Helper()
	suffix := ".json"
	if streaming {
		suffix = ".chunks.txt"
	}
	client := http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Get(vercelFixtures + path + suffix)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("fixture HTTP %d for %s", res.StatusCode, path)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if err != nil {
		t.Fatal(err)
	}
	if !streaming {
		if !json.Valid(data) {
			t.Fatal("invalid fixture")
		}
		return data
	}
	var sse bytes.Buffer
	for line := range bytes.SplitSeq(data, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		if !json.Valid(line) {
			t.Fatal("invalid fixture line")
		}
		sse.Write(sseWrite(line))
	}
	if !strings.HasPrefix(path, "google/") && !strings.HasPrefix(path, "anthropic/") && !strings.HasPrefix(path, "openai/") {
		sse.WriteString("data: [DONE]\n\n")
	}
	return sse.Bytes()
}

func TestSDKFixtures(t *testing.T) {
	// Counts are pinned to each recorded response. The streaming and
	// non-streaming samples are independent upstream generations.
	for _, tc := range []struct {
		family, path   string
		normal, stream int
		want           string
	}{
		{"qwen", "alibaba/src/__fixtures__/alibaba-text", 1082, 797, "text"},
		{"qwen", "alibaba/src/__fixtures__/alibaba-reasoning", 1692, 1379, "text+reasoning"},
		{"qwen", "alibaba/src/__fixtures__/alibaba-tool-call", 317, 317, "tool"},
		{"claude", "anthropic/src/__fixtures__/anthropic-text", 41, 42, "text"},
		{"cerebras", "cerebras/src/fixtures/cerebras-structured-output-tools.1", 387, 0, "tool+reasoning"},
		{"deepseek", "deepseek/src/chat/__fixtures__/deepseek-text", 313, 413, "text"},
		{"deepseek", "deepseek/src/chat/__fixtures__/deepseek-reasoning", 363, 237, "text+reasoning"},
		{"deepseek", "deepseek/src/chat/__fixtures__/deepseek-tool-call", 431, 422, "tool+reasoning"},
		{"gemini", "google/src/__fixtures__/google-text", 281, 217, "text"},
		{"gemini", "google/src/__fixtures__/google-reasoning", 320, 294, "text"},
		{"gemini", "google/src/__fixtures__/google-tool-call", 937, 89, "tool"},
		{"groq", "groq/src/__fixtures__/groq-text", 652, 707, "text"},
		{"groq", "groq/src/__fixtures__/groq-reasoning", 666, 1124, "text+reasoning"},
		{"groq", "groq/src/__fixtures__/groq-tool-call", 233, 225, "tool"},
		{"mistral", "mistral/src/__fixtures__/mistral-text", 447, 21, "text"},
		{"mistral", "mistral/src/__fixtures__/mistral-reasoning", 56, 56, "text+reasoning"},
		{"mistral", "mistral/src/__fixtures__/mistral-tool-call", 146, 146, "tool"},
		{"kimi", "moonshotai/src/__fixtures__/moonshotai-text", 14, 0, "text"},
		{"kimi", "moonshotai/src/__fixtures__/moonshotai-reasoning", 50, 0, "text+reasoning"},
		{"kimi", "moonshotai/src/__fixtures__/moonshotai-tool-call", 42, 42, "tool"},
		{"openai-compatible", "openai-compatible/src/chat/__fixtures__/xai-text", 334, 354, "text+reasoning"},
		{"openai", "openai/src/responses/__fixtures__/openai-phase.1", 7666, 7575, "text"},
		{"grok", "xai/src/__fixtures__/xai-text", 241, 303, "text+reasoning"},
	} {
		for _, mode := range []string{"normal", "stream"} {
			stream := mode == "stream"
			expected := tc.normal
			if stream {
				expected = tc.stream
			}
			if expected == 0 {
				continue
			}
			name := tc.path[strings.LastIndex(tc.path, "/")+1:]
			t.Run(tc.family+"/"+name+"/"+mode, func(t *testing.T) {
				t.Parallel()
				data := fetchSDKSample(t, tc.path, stream)
				fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method != http.MethodPost {
						t.Error("unexpected request", r.Method)
					}
					if stream {
						w.Header().Set("Content-Type", "text/event-stream")
					} else {
						w.Header().Set("Content-Type", "application/json")
					}
					w.Write(data)
				}))
				defer fake.Close()
				s := newTestServerNoAdapter(t)
				createPlatformAccount(t, s, tc.family, map[string]any{"api_key": "synthetic", "base_url": fake.URL + "/v1", "models": []string{"sample"}})
				req := map[string]any{"model": tc.family + "/sample", "messages": []any{map[string]string{"role": "user", "content": "sample"}}, "stream": stream}
				res := callComplete(t, s, "POST", "/v1/chat/completions", string(mustJSON(req)))
				if res.Code != 200 {
					t.Fatal("gateway response", res.Code)
				}
				checkSDKReply(t, res.Body.Bytes(), stream, expected, tc.want)
			})
		}
	}
}

func checkSDKReply(t *testing.T, body []byte, stream bool, expected int, want string) {
	t.Helper()
	total := 0
	got := map[string]bool{}
	consume := func(m map[string]any) {
		if u, ok := m["usage"].(map[string]any); ok {
			total = parseUsage(u).TotalTokens
		}
		for _, v := range choicesOf(m) {
			c := v.(map[string]any)
			part, _ := c["message"].(map[string]any)
			if stream {
				part, _ = c["delta"].(map[string]any)
			}
			if s, ok := part["content"].(string); ok && s != "" {
				got["text"] = true
			}
			if s, ok := part["reasoning_content"].(string); ok && s != "" {
				got["reasoning"] = true
			}
			if tools, ok := part["tool_calls"].([]any); ok && len(tools) > 0 {
				got["tool"] = true
			}
		}
	}
	if stream {
		reader := newSSEFrameReader(bytes.NewReader(body))
		for {
			f, err := reader.Next()
			if err != nil {
				t.Fatal("stream missing terminal marker", err)
			}
			if f.IsDone {
				break
			}
			consume(f.Parsed)
		}
	} else {
		var m map[string]any
		if err := json.Unmarshal(body, &m); err != nil {
			t.Fatal(err)
		}
		consume(m)
	}
	if total != expected {
		t.Errorf("usage.total_tokens=%d, want %d", total, expected)
	}
	for _, key := range strings.Split(want, "+") {
		if !got[key] {
			t.Errorf("missing %s", key)
		}
	}
}
