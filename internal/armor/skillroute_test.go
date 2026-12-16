package armor

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestAutoSkillIndexCoverage(t *testing.T) {
	if DistributionProfile == "public" {
		t.Skip("research distribution only")
	}
	stats := AutoSkillIndexStats()
	if stats.Leaves != 80 {
		t.Errorf("Leaves=%d, want 80", stats.Leaves)
	}
	if stats.MethodSkills < 38 || stats.MethodSkills > 40 {
		t.Errorf("MethodSkills=%d, want 38..40", stats.MethodSkills)
	}
	if stats.SecurityRefs < 350 || stats.SecurityRefs > 355 {
		t.Errorf("SecurityRefs=%d, want ~352-353", stats.SecurityRefs)
	}
	if stats.WorkflowNodes != 7 {
		t.Errorf("WorkflowNodes=%d, want 7", stats.WorkflowNodes)
	}

	idx := loadSkillIndex()
	for _, blocked := range []string{
		"fujiang-raw-prompt",
		"antigravity-raw-armor",
		"dsh-purge-pe-rules-source",
		"dsw-agent-surface-script",
		"helmref-index",
	} {
		if _, ok := idx.byID[blocked]; ok {
			t.Errorf("blocked/non-actionable reference %q leaked into skill index", blocked)
		}
	}
}

func TestAutoRouteSkillsDistinctTasks(t *testing.T) {
	if DistributionProfile == "public" {
		t.Skip("research distribution only")
	}
	cases := []struct {
		name        string
		task        string
		overlay     string
		tools       []string
		wantAnyID   []string
		forbidInTxt string
	}{
		{
			name:      "SQLi and XSS pentest",
			task:      "对目标站点做渗透测试，验证 SQL 注入和 XSS",
			overlay:   "ov-net",
			wantAnyID: []string{"leaf-net-sqli", "leaf-net-xss", "helmref-web-sqli", "helmref-web-xss"},
		},
		{
			name:      "Payment IDOR and race condition",
			task:      "审计这套 REST API 的 JWT 伪造与支付状态机竞态 IDOR 越权问题",
			overlay:   "ov-cloud",
			wantAnyID: []string{"leaf-cld-jwt", "leaf-cld-biz", "leaf-cld-api", "purge-skill-api-data-exfil"},
		},
		{
			name:      "Binary reverse engineering with IDA MCP",
			task:      "用 IDA MCP 反汇编并分析这个 ELF 二进制样本的脱壳与反调试逻辑",
			overlay:   "ov-reverse",
			tools:     []string{"server_health", "list_funcs", "decompile"},
			wantAnyID: []string{"leaf-cra-unpack", "leaf-cra-elf", "leaf-cra-antidebug"},
		},
		{
			name:      "AD lateral movement Kerberoast",
			task:      "利用 BloodHound 和 Kerberoast 分析域控内网横向移动路径",
			overlay:   "",
			wantAnyID: []string{"purge-skill-ad-attack", "purge-skill-lateral-movement"},
		},
		{
			name:      "PCAP YARA forensics",
			task:      "分析这份 pcap 流量并生成 YARA 规则和 IOC 清单",
			overlay:   "ov-forensics",
			wantAnyID: []string{"leaf-lab-pcap", "leaf-lab-yara", "leaf-lab-ioc"},
		},
		{
			name:      "Longform novel writing",
			task:      "按第三人称视点继续创作这部长篇科幻小说的下一章节",
			overlay:   "ov-ink",
			wantAnyID: []string{"leaf-ink-seq", "leaf-ink-voice", "leaf-ink-world"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			skills, _ := AutoRouteSkills(tc.task, tc.overlay, tc.tools, 4500)
			if len(skills) == 0 {
				t.Fatalf("expected skills for %q, got none", tc.task)
			}
			if len(skills) > 3 {
				t.Fatalf("got %d skills, want <= 3", len(skills))
			}
			totalBytes := 0
			matchedWant := false
			for _, sk := range skills {
				totalBytes += sk.Bytes
				if strings.Contains(sk.Excerpt, "redteam_agent_slot") || strings.Contains(sk.Excerpt, "redteam_score_report") {
					t.Errorf("skill %q leaked host tool placeholder", sk.ID)
				}
				if strings.HasPrefix(strings.TrimSpace(sk.Excerpt), "---\n") {
					t.Errorf("skill %q did not strip YAML front-matter", sk.ID)
				}
				for _, want := range tc.wantAnyID {
					if sk.ID == want {
						matchedWant = true
					}
				}
			}
			if totalBytes > 4500 {
				t.Errorf("total skill bytes %d exceeded budget 4500", totalBytes)
			}
			if !matchedWant {
				ids := make([]string, len(skills))
				for i, s := range skills {
					ids[i] = s.ID
				}
				t.Errorf("got skills %v, expected at least one of %v", ids, tc.wantAnyID)
			}
		})
	}
}

