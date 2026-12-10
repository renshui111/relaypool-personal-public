package api

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/relaypool/relaypool/internal/pool"
	"github.com/relaypool/relaypool/internal/store"
)

func TestExistingAccountBrowserReloginPreservesAccountAndGuardsExpiry(t *testing.T) {
	s, _ := claudeLoginTestServer(t)

	// 1. 先创建带权重、优先级和现有凭证的 Claude 账号。
	acc, err := s.store.CreateAccount(t.Context(), store.Account{
		Name:     "主力 Claude",
		Provider: "claude",
		Region:   "global",
		AuthType: "oauth",
		Enabled:  true,
		Priority: 88,
		Weight:   200,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.store.UpsertCredential(t.Context(), store.Credential{
		AccountID: acc.ID,
		Format:    "claude-oauth-v1",
		Payload:   []byte(`{"access_token":"old-token","refresh_token":"old-refresh"}`),
		AuthType:  "oauth",
		ExpiresAt: time.Now().Add(-time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	s.pool.Upsert(s.accountPoolItem(acc))
	s.pool.MarkClassified(acc.ID, pool.Classified{Kind: pool.KindAuth, Cooldown: 10 * time.Minute, Message: "expired"}, 3)

	// 2. 启动重新授权后取消，不能删除或停用原账号，也不能把已取消会话误报为 done。
	loginID1, _ := startClaudeTestLogin(t, s, "127.0.0.1:9876", `{"account_id":"`+acc.ID+`"}`)
	if !strings.HasPrefix(loginID1, "relogin_") {
		t.Fatalf("expected relogin_ prefix, got %q", loginID1)
	}
	loginTestRequest(s, "POST", "/admin/accounts/login/"+loginID1+"/cancel", "{}")
	kept, err := s.store.GetAccount(t.Context(), acc.ID)
	if err != nil || !kept.Enabled || kept.Priority != 88 || kept.Weight != 200 {
		t.Fatalf("cancelling relogin altered or deleted existing account: %+v, err=%v", kept, err)
	}
	if pollCanceled := loginTestRequest(s, "GET", "/admin/accounts/login/"+loginID1, ""); pollCanceled.Code != 404 {
		t.Fatalf("cancelled relogin must not report done from old credential: %d %s", pollCanceled.Code, pollCanceled.Body.String())
	}

	// 3. 再次启动并完成授权：原账号 ID、权重、优先级保留，新凭证入库，认证冷却立即解除。
	loginID2, _ := startClaudeTestLogin(t, s, "127.0.0.1:9876", `{"account_id":"`+acc.ID+`"}`)
	p, ok := s.getLogin(loginID2)
	if !ok {
		t.Fatal("pending relogin missing")
	}
	cb := httptest.NewRequest("GET", "/callback?code=reauth-ok&state="+url.QueryEscape(p.flow.session.State), nil)
	cbW := httptest.NewRecorder()
	s.Handler().ServeHTTP(cbW, cb)
	if cbW.Code != 200 {
		t.Fatalf("callback failed: %d %s", cbW.Code, cbW.Body.String())
	}

	pollDone := loginTestRequest(s, "GET", "/admin/accounts/login/"+loginID2, "")
	if pollDone.Code != 200 || !strings.Contains(pollDone.Body.String(), `"status":"done"`) {
		t.Fatalf("late poll after relogin callback failed: %d %s", pollDone.Code, pollDone.Body.String())
	}
	updatedCred, err := s.store.GetCredential(t.Context(), acc.ID)
	if err != nil || !strings.Contains(string(updatedCred.Payload), "synthetic-claude-access") {
		t.Fatalf("credential not updated in place: err=%v", err)
	}
	live, _ := s.pool.ByID(acc.ID)
	if live.AccountDownUntil().After(time.Now()) || live.LastKind != "" || live.Priority != 88 || live.Weight != 200 {
		t.Fatalf("pool item health/config unexpected after relogin: %+v", live)
	}
}

func TestManualCooldownClearModelsUpdateAndPoolRouting(t *testing.T) {
	s := newTestServerNoAdapter(t)

	// 1. 创建兼容 API 账号并验证手动修改型号清单、手动解除模型与账号冷却。
	created := loginTestRequest(s, "POST", "/admin/accounts", `{"name":"兼容号","provider":"openai-compatible","region":"global","auth_type":"api_key","quota_scope":"shared","quota_group":"team-a","credential":"{\"base_url\":\"https://api.example.com/v1\",\"api_key\":\"sk-keep-me\",\"models\":[\"old-m\"]}"}`)
	if created.Code != 201 {
		t.Fatalf("create account: %d %s", created.Code, created.Body.String())
	}
	var accView struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(created.Body.Bytes(), &accView)

	putModels := loginTestRequest(s, "PUT", "/admin/accounts/"+accView.ID+"/models", `{"models":["gpt-4.1","claude-sonnet-4","GPT-4.1"]}`)
	if putModels.Code != 200 {
		t.Fatalf("put models: %d %s", putModels.Code, putModels.Body.String())
	}
	live, _ := s.pool.ByID(accView.ID)
	if len(live.Models) != 2 || live.Models[0] != "gpt-4.1" {
		t.Fatalf("unexpected live models: %+v", live.Models)
	}
	cred, err := s.store.GetCredential(t.Context(), accView.ID)
	if err != nil || !strings.Contains(string(cred.Payload), "sk-keep-me") || !strings.Contains(string(cred.Payload), "claude-sonnet-4") {
		t.Fatalf("credential secret or updated models lost: %s, err=%v", string(cred.Payload), err)
	}

	s.pool.MarkClassified(accView.ID, pool.Classified{Kind: pool.KindRateLimit, Model: "gpt-4.1", Cooldown: 5 * time.Minute}, 3)
	s.pool.MarkClassified(accView.ID, pool.Classified{Kind: pool.KindQuota, Cooldown: 10 * time.Minute}, 3)

	// liveHealth 应准确识别冷却账号。
	statsW := loginTestRequest(s, "GET", "/admin/stats?window=1h", "")
	if statsW.Code != 200 || !strings.Contains(statsW.Body.String(), `"accounts_cooling":1`) {
		t.Fatalf("liveHealth did not report cooling account: %s", statsW.Body.String())
	}

	clearModel := loginTestRequest(s, "POST", "/admin/accounts/"+accView.ID+"/cooldown/clear", `{"model":"gpt-4.1"}`)
	if clearModel.Code != 200 {
		t.Fatalf("clear model cooldown: %d %s", clearModel.Code, clearModel.Body.String())
	}
	live, _ = s.pool.ByID(accView.ID)
	if len(live.ModelDownUntil) != 0 || !live.AccountDownUntil().After(time.Now()) {
		t.Fatalf("expected model cooldown cleared while account cooldown kept: %+v", live)
	}

	clearAll := loginTestRequest(s, "POST", "/admin/accounts/"+accView.ID+"/cooldown/clear", `{}`)
	if clearAll.Code != 200 {
		t.Fatalf("clear all cooldown: %d %s", clearAll.Code, clearAll.Body.String())
	}
	live, _ = s.pool.ByID(accView.ID)
	if live.AccountDownUntil().After(time.Now()) || live.LastKind != "" {
		t.Fatalf("expected account and group cooldown cleared: %+v", live)
	}

	// 2. 路由策略查询与持久化切换。
	badRouting := loginTestRequest(s, "PUT", "/admin/pool/routing", `{"strategy":"invalid"}`)
	if badRouting.Code != 400 {
		t.Fatalf("expected 400 on invalid strategy, got %d", badRouting.Code)
	}
	putRouting := loginTestRequest(s, "PUT", "/admin/pool/routing", `{"strategy":"weighted-round-robin"}`)
	if putRouting.Code != 200 || s.pool.Strategy() != pool.StrategyWeightedRoundRobin {
		t.Fatalf("put routing failed: %d %s", putRouting.Code, putRouting.Body.String())
	}
	saved, err := s.store.GetSetting(t.Context(), store.SettingPoolRouting)
	if err != nil || saved != pool.StrategyWeightedRoundRobin {
		t.Fatalf("routing strategy not persisted: %q %v", saved, err)
	}
}

func TestRequestLogExtendedFiltersAndFields(t *testing.T) {
	s := newTestServerNoAdapter(t)
	cached := int64(80)
	sample := int64(100)
	prompt := 100
	comp := 20
	tot := 120
	if err := s.store.StartRequest(t.Context(), store.RequestLog{
		ID: "req_alpha123", APIKeyID: "key_one", Protocol: "messages",
		RequestedModel: "claude-sonnet-4", MappedModel: "claude-sonnet-4-20250514",
		Status: store.StatusStreaming,
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.store.FinishRequest(t.Context(), store.RequestLog{
		ID: "req_alpha123", Status: store.StatusOK, AccountID: "acc_1", Provider: "claude",
		MappedModel: "claude-sonnet-4-20250514",
		PromptTokens: &prompt, CompletionTokens: &comp, TotalTokens: &tot,
		CachedInputTokens: &cached, CacheSampleInputTokens: &sample,
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.store.StartRequest(t.Context(), store.RequestLog{
		ID: "req_beta456", APIKeyID: "key_two", Protocol: "chat.completions",
		RequestedModel: "glm-5.2", Status: store.StatusStreaming,
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.store.FinishRequest(t.Context(), store.RequestLog{
		ID: "req_beta456", Status: store.StatusError, AccountID: "acc_2", Provider: "workbuddy",
		ErrorKind: pool.KindRateLimit, ErrorCode: "429", ErrorMessage: "rate limited",
	}); err != nil {
		t.Fatal(err)
	}

	w1 := loginTestRequest(s, "GET", "/admin/requests?model=sonnet&api_key_id=key_one", "")
	if w1.Code != 200 || !strings.Contains(w1.Body.String(), "req_alpha123") || strings.Contains(w1.Body.String(), "req_beta456") || !strings.Contains(w1.Body.String(), `"cached_input_tokens":80`) {
		t.Fatalf("unexpected model/key filtered logs: %d %s", w1.Code, w1.Body.String())
	}
	w2 := loginTestRequest(s, "GET", "/admin/requests?error_kind=rate_limit&request_id=beta", "")
	if w2.Code != 200 || !strings.Contains(w2.Body.String(), "req_beta456") || strings.Contains(w2.Body.String(), "req_alpha123") {
		t.Fatalf("unexpected error_kind/request_id filtered logs: %d %s", w2.Code, w2.Body.String())
	}

	// 验证概览统计按账号汇总包含 Token 字段。
	statsW := loginTestRequest(s, "GET", "/admin/stats?window=1h", "")
	if statsW.Code != 200 || !strings.Contains(statsW.Body.String(), `"total_tokens":120`) {
		t.Fatalf("account stats missing token totals: %d %s", statsW.Code, statsW.Body.String())
	}
}

func TestOverviewStatsAllToday6hFilterAndModelRoutes(t *testing.T) {
	s := newTestServerNoAdapter(t)

	// 创建两个共享同一个统一模型 claude-sonnet-4.5 的账号（跨渠道主备优先级）+ 一个正在单模型冷却的账号。
	a1, err := s.store.CreateAccount(t.Context(), store.Account{
		Name: "主力 WorkBuddy", Provider: "workbuddy", Region: "cn", AuthType: "oauth",
		Enabled: true, Priority: 20, Weight: 100, MaxInflight: 4,
	})
	if err != nil {
		t.Fatal(err)
	}
	a2, err := s.store.CreateAccount(t.Context(), store.Account{
		Name: "备用 Qoder", Provider: "qoder", Region: "global", AuthType: "oauth",
		Enabled: true, Priority: 10, Weight: 50, MaxInflight: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, acc := range []store.Account{a1, a2} {
		if err := s.store.UpsertCredential(t.Context(), store.Credential{
			AccountID: acc.ID, Format: "json", Payload: []byte(`{"access_token":"tok"}`), AuthType: "oauth",
		}); err != nil {
			t.Fatal(err)
		}
		models := []string{"claude_sonnet_4_5", "glm-5.2", "deepseek-v4.1-flash"}
		if acc.ID == a2.ID {
			models = []string{"claude-4-5-sonnet", "deepseek-v4.1-flash-1017"}
		}
		item := s.accountPoolItem(acc)
		item.Models = models
		s.pool.Upsert(item)
	}
	s.pool.MarkClassified(a2.ID, pool.Classified{Kind: pool.KindRateLimit, Model: "claude-4-5-sonnet", Cooldown: 3 * time.Minute}, 3)

	// 插入三条最近调用（2 条属于 a1/workbuddy，1 条失败属于 a2/qoder），测试各窗口、维度过滤及 model_routes 聚合。
	ttfb1, lat1, tok1 := 150, 500, 90
	ttfb2, lat2, tok2 := 240, 800, 30
	for _, item := range []struct {
		id, acc, prov, model string
		ttfb, lat, tok       int
		status               string
	}{
		{"req_old", a1.ID, "workbuddy", "claude_sonnet_4_5", ttfb1, lat1, tok1, store.StatusOK},
		{"req_now1", a1.ID, "workbuddy", "claude_sonnet_4_5", ttfb1, lat1, tok1, store.StatusOK},
		{"req_now2", a2.ID, "qoder", "claude-4-5-sonnet", ttfb2, lat2, tok2, store.StatusError},
	} {
		tVal, lVal, tokVal := item.ttfb, item.lat, item.tok
		if err := s.store.StartRequest(t.Context(), store.RequestLog{
			ID: item.id, APIKeyID: "k1", Protocol: "messages",
			RequestedModel: item.model, MappedModel: item.model,
			Status: store.StatusStreaming,
		}); err != nil {
			t.Fatal(err)
		}
		errKind := ""
		if item.status == store.StatusError {
			errKind = pool.KindRateLimit
		}
		if err := s.store.FinishRequest(t.Context(), store.RequestLog{
			ID: item.id, Status: item.status, AccountID: item.acc, Provider: item.prov,
			MappedModel: item.model, LatencyMs: &lVal, TTFBMs: &tVal, TotalTokens: &tokVal,
			ErrorKind: errKind, ErrorCode: "429",
		}); err != nil {
			t.Fatal(err)
		}
	}

	for _, win := range []string{"6h", "today"} {
		w := loginTestRequest(s, "GET", "/admin/stats?window="+win, "")
		if w.Code != 200 {
			t.Fatalf("stats window=%s status=%d %s", win, w.Code, w.Body.String())
		}
	}

	allW := loginTestRequest(s, "GET", "/admin/stats?window=all", "")
	if allW.Code != 200 {
		t.Fatalf("stats window=all status=%d %s", allW.Code, allW.Body.String())
	}
	var allPayload struct {
		Window  string `json:"window"`
		Windows []struct {
			Key string `json:"key"`
		} `json:"windows"`
		Summary struct {
			Requests int64 `json:"requests"`
		} `json:"summary"`
		Series []struct {
			Requests int64 `json:"requests"`
		} `json:"series"`
		ModelRoutes []struct {
			Model         string   `json:"model"`
			CategoryID    string   `json:"category_id"`
			Subcategory   string   `json:"subcategory"`
			Aliases       []string `json:"aliases"`
			AccountsTotal int      `json:"accounts_total"`
			AccountsReady int      `json:"accounts_ready"`
			AccountsCool  int      `json:"accounts_cooling"`
			Requests      int64    `json:"requests"`
			Matches       []struct {
				AccountID string `json:"account_id"`
				State     string `json:"state"`
				Tier      int    `json:"tier"`
				Primary   bool   `json:"primary"`
				Requests  int64  `json:"requests"`
			} `json:"matches"`
		} `json:"model_routes"`
	}
	if err := json.Unmarshal(allW.Body.Bytes(), &allPayload); err != nil {
		t.Fatal(err)
	}
	if len(allPayload.Windows) != 7 || allPayload.Summary.Requests != 3 {
		t.Fatalf("unexpected all payload windows/requests: windows=%d requests=%d", len(allPayload.Windows), allPayload.Summary.Requests)
	}
	var seriesSum int64
	for _, b := range allPayload.Series {
		seriesSum += b.Requests
	}
	if seriesSum != 3 {
		t.Fatalf("all-window series missed historical rows: seriesSum=%d want 3", seriesSum)
	}
	var foundSonnet, foundDeepSeek bool
	for _, mr := range allPayload.ModelRoutes {
		if mr.Model == "deepseek-v4.1-flash" {
			foundDeepSeek = true
			if mr.CategoryID != "deepseek" || mr.Subcategory != "DeepSeek V4.1 系列" || mr.AccountsTotal != 2 || len(mr.Aliases) != 2 {
				t.Fatalf("expected cross-platform deepseek-v4.1-flash variants merged: %+v", mr)
			}
		}
		if mr.Model != "claude-sonnet-4.5" {
			continue
		}
		foundSonnet = true
		if mr.CategoryID != "claude" || mr.Subcategory != "Claude 4.5+ 系列" || mr.AccountsTotal != 2 || mr.AccountsReady != 1 || mr.AccountsCool != 1 || mr.Requests != 3 {
			t.Fatalf("unexpected sonnet route counts: %+v", mr)
		}
		if len(mr.Matches) != 2 || mr.Matches[0].AccountID != a1.ID || !mr.Matches[0].Primary || mr.Matches[0].Requests != 2 || mr.Matches[1].State != "model_cooldown" {
			t.Fatalf("unexpected sonnet route matches: %+v", mr.Matches)
		}
	}
	if !foundSonnet || !foundDeepSeek {
		t.Fatalf("missing canonical claude-sonnet-4.5 or deepseek-v4.1-flash route in %+v", allPayload.ModelRoutes)
	}

	// 按渠道过滤应只统计 qoder 的 1 条失败请求。
	filtW := loginTestRequest(s, "GET", "/admin/stats?window=all&provider=qoder", "")
	if filtW.Code != 200 || !strings.Contains(filtW.Body.String(), `"requests":1`) || !strings.Contains(filtW.Body.String(), `"failures":1`) {
		t.Fatalf("unexpected provider filter response: %d %s", filtW.Code, filtW.Body.String())
	}

	// 验证 liveHealth 对鉴权失败离线、局部模型冷却、core_models 及 /v1/models taxonomy 的一致性。
	a3, err := s.store.CreateAccount(t.Context(), store.Account{
		Name: "鉴权失效号", Provider: "workbuddy", Region: "cn", AuthType: "oauth", Enabled: true, Weight: 50,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.store.UpsertCredential(t.Context(), store.Credential{AccountID: a3.ID, Format: "workbuddy", Payload: []byte(`{"token":"t3"}`)}); err != nil {
		t.Fatal(err)
	}
	a3Item := s.accountPoolItem(a3)
	a3Item.Models = []string{"claude-sonnet-4.5"}
	s.pool.Upsert(a3Item)
	s.pool.MarkClassified(a3.ID, pool.Classified{Kind: pool.KindAuth, Message: "expired"}, 3)

	hW := loginTestRequest(s, "GET", "/admin/stats?window=24h", "")
	if hW.Code != 200 {
		t.Fatalf("stats 24h failed: %d %s", hW.Code, hW.Body.String())
	}
	var hPayload struct {
		Health struct {
			Ready        int `json:"accounts_ready"`
			ModelCooling int `json:"accounts_model_cooling"`
			Offline      int `json:"accounts_offline"`
			CoreModels   int `json:"core_models"`
		} `json:"health"`
		PrevSummary *store.PrevSummaryTotals `json:"prev_summary"`
	}
	if err := json.Unmarshal(hW.Body.Bytes(), &hPayload); err != nil {
		t.Fatal(err)
	}
	// a1 就绪，a2 因 claude-sonnet-4.5 局部冷却计入 ready + model_cooling=1，a3 因 KindAuth 计入 offline=1，归并核心模型共 3 个。
	if hPayload.Health.Ready != 2 || hPayload.Health.ModelCooling != 1 || hPayload.Health.Offline != 1 || hPayload.Health.CoreModels != 3 {
		t.Fatalf("unexpected aligned liveHealth metrics: %+v", hPayload.Health)
	}
	// 无上一周期历史日志时不虚构 prev_summary。
	if hPayload.PrevSummary != nil {
		t.Fatalf("expected nil prev_summary when no prior window data, got %+v", hPayload.PrevSummary)
	}

	modelsW := loginTestRequest(s, "GET", "/v1/models", "")
	if modelsW.Code != 200 || !strings.Contains(modelsW.Body.String(), `"taxonomy"`) || !strings.Contains(modelsW.Body.String(), `"category_id":"deepseek"`) {
		t.Fatalf("expected /v1/models to include backend taxonomy metadata: %d %s", modelsW.Code, modelsW.Body.String())
	}
}

func TestModelRoutesMultiAliasBestStatePromotionAndPerModelCache(t *testing.T) {
	s := newTestServerNoAdapter(t)
	acc, err := s.store.CreateAccount(t.Context(), store.Account{
		Name: "双别名号", Provider: "workbuddy", Region: "cn", AuthType: "oauth", Enabled: true, Weight: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.store.UpsertCredential(t.Context(), store.Credential{AccountID: acc.ID, Format: "workbuddy", Payload: []byte(`{"token":"t"}`)}); err != nil {
		t.Fatal(err)
	}
	item := s.accountPoolItem(acc)
	// Listed cooling alias FIRST, healthy alias SECOND — best-state promotion must report ready!
	item.Models = []string{"deepseek-v4.1-flash-1017", "deepseek-v4.1-flash"}
	s.pool.Upsert(item)
	s.pool.MarkClassified(acc.ID, pool.Classified{Kind: pool.KindRateLimit, Model: "deepseek-v4.1-flash-1017", Cooldown: 3 * time.Minute}, 3)

	cached := int64(120)
	sampleIn := int64(200)
	if err := s.store.StartRequest(t.Context(), store.RequestLog{
		ID: "req_cache_mr", APIKeyID: "k1", Protocol: "chat.completions",
		RequestedModel: "deepseek-v4.1-flash", MappedModel: "deepseek-v4.1-flash",
		Status: store.StatusStreaming,
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.store.FinishRequest(t.Context(), store.RequestLog{
		ID: "req_cache_mr", Status: store.StatusOK, AccountID: acc.ID, Provider: "workbuddy",
		MappedModel: "deepseek-v4.1-flash", CachedInputTokens: &cached, CacheSampleInputTokens: &sampleIn,
	}); err != nil {
		t.Fatal(err)
	}

	w := loginTestRequest(s, "GET", "/admin/stats?window=1h", "")
	if w.Code != 200 {
		t.Fatalf("stats failed: %d %s", w.Code, w.Body.String())
	}
	var payload struct {
		ModelRoutes []struct {
			Model             string `json:"model"`
			AccountsReady     int    `json:"accounts_ready"`
			AccountsCool      int    `json:"accounts_cooling"`
			CachedTokens      int64  `json:"cached_input_tokens"`
			SampleInputTokens int64  `json:"cache_sample_input_tokens"`
			CacheSamples      int64  `json:"cache_samples"`
			Matches           []struct {
				AccountID         string   `json:"account_id"`
				State             string   `json:"state"`
				NativeModel       string   `json:"native_model"`
				NativeAliases     []string `json:"native_aliases"`
				CachedTokens      int64    `json:"cached_input_tokens"`
				SampleInputTokens int64    `json:"cache_sample_input_tokens"`
				CacheSamples      int64    `json:"cache_samples"`
			} `json:"matches"`
		} `json:"model_routes"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.ModelRoutes) != 1 {
		t.Fatalf("expected 1 unified model route, got %+v", payload.ModelRoutes)
	}
	mr := payload.ModelRoutes[0]
	if mr.AccountsReady != 1 || mr.AccountsCool != 0 || mr.CachedTokens != 120 || mr.SampleInputTokens != 200 || mr.CacheSamples != 1 {
		t.Fatalf("unexpected promoted model_route summary: %+v", mr)
	}
	m := mr.Matches[0]
	if m.State != "ready" || m.NativeModel != "deepseek-v4.1-flash" || len(m.NativeAliases) != 2 || m.CachedTokens != 120 {
		t.Fatalf("expected best-state promotion to ready native deepseek-v4.1-flash, got %+v", m)
	}
}

func TestUnifiedOverviewEndpointDiagnosticsAndAuthStatusConsistency(t *testing.T) {
	s := newTestServerNoAdapter(t)

	// 1. Account with expired OAuth + KindAuth runtime failure (no active cooldown deadline -> status MUST be not_ready!).
	aAuth, err := s.store.CreateAccount(t.Context(), store.Account{
		Name: "认证失效号", Provider: "workbuddy", Region: "cn", AuthType: "oauth", Enabled: true, Weight: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.store.UpsertCredential(t.Context(), store.Credential{
		AccountID: aAuth.ID, Format: "workbuddy", Payload: []byte(`{"token":"t"}`),
		AuthType: "oauth", ExpiresAt: time.Now().Add(-15 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	itemAuth := s.accountPoolItem(aAuth)
	itemAuth.Models = []string{"glm-5.2"}
	s.pool.Upsert(itemAuth)
	s.pool.MarkClassified(aAuth.ID, pool.Classified{Kind: pool.KindAuth, Message: "token expired"}, 3)

	// 2. Seed 5 requests in qoder (1 ok failover-rescued + 4 failed -> degraded provider diagnostic & failover_rescued).
	for i := 0; i < 5; i++ {
		st := store.StatusError
		attempts := 1
		errKind := pool.KindRateLimit
		armorName := ""
		if i == 0 {
			st = store.StatusOK
			attempts = 2
			errKind = ""
			armorName = "glm-default"
		}
		reqID := "req_ov_" + string(rune('a'+i))
		if err := s.store.StartRequest(t.Context(), store.RequestLog{
			ID: reqID, APIKeyID: "k1", Protocol: "chat.completions",
			RequestedModel: "glm-5.2", MappedModel: "glm-5.2",
			Status: store.StatusStreaming, AttemptCount: attempts,
		}); err != nil {
			t.Fatal(err)
		}
		if err := s.store.FinishRequest(t.Context(), store.RequestLog{
			ID: reqID, Status: st, AccountID: aAuth.ID, Provider: "qoder",
			MappedModel: "glm-5.2", AttemptCount: attempts, ArmorPreset: armorName,
			ErrorKind: errKind, ErrorCode: "429",
		}); err != nil {
			t.Fatal(err)
		}
	}

	// Verify include_static=1 returns complete unified snapshot.
	w1 := loginTestRequest(s, "GET", "/admin/overview?window=24h&include_static=1", "")
	if w1.Code != 200 {
		t.Fatalf("GET /admin/overview?include_static=1 failed: %d %s", w1.Code, w1.Body.String())
	}
	var snap1 struct {
		Ready    struct{ OK bool `json:"ok"` } `json:"ready"`
		Version  map[string]any              `json:"version"`
		Armor    map[string]any              `json:"armor"`
		KeyArmor map[string]any              `json:"key_armor"`
		Schedule map[string]any              `json:"schedule"`
		Recent   []map[string]any            `json:"recent"`
		Accounts []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Ready  *bool  `json:"ready"`
		} `json:"accounts"`
		Stats struct {
			Summary struct {
				Requests          int64 `json:"requests"`
				FailoverRequests  int64 `json:"failover_requests"`
				FailoverRecovered int64 `json:"failover_recovered"`
				ArmorRequests     int64 `json:"armor_requests"`
			} `json:"summary"`
			Diagnostics []overviewDiagnostic `json:"diagnostics"`
		} `json:"stats"`
	}
	if err := json.Unmarshal(w1.Body.Bytes(), &snap1); err != nil {
		t.Fatal(err)
	}
	if !snap1.Ready.OK || snap1.Version == nil || snap1.Armor == nil || snap1.KeyArmor == nil || snap1.Schedule == nil {
		t.Fatalf("missing static or ready fields in /admin/overview: %+v", snap1)
	}
	if len(snap1.Recent) != 5 || len(snap1.Accounts) != 1 {
		t.Fatalf("unexpected accounts/recent counts: accounts=%d recent=%d", len(snap1.Accounts), len(snap1.Recent))
	}
	if snap1.Accounts[0].Ready == nil || *snap1.Accounts[0].Ready || snap1.Accounts[0].Status != "not_ready" {
		t.Fatalf("expected KindAuth account status=not_ready & ready=false, got %+v", snap1.Accounts[0])
	}
	if snap1.Stats.Summary.Requests != 5 || snap1.Stats.Summary.FailoverRequests != 1 || snap1.Stats.Summary.FailoverRecovered != 1 || snap1.Stats.Summary.ArmorRequests != 1 {
		t.Fatalf("unexpected overview failover/armor summary: %+v", snap1.Stats.Summary)
	}
	var sawAuth, sawDegraded, sawRescued bool
	for _, d := range snap1.Stats.Diagnostics {
		if d.Kind == "auth_failed" {
			sawAuth = true
		}
		if d.Kind == "provider_degraded" {
			sawDegraded = true
		}
		if d.Kind == "failover_rescued" {
			sawRescued = true
		}
	}
	if !sawAuth || !sawDegraded || !sawRescued {
		t.Fatalf("missing expected backend diagnostics (auth=%v degraded=%v rescued=%v): %+v", sawAuth, sawDegraded, sawRescued, snap1.Stats.Diagnostics)
	}

	// Verify include_static=0 omits heavy static metadata sections.
	w0 := loginTestRequest(s, "GET", "/admin/overview?window=24h&include_static=0", "")
	if w0.Code != 200 {
		t.Fatalf("GET /admin/overview?include_static=0 failed: %d %s", w0.Code, w0.Body.String())
	}
	var raw0 map[string]any
	if err := json.Unmarshal(w0.Body.Bytes(), &raw0); err != nil {
		t.Fatal(err)
	}
	for _, omitted := range []string{"version", "armor", "key_armor", "schedule"} {
		if _, exists := raw0[omitted]; exists {
			t.Fatalf("expected include_static=0 to omit %q, got %+v", omitted, raw0[omitted])
		}
	}
}
