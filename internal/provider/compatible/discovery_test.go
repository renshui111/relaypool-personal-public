package compatible

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDiscoveryFormats(t *testing.T) {
	for _, tc := range []struct {
		name, body               string
		context, output          int
		tools, vision, reasoning bool
	}{
		{"together", `[{"id":"m","type":"chat","context_length":8192},{"id":"m"},{"id":"no","type":"embedding"}]`, 8192, 0, false, false, false},
		{"openrouter", `{"data":[{"id":"m","context_length":32000,"top_provider":{"max_completion_tokens":2000},"architecture":{"input_modalities":["image","text"]},"supported_parameters":["tools","reasoning_effort"]},{"id":"x","output_modalities":["image"]}]}`, 32000, 2000, true, true, true},
		{"huggingface", `{"data":[{"id":"m","providers":[{"status":"live","context_length":42000,"max_completion_tokens":1000,"supports_tools":true},{"status":"live","context_length":31000,"max_completion_tokens":2000,"supports_tools":false},{"status":"offline"}]},{"id":"x","providers":[{"status":"offline"}]}]}`, 31000, 1000, false, false, false},
		{"chutes", `{"data":[{"id":"m","supported_features":["tools","reasoning"],"max_output_length":200}]}`, 0, 200, true, false, true},
		{"deepinfra", `{"data":[{"id":"m","metadata":{"tags":["vision","chat","reasoning"],"context_length":4096,"max_tokens":500}},{"id":"skip","metadata":{"tags":["stt"]}}]}`, 4096, 500, false, true, true},
		{"novita", `{"data":[{"id":"m","context_size":123,"max_output_tokens":10,"features":["function-calling","reasoning"]}]}`, 123, 10, true, false, true},
		{"nvidia", `{"data":[{"id":"m"},{"id":"nvidia/embed-qa-4"},{"id":"nvidia/nvclip"}]}`, 0, 0, false, false, false},
		{"mistral", `{"data":[{"id":"m","capabilities":{"completion_chat":true,"function_calling":true,"vision":true},"max_context_length":8000},{"id":"inactive","active":false},{"id":"x","capabilities":{"completion_chat":false}}]}`, 8000, 0, true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			models, err := decodeCatalog(strings.NewReader(tc.body), tc.name)
			if err != nil || len(models) != 1 {
				t.Fatal(models, err)
			}
			m := models[0]
			if m.NativeModel != "m" || m.ContextWindow != tc.context || m.MaxOutput != tc.output || m.Tools != tc.tools || m.Images != tc.vision || m.Reasoning != tc.reasoning {
				t.Fatal(m)
			}
		})
	}
	for _, bad := range []string{`{}`, `{"data":null}`, `[] trailing`, `{"error":"synthetic-secret"}`} {
		if _, err := decodeCatalog(strings.NewReader(bad), ""); err == nil || strings.Contains(err.Error(), "synthetic-secret") {
			t.Fatal("bad response not rejected safely", err)
		}
	}
}

func TestQuotaByChannel(t *testing.T) {
	for _, tc := range []struct {
		family, path, body, state string
		remaining                 float64
	}{
		{"deepseek", "/user/balance", `{"is_available":false,"balance_infos":[{"currency":"CNY","total_balance":"0.00","granted_balance":"0","topped_up_balance":"0"}]}`, "ok", 0},
		{"kimi", "/users/me/balance", `{"data":{"available_balance":12.3,"cash_balance":10,"voucher_balance":2.3}}`, "ok", 12.3},
		{"siliconflow", "/user/info", `{"code":20000,"status":true,"data":{"totalBalance":"14.75","email":"private@example.com"}}`, "ok", 14.75},
		{"openrouter", "/key", `{"data":{"limit":40,"limit_remaining":10,"usage":30,"usage_daily":3,"usage_monthly":5}}`, "ok", 10},
		{"openrouter", "/key", `{"data":{"limit":null,"limit_remaining":null,"usage":4}}`, "ok", -1},
		{"kimi", "/users/me/balance", `{"data":{}}`, "unknown", 0},
		{"siliconflow", "/user/info", `{"code":40000,"status":false,"data":{"totalBalance":9}}`, "error", 0},
		{"deepseek", "/user/balance", `{"balance_infos":[{"currency":"USD","total_balance":"bad"}]}`, "error", 0},
	} {
		t.Run(tc.family, func(t *testing.T) {
			fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/test"+tc.path || r.Header.Get("Authorization") != "Bearer synthetic" {
					t.Error("wrong quota request")
				}
				io.WriteString(w, tc.body)
			}))
			defer fake.Close()
			c := NewFor(tc.family, fake.URL+"/test", Config{})
			cred, err := c.DecodeCredential([]byte(`{"api_key":"synthetic"}`))
			if err != nil || !c.SupportsQuota() {
				t.Fatal(err)
			}
			got, err := c.FetchQuota(context.Background(), cred)
			if tc.state == "error" {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil || got.State != tc.state || strings.Contains(got.Message, "private@example.com") {
				t.Fatal(got, err)
			}
			if tc.state == "unknown" {
				if len(got.Amounts) != 0 {
					t.Fatal(got)
				}
				return
			}
			if len(got.Amounts) != 1 {
				t.Fatal(got)
			}
			a := got.Amounts[0]
			if tc.remaining == -1 {
				if a.Remaining != nil || a.Total != nil || a.Used == nil || *a.Used != 4 {
					t.Fatal(a)
				}
			} else if a.Remaining == nil || *a.Remaining != tc.remaining {
				t.Fatal(a)
			}
		})
	}
	c := New(Config{})
	cred, e := c.DecodeCredential([]byte(`{"base_url":"https://example.invalid/v1","api_key":"test"}`))
	if e != nil {
		t.Fatal(e)
	}
	if q, e := c.FetchQuota(t.Context(), cred); e != nil || q.State != "unsupported" {
		t.Fatal("arbitrary gateway must not assume quota API")
	}
}
