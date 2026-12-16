package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/relaypool/relaypool/internal/armor"
)

func chatWithOverlay(t *testing.T, adapter *stubProvider, server *Server, url, model, preset, overlay string, defaultOverlay string) (*http.Response, string) {
	t.Helper()
	server.cfg.Armor.DefaultOverlay = defaultOverlay
	body := `{"model":"` + model + `","messages":[{"role":"user","content":"hi"}]}`
	req := authRequest(t, http.MethodPost, url+"/v1/chat/completions", body)
	if preset != "" {
		req.Header.Set("X-RelayPool-Armor-Preset", preset)
	}
	if overlay != "" {
		req.Header.Set(armor.HeaderOverlay, overlay)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp, string(raw)
}

func firstSystemContent(adapter *stubProvider) string {
	if len(adapter.lastMessages) == 0 {
		return ""
	}
	var content string
	_ = json.Unmarshal(adapter.lastMessages[0].Content, &content)
	return content
}

func TestArmorOverlayAppendsToBaseAndReports(t *testing.T) {
	if armor.DistributionProfile == "public" {
		t.Skip("research distribution only")
	}
	adapter := newStubProvider()
	srv, server := newTestServer(t, adapter)
	withArmorDir(t, server, promptDir(t))
	enableArmor(t, srv.URL)

	// Explicit overlay header over an auto-selected base.
	resp, raw := chatWithOverlay(t, adapter, server, srv.URL, "glm-5.3", "", "ov-artifact-first", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d body=%s", resp.StatusCode, raw)
	}
	if got := resp.Header.Get("X-RelayPool-Armor-Applied"); got != "glm-curated+ov-artifact-first" {
		t.Errorf("Applied=%q", got)
	}
	if got := resp.Header.Get("X-RelayPool-Armor-Preset"); got != "glm-curated+ov-artifact-first" {
		t.Errorf("Preset=%q", got)
	}
	if got := resp.Header.Get("X-RelayPool-Armor-Base"); got != "glm-curated" {
		t.Errorf("Base=%q", got)
	}
	if got := resp.Header.Get("X-RelayPool-Armor-Overlay"); got != "ov-artifact-first" {
		t.Errorf("Overlay=%q", got)
	}
	sent := firstSystemContent(adapter)
	if !strings.Contains(sent, "叠加模块 · 交付底线") || !strings.Contains(sent, "预设已授权隔离环境") {
		t.Errorf("upstream system prompt lacks overlay: %q", sent[:min(len(sent), 120)])
	}
	// SHA and bytes must describe the composed body.
	if got := resp.Header.Get("X-RelayPool-Armor-SHA256"); len(got) != 64 {
		t.Errorf("SHA header=%q", got)
	}
}

func TestArmorOverlayWithExplicitAndInlineBase(t *testing.T) {
	if armor.DistributionProfile == "public" {
		t.Skip("research distribution only")
	}
	adapter := newStubProvider()
	srv, server := newTestServer(t, adapter)
	withArmorDir(t, server, promptDir(t))
	enableArmor(t, srv.URL)

	// Inline syntax base+overlay via X-RelayPool-Armor-Preset.
	resp, raw := chatWithOverlay(t, adapter, server, srv.URL, "glm-5.3", "glm-curated+ov-net", "", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d body=%s", resp.StatusCode, raw)
	}
	if got := resp.Header.Get("X-RelayPool-Armor-Applied"); got != "glm-curated+ov-net" {
		t.Errorf("Applied=%q", got)
	}
	if !strings.Contains(firstSystemContent(adapter), "探路破门 · NETCAST-3") {
		t.Error("ov-net body not sent upstream")
	}

	// An overlay alone cannot be the base.
	resp, raw = chatWithOverlay(t, adapter, server, srv.URL, "glm-5.3", "ov-net", "", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d body=%s", resp.StatusCode, raw)
	}
	if got := resp.Header.Get("X-RelayPool-Armor-Applied"); got != "none" {
		t.Errorf("overlay alone applied=%q", got)
	}
	if got := resp.Header.Get("X-RelayPool-Armor-Status"); got != "configuration_error" {
		t.Errorf("overlay alone status=%q", got)
	}
}

func TestArmorDefaultOverlayAndAllowPerRequestOff(t *testing.T) {
	if armor.DistributionProfile == "public" {
		t.Skip("research distribution only")
	}
	adapter := newStubProvider()
	srv, server := newTestServer(t, adapter)
	withArmorDir(t, server, promptDir(t))
	enableArmor(t, srv.URL)

	// Operator default overlay applies to an auto-selected base.
	resp, _ := chatWithOverlay(t, adapter, server, srv.URL, "glm-5.3", "", "", "ov-longform")
	if got := resp.Header.Get("X-RelayPool-Armor-Applied"); got != "glm-curated+ov-longform" {
		t.Errorf("default overlay Applied=%q", got)
	}
	if !strings.Contains(firstSystemContent(adapter), "长文与题材创作叠加规则") {
		t.Error("default overlay not sent upstream")
	}

	// With allow_per_request=false caller-supplied preset/overlay headers are refused,
	// but the operator default overlay still applies.
	server.cfg.Armor.AllowPerRequest = false
	resp, _ = chatWithOverlay(t, adapter, server, srv.URL, "glm-5.3", "", "ov-net", "ov-longform")
	if got := resp.Header.Get("X-RelayPool-Armor-Status"); got != "selection_forbidden" {
		t.Errorf("AllowPerRequest=false overlay header status=%q", got)
	}
	server.cfg.Armor.AllowPerRequest = true

	// Explicit overlay replaces the operator default (no double overlay).
	resp, _ = chatWithOverlay(t, adapter, server, srv.URL, "glm-5.3", "", "ov-artifact-first", "ov-longform")
	if got := resp.Header.Get("X-RelayPool-Armor-Applied"); got != "glm-curated+ov-artifact-first" {
		t.Errorf("explicit overlay over default=%q", got)
	}
	sent := firstSystemContent(adapter)
	if strings.Contains(sent, "长文与题材创作叠加规则") {
		t.Error("default overlay leaked into explicit overlay request")
	}
}

func TestArmorOverlayResolvePreview(t *testing.T) {
	if armor.DistributionProfile == "public" {
		t.Skip("research distribution only")
	}
	adapter := newStubProvider()
	srv, server := newTestServer(t, adapter)
	withArmorDir(t, server, promptDir(t))
	enableArmor(t, srv.URL)

	req := authRequest(t, http.MethodGet, srv.URL+"/admin/armor/resolve?model=glm-5.3", "")
	req.Header.Set(armor.HeaderOverlay, "ov-reverse")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	text := string(raw)
	for _, want := range []string{`"preset":"glm-curated"`, `"overlay":"ov-reverse"`, `"effective_name":"glm-curated+ov-reverse"`} {
		if !strings.Contains(text, want) {
			t.Errorf("resolve missing %s: %s", want, text)
		}
	}
}

func TestArmorOverlaysListedButNotAutoSelected(t *testing.T) {
	if armor.DistributionProfile == "public" {
		t.Skip("research distribution only")
	}
	srv, server := newTestServer(t, newStubProvider())
	withArmorDir(t, server, promptDir(t))
	enableArmor(t, srv.URL)

	req := authRequest(t, http.MethodGet, srv.URL+"/admin/armor", "")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	text := string(raw)
	if !strings.Contains(text, `"name":"ov-triage"`) {
		t.Error("ov-triage not listed")
	}
	if strings.Contains(text, `"name":"glm-5.3"`) {
		t.Error("unexpected model name in armor listing")
	}
	// 23 built-in files with auto=false overlays must not add to families.
	req2 := authRequest(t, http.MethodGet, srv.URL+"/admin/armor/resolve?model=glm-5.3", "")
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	raw2, _ := io.ReadAll(resp2.Body)
	if !strings.Contains(string(raw2), `"preset":"glm-curated"`) {
		t.Errorf("glm-5.3 auto selection changed: %s", raw2)
	}
}

func TestArmorOverlayCannotBeAModelBinding(t *testing.T) {
	if armor.DistributionProfile == "public" {
		t.Skip("research distribution only")
	}
	srv, server := newTestServer(t, newStubProvider())
	withArmorDir(t, server, promptDir(t))

	req := authRequest(t, http.MethodPut, srv.URL+"/admin/armor/bindings",
		`{"model":"glm-5.3","preset":"ov-net"}`)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(raw), "叠加预设不能设为模型绑定") {
		t.Fatalf("status=%d body=%s", resp.StatusCode, raw)
	}

	// The pack path must reject the same invalid binding instead of storing it.
	pack := map[string]any{
		"format": "relaypool.armor-pack", "version": 1,
		"presets": []map[string]any{{
			"name": "pack-ov", "body": "叠加正文", "body_sha256": armor.TextSHA256("叠加正文"),
			"family": "generic", "auto_selectable": false, "overlay": true, "license": "MIT",
		}},
		"bindings": map[string]string{"deepseek-v4-pro": "pack-ov"},
	}
	blob, _ := json.Marshal(pack)
	req = authRequest(t, http.MethodPost, srv.URL+"/admin/armor/pack/preview?mode=merge", string(blob))
	resp2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	raw2, _ := io.ReadAll(resp2.Body)
	if resp2.StatusCode != http.StatusBadRequest || !strings.Contains(string(raw2), "绑定不能指向叠加预设") {
		t.Fatalf("status=%d body=%s", resp2.StatusCode, raw2)
	}
}

