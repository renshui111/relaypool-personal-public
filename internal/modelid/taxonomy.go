package modelid

import (
	"strings"
	"time"
	"unicode"
)

// Taxonomy describes a core model's normalized identity and its two-tier
// display hierarchy (major category -> subcategory) without changing routing's
// Canonical() semantics.
type Taxonomy struct {
	CoreID        string `json:"core_id"`
	DisplayName   string `json:"display_name"`
	CategoryID    string `json:"category_id"`
	CategoryLabel string `json:"category_label"`
	CategoryOrder int    `json:"category_order"`
	Subcategory   string `json:"subcategory"`
	RoutableID    string `json:"routable_id"`
}

var routingPolicyMeta = map[string]struct {
	sub  string
	name string
}{
	"auto":           {sub: "自动路由", name: "Auto 智能选型"},
	"default":        {sub: "均衡默认档", name: "Default 默认档"},
	"balanced-model": {sub: "均衡默认档", name: "Balanced 均衡档"},
	"fast-model":     {sub: "轻量与极速档", name: "Fast 极速档"},
	"lite":           {sub: "轻量与极速档", name: "Lite 轻量档"},
	"speed":          {sub: "轻量与极速档", name: "Speed 极速档"},
	"deep-model":     {sub: "深度思考档", name: "Deep 深度推理档"},
	"space-bunny":    {sub: "平台特色档", name: "Space Bunny"},
}

var hostingSuffixes = []string{
	"-volc", "-volcano", "-ark", "-maas", "-bailian", "-aliyun",
	"-huawei", "-codearts", "-officeace", "-siliconflow",
	"-bedrock", "-vertex", "-azure", "-groq", "-together", "-fireworks",
	"-openrouter", "-novita", "-deepinfra", "-nebius", "-cerebras", "-sambanova",
	"-latest", "-official", "-free", "-online", "-nitro",
}

var cloudRegionPrefixes = []string{
	"us.", "eu.", "ap.", "global.",
}

var cloudVendorPrefixes = []string{
	"anthropic.", "meta.", "mistral.", "deepseek.", "amazon.", "openai.", "google.", "cohere.", "ai21.",
}

var colonTagSuffixes = []string{
	"-v1:0", "-v2:0", "-v3:0",
	":free", ":thinking", ":latest", ":exacto", ":nitro", ":online", ":extended", ":floor", ":beta", ":0",
}

// Analyze maps a provider + native model string into its underlying core model
// ID (merging cross-platform snapshots/hosting aliases of the same model) and
// a clean two-tier taxonomy (major category -> subcategory).
func Analyze(provider, raw string) Taxonomy {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return Taxonomy{}
	}
	canon := Canonical(cleaned)
	if canon == "" {
		return Taxonomy{}
	}

	routable := canon
	bare := strings.ToLower(cleaned)
	// Strip leading bracket tags sometimes added by third-party aggregators (e.g. "[free] model").
	if strings.HasPrefix(bare, "[") {
		if end := strings.Index(bare, "]"); end > 0 && end < len(bare)-1 {
			bare = strings.TrimSpace(bare[end+1:])
		}
	}
	if idx := strings.LastIndex(bare, "/"); idx >= 0 && idx < len(bare)-1 {
		bare = strings.TrimSpace(bare[idx+1:])
	}
	bare = stripPlatformWrappers(bare)
	bare = Canonical(bare)

	if meta, ok := routingPolicyMeta[bare]; ok {
		if !strings.Contains(routable, "/") && bare != "space-bunny" && provider != "" {
			routable = provider + "/" + bare
		}
		return Taxonomy{
			CoreID:        bare,
			DisplayName:   meta.name,
			CategoryID:    "routing",
			CategoryLabel: "智能路由档位",
			CategoryOrder: 90,
			Subcategory:   meta.sub,
			RoutableID:    routable,
		}
	}

	core := canonicalCoreAlias(bare)
	catID, catLabel, catOrder, sub := classifyModel(core)

	return Taxonomy{
		CoreID:        core,
		DisplayName:   formatDisplayName(core),
		CategoryID:    catID,
		CategoryLabel: catLabel,
		CategoryOrder: catOrder,
		Subcategory:   sub,
		RoutableID:    routable,
	}
}

