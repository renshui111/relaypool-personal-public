package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Offline reduced cases for the alternate wire shapes exercised by the
// opt-in SDK fixtures. Preserve whitespace and avoid losing usage after stop.
func TestCompatibleReplyFields(t *testing.T) {
	for _, family := range []string{"groq", "cerebras", "mistral"} {
		t.Run(family, func(t *testing.T) {
			message := `{"role":"assistant","content":" answer ","reasoning":" detail "}`
			if family == "mistral" {
				message = `{"role":"assistant","content":[{"type":"thinking","thinking":[{"type":"text","text":" detail "}]},{"type":"text","text":" ans"},{"type":"text","text":"wer "}]}`
			}
			const usage = `{"prompt_tokens":4,"completion_tokens":2,"total_tokens":6}`
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct{ Stream bool }
				if json.NewDecoder(r.Body).Decode(&req) != nil {
					t.Error("bad request")
					w.WriteHeader(400)
					return
				}
				if !req.Stream {
					io.WriteString(w, `{"choices":[{"message":`+message+`,"finish_reason":"stop"}],"usage":`+usage+`}`)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				w.Write(sseWrite([]byte(`{"choices":[{"index":0,"delta":` + message + `,"finish_reason":"stop"}],"created":9007199254740993}`)))
				w.Write(sseWrite([]byte(`{"choices":[],"usage":` + usage + `}`)))
				w.Write(sseWrite([]byte("[DONE]")))
			}))
			defer upstream.Close()
			s := newTestServerNoAdapter(t)
			createPlatformAccount(t, s, family, map[string]any{"api_key": "sample-only", "base_url": upstream.URL, "models": []string{"test"}})
			for _, stream := range []bool{false, true} {
				req := map[string]any{"model": family + "/test", "messages": []any{map[string]string{"role": "user", "content": "sample"}}, "stream": stream}
				res := callComplete(t, s, "POST", "/v1/chat/completions", string(mustJSON(req)))
				data := res.Body.String()
				if res.Code != 200 || !strings.Contains(data, `"content":" answer "`) || !strings.Contains(data, `"reasoning_content":" detail "`) || !strings.Contains(data, `"total_tokens":6`) {
					t.Fatal(data)
				}
				if stream && (!strings.Contains(data, "9007199254740993") || strings.Count(data, "[DONE]") != 1) {
					t.Fatal(data)
				}
			}
		})
	}
}
