package modelid

import "testing"

func TestAnalyzeCrossPlatformEquivalenceAndHierarchy(t *testing.T) {
	// 1. Cross-platform naming aliases of the SAME underlying core model must converge.
	if a, b := Analyze("workbuddy", "deepseek-v4.1-flash"), Analyze("codearts", "deepseek-v4.1-flash-1017"); a.CoreID != "deepseek-v4.1-flash" || b.CoreID != a.CoreID {
		t.Fatalf("deepseek-v4.1-flash aliases failed to unify: a=%+v b=%+v", a, b)
	}
	if a, b := Analyze("workbuddy", "deepseek-v3-2-volc"), Analyze("deepseek", "deepseek-ai/DeepSeek_V3_2"); a.CoreID != "deepseek-v3.2" || b.CoreID != "deepseek-v3.2" {
		t.Fatalf("deepseek-v3.2 hosting aliases failed to unify: a=%+v b=%+v", a, b)
	}
	if a, b := Analyze("workbuddy", "hy4flash"), Analyze("workbuddy", "hy4flash-free"); a.CoreID != "hunyuan-4-flash" || b.CoreID != "hunyuan-4-flash" {
		t.Fatalf("hy4flash aliases failed to unify: a=%+v b=%+v", a, b)
	}
	if got := Analyze("claude", "claude-3-5-sonnet-20241022"); got.CoreID != "claude-sonnet-3.5" || got.CategoryID != "claude" || got.Subcategory != "Claude 3.7 / 3.5 系列" {
		t.Fatalf("claude snapshot taxonomy mismatch: %+v", got)
	}
	if got := Analyze("openai", "gpt-4.1-2025-04-14"); got.CoreID != "gpt-4.1" || got.CategoryID != "openai" {
		t.Fatalf("gpt-4.1 date taxonomy mismatch: %+v", got)
	}

	// 2. Distinct model variants / sizes must NEVER be merged.
	pairs := [][2]string{
		{"deepseek-v4-flash", "deepseek-v4-pro"},
		{"deepseek-v4-flash", "deepseek-v4.1-flash"},
		{"glm-5.2", "glm-5.2-harmony"},
		{"kimi-k3.1", "kimi-k3.1-pro"},
		{"qwen3-32b", "qwen3-235b-a22b"},
		{"hunyuan-4-std", "hunyuan-4-flash"},
	}
	for _, p := range pairs {
		if a, b := Analyze("workbuddy", p[0]), Analyze("workbuddy", p[1]); a.CoreID == b.CoreID {
			t.Fatalf("incorrectly merged distinct variants %v -> %q", p, a.CoreID)
		}
	}

	// 3. Separate media & routing tiers cleanly out of text LLM families.
	if got := Analyze("workbuddy", "kling-video-v3"); got.CategoryID != "media" || got.Subcategory != "视频生成" {
		t.Fatalf("unexpected media taxonomy: %+v", got)
	}
	if got := Analyze("workbuddy", "hunyuan-image-alpha-edit"); got.CategoryID != "media" || got.Subcategory != "图像生成与编辑" {
		t.Fatalf("unexpected image taxonomy: %+v", got)
	}
	if got := Analyze("workbuddy", "auto"); got.CategoryID != "routing" || got.RoutableID != "workbuddy/auto" {
		t.Fatalf("unexpected routing taxonomy: %+v", got)
	}

	// 4. Third-party wrapper formats (Bedrock dot prefixes, OpenRouter colon tags, Vertex @dates, Fireworks paths).
	wrapperCases := []struct {
		raw      string
		wantCore string
		wantCat  string
	}{
		{"us.anthropic.claude-3-5-sonnet-20241022-v2:0", "claude-sonnet-3.5", "claude"},
		{"global.anthropic.claude-sonnet-4-5-20250929-v1:0", "claude-sonnet-4.5", "claude"},
		{"claude-sonnet-4@20250514", "claude-sonnet-4", "claude"},
		{"deepseek/deepseek-r1:free", "deepseek-r1", "deepseek"},
		{"accounts/fireworks/models/deepseek-v3-0324", "deepseek-v3", "deepseek"},
		{"meta-llama/Meta-Llama-3.3-70B-Instruct:free", "llama-3.3-70b-instruct", "llama"},
		{"mistralai/codestral-2501", "codestral-2501", "mistral"},
		{"baidu/ernie-4.5-turbo", "ernie-4.5-turbo", "ernie"},
		{"BAAI/bge-m3", "bge-m3", "specialized"},
		{"text-embedding-3-large", "text-embedding-3-large", "specialized"},
		// Binary capacity suffix like 1024 must NOT be mistaken for Oct 24 snapshot date.
		{"custom-embed-1024", "custom-embed-1024", "specialized"},
	}
	for _, tc := range wrapperCases {
		got := Analyze("openai-compatible", tc.raw)
		if got.CoreID != tc.wantCore || got.CategoryID != tc.wantCat {
			t.Fatalf("wrapper %q -> %+v, want core=%q cat=%q", tc.raw, got, tc.wantCore, tc.wantCat)
		}
	}
}
