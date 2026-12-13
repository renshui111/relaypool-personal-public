package native

import (
	"encoding/json"
	"testing"
)

func TestBlockedPartialOutputIsNotProof(t *testing.T) {
	for _, tc := range []struct{ family, body string }{
		{"claude", `{"type":"message","content":[{"type":"text","text":"partial"}],"stop_reason":"refusal"}`},
		{"gemini", `{"candidates":[{"content":{"parts":[{"text":"partial"}]},"finishReason":"SAFETY"}]}`},
		{"openai", `{"status":"incomplete","incomplete_details":{"reason":"content_filter"},"output":[{"type":"message","content":[{"type":"output_text","text":"partial"}]}]}`},
	} {
		t.Run(tc.family, func(t *testing.T) {
			var body map[string]any
			if err := json.Unmarshal([]byte(tc.body), &body); err != nil {
				t.Fatal(err)
			}
			r, err := convertResult(tc.family, body, "test")
			if err != nil || r.HasOutput() || r.FinishReason != "content_filter" {
				t.Fatal(r, err)
			}
		})
	}
}
