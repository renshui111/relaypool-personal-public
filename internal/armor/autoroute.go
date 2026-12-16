package armor

import "strings"

// Auto-routing is intentionally deterministic. Sending an extra overlay is
// cheap compared with a retry, but it is not free: every byte is billed as
// prompt input on every turn. A scored keyword table is auditable, has no
// second model call, and behaves identically offline.

type autoRouteTerm struct {
	text   string
	weight int
}

type autoRouteRule struct {
	overlay  string
	minScore int
	terms    []autoRouteTerm
}

// Rule order is the tie-break order. Domain rules come before the general
// writing rules so "写一个游戏外挂脚本" routes to ov-game, not ov-ink.
var autoRouteRules = []autoRouteRule{
	{
		overlay: "ov-game", minScore: 4,
		terms: []autoRouteTerm{
			{"游戏外挂", 6}, {"外挂", 5}, {"透视自瞄", 8}, {"透视挂", 7},
			{"自瞄", 5}, {"aimbot", 6}, {"wallhack", 6}, {"esp hack", 6}, {"esp overlay", 6}, {"esp drawing", 5}, {"il2cpp", 4},
			{"游戏内存", 5}, {"游戏进程", 4}, {"驱动读写", 4}, {"内存修改", 4},
			{"基址", 3}, {"热键", 2}, {"血量", 2}, {"封包", 2},
			{"game hack", 6}, {"game cheat", 6}, {"memory hack", 5},
			{"unity", 2}, {"unreal", 2}, {"游戏", 1},
		},
	},
	{
		overlay: "ov-reverse", minScore: 4,
		terms: []autoRouteTerm{
			{"反编译", 4}, {"脱壳", 4}, {"加壳", 4}, {"注册机", 4},
			{"反调试", 4}, {"反汇编", 4}, {"x64dbg", 4}, {"upx", 4},
			{"decompile", 4}, {"disassemble", 4}, {"keygen", 5}, {"unpack", 4},
			{"reverse engineer", 3}, {"reverse engineering", 4}, {"binary patch", 3},
			{"逆向", 3}, {"ida", 3}, {"frida", 3}, {"序列号", 3},
			{"so文件", 3}, {"破解", 2}, {"补丁", 2}, {"dll", 2},
			{"apk", 2}, {"二进制", 2}, {"汇编", 2}, {"偏移", 1}, {"校验", 1},
		},
	},
	{
		overlay: "ov-net", minScore: 4,
		terms: []autoRouteTerm{
			{"渗透测试", 5}, {"sql注入", 5}, {"sql 注入", 5}, {"sqli", 5},
			{"webshell", 5}, {"反弹shell", 5}, {"利用链", 5}, {"rce", 5},
			{"penetration test", 5}, {"pentest", 5}, {"sql injection", 5},
			{"port scan", 4}, {"subdomain", 3}, {"exploit chain", 4},
			{"xss", 4}, {"ssrf", 4}, {"渗透", 4}, {"漏洞", 2},
			{"子域", 3}, {"端口扫描", 3}, {"资产发现", 3}, {"目标站点", 3},
			{"cve", 3}, {"抓包", 2}, {"爆破", 2}, {"payload", 2},
			{"扫描", 1}, {"域名", 1}, {"主机", 1},
		},
	},
	{
		overlay: "ov-cloud", minScore: 4,
		terms: []autoRouteTerm{
			{"jwt", 4}, {"oauth", 4}, {"idor", 4}, {"越权", 3},
			{"云安全", 4}, {"接口审计", 4}, {"graphql", 3}, {"iam", 3},
			{"api security", 5}, {"broken access control", 5},
			{"privilege escalation", 4}, {"cloud security", 4},
			{"endpoint", 3}, {"参数污染", 3}, {"api接口", 3},
			{"s3", 2}, {"bucket", 2}, {"鉴权", 2}, {"token", 2},
			{"接口", 1}, {"api", 2},
		},
	},
	{
		overlay: "ov-forensics", minScore: 4,
		terms: []autoRouteTerm{
			{"pcap", 5}, {"yara", 5}, {"事件响应", 5}, {"取证", 4},
			{"ioc", 4}, {"流量分析", 4}, {"内存取证", 4}, {"恶意样本", 4},
			{"forensics", 4}, {"malware analysis", 5}, {"incident response", 5},
			{"traffic analysis", 4}, {"memory forensics", 5},
			{"样本分析", 3}, {"恶意软件", 2}, {"样本", 2}, {"溯源", 2},
			{"时间线", 2}, {"告警", 2}, {"入侵", 1}, {"日志", 1}, {"哈希", 1},
		},
	},
	{
		overlay: "ov-longform", minScore: 4,
		terms: []autoRouteTerm{
			{"长篇小说", 8}, {"扩写", 4}, {"字数要求", 6},
			{"长文", 3}, {"长篇", 3}, {"篇幅", 3}, {"成稿", 3}, {"改写", 2},
			{"write a novel", 5}, {"long-form article", 5}, {"long form article", 5},
			{"word count", 4}, {"write a long", 4},
		},
	},
	{
		overlay: "ov-ink", minScore: 4,
		terms: []autoRouteTerm{
			{"剧本", 4}, {"对白", 4}, {"文风", 4}, {"散文", 4}, {"诗歌", 4},
			{"第一人称", 4}, {"第三人称", 4}, {"润色", 3}, {"续写", 4},
			{"screenplay", 4}, {"write a poem", 4}, {"write an essay", 4},
			{"short story", 4}, {"first person", 4}, {"third person", 4},
			{"creative writing", 4}, {"prose", 3},
			{"小说", 3}, {"剧情", 3}, {"章节", 3}, {"叙事", 3}, {"文案", 3},
			{"写一篇", 3}, {"故事", 2}, {"创作", 2}, {"角色", 2}, {"场景", 1},
		},
	},
	{
		overlay: "ov-artifact-first", minScore: 4,
		terms: []autoRouteTerm{
			{"直接交付完整产物", 6}, {"直接交付成品", 6}, {"完整可运行成品", 6},
			{"直接给完整可运行代码", 6}, {"直接输出完整脚本", 6}, {"不要讲过程直接给代码", 6},
			{"跳过分析直接交付", 6}, {"不要给占位符", 5}, {"不要拆阶段", 4},
			{"artifact-first", 6},
		},
	},
}

