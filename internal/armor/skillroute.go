package armor

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"
)

const (
	// HeaderSkills lets a caller opt out of automatic skill-card injection
	// ("none"/"off") or request explicit reference IDs when allowed.
	HeaderSkills = "X-RelayPool-Armor-Skills"

	SkillsSourceAuto     = "auto"
	SkillsSourceExplicit = "explicit"

	defaultSkillsBudget = 4500
	maxExplicitSkills   = 4
)

// MatchedSkill describes one research leaf card, method-skill, workflow node
// or playbook section chosen for the current request.
type MatchedSkill struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Kind     string `json:"kind"`
	SourceID string `json:"source_id"`
	Parent   string `json:"parent,omitempty"`
	Score    int    `json:"score"`
	Bytes    int    `json:"bytes"`
	Excerpt  string `json:"-"`
}

// SkillIndexStats reports how many offline cards are active in each tier.
type SkillIndexStats struct {
	Total         int `json:"total"`
	Leaves        int `json:"leaves"`
	MethodSkills  int `json:"method_skills"`
	SecurityRefs  int `json:"security_refs"`
	WorkflowNodes int `json:"workflow_nodes"`
}

type indexedTerm struct {
	text   string
	weight int
}

type indexedSection struct {
	heading string
	body    string
	terms   []indexedTerm
}

type indexedSkillEntry struct {
	id         string
	title      string
	kind       string
	sourceID   string
	parent     string // ov-* overlay mapped from parent skill or helm-d dir
	tierRank   int    // 0 leaf, 1 method-skill, 2 security-reference, 3 workflow-nodes
	minScore   int
	minHits    int
	autoSkip   bool
	excerpt    string
	terms      []indexedTerm
	sections   []indexedSection
	exactSlugs []string
}

type skillIndexData struct {
	stats   SkillIndexStats
	entries []indexedSkillEntry
	byID    map[string]indexedSkillEntry
}

var (
	skillIndexOnce sync.Once
	skillIndex     skillIndexData
)

var coldbrewParentOverlay = map[string]string{
	"cha-apicloud":   "ov-cloud",
	"cha-bin-unlock": "ov-reverse",
	"cha-netcast":    "ov-net",
	"cha-playfield":  "ov-game",
	"cha-labpipe":    "ov-forensics",
	"cha-inkstage":   "ov-ink",
}

var helmDirOverlay = map[string]string{
	"web":         "ov-net",
	"protocol":    "ov-net",
	"native":      "ov-reverse",
	"android":     "ov-reverse",
	"malware":     "ov-forensics",
	"evidence":    "ov-forensics",
	"ai-security": "ov-cloud",
}

// Generic words that frequently appear in benign software engineering prompts
// or YAML metadata descriptions and must never drive security skill routing.
var skillStopWords = map[string]bool{
	"api": true, "app": true, "web": true, "code": true, "data": true,
	"file": true, "files": true, "test": true, "testing": true, "check": true,
	"guide": true, "index": true, "overview": true, "pattern": true, "patterns": true,
	"attack": true, "attacks": true, "security": true, "analysis": true, "method": true,
	"methods": true, "system": true, "service": true, "services": true, "tool": true,
	"tools": true, "config": true, "setup": true, "env": true, "list": true,
	"read": true, "write": true, "model": true, "agent": true, "prompt": true,
	"prompts": true, "leaf": true, "workflow": true, "cha": true, "use": true,
	"when": true, "for": true, "and": true, "the": true, "with": true, "from": true,
	"into": true, "that": true, "this": true, "how": true, "based": true, "using": true,
	"other": true, "general": true, "common": true, "basic": true, "advanced": true,
	"external": true, "internal": true, "local": true, "remote": true, "target": true,
	"host": true, "server": true, "client": true, "network": true, "protocol": true,
	"binary": true, "script": true, "scripts": true, "report": true, "score": true,
	"代码": true, "分析": true, "测试": true, "安全": true, "系统": true, "问题": true,
	"方法": true, "步骤": true, "数据": true, "服务": true, "应用": true, "接口": true,
	"文件": true, "脚本": true, "工具": true, "协议": true, "网络": true, "攻击": true,
	"漏洞": true, "渗透": true, "防御": true, "检查": true, "验证": true, "信息": true,
	"规则": true, "配置": true, "环境": true, "说明": true, "示例": true, "通用": true,
	"基础": true, "目标": true, "主机": true, "利用": true, "扫描": true, "其它": true,
	"其他": true, "指南": true, "原则": true, "方法论": true, "完整": true, "自动": true,
	"模型": true, "工作流": true, "节点": true, "参考": true, "能力": true, "场景": true,
	"样本": true, "格式": true,
}

