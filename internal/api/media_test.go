package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestMediaGenerationContracts(t *testing.T) {
	for _, tc := range []struct{ family, model, path, header string }{
		{"muse", "muse-image-1.0", "/v1/images/generations", "Authorization"},
		{"muse-app", "muse-image", "/v1/images/generations", "Authorization"},
		{"openai", "gpt-image-1", "/v1/images/generations", "Authorization"},
		{"openai-compatible", "fixture", "/v1/images/generations", "Authorization"},
		{"opencode-zen", "gpt-image-1", "/openai/v1/images/generations", "Authorization"},
		{"grok", "grok-imagine-image", "/v1/images/generations", "Authorization"},
		{"siliconflow", "model-x", "/v1/images/generations", "Authorization"},
		{"openrouter", "vendor/vision", "/v1/chat/completions", "Authorization"},
		{"gemini", "gemini-test", "/v1/models/gemini-test:generateContent", "x-goog-api-key"},
	} {
		t.Run(tc.family, func(t *testing.T) {
			var requests atomic.Int32
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/readyz" {
					io.WriteString(w, `{"ready":true,"driver":{"driver":"browser"}}`)
					return
				}
				requests.Add(1)
				if !strings.HasSuffix(r.Header.Get(tc.header), "test-only") || r.URL.Path != tc.path || r.Method != "POST" {
					t.Error(r.URL.Path, tc.header)
				}
				var body map[string]any
				if json.NewDecoder(r.Body).Decode(&body) != nil || (tc.family != "gemini" && body["model"] != tc.model) {
					t.Error(body)
				}
				w.Header().Set("X-RateLimit-Remaining-Requests", "0")
				switch tc.family {
				case "siliconflow":
					io.WriteString(w, `{"images":[{"url":"https://example.org/image.png"}]}`)
				case "gemini":
					io.WriteString(w, `{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"YWJj"}}]}}]}`)
				case "openrouter":
					io.WriteString(w, `{"choices":[{"message":{"images":[{"image_url":{"url":"data:image/png;base64,YWJj"}}]}}]}`)
				default:
					io.WriteString(w, `{"data":[{"b64_json":"YWJj"}],"private":"upstream-private"}`)
				}
			}))
			defer up.Close()
			s := newTestServerNoAdapter(t)
			id := createPlatformAccount(t, s, tc.family, map[string]any{"api_key": "test-only", "base_url": up.URL + "/v1", "models": []string{tc.model}})
			resp := callComplete(t, s, "POST", "/v1/images/generations", string(mustJSON(map[string]any{"model": tc.family + "/" + tc.model, "prompt": "test"})))
			if resp.Code != 200 || !strings.Contains(resp.Body.String(), `"data":[`) || strings.Contains(resp.Body.String(), "upstream-private") || requests.Load() != 1 {
				t.Fatalf("response %d %s", resp.Code, resp.Body.String())
			}
			item, _ := s.pool.ByID(id)
			if len(item.ProvenModels) != 0 {
				t.Fatal("media must not prove chat")
			}
		})
	}
}

func TestVideoBindingAndPolling(t *testing.T) {
	for _, family := range []string{"muse-app", "grok", "siliconflow", "opencode-zen", "openai-compatible"} {
		t.Run(family, func(t *testing.T) {
			var n atomic.Int32
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/readyz" {
					io.WriteString(w, `{"ready":true}`)
					return
				}
				if r.URL.Path == "/v1/media/result.mp4" {
					if r.Header.Get("Authorization") != "" {
						t.Error("credential sent to media URL")
					}
					w.Header().Set("Content-Type", "video/mp4")
					io.WriteString(w, "fixture-video")
					return
				}
				n.Add(1)
				if r.Header.Get("Authorization") != "Bearer fixture" {
					t.Error("wrong account")
				}
				path := r.Method + " " + r.URL.Path
				switch path {
				case "POST /v1/video/submit":
					io.WriteString(w, `{"requestId":"private-task"}`)
				case "POST /v1/video/status":
					raw, _ := io.ReadAll(r.Body)
					if !strings.Contains(string(raw), `"requestId":"private-task"`) {
						t.Error(string(raw))
					}
					io.WriteString(w, `{"status":"Succeed","results":{"videos":[{"url":"https://example.org/result.mp4"}]}}`)
				case "POST /v1/videos":
					io.WriteString(w, `{"id":"private-task","status":"queued"}`)
				case "POST /v1/videos/generations", "POST /xai/v1/videos/generations":
					io.WriteString(w, `{"request_id":"private-task"}`)
				case "GET /v1/videos/private-task", "GET /xai/v1/videos/private-task":
					if family == "muse-app" {
						io.WriteString(w, `{"status":"succeeded","result":{"url":"http://`+r.Host+`/v1/media/result.mp4"}}`)
					} else {
						io.WriteString(w, `{"status":"done","video":{"url":"https://example.org/result.mp4"}}`)
					}
				default:
					t.Error(path)
				}
			}))
			defer up.Close()
			s := newTestServerNoAdapter(t)
			model := "grok-imagine-video"
			if family == "muse-app" {
				model = "muse-video"
			}
			cred := map[string]any{"api_key": "fixture", "base_url": up.URL + "/v1", "models": []string{model}}
			id := createPlatformAccount(t, s, family, cred)
			resp := callComplete(t, s, "POST", "/v1/videos", string(mustJSON(map[string]any{"model": family + "/" + model, "prompt": "test"})))
			var job struct{ ID string }
			if json.Unmarshal(resp.Body.Bytes(), &job) != nil || resp.Code != 200 || !strings.HasPrefix(job.ID, "video_") || strings.Contains(resp.Body.String(), "private-task") {
				t.Fatal(resp.Code, resp.Body.String())
			}
			if _, err := s.store.VideoJob(t.Context(), job.ID, "unrelated-key"); err == nil {
				t.Fatal("different key can read job")
			}
			poll := "/v1/videos/" + job.ID
			result := callComplete(t, s, "GET", poll, "")
			if result.Code != 200 || !strings.Contains(result.Body.String(), "result.mp4") {
				t.Fatal(result.Code, result.Body.String())
			}
			want := int32(2)
			if family == "muse-app" {
				download := callComplete(t, s, "GET", poll+"/content", "")
				if download.Code != 200 || download.Body.String() != "fixture-video" || download.Header().Get("Content-Type") != "video/mp4" {
					t.Fatal(download.Code, download.Body.String())
				}
				want++
			}
			cred["api_key"] = "new-value"
			if callComplete(t, s, "PUT", "/admin/accounts/"+id+"/credential", string(mustJSON(map[string]any{"payload": cred}))).Code != 200 {
				t.Fatal("replace credential")
			}
			if callComplete(t, s, "GET", poll, "").Code != 404 || n.Load() != want {
				t.Fatal("reused stale video job")
			}
		})
	}
}

func TestMuseBridgeMockNotVerified(t *testing.T) {
	s := newTestServerNoAdapter(t)
	u := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/readyz" || r.Header.Get("Authorization") != "" {
			t.Error("mock bridge should be rejected before dispatch")
		}
		io.WriteString(w, `{"ready":true,"driver":{"driver":"mock"}}`)
	}))
	defer u.Close()
	id := createPlatformAccount(t, s, "muse-app", map[string]any{"api_key": "test", "base_url": u.URL + "/v1", "models": []string{"muse-chat"}})
	for _, stream := range []bool{false, true} {
		item, _ := s.pool.ByID(id)
		if r := s.verifyAccount(t.Context(), item, "muse-chat", "manual", stream); r.Status == "success" {
			t.Fatal(r)
		}
	}
}
