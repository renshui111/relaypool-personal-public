package api

import (
	"encoding/json"
	"github.com/relaypool/relaypool/internal/provider/compatible"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const previewSecret = "synthetic-preview-secret"

func sampleCredential(family, auth, region string, p map[string]any) map[string]any {
	c := map[string]any{"models": []string{"sample"}}
	if auth == "api_key" {
		c["api_key"] = previewSecret
		if family == "antigravity" {
			c["base_url"] = "http://127.0.0.1:9/antigravity"
			c["models"] = []string{"claude-test"}
		}
		if family == "openai-compatible" {
			c["base_url"] = "http://127.0.0.1:9/v1"
		}
		if list, ok := p["endpoints"].([]compatible.Endpoint); ok {
			for _, e := range list {
				if e.Region == region {
					c["base_url"] = strings.ReplaceAll(e.URL, "{workspace_id}", "sample")
					break
				}
			}
		}
		return c
	}
	c["access_token"] = previewSecret
	c["uid"] = "test-user"
	switch family {
	case "workbuddy":
		if region == "global" {
			c["domain"] = "workbuddy.ai"
		}
	case "codearts":
		return map[string]any{"credential_kind": "aksk", "access_key": "test-ak", "secret_key": previewSecret}
	case "officeace":
		return map[string]any{"model_app_key": "test-app", "model_app_secret": previewSecret, "model_base_url": "http://127.0.0.1:9/v1"}
	case "grok", "antigravity":
		c["mode"] = family
		c["project_id"] = "demo"
	case "gemini":
		c["project_id"] = "demo"
		c["mode"] = "code_assist"
	case "codex":
		c["account_id"] = "test-account"
	case "qoder", "trae", "trae-intl":
		c["region"] = region
		c["machine_id"] = "test-machine"
		c["device_id"] = "test-device"
	}
	return c
}

func TestAccountPreviewEveryChannel(t *testing.T) {
	s := newTestServerNoAdapter(t)
	entries := s.providerEntries()
	if len(entries) != len(s.registry.Families()) {
		t.Fatalf("missing channels: %d vs %d", len(entries), len(s.registry.Families()))
	}
	for _, entry := range entries {
		family := entry["id"].(string)
		for _, region := range entry["regions"].([]string) {
			for _, auth := range entry["auth_types"].([]string) {
				t.Run(family+"/"+region+"/"+auth, func(t *testing.T) {
					c := sampleCredential(family, auth, region, entry)
					req := map[string]any{"provider": family, "auth_type": auth, "region": region, "credential": string(mustJSON(c))}
					preview := callComplete(t, s, "POST", "/admin/accounts/preview", string(mustJSON(req)))
					if preview.Code != 200 || !strings.Contains(preview.Body.String(), `"state":"local"`) || strings.Contains(preview.Body.String(), previewSecret) {
						t.Fatal(preview.Body.String())
					}
					req["enabled"] = false
					req["name"] = family + "-" + region + "-" + auth
					saved := callComplete(t, s, "POST", "/admin/accounts", string(mustJSON(req)))
					if saved.Code != 201 || strings.Contains(saved.Body.String(), previewSecret) {
						t.Fatal(saved.Body.String())
					}
					req["credential"] = "{}"
					delete(req, "enabled")
					delete(req, "name")
					bad := callComplete(t, s, "POST", "/admin/accounts/preview", string(mustJSON(req)))
					if bad.Code != 400 {
						t.Fatal("accepted empty credential", bad.Body.String())
					}
				})
			}
		}
	}
}

func TestAccountPreviewReadOnlyAndRedacted(t *testing.T) {
	s := newTestServerNoAdapter(t)
	const path = "/admin/accounts/preview"
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, nil))
	if rec.Code != 401 {
		t.Fatal(rec.Code)
	}
	before := len(s.pool.Items())
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || !strings.HasSuffix(r.URL.Path, "/models") {
			t.Error("unexpected request", r.Method, r.URL.Path)
		}
		switch r.URL.Path {
		case "/bad/models":
			http.Error(w, previewSecret+" private upstream message", 401)
		case "/claude/models":
			io.WriteString(w, `{"data":[{"id":"model-a","display_name":"Test","max_input_tokens":10000,"max_tokens":1234}]}`)
		case "/gemini/models":
			io.WriteString(w, `{"models":[{"name":"models/model-a","displayName":"Test","inputTokenLimit":10000,"outputTokenLimit":1234,"supportedGenerationMethods":["generateContent"]},{"name":"models/skip","supportedGenerationMethods":["embedContent"]}]}`)
		default:
			io.WriteString(w, `{"data":[{"id":"model-a","name":"Test","context_length":10000,"max_output_length":1234},{"id":"`+previewSecret+`"}]}`)
		}
	}))
	defer fake.Close()
	for _, family := range []string{"openrouter", "claude", "gemini", "bad"} {
		c := map[string]any{"base_url": fake.URL + "/" + family, "api_key": previewSecret, "models": []string{"manual"}}
		id := family
		if id == "bad" {
			id = "openai-compatible"
		}
		body := map[string]any{"provider": id, "auth_type": "api_key", "credential": string(mustJSON(c)), "query_catalog": true}
		result := callComplete(t, s, "POST", path, string(mustJSON(body)))
		var out struct {
			State, Message string
			Details        []modelDetails
		}
		if result.Code != 200 || json.Unmarshal(result.Body.Bytes(), &out) != nil || strings.Contains(result.Body.String(), previewSecret) || strings.Contains(result.Body.String(), "private upstream") || result.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(family, result.Body.String())
		}
		if family == "bad" {
			if out.State != "error" || !strings.Contains(out.Message, "鉴权失败") {
				t.Fatal(out)
			}
			continue
		}
		if out.State != "catalog" || len(out.Details) != 1 || out.Details[0] != (modelDetails{ID: "model-a", Name: "Test", Context: 10000, MaxOutput: 1234}) {
			t.Fatal(family, out)
		}
	}
	if len(s.pool.Items()) != before {
		t.Fatal("preview saved an account")
	}
}

