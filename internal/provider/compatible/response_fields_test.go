package compatible

import (
	"encoding/json"
	"testing"

	"github.com/relaypool/relaypool/internal/provider"
)

func TestPreserveUnrecognizedResponseFields(t *testing.T) {
	client := NewFor("mistral", "", Config{})
	for _, raw := range []string{
		`[{"type":"text","text":"x"},{"type":"image_url","image_url":"https://example.org/i"}]`,
		`[{"type":"thinking","thinking":null}]`, `null`, `[]`,
	} {
		value, reason := client.responseFields(json.RawMessage(raw), json.RawMessage(`"other"`), "original")
		if string(value) != raw || reason != "original" {
			t.Errorf("changed content or canonical field: %s %s", value, reason)
		}
	}
	var frame map[string]any
	if err := json.Unmarshal([]byte(`{"choices":[{"delta":{"content":[{"type":"reference","id":"ref"}],"reasoning":{"type":"opaque"}}}]}`), &frame); err != nil {
		t.Fatal(err)
	}
	if client.normalizeChunk(frame) {
		t.Fatal("unknown block should pass through")
	}
}

func TestCompletionLimitParameterMapping(t *testing.T) {
	maxTokens := 128
	for _, family := range []string{"mimo", "chutes", "groq", Family} {
		body, err := chatBodyFor(&provider.ChatRequest{Model: "sample", MaxTokens: &maxTokens, Raw: json.RawMessage(`{"max_completion_tokens":128}`)}, true, family)
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err = json.Unmarshal(body, &got); err != nil {
			t.Fatal(err)
		}
		keep, drop := "max_completion_tokens", "max_tokens"
		if family == "mimo" || family == "chutes" {
			keep, drop = drop, keep
		}
		if got[keep] != float64(128) || got[drop] != nil {
			t.Fatalf("%s: %s", family, body)
		}
	}
}