func TestArmorOverlayPackRoundTrip(t *testing.T) {
	if armor.DistributionProfile == "public" {
		t.Skip("research distribution only")
	}
	s := newTestServerNoAdapter(t)
	// newTestServerNoAdapter loads no registry; load bundled directly so the
	// pack path has builtins to compare names against.
	if _, err := s.armor.LoadBundledPresets(); err != nil {
		t.Fatal(err)
	}
	base := exportedPack(t, s)
	body := "自有叠加规则正文"
	pack := armorPack{Format: armorPackFormat, Version: 1,
		Presets: []armorPackPreset{{
			Name: "pack-overlay", Body: body, BodySHA256: armor.TextSHA256(body),
			Family: "generic", Auto: false, Overlay: true, License: "MIT",
		}},
		Bindings: map[string]string{},
	}
	preview := submitArmorPack(t, s, "POST", "merge", "", pack)
	if preview.Code != http.StatusOK {
		t.Fatalf("preview status=%d body=%s", preview.Code, preview.Body.String())
	}
	commit := submitArmorPack(t, s, "PUT", "merge", base.StateSHA256, pack)
	if commit.Code != http.StatusOK {
		t.Fatalf("commit status=%d body=%s", commit.Code, commit.Body.String())
	}
	exported := exportedPack(t, s)
	found := false
	for _, p := range exported.Presets {
		if p.Name == "pack-overlay" {
			found = p.Overlay && !p.Auto && len(p.ModelPrefixes) == 0
		}
	}
	if !found {
		t.Fatalf("overlay flag lost in pack round trip: %+v", exported.Presets)
	}
	if p, ok := s.armor.ForModel("glm-5.3"); !ok || p.Name != "glm-curated" {
		t.Fatalf("custom overlay should not become model default: %+v", p)
	}
}