func TestPreviewEveryOfficialSite(t *testing.T) {
	s := newTestServerNoAdapter(t)
	for _, p := range compatible.Profiles() {
		sites := p.Endpoints
		if p.ID == "antigravity" {
			sites = []compatible.Endpoint{{Name: "gateway", URL: "http://127.0.0.1:9/antigravity", Region: "global"}}
		}
		if len(sites) == 0 {
			sites = []compatible.Endpoint{{Name: "default", URL: p.DefaultBaseURL, Region: p.DefaultRegion}}
		}
		for _, site := range sites {
			t.Run(p.ID+"/"+site.Name, func(t *testing.T) {
				url := strings.ReplaceAll(site.URL, "{workspace_id}", "test-space")
				c := map[string]any{"api_key": previewSecret, "base_url": url, "models": []string{"example"}}
				if p.ID == "antigravity" {
					c["models"] = []string{"claude-example"}
				}
				req := map[string]any{"provider": p.ID, "auth_type": "api_key", "region": site.Region, "credential": string(mustJSON(c))}
				res := callComplete(t, s, "POST", "/admin/accounts/preview", string(mustJSON(req)))
				if res.Code != 200 || !strings.Contains(res.Body.String(), `"state":"local"`) {
					t.Fatal(res.Body.String())
				}
				if len(p.Endpoints) == 0 {
					return
				}
				other := "cn"
				if site.Region == "cn" {
					other = "global"
				}
				req["region"] = other
				res = callComplete(t, s, "POST", "/admin/accounts/preview", string(mustJSON(req)))
				if res.Code != 400 {
					t.Errorf("accepted mismatched site %s", site.Name)
				}
			})
		}
	}
}

func TestPreviewAndCreateRegionalSites(t *testing.T) {
	s := newTestServerNoAdapter(t)
	for _, site := range []struct{ family, url string }{{"kimi", "https://api.moonshot.ai/v1"}, {"qwen", "https://demo.us-east-1.maas.aliyuncs.com/compatible-mode/v1"}, {"siliconflow", "https://api.siliconflow.com/v1"}} {
		req := map[string]any{"provider": site.family, "auth_type": "api_key", "region": "cn", "credential": string(mustJSON(map[string]any{"base_url": site.url, "api_key": previewSecret, "models": []string{"sample"}}))}
		for _, path := range []string{"/admin/accounts/preview", "/admin/accounts"} {
			if res := callComplete(t, s, "POST", path, string(mustJSON(req))); res.Code != 400 {
				t.Fatal(path, res.Body.String())
			}
		}
		delete(req, "region")
		req["enabled"] = false
		res := callComplete(t, s, "POST", "/admin/accounts", string(mustJSON(req)))
		if res.Code != 201 || !strings.Contains(res.Body.String(), `"region":"global"`) {
			t.Fatal(site, res.Body.String())
		}
	}
}

func TestNativeModelPrefixRoundTrip(t *testing.T) {
	s := newTestServerNoAdapter(t)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Model string }
		if r.URL.Path != "/chat/completions" || json.NewDecoder(r.Body).Decode(&body) != nil || body.Model != "openai/example" {
			t.Error("sent wrong model", body.Model, r.URL.Path)
		}
		io.WriteString(w, `{"id":"chat-test","choices":[{"message":{"role":"assistant","content":"roundtrip"},"finish_reason":"stop"}]}`)
	}))
	defer fake.Close()
	id := createPlatformAccount(t, s, "openrouter", map[string]any{"api_key": previewSecret, "base_url": fake.URL, "models": []string{"openai/example"}})
	models := callComplete(t, s, "GET", "/v1/models", "")
	if !strings.Contains(models.Body.String(), `"id":"openrouter/openai/example"`) {
		t.Fatal(models.Body.String())
	}
	item, ok := s.pool.ByID(id)
	if !ok {
		t.Fatal("missing account")
	}
	for _, selection := range []string{"", "openai/example", "openrouter/openai/example"} {
		result := s.testAccount(t.Context(), item, selection)
		if result.Status != "success" || result.Model != "openai/example" {
			t.Fatal(result)
		}
	}
	for endpoint, model := range map[string]string{"/v1/chat/completions": "openrouter/openai/example", "/admin/accounts/" + id + "/chat/completions": "openai/example"} {
		result := callComplete(t, s, "POST", endpoint, `{"model":"`+model+`","messages":[{"role":"user","content":"test"}]}`)
		if result.Code != 200 || !strings.Contains(result.Body.String(), "roundtrip") {
			t.Fatal(endpoint, result.Body.String())
		}
	}
}