func stripPlatformWrappers(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, p := range cloudRegionPrefixes {
		if strings.HasPrefix(s, p) && len(s) > len(p)+2 {
			s = strings.TrimPrefix(s, p)
			break
		}
	}
	for _, p := range cloudVendorPrefixes {
		if strings.HasPrefix(s, p) && len(s) > len(p)+2 {
			s = strings.TrimPrefix(s, p)
			break
		}
	}
	for _, suf := range colonTagSuffixes {
		if strings.HasSuffix(s, suf) && len(s) > len(suf)+2 {
			s = strings.TrimSuffix(s, suf)
			break
		}
	}
	// Strip Vertex / aggregator @YYYYMMDD or @YYYY-MM-DD version pins.
	if at := strings.LastIndex(s, "@"); at > 2 {
		tag := s[at+1:]
		if tag == "latest" || isValidDateTag(tag) {
			s = s[:at]
		}
	}
	return s
}

func isValidDateTag(tag string) bool {
	if len(tag) == 8 && isAllDigits(tag) {
		_, err := time.Parse("20060102", tag)
		return err == nil
	}
	if len(tag) == 10 {
		_, err := time.Parse("2006-01-02", tag)
		return err == nil
	}
	return false
}

func canonicalCoreAlias(bare string) string {
	core := Canonical(bare)

	// Normalize WorkBuddy's Tencent Hunyuan 4 shorthand aliases (hy4*).
	switch core {
	case "hy4std", "hy4-std":
		core = "hunyuan-4-std"
	case "hy4flash", "hy4-flash", "hy4flash-free", "hy4-flash-free":
		core = "hunyuan-4-flash"
	case "hy4-preview-x", "hy4preview-x":
		core = "hunyuan-4-preview-x"
	default:
		if strings.HasPrefix(core, "hy4-") {
			core = "hunyuan-4-" + strings.TrimPrefix(core, "hy4-")
		} else if strings.HasPrefix(core, "hy4") && len(core) > 3 {
			core = "hunyuan-4-" + strings.TrimPrefix(core, "hy4")
		}
	}

	// Normalize reordered major-only Claude names (e.g. claude-4-sonnet -> claude-sonnet-4).
	for _, fam := range []string{"sonnet", "opus", "haiku"} {
		for _, maj := range []string{"4", "3"} {
			if strings.HasPrefix(core, "claude-"+maj+"-"+fam) {
				rest := strings.TrimPrefix(core, "claude-"+maj+"-"+fam)
				core = "claude-" + fam + "-" + maj + rest
			}
		}
	}

	// Normalize Meta Llama prefix across OpenRouter/Together/Fireworks/Bedrock.
	if strings.HasPrefix(core, "meta-llama-") && len(core) > len("meta-llama-")+2 {
		core = strings.TrimPrefix(core, "meta-")
	}

	// Strip trailing hosting/channel tags and release date snapshots (-YYYY-MM-DD, -YYYYMMDD, -MMDD)
	// so equivalent underlying models across platforms converge under one core ID.
	for {
		trimmed := stripOneAliasSuffix(core)
		if trimmed == core || trimmed == "" {
			break
		}
		core = trimmed
	}

	return Canonical(core)
}

