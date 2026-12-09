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