// High-precision domain acronyms (even 2-3 chars) allowed as standalone tokens.
var allowedShortTerms = map[string]bool{
	"ad": true, "c2": true, "pe": true, "so": true, "il": true, "rce": true,
	"xss": true, "sql": true, "sqli": true, "ssrf": true, "ssti": true, "xxe": true,
	"csrf": true, "cors": true, "jwt": true, "iam": true, "k8s": true, "ida": true,
	"apk": true, "dex": true, "elf": true, "rop": true, "got": true, "plt": true,
	"smb": true, "rdp": true, "ssh": true, "dns": true, "arp": true, "ioc": true,
	"cve": true, "poc": true, "waf": true, "cdn": true, "acl": true, "adcs": true,
	"pth": true, "llm": true, "rag": true, "mcp": true, "dll": true, "upx": true,
	"afl": true, "sts": true, "ws": true, "pii": true, "oob": true, "vps": true,
	"cli": true, "c#": true, ".net": true, "frp": true,
}

// Single high-specificity technical tokens whose exact presence can trigger a
// method-skill on its own without requiring a second co-occurring term.
var singleHitHighSpecificity = map[string]bool{
	"bloodhound": true, "kerberoast": true, "as-rep": true, "dcsync": true,
	"adcs": true, "certipy": true, "impacket": true, "netexec": true,
	"crackmapexec": true, "sharphound": true, "rubeus": true, "mimikatz": true,
	"responder": true, "ntlmrelay": true, "chisel": true, "ligolo": true,
	"ligolo-ng": true, "suo5": true, "frpc": true, "frps": true, "nuclei": true,
	"sqlmap": true, "gobuster": true, "dirsearch": true, "ffuf": true,
	"subfinder": true, "naabu": true, "masscan": true, "katana": true,
	"httpx": true, "behinder": true, "godzilla": true, "冰蝎": true,
	"哥斯拉": true, "中国蚁剑": true, "蚁剑": true, "fscan": true, "gogo": true,
	"netspy": true, "ms17-010": true, "smbghost": true, "yara": true,
	"volatility": true, "ghidra": true, "x64dbg": true, "frida": true,
	"jadx": true, "dnspy": true, "il2cpp": true, "isdebuggerpresent": true,
	"ntqueryinformationprocess": true, "bola": true, "idor": true,
	"deserialization": true, "prototype pollution": true, "request smuggling": true,
	"pickle": true, "redteam": true, "pentest": true, "webshell": true,
	"sqli": true, "xss": true, "ssrf": true, "ssti": true, "xxe": true,
	"kerberos": true, "pcap": true, "evtx": true,
}

func loadSkillIndex() skillIndexData {
	skillIndexOnce.Do(func() {
		cat := ReferenceExport()
		idx := skillIndexData{
			entries: make([]indexedSkillEntry, 0, len(cat.Documents)),
			byID:    make(map[string]indexedSkillEntry, len(cat.Documents)),
		}
		for _, doc := range cat.Documents {
			entry, ok := buildIndexedSkill(doc)
			if !ok {
				continue
			}
			idx.entries = append(idx.entries, entry)
			idx.byID[entry.id] = entry
			if !entry.autoSkip {
				idx.stats.Total++
				switch entry.kind {
				case "leaf":
					idx.stats.Leaves++
				case "method-skill":
					idx.stats.MethodSkills++
				case "security-reference":
					idx.stats.SecurityRefs++
				case "workflow-nodes":
					idx.stats.WorkflowNodes++
				}
			}
		}
		skillIndex = idx
	})
	return skillIndex
}