func stripOneAliasSuffix(s string) string {
	for _, suf := range hostingSuffixes {
		if strings.HasSuffix(s, suf) && len(s) > len(suf)+2 {
			return strings.TrimSuffix(s, suf)
		}
	}
	parts := strings.Split(s, "-")
	n := len(parts)
	if n >= 4 {
		cand := strings.Join(parts[n-3:], "-")
		if len(parts[n-3]) == 4 && len(parts[n-2]) == 2 && len(parts[n-1]) == 2 {
			if _, err := time.Parse("2006-01-02", cand); err == nil {
				base := strings.Join(parts[:n-3], "-")
				if len(base) >= 3 {
					return base
				}
			}
		}
	}
	if n >= 2 {
		last := parts[n-1]
		base := strings.Join(parts[:n-1], "-")
		if len(base) >= 3 && isAllDigits(last) {
			if len(last) == 8 {
				if _, err := time.Parse("20060102", last); err == nil {
					return base
				}
			}
			// 4-digit MMDD snapshot tags such as deepseek-v4.1-flash-1017 or deepseek-r1-0528,
			// skipping common binary / capacity numbers such as 0128, 0256, 0512, 1024.
			if len(last) == 4 && len(base) >= 4 && last != "0128" && last != "0256" && last != "0512" && last != "1024" {
				if _, err := time.Parse("20060102", "2024"+last); err == nil {
					return base
				}
			}
		}
	}
	return s
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func classifyModel(core string) (catID, catLabel string, order int, sub string) {
	switch {
	case strings.Contains(core, "video") || hasAnyPrefix(core, "kling-", "sora-", "veo-", "hailuo-"):
		return "media", "图像与视频", 80, "视频生成"
	case strings.Contains(core, "image") || hasAnyPrefix(core, "dall-e", "imagen-", "flux-"):
		return "media", "图像与视频", 80, "图像生成与编辑"
	case strings.Contains(core, "embedding") || strings.Contains(core, "embed") || strings.Contains(core, "rerank") || hasAnyPrefix(core, "bge-", "whisper", "tts-"):
		return "specialized", "向量与语音", 82, "Embedding / Rerank / 语音"
	case strings.HasPrefix(core, "claude"):
		switch {
		case strings.Contains(core, "4.5") || strings.Contains(core, "4.6"):
			return "claude", "Claude", 10, "Claude 4.5+ 系列"
		case strings.Contains(core, "-4"):
			return "claude", "Claude", 10, "Claude 4 系列"
		case strings.Contains(core, "3.7") || strings.Contains(core, "3.5"):
			return "claude", "Claude", 10, "Claude 3.7 / 3.5 系列"
		default:
			return "claude", "Claude", 10, "Claude 系列"
		}
	case hasAnyPrefix(core, "gpt-", "chatgpt-", "codex", "o1", "o3", "o4"):
		switch {
		case strings.Contains(core, "codex"):
			return "openai", "OpenAI", 12, "Codex 编程系列"
		case hasAnyPrefix(core, "o1", "o3", "o4"):
			return "openai", "OpenAI", 12, "o 系列推理"
		case strings.HasPrefix(core, "gpt-5"):
			return "openai", "OpenAI", 12, "GPT-5 系列"
		case strings.HasPrefix(core, "gpt-4.1") || strings.HasPrefix(core, "gpt-4o"):
			return "openai", "OpenAI", 12, "GPT-4.1 / 4o 系列"
		default:
			return "openai", "OpenAI", 12, "GPT 系列"
		}
	case strings.HasPrefix(core, "gemini"):
		switch {
		case strings.HasPrefix(core, "gemini-3"):
			return "gemini", "Gemini", 14, "Gemini 3 系列"
		case strings.HasPrefix(core, "gemini-2.5"):
			return "gemini", "Gemini", 14, "Gemini 2.5 系列"
		default:
			return "gemini", "Gemini", 14, "Gemini 系列"
		}
	case strings.HasPrefix(core, "deepseek"):
		switch {
		case strings.HasPrefix(core, "deepseek-v4.1"):
			return "deepseek", "DeepSeek", 16, "DeepSeek V4.1 系列"
		case strings.HasPrefix(core, "deepseek-v4"):
			return "deepseek", "DeepSeek", 16, "DeepSeek V4 系列"
		case strings.HasPrefix(core, "deepseek-v3"):
			return "deepseek", "DeepSeek", 16, "DeepSeek V3 系列"
		case strings.HasPrefix(core, "deepseek-r1"):
			return "deepseek", "DeepSeek", 16, "DeepSeek R1 推理"
		default:
			return "deepseek", "DeepSeek", 16, "DeepSeek 系列"
		}
	case hasAnyPrefix(core, "glm", "chatglm"):
		switch {
		case strings.HasPrefix(core, "glm-5"):
			return "glm", "GLM · 智谱", 18, "GLM-5 系列"
		case strings.HasPrefix(core, "glm-4"):
			return "glm", "GLM · 智谱", 18, "GLM-4 系列"
		default:
			return "glm", "GLM · 智谱", 18, "GLM 系列"
		}
	case hasAnyPrefix(core, "kimi", "moonshot"):
		switch {
		case strings.HasPrefix(core, "kimi-k3"):
			return "kimi", "Kimi", 20, "Kimi K3 系列"
		case strings.HasPrefix(core, "kimi-k2"):
			return "kimi", "Kimi", 20, "Kimi K2 系列"
		default:
			return "kimi", "Kimi", 20, "Kimi / Moonshot"
		}
	case hasAnyPrefix(core, "qwen", "qwq"):
		switch {
		case strings.HasPrefix(core, "qwq"):
			return "qwen", "Qwen · 千问", 22, "QwQ 推理系列"
		case strings.Contains(core, "coder"):
			return "qwen", "Qwen · 千问", 22, "Qwen Coder 编程"
		case hasAnyPrefix(core, "qwen3", "qwen-3"):
			return "qwen", "Qwen · 千问", 22, "Qwen 3 系列"
		default:
			return "qwen", "Qwen · 千问", 22, "Qwen 通用系列"
		}
	case strings.HasPrefix(core, "hunyuan"):
		switch {
		case strings.HasPrefix(core, "hunyuan-4"):
			return "hunyuan", "腾讯混元", 24, "混元 4 系列 (HY4)"
		case strings.HasPrefix(core, "hunyuan-2") || strings.Contains(core, "thinking"):
			return "hunyuan", "腾讯混元", 24, "混元 2 / 深度思考"
		default:
			return "hunyuan", "腾讯混元", 24, "混元通用对话"
		}
	case hasAnyPrefix(core, "llama", "meta-llama"):
		switch {
		case strings.HasPrefix(core, "llama-4"):
			return "llama", "Llama · Meta", 25, "Llama 4 系列"
		case strings.HasPrefix(core, "llama-3"):
			return "llama", "Llama · Meta", 25, "Llama 3 系列"
		default:
			return "llama", "Llama · Meta", 25, "Llama 系列"
		}
	case hasAnyPrefix(core, "minimax", "abab"):
		switch {
		case strings.HasPrefix(core, "minimax-m4"):
			return "minimax", "MiniMax", 26, "MiniMax M4 系列"
		case strings.HasPrefix(core, "minimax-m3"):
			return "minimax", "MiniMax", 26, "MiniMax M3 系列"
		case strings.HasPrefix(core, "minimax-m2"):
			return "minimax", "MiniMax", 26, "MiniMax M2 系列"
		default:
			return "minimax", "MiniMax", 26, "MiniMax 系列"
		}
	case hasAnyPrefix(core, "mistral", "mixtral", "codestral", "pixtral", "ministral", "devstral", "magistral"):
		return "mistral", "Mistral", 27, "Mistral 系列"
	case strings.HasPrefix(core, "doubao"):
		return "doubao", "豆包", 28, "豆包大模型"
	case strings.HasPrefix(core, "grok"):
		return "grok", "Grok", 30, "Grok 系列"
	case strings.HasPrefix(core, "mimo"):
		return "mimo", "小米 MiMo", 32, "MiMo 系列"
	case strings.HasPrefix(core, "step"):
		return "step", "阶跃星辰", 34, "Step 系列"
	case strings.HasPrefix(core, "ernie"):
		return "ernie", "文心 · 百度", 36, "ERNIE 文心系列"
	case hasAnyPrefix(core, "spark", "sparkdesk"):
		return "spark", "星火 · 讯飞", 38, "Spark 星火系列"
	case strings.HasPrefix(core, "internlm"):
		return "internlm", "书生 · InternLM", 40, "InternLM 系列"
	case hasAnyPrefix(core, "command-r", "command-a"):
		return "cohere", "Cohere", 42, "Command 系列"
	case strings.HasPrefix(core, "nova-"):
		return "nova", "Amazon Nova", 44, "Nova 系列"
	default:
		return "other", "其他模型", 70, "通用模型"
	}
}

func hasAnyPrefix(s string, prefixes ...string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

var displayBrandMap = map[string]string{
	"deepseek": "DeepSeek",
	"glm":      "GLM",
	"gpt":      "GPT",
	"kimi":     "Kimi",
	"qwen":     "Qwen",
	"hunyuan":  "混元",
	"minimax":  "MiniMax",
	"mimo":     "MiMo",
	"claude":   "Claude",
	"gemini":   "Gemini",
	"doubao":   "Doubao",
	"grok":     "Grok",
	"step":     "Step",
	"kling":     "可灵",
	"codex":     "Codex",
	"qwq":       "QwQ",
	"llama":     "Llama",
	"mistral":   "Mistral",
	"mixtral":   "Mixtral",
	"codestral": "Codestral",
	"ernie":     "ERNIE",
	"spark":     "Spark",
	"internlm":  "InternLM",
	"nova":      "Nova",
	"bge":       "BGE",
}

func formatDisplayName(core string) string {
	parts := strings.Split(core, "-")
	if len(parts) == 0 {
		return core
	}
	if len(parts) >= 2 && (parts[0] == "glm" || parts[0] == "gpt") && len(parts[1]) > 0 && parts[1][0] >= '0' && parts[1][0] <= '9' {
		head := strings.ToUpper(parts[0]) + "-" + strings.ToUpper(parts[1])
		if len(parts) == 2 {
			return head
		}
		parts = append([]string{head}, parts[2:]...)
	} else {
		if b, ok := displayBrandMap[parts[0]]; ok {
			parts[0] = b
		} else {
			parts[0] = titleToken(parts[0])
		}
	}
	for i := 1; i < len(parts); i++ {
		if i == 0 {
			continue
		}
		tok := parts[i]
		if tok == "" {
			continue
		}
		if i == 1 && (tok[0] == 'v' || tok[0] == 'k' || tok[0] == 'm' || tok[0] == 'r') && len(tok) >= 2 && tok[1] >= '0' && tok[1] <= '9' {
			parts[i] = strings.ToUpper(tok)
		} else if tok == "std" {
			parts[i] = "Std"
		} else {
			parts[i] = titleToken(tok)
		}
	}
	return strings.Join(parts, " ")
}

func titleToken(s string) string {
	if s == "" {
		return ""
	}
	runes := []rune(s)
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}
