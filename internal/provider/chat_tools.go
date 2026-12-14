package provider

import "encoding/json"

// ChatFunctionTools normalizes flat Responses and Messages functions.
// Preserve built-in tools and already nested Chat Completions declarations.
func ChatFunctionTools(raw json.RawMessage) json.RawMessage {
	var tools []map[string]any
	if json.Unmarshal(raw, &tools) != nil {
		return raw
	}
	for i, tool := range tools {
		if _, nested := tool["function"]; nested {
			continue
		}
		if kind, _ := tool["type"].(string); kind != "" && kind != "function" && !(kind == "custom" && tool["input_schema"] != nil) {
			continue
		}
		fn := map[string]any{}
		if name, ok := tool["name"]; ok {
			fn["name"] = name
		}
		if desc, ok := tool["description"]; ok {
			fn["description"] = desc
		}
		if schema, ok := tool["input_schema"]; ok {
			fn["parameters"] = schema
		} else if schema, ok := tool["parameters"]; ok {
			fn["parameters"] = schema
		}
		if strict, ok := tool["strict"]; ok {
			fn["strict"] = strict
		}
		tools[i] = map[string]any{"type": "function", "function": fn}
	}
	encoded, err := json.Marshal(tools)
	if err != nil {
		return raw
	}
	return encoded
}