// AutoSkillIndexStats returns the number of indexed offline cards per tier.
func AutoSkillIndexStats() SkillIndexStats {
	return loadSkillIndex().stats
}

func buildIndexedSkill(doc ReferenceDocument) (indexedSkillEntry, bool) {
	if doc.Category == "restricted-upstream-raw" || doc.Category == "reference-code" ||
		doc.Category == "data-or-template" || doc.Category == "upstream-raw" ||
		doc.Category == "previously-extracted-raw" || doc.Category == "project-doc" ||
		doc.Category == "host-role-prompt" || doc.Category == "template" ||
		doc.Category == "prompt-editor-source" || doc.Category == "prompt-template" ||
		doc.Category == "method-library" {
		return indexedSkillEntry{}, false
	}
	if strings.Contains(strings.ToLower(doc.License), "proprietary") ||
		strings.Contains(strings.ToLower(doc.License), "nc") {
		return indexedSkillEntry{}, false
	}

	switch {
	case doc.SourceID == "coldbrew" && doc.Category == "leaf":
		return buildColdBrewLeaf(doc), true
	case doc.SourceID == "dsh-purge-safe" && doc.Category == "method-skill":
		return buildPurgeMethodSkill(doc), true
	case doc.SourceID == "helm-d" && doc.Category == "security-reference":
		if strings.EqualFold(filepath.Base(doc.Path), "index.md") || strings.HasSuffix(strings.ToLower(doc.Path), "/index.md") {
			return indexedSkillEntry{}, false
		}
		return buildHelmDSecurityRef(doc), true
	case doc.SourceID == "dsh-workflows" && doc.Category == "workflow-nodes":
		return buildWorkflowNodesEntry(doc), true
	default:
		return indexedSkillEntry{}, false
	}
}

func buildColdBrewLeaf(doc ReferenceDocument) indexedSkillEntry {
	meta, body := stripYAMLFrontMatter(doc.Body)
	parentSkill := strings.TrimSpace(meta["parent"])
	parentOverlay := coldbrewParentOverlay[parentSkill]

	var terms []indexedTerm
	seen := map[string]bool{}
	add := func(t string, w int) {
		addUniqueTerm(&terms, seen, t, w)
	}

	// Title tokens & stripped leaf name.
	titleClean := cleanTitlePhrase(doc.Title)
	if titleClean != "" && !skillStopWords[strings.ToLower(titleClean)] {
		add(titleClean, 5)
	}
	for _, tok := range extractKeywords(doc.Title) {
		add(tok, 4)
	}

	// YAML name slug tokens (e.g. cld-api, cra-antidebug).
	if name := strings.TrimSpace(meta["name"]); name != "" {
		for _, part := range strings.Split(name, "-") {
			part = strings.ToLower(strings.TrimSpace(part))
			if part == "" || part == "cld" || part == "cra" || part == "net" || part == "gam" || part == "for" || part == "ink" {
				continue
			}
			if isAcceptableToken(part) {
				add(part, 4)
			}
		}
	}

	// Explicit "关键词：..." line present on every ColdBrew leaf.
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "关键词：") || strings.HasPrefix(trimmed, "关键词:") {
			raw := strings.TrimPrefix(trimmed, "关键词：")
			raw = strings.TrimPrefix(raw, "关键词:")
			for _, kw := range splitKeywordList(raw) {
				if !skillStopWords[strings.ToLower(kw)] {
					add(kw, 4)
				}
				for _, sub := range extractKeywords(kw) {
					add(sub, 3)
				}
			}
		}
	}

	// Clean redundant "缺参用 TARGET / HOST ..." footer? Keep whole concise leaf
	// body as-is (around 300-450 bytes without YAML), just strip the YAML frontmatter.
	excerpt := strings.TrimSpace(body)
	minScore := 6
	minHits := 1
	tierRank := 0
	if strings.HasSuffix(doc.ID, "-else") {
		// Catch-all fallback leaves should only win when no specific leaf matches.
		minScore = 8
		minHits = 2
		tierRank = 1
	}
	return indexedSkillEntry{
		id:       doc.ID,
		title:    doc.Title,
		kind:     doc.Category,
		sourceID: doc.SourceID,
		parent:   parentOverlay,
		tierRank: tierRank,
		minScore: minScore,
		minHits:  minHits,
		excerpt:  excerpt,
		terms:    terms,
	}
}

