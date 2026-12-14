package compatible

import (
	"encoding/json"
	"github.com/relaypool/relaypool/internal/provider"
	"testing"
)

func TestParallelChoiceCompatible(t *testing.T) {
	parallel := false
	req := &provider.ChatRequest{Model: "m", ToolChoice: json.RawMessage(`{"type":"tool","name":"lookup","disable_parallel_tool_use":true}`), ParallelToolCalls: &parallel}
	body, err := chatBody(req, true)
	var doc map[string]any
	if err != nil || json.Unmarshal(body, &doc) != nil || doc["parallel_tool_calls"] != false || doc["tool_choice"].(map[string]any)["type"] != "function" {
		t.Fatal(err, string(body))
	}
}
