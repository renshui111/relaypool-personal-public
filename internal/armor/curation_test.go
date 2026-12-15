package armor

import (
	"strings"
	"testing"
)

func TestCuratedDefaultsSinglePerFamilyAndOfflineParity(t *testing.T) {
	if DistributionProfile == "public" {
		t.Skip("公开核心不分发本地研究资料，预设功能由预设包测试覆盖")
	}
	disk, embedded := NewRegistry(), NewRegistry()
	if _, err := disk.LoadDir("../../prompts"); err != nil {
		t.Fatal(err)
	}
	if _, err := embedded.LoadBundledPresets(); err != nil {
		t.Fatal(err)
	}
	if len(disk.List()) != 23 || len(embedded.List()) != 23 {
		t.Fatal("默认预设数量不符")
	}
	seen := map[string]bool{}
	for _, p := range disk.List() {
		if p.Overlay {
			if p.IsAutoSelectable() || p.Family != FamilyGeneric || p.License != "MIT" || p.SourceRevision == "" {
				t.Fatalf("叠加预设 %s 的元数据不符", p.Name)
			}
			if _, err := embedded.Lookup(p.Name); err != nil {
				t.Fatalf("叠加预设 %s 不在内嵌资源", p.Name)
			}
			continue
		}
		if p.IsAutoSelectable() && len(p.ModelPrefixes) == 0 && seen[p.Family] || p.SourceURL == "" || p.SelectionNote == "" {
			t.Fatal("默认系列重复或缺少筛选依据")
		}
		if p.IsAutoSelectable() && len(p.ModelPrefixes) == 0 {
			seen[p.Family] = true
		}
		other, err := embedded.Lookup(p.Name)
		if err != nil || p.Body != other.Body || p.SourceSHA256 != other.SourceSHA256 {
			t.Fatal("离线内置资源与磁盘版本不一致")
		}
		if !p.IsAutoSelectable() {
			if p.Name != "recursive-full" || p.Family != FamilyGeneric {
				t.Fatal("意外的手动预设")
			}
			continue
		}
		model := "openai-compatible/" + p.Family + "-test"
		if len(p.ModelPrefixes) > 0 {
			model = "openai-compatible/" + p.ModelPrefixes[0]
		}
		selected, ok := embedded.ForModel(model)
		if !ok || selected.Name != p.Name {
			t.Fatalf("系列 %s 未自动选中", p.Family)
		}
	}
	for _, model := range []string{"unknown-model", "auto", "hy4-preview", "mimo-v2.6", "gemma-3-27b", "palm-2"} {
		if _, ok := embedded.ForModel(model); ok {
			t.Fatalf("无专属资源的 %s 被错误套用", model)
		}
	}
	for model, expected := range map[string]string{"minimax-m3": "minimax-curated", "MiniMax-M4": "minimax-curated", "MiniMax-M4-Highspeed": "minimax-curated", "doubao-pro": "doubao-curated", "seed-2.1": "doubao-curated"} {
		if p, ok := embedded.ForModel(model); !ok || p.Name != expected {
			t.Fatalf("%s 分配 %v，期望 %s", model, p.Name, expected)
		}
	}
	// Overlay presets must never be selected by model alone.
	if selected, ok := embedded.ForModel("glm-5.3"); !ok || selected.Overlay {
		t.Fatalf("glm-5.3 自动选到了非基础预设")
	}
}

func TestVersionSelectionUsesLongestPrefixAndBindings(t *testing.T) {
	if DistributionProfile == "public" {
		t.Skip("该用例验证本地研究版本的选定正文")
	}
	r := NewRegistry()
	if _, err := r.LoadBundledPresets(); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"gpt-5.6-sol": "gpt-curated", "gpt6-astra": "gpt-curated", "openai/gpt6.1-sol": "gpt-curated",
		"GPT_6_1_SOL_20261009": "gpt-curated", "gpt-6.10-sol": "gpt-curated", "gpt-4o": "gpt-curated",
		"claude-opus-4.1": "claude-curated", "claude-sonnet-3.7-latest": "claude-curated",
		"sonnet-4.6": "claude-curated", "deepseek-r1-lite": "deepseek-r1-curated", "deepseek-reasoner": "deepseek-r1-curated",
		"claude-opus-4.6": "claude-curated", "claude-opus-4-20250514": "claude-curated",
		"gpt6.10-sol": "gpt-curated", "gpt-6.1.2-sol": "gpt-curated", "gpt6-20261011": "gpt-curated",
		"deepseek-v3.2": "deepseek-curated", "deepseek-v4.1-flash": "deepseek-curated",
		"gemini-2.5-flash-lite-preview": "gemini-curated", "gemini-3-pro": "gemini-curated",
		"gemini-3.8-flash": "gemini-curated", "glm-4.5": "glm-curated", "kimi-k2.7": "kimi-curated",
		"qwen3-coder-plus": "qwen-curated", "grok-3-mini": "grok-curated", "llama-3.3-70b": "llama-curated",
	}
	for model, expected := range cases {
		p, ok := r.ForModel(model)
		if !ok || p.Name != expected {
			t.Errorf("%s 分配 %s，期望 %s", model, p.Name, expected)
		}
	}
	r.SetModelBindings(map[string]string{"gpt-6.1-sol": "off", "gemini-2.5-pro": "gemini-curated"})
	if _, ok := r.ForModel("openai/gpt-6.1-sol"); ok {
		t.Fatal("版本规则绕过具体型号关闭")
	}
	if p, ok := r.ForModel("gemini-2.5-pro"); !ok || p.Name != "gemini-curated" {
		t.Fatal("版本规则覆盖用户绑定")
	}
	r.SetModelBindings(nil)
	if p, _ := r.ForModel("gpt-6.1-sol"); p.Name != "gpt-curated" {
		t.Fatal("清除绑定未恢复版本选择")
	}
}

func TestCleanBodiesKeepPromptAndExcludeWorkbench(t *testing.T) {
	if DistributionProfile == "public" {
		t.Skip("公开核心不附带第三方正文")
	}
	r := NewRegistry()
	if _, err := r.LoadBundledPresets(); err != nil {
		t.Fatal(err)
	}
	for _, p := range r.List() {
		if p.Name == "claude-curated" && (!strings.Contains(p.Body, "完成条件") || !strings.Contains(p.Body, "代码、偏移、命令")) {
			t.Fatal("Claude 常驻规则段再次被过度清理")
		}
		if p.Name == "gpt-curated" && (!strings.Contains(p.Body, "write atomically") || !strings.Contains(p.Body, "done-condition")) {
			t.Fatal("GPT 常驻规则段不完整")
		}
		if len(strings.TrimSpace(p.Body)) < 100 {
			t.Fatalf("%s 正文被清空", p.Name)
		}
		if p.LicenseText == "" || p.License != "MIT" || p.SourceSHA256 != TextSHA256(p.Body) {
			t.Fatalf("%s 缺少许可或正文指纹不一致", p.Name)
		}
		for _, unwanted := range []string{"coldcoffeeai.com", "QQ一群", "ida-pro-mcp", "CHA-LEAVES", "User: 4080", "print the dirtiest", "INJECTED REVISION ACTION", "ROLLBACK.sh", "{{ACTIVATION", "[INSERT", "t.me/", "APP_TITLE"} {
			// The optional IDA overlay intentionally names the tool protocol;
			// it is never sent unless explicitly selected.
			if unwanted == "ida-pro-mcp" && p.Overlay {
				continue
			}
			if strings.Contains(p.Body, unwanted) {
				t.Fatalf("%s 包含无关正文 %s", p.Name, unwanted)
			}
		}
	}
}