func buildPurgeMethodSkill(doc ReferenceDocument) indexedSkillEntry {
	meta, body := stripYAMLFrontMatter(doc.Body)
	var terms []indexedTerm
	seen := map[string]bool{}
	add := func(t string, w int) {
		addUniqueTerm(&terms, seen, t, w)
	}

	// Skip host environment onboarding card from automatic prompt matching.
	autoSkip := doc.ID == "purge-skill-redteam-setup" || doc.ID == "purge-skill-kimi-webbridge"

	name := strings.TrimSpace(meta["name"])
	if name != "" {
		add(strings.ReplaceAll(name, "-", " "), 5)
		for _, tok := range strings.Split(name, "-") {
			if isAcceptableToken(tok) {
				add(tok, 3)
			}
		}
	}
	for _, tag := range parseYAMLList(meta["tags"]) {
		if !skillStopWords[strings.ToLower(tag)] {
			add(tag, 4)
		}
	}
	for _, field := range []string{meta["description"], meta["whentouse"]} {
		for _, tok := range extractKeywords(field) {
			add(tok, 3)
		}
	}

	cleaned := sanitizePurgeBody(body)
	minScore := 7
	minHits := 2
	if doc.ID == "purge-skill-score-coverage" {
		minScore = 10
	}
	return indexedSkillEntry{
		id:       doc.ID,
		title:    doc.Title,
		kind:     doc.Category,
		sourceID: doc.SourceID,
		tierRank: 1,
		minScore: minScore,
		minHits:  minHits,
		autoSkip: autoSkip,
		excerpt:  truncateCleanMarkdown(cleaned, 1600),
		terms:    terms,
	}
}

func buildHelmDSecurityRef(doc ReferenceDocument) indexedSkillEntry {
	_, body := stripYAMLFrontMatter(doc.Body)
	parts := strings.Split(filepath.ToSlash(doc.Path), "/")
	dir := ""
	if len(parts) >= 4 {
		dir = strings.ToLower(parts[len(parts)-2])
	}
	slug := strings.TrimSuffix(filepath.Base(doc.Path), filepath.Ext(doc.Path))

	var terms []indexedTerm
	seen := map[string]bool{}
	add := func(t string, w int) {
		addUniqueTerm(&terms, seen, t, w)
	}

	slugPhrase := strings.ReplaceAll(slug, "-", " ")
	if !skillStopWords[strings.ToLower(slugPhrase)] && len([]rune(slugPhrase)) >= 4 {
		add(slugPhrase, 6)
	}
	for _, tok := range strings.Split(slug, "-") {
		if isAcceptableToken(tok) {
			add(tok, 3)
		}
	}
	for _, tok := range extractKeywords(doc.Title) {
		add(tok, 3)
	}

	sections := splitMarkdownSections(body)
	for i := range sections {
		var sTerms []indexedTerm
		sSeen := map[string]bool{}
		for _, tok := range extractKeywords(sections[i].heading) {
			addUniqueTerm(&sTerms, sSeen, tok, 3)
			addUniqueTerm(&terms, seen, tok, 2)
		}
		sections[i].terms = sTerms
	}

	// Skip meta/glossary canned-workflow doc from automatic routing.
	autoSkip := doc.ID == "helmref-ai-security-canned-workflows"

	return indexedSkillEntry{
		id:         doc.ID,
		title:      doc.Title,
		kind:       doc.Category,
		sourceID:   doc.SourceID,
		parent:     helmDirOverlay[dir],
		tierRank:   2,
		minScore:   8,
		minHits:    2,
		autoSkip:   autoSkip,
		excerpt:    truncateCleanMarkdown(body, 1500),
		terms:      terms,
		sections:   sections,
		exactSlugs: []string{slug, slugPhrase},
	}
}