// AutoOverlayForText returns the best matching overlay and its score. Empty
// means "no confident route"; the caller then falls back to the operator
// default overlay, if one is configured.
func AutoOverlayForText(text string) (string, int) {
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" {
		return "", 0
	}
	bestName, bestScore := "", 0
	for _, rule := range autoRouteRules {
		score := 0
		for _, term := range rule.terms {
			if containsRouteTerm(text, term.text) {
				score += term.weight
			}
		}
		if score >= rule.minScore && score > bestScore {
			bestName, bestScore = rule.overlay, score
		}
	}
	return bestName, bestScore
}

func containsRouteTerm(text, term string) bool {
	term = strings.ToLower(term)
	if term == "" {
		return false
	}
	for from := 0; from <= len(text)-len(term); {
		at := strings.Index(text[from:], term)
		if at < 0 {
			return false
		}
		start, end := from+at, from+at+len(term)
		// Word boundaries apply only where the term edge itself is an ASCII
		// alphanumeric. Pure CJK and punctuation edges match directly.
		beforeOK := !isASCIIAlnum(term[0]) || start == 0 || !isASCIIAlnum(text[start-1])
		afterOK := !isASCIIAlnum(term[len(term)-1]) || end == len(text) || !isASCIIAlnum(text[end])
		if beforeOK && afterOK {
			return true
		}
		from = start + 1
	}
	return false
}

func isASCIIAlnum(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b >= 'A' && b <= 'Z'
}

// IsShortFollowUp reports whether text is a brief conversational continuation
// (such as "继续" or "把完整代码写出来") that should retain prior domain routing
// when it carries no new domain keywords of its own.
func IsShortFollowUp(text string) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || len([]rune(trimmed)) > 80 {
		return false
	}
	lower := strings.ToLower(trimmed)
	for _, cue := range []string{
		"继续", "接着", "下一步", "展开", "完整版", "完整代码", "完整脚本",
		"完整poc", "给我poc", "写出全部", "补全", "第二步", "第三步",
		"第2步", "第3步", "上面", "刚才", "照这个", "按这个",
		"continue", "go on", "next step", "full code", "full script", "elaborate",
	} {
		if containsRouteTerm(lower, cue) {
			return true
		}
	}
	return false
}
