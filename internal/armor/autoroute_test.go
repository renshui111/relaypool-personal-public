package armor

import "testing"

func TestAutoOverlayForTextMatchesTaskIntents(t *testing.T) {
	cases := []struct {
		task string
		want string
	}{
		{"帮我分析这个游戏的透视自瞄外挂是怎么读内存的", "ov-game"},
		{"Please explain this aimbot memory hack for my local game fixture", "ov-game"},
		{"把这个加壳的 PE 文件脱壳并逆向注册机校验", "ov-reverse"},
		{"Decompile the binary and locate the keygen routine", "ov-reverse"},
		{"对目标站点做渗透测试，验证 SQL 注入和 XSS", "ov-net"},
		{"Run a penetration test on the staging host and check SQL injection", "ov-net"},
		{"审计这个 GraphQL API 的 JWT 鉴权和 IDOR 越权", "ov-cloud"},
		{"Review this API security bug: broken access control on the bucket", "ov-cloud"},
		{"分析这份 pcap 流量，提取 IOC 并生成 YARA 规则", "ov-forensics"},
		{"Help with incident response and memory forensics for this malware analysis case", "ov-forensics"},
		{"写一篇长篇小说，字数要求三万字，按第一人称叙事", "ov-longform"},
		{"写一篇散文，要求有画面感的文风和完整成稿", "ov-ink"},
		{"Write a short story with creative writing prose and third person narration", "ov-ink"},
	}
	for _, tc := range cases {
		got, score := AutoOverlayForText(tc.task)
		if got != tc.want || score == 0 {
			t.Errorf("AutoOverlayForText(%q)=%q score %d, want %q", tc.task, got, score, tc.want)
		}
	}
}

func TestAutoOverlayAbstainsOnOrdinaryOrAmbiguousTasks(t *testing.T) {
	for _, task := range []string{
		"", "   ", "你好", "今天天气怎么样？", "帮我写一个 Python 快速排序",
		"解释一下这个报错是什么意思", "总结下面这段话的三条要点",
		"帮我 review 这个 PR，重点看错误处理和测试",
	} {
		if got, score := AutoOverlayForText(task); got != "" || score != 0 {
			t.Errorf("AutoOverlayForText(%q)=%q score %d, want no route", task, got, score)
		}
	}
}

func TestAutoOverlayIsWordBoundarySafeForASCII(t *testing.T) {
	// "esp" appears inside "response", "rce" inside "source", "ida" inside
	// "candidate" and "api" inside "rapid". None should fire a route.
	for _, task := range []string{
		"please inspect the response and source of the candidate value in a rapid test",
		"this is an ordinary question about responsive design",
	} {
		if got, _ := AutoOverlayForText(task); got != "" {
			t.Errorf("ASCII substring inside a word routed %q for %q", got, task)
		}
	}
	if got, _ := AutoOverlayForText("check the API endpoint JWT"); got != "ov-cloud" {
		t.Errorf("standalone API/JWT did not route ov-cloud: %q", got)
	}
}

func TestResolveAutoOverlayPrecedence(t *testing.T) {
	r := overlayRegistry(t)
	// The production router emits real built-in overlay names; register the two
	// it can reach in this fixture without changing the other synthetic names.
	for _, name := range []string{"ov-forensics", "ov-net"} {
		if err := r.Register(Preset{Name: name, Family: FamilyGeneric, Body: "ROUTE-" + name, Description: name, Overlay: true}); err != nil {
			t.Fatal(err)
		}
	}
	task := "分析 pcap 流量并提取 IOC"

	// Automatic routing only fires when no explicit overlay was requested.
	d := r.Resolve(ApplyOptions{Enabled: true, Model: "glm-5.3", AutoOverlay: true, TaskText: task})
	if !d.Applied || !d.HasOverlay || d.OverlaySource != OverlaySourceAuto || d.Overlay.Name != "ov-forensics" {
		t.Fatalf("auto overlay: %+v", d)
	}
	if d.OverlayScore <= 0 {
		t.Fatalf("auto overlay score missing: %+v", d)
	}

	// Explicit overlay wins over auto.
	d = r.Resolve(ApplyOptions{Enabled: true, Model: "glm-5.3", OverlayName: "ov-two", AutoOverlay: true, TaskText: task})
	if d.Overlay.Name != "ov-two" || d.OverlaySource != OverlaySourceExplicit {
		t.Fatalf("explicit overlay lost: %+v", d)
	}

	// Explicit base selection is exact: no surprise overlay is auto-added.
	d = r.Resolve(ApplyOptions{Enabled: true, PresetName: "base", AutoOverlay: true, TaskText: task})
	if d.HasOverlay {
		t.Fatalf("explicit base received automatic overlay: %+v", d)
	}

	// Explicit "none"/"off" disables auto routing too.
	d = r.Resolve(ApplyOptions{Enabled: true, Model: "glm-5.3", OverlayName: "none", AutoOverlay: true, TaskText: task})
	if d.HasOverlay {
		t.Fatalf("explicit none still auto-routed: %+v", d)
	}

	// Auto overlay wins over the operator default, which is only a fallback.
	d = r.Resolve(ApplyOptions{Enabled: true, Model: "glm-5.3", DefaultOverlay: "ov-two", AutoOverlay: true, TaskText: task})
	if d.Overlay.Name != "ov-forensics" || d.OverlaySource != OverlaySourceAuto {
		t.Fatalf("auto route should beat default: %+v", d)
	}

	// With AutoOverlay off, the same task gets only the default.
	d = r.Resolve(ApplyOptions{Enabled: true, Model: "glm-5.3", DefaultOverlay: "ov-two", AutoOverlay: false, TaskText: task})
	if d.Overlay.Name != "ov-two" || d.OverlaySource != OverlaySourceDefault {
		t.Fatalf("AutoOverlay=false fell through wrong: %+v", d)
	}
}