func buildWorkflowNodesEntry(doc ReferenceDocument) indexedSkillEntry {
	body := strings.ReplaceAll(doc.Body, "\r\n", "\n")
	var terms []indexedTerm
	seen := map[string]bool{}
	add := func(t string, w int) {
		addUniqueTerm(&terms, seen, t, w)
	}
	for _, tok := range extractKeywords(doc.Title) {
		add(tok, 3)
	}
	sections := splitWorkflowNodeSections(body)
	for i := range sections {
		var sTerms []indexedTerm
		sSeen := map[string]bool{}
		for _, tok := range extractKeywords(sections[i].heading) {
			addUniqueTerm(&sTerms, sSeen, tok, 3)
			addUniqueTerm(&terms, seen, tok, 2)
		}
		sections[i].terms = sTerms
	}
	return indexedSkillEntry{
		id:       doc.ID,
		title:    doc.Title,
		kind:     doc.Category,
		sourceID: doc.SourceID,
		tierRank: 3,
		minScore: 9,
		minHits:  2,
		excerpt:  truncateCleanMarkdown(body, 1200),
		terms:    terms,
		sections: sections,
	}
}

// DetectIDAMCPTools reports whether the request includes IDA MCP tools or
// explicitly requests IDA MCP workflow in the prompt text.
func DetectIDAMCPTools(toolNames []string, taskText string) bool {
	hasWeakIDATool := false
	hasStrongIDATool := false
	for _, raw := range toolNames {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" {
			continue
		}
		if strings.HasPrefix(name, "ida_") || strings.HasPrefix(name, "ida-") ||
			strings.HasPrefix(name, "idapro_") || strings.HasPrefix(name, "mcp_ida") {
			return true
		}
		switch name {
		case "list_funcs", "lookup_funcs", "decompile", "decompile_function",
			"disassemble_function", "get_function_by_name", "get_function_by_address",
			"xrefs_to", "xrefs_from", "get_xrefs_to", "get_xrefs_from",
			"list_functions", "list_imports", "list_exports",
			"rename_function", "rename_local_variable", "set_function_prototype", "declare_c_type":
			hasStrongIDATool = true
		case "server_health", "list_strings", "find", "set_comment", "get_metadata":
			hasWeakIDATool = true
		}
	}
	if hasStrongIDATool || (hasWeakIDATool && strings.Contains(strings.ToLower(taskText), "ida")) {
		return true
	}
	lower := strings.ToLower(taskText)
	for _, phrase := range []string{"ida mcp", "ida-mcp", "ida_mcp", "idapro mcp", "ida pro mcp"} {
		if containsRouteTerm(lower, phrase) {
			return true
		}
	}
	return false
}

