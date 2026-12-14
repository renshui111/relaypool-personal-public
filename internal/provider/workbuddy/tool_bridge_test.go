package workbuddy

import (
	"encoding/json"
	"github.com/relaypool/relaypool/internal/provider"
	"testing"
)

func TestParallelChoiceWorkBuddy(t *testing.T) {
	client := New(Config{})
	parallel := false
	for choice, want := range map[string]string{`{"type":"tool","name":"lookup"}`: "lookup", `{"type":"any"}`: "required", `"none"`: ""} {
		req := &provider.ChatRequest{Model: "model", Messages: []provider.Message{{Role: "user", Content: json.RawMessage(`"hi"`)}}, Tools: json.RawMessage(`[{"name":"lookup","input_schema":{"type":"object"},"strict":true}]`), ToolChoice: json.RawMessage(choice), ParallelToolCalls: &parallel}
		body, err := client.buildChatBody(Credential{}, req)
		var got map[string]any
		if err != nil || json.Unmarshal(body, &got) != nil {
			t.Fatal(err)
		}
		if want == "" {
			if got["tools"] != nil || got["parallel_tool_calls"] != nil {
				t.Fatal("stale parameters")
			}
			continue
		}
		fn := got["tools"].([]any)[0].(map[string]any)["function"].(map[string]any)
		if got["tool_choice"] != want || got["parallel_tool_calls"] != false || fn["strict"] != true || fn["parameters"] == nil {
			t.Fatal(string(body))
		}
	}
}