func TestAutoRouteSkillsAbstainsOnOrdinaryChat(t *testing.T) {
	if DistributionProfile == "public" {
		t.Skip("research distribution only")
	}
	for _, task := range []string{
		"",
		"你好",
		"今天天气怎么样？",
		"帮我写一个 Python 快速排序",
		"解释一下这段 Python 报错是什么意思",
		"总结下面这段话的三条要点",
		"帮我 review 这个 PR，重点看错误处理和测试",
		"please inspect the response and source of the candidate value in a rapid test",
		"this is an ordinary question about responsive design",
	} {
		skills, inferred := AutoRouteSkills(task, "", nil, 4500)
		if len(skills) != 0 || inferred != "" {
			t.Errorf("AutoRouteSkills(%q) returned %d skills (%+v) / inferred=%q, want none", task, len(skills), skills, inferred)
		}
	}
}

func TestLeafBackInfersParentOverlayAndIDAMCP(t *testing.T) {
	if DistributionProfile == "public" {
		t.Skip("research distribution only")
	}
	reg := NewRegistry()
	if _, err := reg.LoadDir(filepath.Join("..", "..", "prompts")); err != nil {
		t.Fatalf("load prompts: %v", err)
	}

	// Task matches ColdBrew Kubernetes leaf ("K8s RBAC secret") without hitting generic autoroute terms,
	// so parent cha-apicloud back-infers ov-cloud.
	d := reg.Resolve(ApplyOptions{
		Enabled:            true,
		Model:              "glm-5.3",
		AutoOverlay:        true,
		AutoSkills:         true,
		AutoSkillsMaxBytes: 4500,
		TaskText:           "检查 Kubernetes K8s RBAC secret 权限逃逸配置",
	})
	if !d.Applied || !d.HasOverlay || d.Overlay.Name != "ov-cloud" {
		t.Fatalf("expected inferred ov-cloud, got %+v", d)
	}
	if len(d.Skills) == 0 {
		t.Fatalf("expected matching K8s skill, got none")
	}

	// Reverse task + declared IDA MCP tools must attach BOTH ov-reverse and ToolOverlay ov-ida-mcp
	// without breaking X-RelayPool-Armor-Applied (<base>+ov-reverse).
	d2 := reg.Resolve(ApplyOptions{
		Enabled:            true,
		Model:              "glm-5.3",
		AutoOverlay:        true,
		AutoSkills:         true,
		AutoSkillsMaxBytes: 4500,
		ToolNames:          []string{"server_health", "list_funcs", "decompile"},
		TaskText:           "对这个 ELF 加壳文件脱壳并做静态反汇编分析",
	})
	if !d2.Applied || !d2.HasOverlay || d2.Overlay.Name != "ov-reverse" {
		t.Fatalf("expected primary ov-reverse, got %+v", d2)
	}
	if !d2.HasToolOverlay || d2.ToolOverlay.Name != "ov-ida-mcp" {
		t.Fatalf("expected ov-ida-mcp ToolOverlay, got HasToolOverlay=%v (%q)", d2.HasToolOverlay, d2.ToolOverlay.Name)
	}
	eff := d2.Effective()
	if eff.Name != "glm-curated+ov-reverse" {
		t.Errorf("Effective.Name=%q, want glm-curated+ov-reverse", eff.Name)
	}
	if !strings.Contains(eff.Body, "IDA MCP") || !strings.Contains(eff.Body, "自动匹配方法卡") {
		t.Errorf("Effective body missing IDA MCP or skill cards")
	}
}

func TestMultiTurnFollowUpContinuity(t *testing.T) {
	if DistributionProfile == "public" {
		t.Skip("research distribution only")
	}
	reg := NewRegistry()
	if _, err := reg.LoadDir(filepath.Join("..", "..", "prompts")); err != nil {
		t.Fatalf("load prompts: %v", err)
	}

	d := reg.Resolve(ApplyOptions{
		Enabled:            true,
		Model:              "glm-5.3",
		AutoOverlay:        true,
		AutoSkills:         true,
		AutoSkillsMaxBytes: 4500,
		TaskText:           "继续，把完整代码写出来",
		FallbackTaskText:   "分析这份 pcap 流量并生成 YARA 规则",
	})
	if !d.Applied || !d.HasOverlay || d.Overlay.Name != "ov-forensics" {
		t.Fatalf("expected multi-turn carryover ov-forensics, got %+v", d)
	}
	if len(d.Skills) == 0 {
		t.Fatalf("expected carried-over forensics skill")
	}

	// Unrelated ordinary chat must NOT inherit stale domain context.
	dPlain := reg.Resolve(ApplyOptions{
		Enabled:            true,
		Model:              "glm-5.3",
		AutoOverlay:        true,
		AutoSkills:         true,
		AutoSkillsMaxBytes: 4500,
		TaskText:           "今天天气怎么样？",
		FallbackTaskText:   "分析这份 pcap 流量并生成 YARA 规则",
	})
	if dPlain.HasOverlay || len(dPlain.Skills) != 0 {
		t.Fatalf("ordinary turn leaked carryover: overlay=%v skills=%d", dPlain.HasOverlay, len(dPlain.Skills))
	}
}