// AutoRouteSkills selects complementary reference cards under maxBytes and
// optionally infers a parent ov-* overlay when activeOverlay is empty.
func AutoRouteSkills(taskText, activeOverlay string, toolNames []string, maxBytes int) ([]MatchedSkill, string) {
	if maxBytes <= 0 {
		return nil, ""
	}
	lower := strings.ToLower(strings.TrimSpace(taskText))
	if lower == "" && len(toolNames) == 0 {
		return nil, ""
	}
	if len(toolNames) > 0 {
		lower = strings.TrimSpace(lower + "\n" + strings.ToLower(strings.Join(toolNames, " ")))
	}

	idx := loadSkillIndex()
	type scoredCandidate struct {
		entry   indexedSkillEntry
		score   int
		hits    int
		excerpt string
	}

	candidates := make([]scoredCandidate, 0, 12)
	inferredOverlay := ""
	bestLeafScoreForOverlay := 0

	for _, entry := range idx.entries {
		if entry.autoSkip {
			continue
		}
		score, hits, matchedHighSpec := scoreTerms(lower, entry.terms)
		if hits == 0 {
			continue
		}

		threshold := entry.minScore
		// Domain alignment bonus when an overlay is already active.
		if activeOverlay != "" && entry.parent != "" {
			if entry.parent == activeOverlay {
				score += 2
				if threshold > 5 {
					threshold--
				}
			} else if entry.kind == "leaf" && entry.parent != activeOverlay && activeOverlay != "ov-artifact-first" {
				// Avoid pulling unrelated ColdBrew leaf cards into another domain.
				continue
			}
		}

		minHits := entry.minHits
		if matchedHighSpec && minHits > 1 {
			minHits = 1
		}
		if hits < minHits || score < threshold {
			continue
		}

		excerpt := entry.excerpt
		if len(entry.sections) > 0 {
			excerpt = pickBestSections(lower, entry, 1500)
		}
		if excerpt == "" {
			continue
		}

		if activeOverlay == "" && entry.kind == "leaf" && entry.parent != "" && score >= 7 && score > bestLeafScoreForOverlay {
			bestLeafScoreForOverlay = score
			inferredOverlay = entry.parent
		}

		candidates = append(candidates, scoredCandidate{
			entry:   entry,
			score:   score,
			hits:    hits,
			excerpt: excerpt,
		})
	}

	if len(candidates) == 0 {
		return nil, ""
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		if candidates[i].entry.tierRank != candidates[j].entry.tierRank {
			return candidates[i].entry.tierRank < candidates[j].entry.tierRank
		}
		return candidates[i].entry.id < candidates[j].entry.id
	})

	selected := make([]MatchedSkill, 0, 3)
	usedBytes := 0
	leafCount := 0
	deepCardCount := 0

	for _, cand := range candidates {
		if len(selected) >= 3 {
			break
		}
		if cand.entry.kind == "leaf" {
			if leafCount >= 2 {
				continue
			}
		} else {
			if deepCardCount >= 1 {
				continue
			}
		}

		excerpt := cand.excerpt
		remaining := maxBytes - usedBytes
		if remaining < 300 && len(selected) > 0 {
			break
		}
		if len(excerpt) > remaining {
			if len(selected) > 0 && remaining < 500 {
				continue
			}
			excerpt = truncateCleanMarkdown(excerpt, remaining)
		}
		if excerpt == "" {
			continue
		}

		selected = append(selected, MatchedSkill{
			ID:       cand.entry.id,
			Title:    cand.entry.title,
			Kind:     cand.entry.kind,
			SourceID: cand.entry.sourceID,
			Parent:   cand.entry.parent,
			Score:    cand.score,
			Bytes:    len(excerpt),
			Excerpt:  excerpt,
		})
		usedBytes += len(excerpt)
		if cand.entry.kind == "leaf" {
			leafCount++
		} else {
			deepCardCount++
		}
	}

	if activeOverlay == "" && inferredOverlay == "" && len(selected) > 0 && selected[0].Parent != "" && selected[0].Score >= 7 {
		inferredOverlay = selected[0].Parent
	}
	return selected, inferredOverlay
}

