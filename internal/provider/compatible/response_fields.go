package compatible

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Mistral's Magistral models may emit arrays in both message.content and
// delta.content. Only flatten known text and thinking blocks. Preserve other
// arrays verbatim so e.g. multimodal data isn't silently discarded.
func mistralParts(parts []any) (string, string, bool) {
	if len(parts) == 0 {
		return "", "", false
	}
	var text, thinking strings.Builder
	for _, item := range parts {
		block, _ := item.(map[string]any)
		switch block["type"] {
		case "thinking":
			nested, ok := block["thinking"].([]any)
			if !ok {
				return "", "", false
			}
			for _, raw := range nested {
				part, _ := raw.(map[string]any)
				s, ok := part["text"].(string)
				if !ok || part["type"] != "text" {
					return "", "", false
				}
				thinking.WriteString(s)
			}
		case "text":
			s, ok := block["text"].(string)
			if !ok {
				return "", "", false
			}
			text.WriteString(s)
		default:
			return "", "", false
		}
	}
	return text.String(), thinking.String(), true
}

func (c *Client) responseFields(content, alias json.RawMessage, reasoning string) (json.RawMessage, string) {
	if c.family == "mistral" && bytes.HasPrefix(bytes.TrimSpace(content), []byte("[")) {
		var parts []any
		if json.Unmarshal(content, &parts) == nil {
			if text, thought, ok := mistralParts(parts); ok {
				content, _ = json.Marshal(text)
				if reasoning == "" {
					reasoning = thought
				}
			}
		}
	}
	if reasoning == "" && len(alias) > 0 {
		var value string
		if json.Unmarshal(alias, &value) == nil {
			reasoning = value
		}
	}
	return content, reasoning
}

// Called on the transport's decoded SSE frame. Leave the original bytes
// untouched unless an upstream-specific variant actually needs translation.
func (c *Client) normalizeChunk(frame map[string]any) bool {
	changed := false
	choices, _ := frame["choices"].([]any)
	for _, raw := range choices {
		choice, _ := raw.(map[string]any)
		delta, _ := choice["delta"].(map[string]any)
		reasoning, _ := delta["reasoning_content"].(string)
		if c.family == "mistral" {
			if parts, ok := delta["content"].([]any); ok {
				if text, thought, known := mistralParts(parts); known {
					if text == "" && thought != "" {
						delete(delta, "content")
					} else {
						delta["content"] = text
					}
					if reasoning == "" && thought != "" {
						reasoning = thought
						delta["reasoning_content"] = reasoning
					}
					changed = true
				}
			}
		}
		if alias, ok := delta["reasoning"].(string); ok && alias != "" && reasoning == "" {
			delta["reasoning_content"] = alias
			delete(delta, "reasoning")
			changed = true
		}
	}
	return changed
}