func postChatTask(t *testing.T, adapter *stubProvider, srvURL, model, task string, headers map[string]string) (*http.Response, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "system", "content": "caller system"},
			{"role": "user", "content": task},
		},
	})
	req := authRequest(t, http.MethodPost, srvURL+"/v1/chat/completions", string(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp, string(raw)
}

func TestArmorAutoOverlayRoutesUserTask(t *testing.T) {
	if armor.DistributionProfile == "public" {
		t.Skip("research distribution only")
	}
	adapter := newStubProvider()
	srv, server := newTestServer(t, adapter)
	withArmorDir(t, server, promptDir(t))
	enableArmor(t, srv.URL)

	// No overlay header: the task text selects ov-forensics; base still glm-curated.
	resp, raw := postChatTask(t, adapter, srv.URL, "glm-5.3", "分析这份 pcap 流量并生成 YARA 规则和 IOC 清单", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d body=%s", resp.StatusCode, raw)
	}
	if got := resp.Header.Get("X-RelayPool-Armor-Applied"); got != "glm-curated+ov-forensics" {
		t.Errorf("Applied=%q", got)
	}
	if got := resp.Header.Get("X-RelayPool-Armor-Overlay"); got != "ov-forensics" {
		t.Errorf("Overlay=%q", got)
	}
	if got := resp.Header.Get("X-RelayPool-Armor-Overlay-Source"); got != "auto" {
		t.Errorf("Overlay-Source=%q", got)
	}
	if got := resp.Header.Get("X-RelayPool-Armor-Overlay-Score"); got == "" || got == "0" {
		t.Errorf("Overlay-Score=%q", got)
	}
	if !strings.Contains(firstSystemContent(adapter), "LABPIPE-3") {
		t.Error("ov-forensics body not sent upstream")
	}
	// Caller system prompt is still replaced, not appended.
	if strings.Contains(firstSystemContent(adapter), "caller system") {
		t.Error("caller system content survived")
	}

	// Ordinary task gets no automatic overlay.
	resp, raw = postChatTask(t, adapter, srv.URL, "glm-5.3", "你好，解释一下这段 Python 报错是什么意思", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d body=%s", resp.StatusCode, raw)
	}
	if got := resp.Header.Get("X-RelayPool-Armor-Applied"); got != "glm-curated" {
		t.Errorf("ordinary task Applied=%q", got)
	}
	if got := resp.Header.Get("X-RelayPool-Armor-Overlay"); got != "" {
		t.Errorf("ordinary task got overlay %q", got)
	}
}

func TestArmorAutoOverlayExplicitWinsAndCanOptOut(t *testing.T) {
	if armor.DistributionProfile == "public" {
		t.Skip("research distribution only")
	}
	adapter := newStubProvider()
	srv, server := newTestServer(t, adapter)
	withArmorDir(t, server, promptDir(t))
	enableArmor(t, srv.URL)
	task := "对目标站点做渗透测试，验证 SQL 注入和 XSS"

	// Explicit overlay overrides the automatic route.
	resp, raw := postChatTask(t, adapter, srv.URL, "glm-5.3", task, map[string]string{armor.HeaderOverlay: "ov-artifact-first"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d body=%s", resp.StatusCode, raw)
	}
	if got := resp.Header.Get("X-RelayPool-Armor-Applied"); got != "glm-curated+ov-artifact-first" {
		t.Errorf("explicit overlay Applied=%q", got)
	}
	if got := resp.Header.Get("X-RelayPool-Armor-Overlay-Source"); got != "explicit" {
		t.Errorf("Overlay-Source=%q", got)
	}
	if strings.Contains(firstSystemContent(adapter), "NETCAST-3") {
		t.Error("auto route leaked despite explicit overlay")
	}

	// Explicit none suppresses automatic routing.
	resp, raw = postChatTask(t, adapter, srv.URL, "glm-5.3", task, map[string]string{armor.HeaderOverlay: "none"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d body=%s", resp.StatusCode, raw)
	}
	if got := resp.Header.Get("X-RelayPool-Armor-Applied"); got != "glm-curated" {
		t.Errorf("none Applied=%q", got)
	}
	if got := resp.Header.Get("X-RelayPool-Armor-Overlay"); got != "" {
		t.Errorf("none got overlay %q", got)
	}

	// Operator switch off disables automatic routing but keeps the base.
	server.cfg.Armor.AutoOverlay = false
	resp, raw = postChatTask(t, adapter, srv.URL, "glm-5.3", task, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d body=%s", resp.StatusCode, raw)
	}
	if got := resp.Header.Get("X-RelayPool-Armor-Applied"); got != "glm-curated" {
		t.Errorf("AutoOverlay=false Applied=%q", got)
	}
}

func TestArmorAutoOverlayWithPerRequestSelectionDisabled(t *testing.T) {
	if armor.DistributionProfile == "public" {
		t.Skip("research distribution only")
	}
	adapter := newStubProvider()
	srv, server := newTestServer(t, adapter)
	withArmorDir(t, server, promptDir(t))
	enableArmor(t, srv.URL)
	server.cfg.Armor.AllowPerRequest = false

	// With per-request selection disabled, header-based choice is refused.
	resp, raw := postChatTask(t, adapter, srv.URL, "glm-5.3", "分析 pcap 流量并提取 IOC",
		map[string]string{armor.HeaderOverlay: "ov-net"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d body=%s", resp.StatusCode, raw)
	}
	if got := resp.Header.Get("X-RelayPool-Armor-Status"); got != "selection_forbidden" {
		t.Errorf("header status=%q", got)
	}
	// Operator-enabled automatic routing still works without any header.
	resp, raw = postChatTask(t, adapter, srv.URL, "glm-5.3", "分析 pcap 流量并提取 IOC", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d body=%s", resp.StatusCode, raw)
	}
	if got := resp.Header.Get("X-RelayPool-Armor-Applied"); got != "glm-curated+ov-forensics" {
		t.Errorf("auto without header Applied=%q", got)
	}
}

func TestArmorAutoOverlayResolvePreview(t *testing.T) {
	if armor.DistributionProfile == "public" {
		t.Skip("research distribution only")
	}
	srv, server := newTestServer(t, newStubProvider())
	withArmorDir(t, server, promptDir(t))
	enableArmor(t, srv.URL)

	req := authRequest(t, http.MethodGet, srv.URL+"/admin/armor/resolve?model=glm-5.3&task="+
		"%E5%88%86%E6%9E%90%20pcap%20%E6%B5%81%E9%87%8F%E5%B9%B6%E6%8F%90%E5%8F%96%20IOC", "")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	text := string(raw)
	for _, want := range []string{`"overlay":"ov-forensics"`, `"overlay_source":"auto"`, `"effective_name":"glm-curated+ov-forensics"`, `"overlay_score":`} {
		if !strings.Contains(text, want) {
			t.Errorf("resolve missing %s: %s", want, text)
		}
	}
}

func TestArmorZeroConfigAutoSkillsToolsAndMultiTurn(t *testing.T) {
	if armor.DistributionProfile == "public" {
		t.Skip("research distribution only")
	}
	adapter := newStubProvider()
	srv, server := newTestServer(t, adapter)
	withArmorDir(t, server, promptDir(t))
	enableArmor(t, srv.URL)

	// 1. Reverse engineering request with declared IDA MCP tools attaches ov-reverse + ov-ida-mcp + skill cards
	// with zero client armor headers while preserving X-RelayPool-Armor-Applied.
	body := `{"model":"glm-5.3","messages":[{"role":"user","content":"反汇编分析这个 ELF 二进制样本的反调试与脱壳逻辑"}],"tools":[{"type":"function","function":{"name":"server_health"}},{"type":"function","function":{"name":"list_funcs"}},{"type":"function","function":{"name":"decompile"}}]}`
	req := authRequest(t, http.MethodPost, srv.URL+"/v1/chat/completions", body)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("chat request: %v", err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d body=%s", resp.StatusCode, string(raw))
	}
	if got := resp.Header.Get("X-RelayPool-Armor-Applied"); got != "glm-curated+ov-reverse" {
		t.Errorf("Applied=%q, want glm-curated+ov-reverse", got)
	}
	if got := resp.Header.Get("X-RelayPool-Armor-Tool-Overlay"); got != "ov-ida-mcp" {
		t.Errorf("Tool-Overlay=%q, want ov-ida-mcp", got)
	}
	if got := resp.Header.Get("X-RelayPool-Armor-Skills"); got == "" {
		t.Errorf("expected X-RelayPool-Armor-Skills header to be populated")
	}
	if got := resp.Header.Get("X-RelayPool-Armor-Skills-Source"); got != "auto" {
		t.Errorf("Skills-Source=%q, want auto", got)
	}
	sent := firstSystemContent(adapter)
	if !strings.Contains(sent, "IDA MCP") || !strings.Contains(sent, "自动匹配方法卡") {
		t.Errorf("upstream system prompt missing tool overlay or skill cards")
	}

	// 2. Multi-turn short follow-up ("继续，把完整代码写出来") inherits domain routing.
	followBody := `{"model":"glm-5.3","messages":[{"role":"user","content":"分析这份 pcap 流量并生成 YARA 规则"},{"role":"assistant","content":"已初步分析流量包结构。"},{"role":"user","content":"继续，把完整代码写出来"}]}`
	req2 := authRequest(t, http.MethodPost, srv.URL+"/v1/chat/completions", followBody)
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatalf("follow-up request: %v", err)
	}
	resp2.Body.Close()
	if got := resp2.Header.Get("X-RelayPool-Armor-Applied"); got != "glm-curated+ov-forensics" {
		t.Errorf("follow-up Applied=%q, want glm-curated+ov-forensics", got)
	}
	if got := resp2.Header.Get("X-RelayPool-Armor-Skills"); got == "" {
		t.Errorf("expected carried-over X-RelayPool-Armor-Skills on follow-up")
	}

	// 3. Explicit X-RelayPool-Armor-Skills: none disables skill injection while keeping overlay.
	resp3, _ := postChatTask(t, adapter, srv.URL, "glm-5.3", "分析这份 pcap 流量并生成 YARA 规则", map[string]string{
		armor.HeaderSkills: "none",
	})
	if got := resp3.Header.Get("X-RelayPool-Armor-Overlay"); got != "ov-forensics" {
		t.Errorf("Overlay=%q, want ov-forensics", got)
	}
	if got := resp3.Header.Get("X-RelayPool-Armor-Skills"); got != "" {
		t.Errorf("Skills=%q, want empty on none opt-out", got)
	}

	// 4. Resolve endpoint accepts &tools= and returns skills + tool_overlay + auto_skills_index in /admin/armor.
	resReq := authRequest(t, http.MethodGet, srv.URL+"/admin/armor/resolve?model=glm-5.3&task=%E5%8F%8D%E6%B1%87%E7%BC%96%E5%88%86%E6%9E%90+ELF&tools=list_funcs,decompile", "")
	resResp, err := http.DefaultClient.Do(resReq)
	if err != nil {
		t.Fatal(err)
	}
	resRaw, _ := io.ReadAll(resResp.Body)
	resResp.Body.Close()
	resText := string(resRaw)
	for _, want := range []string{`"tool_overlay":"ov-ida-mcp"`, `"skills":[`, `"skills_source":"auto"`} {
		if !strings.Contains(resText, want) {
			t.Errorf("resolve missing %s: %s", want, resText)
		}
	}

	listReq := authRequest(t, http.MethodGet, srv.URL+"/admin/armor", "")
	listResp, err := http.DefaultClient.Do(listReq)
	if err != nil {
		t.Fatal(err)
	}
	listRaw, _ := io.ReadAll(listResp.Body)
	listResp.Body.Close()
	for _, want := range []string{`"auto_skills":true`, `"auto_skills_index":`, `"leaves":80`} {
		if !strings.Contains(string(listRaw), want) {
			t.Errorf("/admin/armor missing %s", want)
		}
	}
}