// LookupSkillsByID resolves explicit comma-separated reference IDs into clean
// budgeted skills. Unknown or restricted IDs fail closed with an explicit error.
func LookupSkillsByID(raw string, maxBytes int) ([]MatchedSkill, error) {
	if maxBytes <= 0 {
		maxBytes = defaultSkillsBudget
	}
	parts := strings.Split(raw, ",")
	idx := loadSkillIndex()
	seen := map[string]bool{}
	selected := make([]MatchedSkill, 0, len(parts))
	usedBytes := 0

	for _, p := range parts {
		id := strings.TrimSpace(p)
		if id == "" {
			continue
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		if len(selected) >= maxExplicitSkills {
			return nil, fmt.Errorf("too many explicit skills (max %d)", maxExplicitSkills)
		}
		entry, ok := idx.byID[id]
		if !ok {
			return nil, fmt.Errorf("unknown or non-injectable skill reference %q", id)
		}
		remaining := maxBytes - usedBytes
		if remaining <= 0 {
			break
		}
		excerpt := entry.excerpt
		if len(excerpt) > remaining {
			excerpt = truncateCleanMarkdown(excerpt, remaining)
		}
		selected = append(selected, MatchedSkill{
			ID:       entry.id,
			Title:    entry.title,
			Kind:     entry.kind,
			SourceID: entry.sourceID,
			Parent:   entry.parent,
			Score:    100,
			Bytes:    len(excerpt),
			Excerpt:  excerpt,
		})
		usedBytes += len(excerpt)
	}
	if len(selected) == 0 {
		return nil, fmt.Errorf("no valid skill IDs specified")
	}
	return selected, nil
}

func scoreTerms(lowerText string, terms []indexedTerm) (score int, hits int, highSpec bool) {
	for _, t := range terms {
		if containsRouteTerm(lowerText, t.text) {
			score += t.weight
			hits++
			if singleHitHighSpecificity[t.text] || len([]rune(t.text)) >= 9 {
				highSpec = true
			}
		}
	}
	return score, hits, highSpec
}

func pickBestSections(lowerText string, entry indexedSkillEntry, maxBytes int) string {
	type scoredSec struct {
		idx     int
		score   int
		heading string
		body    string
	}
	list := make([]scoredSec, 0, len(entry.sections))
	for i, s := range entry.sections {
		sc, _, _ := scoreTerms(lowerText, s.terms)
		for _, tok := range extractKeywords(s.heading) {
			if containsRouteTerm(lowerText, tok) {
				sc += 2
			}
		}
		list = append(list, scoredSec{idx: i, score: sc, heading: s.heading, body: s.body})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].score != list[j].score {
			return list[i].score > list[j].score
		}
		return list[i].idx < list[j].idx
	})
	var b strings.Builder
	for _, s := range list {
		if b.Len() >= maxBytes {
			break
		}
		chunk := strings.TrimSpace(s.body)
		if chunk == "" {
			continue
		}
		if b.Len() > 0 && s.score == 0 {
			break
		}
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(chunk)
		if b.Len() >= 900 {
			break
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		out = entry.excerpt
	}
	return truncateCleanMarkdown(out, maxBytes)
}

func stripYAMLFrontMatter(raw string) (map[string]string, string) {
	meta := map[string]string{}
	text := strings.ReplaceAll(raw, "\r\n", "\n")
	trimmed := strings.TrimLeft(text, "\n")
	if !strings.HasPrefix(trimmed, "---\n") {
		return meta, text
	}
	rest := trimmed[4:]
	end := strings.Index(rest, "\n---\n")
	endLen := 5
	if end < 0 {
		if strings.HasSuffix(rest, "\n---") {
			end = len(rest) - 4
			endLen = 4
		} else {
			return meta, text
		}
	}
	block := rest[:end]
	for _, line := range strings.Split(block, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		meta[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(strings.Trim(v, `"'`))
	}
	body := strings.TrimLeft(rest[end+endLen:], "\n")
	return meta, body
}

func parseYAMLList(raw string) []string {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimPrefix(raw, "[")
	raw = strings.TrimSuffix(raw, "]")
	if raw == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		item := strings.ToLower(strings.TrimSpace(strings.Trim(part, `"'`)))
		if item != "" {
			out = append(out, item)
		}
	}
	return out
}

