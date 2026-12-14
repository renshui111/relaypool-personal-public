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

func TestVendorMedia(t *testing.T) {
	for _, v := range []struct{ family, kind, base, path, reply, status, done string }{
		{"glm", "image", "/v4", "/v4/images/generations", `{"data":[{"url":"https://example.org/out"}]}`, "", ""},
		{"together", "image", "/v1", "/v1/images/generations", `{"data":[{"url":"https://example.org/out"}]}`, "", ""},
		{"deepinfra", "image", "/v1/openai", "/v1/openai/images/generations", `{"data":[{"url":"https://example.org/out"}]}`, "", ""},
		{"nebius", "image", "/v1", "/v1/images/generations", `{"data":[{"url":"https://example.org/out"}]}`, "", ""},
		{"stepfun", "image", "/v1", "/v1/images/generations", `{"data":[{"url":"https://example.org/out"}]}`, "", ""},
		{"doubao", "image", "/api/v3", "/api/v3/images/generations", `{"data":[{"url":"https://example.org/out"}]}`, "", ""},
		{"modelscope", "image", "/v1", "/v1/images/generations", `{"task_id":"job"}`, "/v1/tasks/job", `{"task_status":"SUCCEED","output_images":["https://example.org/out"]}`},
		{"minimax", "image", "/v1", "/v1/image_generation", `{"data":{"image_urls":["https://example.org/out"]}}`, "", ""},
		{"qwen", "image", "/compatible-mode/v1", "/api/v1/services/aigc/multimodal-generation/generation", `{"output":{"choices":[{"message":{"content":[{"image":"https://example.org/out"}]}}]}}`, "", ""},
		{"glm", "video", "/v4", "/v4/videos/generations", `{"id":"job"}`, "/v4/async-result/job", `{"task_status":"SUCCESS","video_result":[{"url":"https://example.org/out"}]}`},
		{"qwen", "video", "/compatible-mode/v1", "/api/v1/services/aigc/video-generation/video-synthesis", `{"output":{"task_id":"job"}}`, "/api/v1/tasks/job", `{"output":{"task_status":"SUCCEEDED","video_url":"https://example.org/out"}}`},
		{"minimax", "video", "/v1", "/v1/video_generation", `{"task_id":"job"}`, "/v1/query/video_generation?task_id=job", `{"status":"Success","file_id":"file123"}`},
		{"openrouter", "video", "/api/v1", "/api/v1/videos", `{"id":"job","polling_url":"https://untrusted.invalid"}`, "/api/v1/videos/job", `{"status":"completed","unsigned_urls":["https://example.org/out"]}`},
		{"gemini", "video", "/v1beta", "/v1beta/models/sample:predictLongRunning", `{"name":"models/sample/operations/job"}`, "/v1beta/models/sample/operations/job", `{"name":"models/sample/operations/job","done":true,"response":{"generateVideoResponse":{"generatedSamples":[{"video":{"uri":"https://generativelanguage.googleapis.com/v1beta/files/file123:download?alt=media"}}]}}}`},
	} {
		t.Run(v.family+"/"+v.kind, func(t *testing.T) {
			var submitted atomic.Int32
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if v.family == "gemini" {
					if r.Header.Get("x-goog-api-key") != "fake" {
						t.Error("auth")
					}
				} else if r.Header.Get("Authorization") != "Bearer fake" {
					t.Error("auth")
				}
				if r.Method == "POST" {
					submitted.Add(1)
					b, _ := io.ReadAll(r.Body)
					if r.URL.RequestURI() != v.path || (v.family != "gemini" && !strings.Contains(string(b), "sample")) || !strings.Contains(string(b), "prompt") {
						t.Error(r.URL, string(b))
					}
					if v.family == "qwen" && v.kind == "video" && r.Header.Get("X-DashScope-Async") != "enable" {
						t.Error("async")
					}
					if v.family == "modelscope" && r.Header.Get("X-ModelScope-Async-Mode") != "true" {
						t.Error("async")
					}
					io.WriteString(w, v.reply)
					return
				}
				switch r.URL.RequestURI() {
				case v.status:
					io.WriteString(w, v.done)
				case "/v1/files/retrieve?file_id=file123":
					io.WriteString(w, `{"file":{"download_url":"https://example.org/out"}}`)
				case "/v1beta/files/file123:download?alt=media":
					w.Header().Set("Content-Type", "video/mp4")
					io.WriteString(w, "fixture-mp4")
				default:
					t.Error(r.URL)
					w.WriteHeader(400)
				}
			}))
			defer up.Close()
			s := newTestServerNoAdapter(t)
			createPlatformAccount(t, s, v.family, map[string]any{"api_key": "fake", "base_url": up.URL + v.base, "models": []string{"sample"}})
			r := callComplete(t, s, "POST", "/v1/"+v.kind+"s/generations", `{"model":"`+v.family+`/sample","prompt":"prompt"}`)
			if r.Code != 200 {
				t.Fatal(r.Code, r.Body.String())
			}
			want := "https://example.org/out"
			if v.kind == "video" {
				var job struct{ ID string }
				if json.Unmarshal(r.Body.Bytes(), &job) != nil || job.ID == "" || job.ID == "job" {
					t.Fatal(r.Body.String())
				}
				r = callComplete(t, s, "GET", "/v1/videos/"+job.ID, "")
				if v.family == "gemini" {
					if !strings.Contains(r.Body.String(), "/content") {
						t.Fatal(r.Body.String())
					}
					r = callComplete(t, s, "GET", "/v1/videos/"+job.ID+"/content", "")
					want = "fixture-mp4"
				}
			}
			if r.Code != 200 || !strings.Contains(r.Body.String(), want) || submitted.Load() != 1 {
				t.Fatal(r.Code, r.Body.String(), submitted.Load())
			}
		})
	}
}
