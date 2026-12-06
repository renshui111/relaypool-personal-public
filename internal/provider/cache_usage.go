package provider

import (
	"encoding/json"
	"math"
)

// InputCache is one upstream usage sample. Input includes reads and writes.
type InputCache struct{ Read, Input int64 }

func tokenCount(value any) (int64, bool) {
	switch n := value.(type) {
	case int:
		return int64(n), n >= 0
	case json.Number:
		v, err := n.Int64()
		return v, err == nil && v >= 0
	case float64:
		return int64(n), n >= 0 && n < math.MaxInt64 && math.Trunc(n) == n
	}
	return 0, false
}

// ReportedCache pairs a cache read count with the input total from the same report.
func ReportedCache(m map[string]any) *InputCache {
	var read, input any
	switch {
	case m["cache_read_input_tokens"] != nil:
		hit, ok := tokenCount(m["cache_read_input_tokens"])
		base, valid := tokenCount(m["input_tokens"])
		var written int64
		if value, exists := m["cache_creation_input_tokens"]; exists {
			var ok bool
			written, ok = tokenCount(value)
			if !ok {
				return nil
			}
		}
		if !ok || !valid || hit > math.MaxInt64-base || written > math.MaxInt64-base-hit {
			return nil
		}
		return &InputCache{Read: hit, Input: base + hit + written}
	case m["cachedContentTokenCount"] != nil:
		read, input = m["cachedContentTokenCount"], m["promptTokenCount"]
	case m["input_tokens_details"] != nil:
		details, _ := m["input_tokens_details"].(map[string]any)
		read, input = details["cached_tokens"], m["input_tokens"]
	default:
		details, _ := m["prompt_tokens_details"].(map[string]any)
		read, input = details["cached_tokens"], m["prompt_tokens"]
		if read == nil {
			read = m["prompt_cache_hit_tokens"]
		}
	}
	hit, ok := tokenCount(read)
	total, valid := tokenCount(input)
	if !ok || !valid || hit > total {
		return nil
	}
	return &InputCache{Read: hit, Input: total}
}