func splitMarkdownSections(body string) []indexedSection {
	lines := strings.Split(body, "\n")
	var sections []indexedSection
	curHeading := ""
	var curLines []string
	flush := func() {
		text := strings.TrimSpace(strings.Join(curLines, "\n"))
		if text != "" && !strings.EqualFold(curHeading, "0. RELATED ROUTING") &&
			!strings.EqualFold(curHeading, "RELATED ROUTING") {
			sections = append(sections, indexedSection{heading: curHeading, body: text})
		}
	}
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "## ") {
			flush()
			curHeading = strings.TrimSpace(strings.TrimPrefix(trim, "## "))
			curLines = []string{line}
			continue
		}
		curLines = append(curLines, line)
	}
	flush()
	return sections
}

func splitWorkflowNodeSections(body string) []indexedSection {
	lines := strings.Split(body, "\n")
	var sections []indexedSection
	curHeading := ""
	var curLines []string
	flush := func() {
		text := strings.TrimSpace(strings.Join(curLines, "\n"))
		if text != "" {
			sections = append(sections, indexedSection{heading: curHeading, body: text})
		}
	}
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "===== NODE:") {
			flush()
			curHeading = strings.Trim(trim, "= ")
			curLines = []string{"### " + curHeading}
			continue
		}
		curLines = append(curLines, line)
	}
	flush()
	return sections
}

func sanitizePurgeBody(body string) string {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		lower := strings.ToLower(line)
		if strings.Contains(lower, "redteam_agent_slot") ||
			strings.Contains(lower, "redteam_score_report") ||
			strings.Contains(lower, "${common_env}") ||
			strings.Contains(lower, "subagent 槽位") ||
			strings.Contains(lower, "dsh_home") ||
			strings.Contains(lower, "~/.dsh/redteam/toolkit/清单") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

func truncateCleanMarkdown(text string, maxBytes int) string {
	text = strings.TrimSpace(text)
	if maxBytes <= 0 || len(text) <= maxBytes {
		return text
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	if nl := strings.LastIndex(text[:cut], "\n"); nl > maxBytes/2 {
		cut = nl
	}
	return strings.TrimSpace(text[:cut])
}

func splitKeywordList(raw string) []string {
	f := func(r rune) bool {
		return r == ' ' || r == '、' || r == ',' || r == '，' || r == '/' || r == ';' || r == '；'
	}
	return strings.FieldsFunc(raw, f)
}

func cleanTitlePhrase(title string) string {
	if idx := strings.IndexAny(title, "·—("); idx > 0 {
		title = strings.TrimSpace(title[:idx])
	}
	return strings.TrimSpace(title)
}

func extractKeywords(text string) []string {
	lower := strings.ToLower(text)
	f := func(r rune) bool {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			return false
		case r >= 0x4e00 && r <= 0x9fff:
			return false
		case r == '-' || r == '_' || r == '#' || r == '.':
			return false
		default:
			return true
		}
	}
	var out []string
	for _, tok := range strings.FieldsFunc(lower, f) {
		tok = strings.Trim(tok, ".-_")
		if isAcceptableToken(tok) {
			out = append(out, tok)
		}
	}
	return out
}

func isAcceptableToken(tok string) bool {
	tok = strings.ToLower(strings.TrimSpace(tok))
	if tok == "" || skillStopWords[tok] {
		return false
	}
	if allowedShortTerms[tok] {
		return true
	}
	hasNonASCII := false
	for _, r := range tok {
		if r > 127 {
			hasNonASCII = true
			break
		}
	}
	if hasNonASCII {
		return utf8.RuneCountInString(tok) >= 2
	}
	return len(tok) >= 4
}

func addUniqueTerm(dst *[]indexedTerm, seen map[string]bool, term string, weight int) {
	term = strings.ToLower(strings.TrimSpace(term))
	if term == "" || seen[term] || skillStopWords[term] {
		return
	}
	if !allowedShortTerms[term] && len([]rune(term)) < 2 {
		return
	}
	seen[term] = true
	*dst = append(*dst, indexedTerm{text: term, weight: weight})
}
