package native

import (
	"encoding/json"
	"github.com/relaypool/relaypool/internal/provider"
	"testing"
)

func TestParallelChoiceNative(t *testing.T) {
	parallel := false
	for _, choice := range []string{"", `"required"`, `{"type":"function","name":"lookup"}`, `{"type":"function","function":{"name":"lookup"}}`} {
		req := &provider.ChatRequest{Model: "model", Tools: json.RawMessage(`[{"type":"function","function":{"name":"lookup","parameters":{"type":"object"}}}]`), ToolChoice: json.RawMessage(choice), ParallelToolCalls: &parallel}
		body, err := claudeBody(req, false)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			ToolChoice struct {
				Type, Name string
				Disable    bool `json:"disable_parallel_tool_use"`
			} `json:"tool_choice"`
		}
		if json.Unmarshal(body, &doc) != nil || !doc.ToolChoice.Disable || choice == "" && doc.ToolChoice.Type != "auto" || choice == `"required"` && doc.ToolChoice.Type != "any" || len(choice) > 12 && doc.ToolChoice.Name != "lookup" {
			t.Fatal(string(body))
		}
		body, err = responsesBody(req, false, false)
		var output map[string]any
		if err != nil || json.Unmarshal(body, &output) != nil || output["parallel_tool_calls"] != false {
			t.Fatal(err, string(body))
		}
	}
}
