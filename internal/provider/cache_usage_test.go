package provider

import (
	"encoding/json"
	"testing"
)

func TestReportedCache(t *testing.T) {
	for _, tc := range []struct {
		raw         string
		read, input int64
	}{
		{`{"prompt_tokens":100,"prompt_tokens_details":{"cached_tokens":0}}`, 0, 100},
		{`{"prompt_tokens":100,"prompt_cache_hit_tokens":30}`, 30, 100},
		{`{"input_tokens":100,"input_tokens_details":{"cached_tokens":9}}`, 9, 100},
		{`{"input_tokens":5,"cache_creation_input_tokens":3,"cache_read_input_tokens":12}`, 12, 20},
		{`{"promptTokenCount":45,"cachedContentTokenCount":15}`, 15, 45},
		{`{"prompt_tokens":100}`, -1, 0},
		{`{"prompt_tokens_details":{"cached_tokens":0}}`, -1, 0},
		{`{"prompt_tokens":3,"prompt_cache_hit_tokens":4}`, -1, 0},
	} {
		var m map[string]any
		if err := json.Unmarshal([]byte(tc.raw), &m); err != nil {
			t.Fatal(err)
		}
		got := ReportedCache(m)
		if tc.read < 0 {
			if got != nil {
				t.Fatal(tc, got)
			}
			continue
		}
		if got == nil || got.Read != tc.read || got.Input != tc.input {
			t.Fatal(tc, got)
		}
	}
}
