package api

import (
	"bytes"
	"encoding/json"
	"github.com/relaypool/relaypool/internal/store"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAddonProbeHistoryAndDiagnosis(t *testing.T) {
	var invalid atomic.Bool
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if bytes.Contains(b, []byte("verify_echo")) && !invalid.Load() {
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","tool_calls":[{"type":"function","id":"c","function":{"name":"verify_echo","arguments":"{\"value\":\"OK\"}"}}]},"finish_reason":"tool_calls"}]}`)
		} else {
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}]}`)
		}
	}))
	defer up.Close()
	s := newTestServerNoAdapter(t)
	id := createPlatformAccount(t, s, "openai-compatible", map[string]any{"api_key": "sample", "base_url": up.URL, "models": []string{"demo"}})
	for _, mode := range []string{"tools", "responses", "tools"} {
		out := callComplete(t, s, "POST", "/admin/accounts/test", string(mustJSON(map[string]any{"ids": []string{id}, "model": "demo", "capability": mode})))
		want := `"status":"success"`
		if invalid.Load() {
			want = "tool_unconfirmed"
		}
		if out.Code != 200 || !strings.Contains(out.Body.String(), want) {
			t.Fatal(mode, out.Body.String())
		}
		if mode == "responses" {
			invalid.Store(true)
		}
	}
	out := callComplete(t, s, "GET", "/admin/accounts/"+id+"/inspect/verification", "")
	if !strings.Contains(out.Body.String(), "capabilities") || !strings.Contains(out.Body.String(), "tool_unconfirmed") {
		t.Fatal(out.Body.String())
	}
	if v, _ := s.pool.ByID(id); len(v.ProvenModels) > 0 {
		t.Fatal("special probe proved chat")
	}
	for _, v := range []struct {
		method, path, body, want string
		code                     int
	}{
		{"PUT", "/admin/pool/routing", `{"strategy":"adaptive","threshold":90}`, "adaptive", 200},
		{"PUT", "/admin/pool/routing", `{"strategy":"adaptive","threshold":120}`, "", 400},
		{"GET", "/admin/pool/routing", "", "\"threshold\":90", 200},
		{"GET", "/admin/pool/diagnose?model=openai-compatible/demo", "", "candidate", 200},
	} {
		r := callComplete(t, s, v.method, v.path, v.body)
		if r.Code != v.code || !strings.Contains(r.Body.String(), v.want) {
			t.Fatal(v.path, r.Code, r.Body.String())
		}
	}
}
func TestAddonVideo(t *testing.T) {
	for _, tc := range []struct{ family, entry, upstream string }{
		{"doubao", "/api/v3/contents/generations/tasks", "/contents/generations/tasks"}, {"grok", "/v1/videos/edits", "/videos/edits"}, {"grok", "/v1/videos/extensions", "/videos/extensions"},
	} {
		t.Run(tc.entry, func(t *testing.T) {
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "POST" {
					if r.URL.Path != tc.upstream {
						t.Error(r.URL)
					}
					b, _ := io.ReadAll(r.Body)
					if tc.family == "doubao" && !bytes.Contains(b, []byte("content")) {
						t.Error(string(b))
					}
					io.WriteString(w, `{"id":"job","request_id":"job"}`)
					return
				}
				if !strings.HasSuffix(r.URL.Path, "/job") {
					t.Error(r.URL)
				}
				if r.Method == "DELETE" {
					w.WriteHeader(204)
					return
				}
				io.WriteString(w, `{"status":"succeeded","content":{"video_url":"https://example.org/a.mp4"},"video":{"url":"https://example.org/a.mp4"}}`)
			}))
			defer up.Close()
			s := newTestServerNoAdapter(t)
			accountID := createPlatformAccount(t, s, tc.family, map[string]any{"api_key": "fake", "base_url": up.URL, "models": []string{"demo"}})
			res := callComplete(t, s, "POST", tc.entry, `{"model":"`+tc.family+`/demo","prompt":"sample","video":{"url":"https://example.org/v.mp4"}}`)
			var job struct{ ID string }
			if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &job) != nil || job.ID == "" || job.ID == "job" {
				t.Fatal(res.Code, res.Body.String())
			}
			res = callComplete(t, s, "GET", "/v1/videos/"+job.ID, "")
			if !strings.Contains(res.Body.String(), "a.mp4") {
				t.Fatal(res.Body.String())
			}
			callComplete(t, s, "GET", "/v1/videos/"+job.ID, "")
			item, _ := s.pool.ByID(accountID)
			_, history, e := s.store.VerificationDetails(t.Context(), item.ID, item.Binding)
			if e != nil || len(history) != 1 || !strings.HasPrefix(history[0].Capability, "video") {
				t.Fatal(history, e)
			}
			if tc.family == "doubao" {
				res = callComplete(t, s, "DELETE", tc.entry+"/"+job.ID, "")
				if res.Code != 200 {
					t.Fatal(res.Body.String())
				}
			}
		})
	}
}
func TestAddonAudioAndSearch(t *testing.T) {
	for _, tc := range []struct{ family, route, path string }{
		{"grok", "tts", "/tts"}, {"grok", "stt", "/stt"}, {"grok", "web_search", "/responses"}, {"grok", "x_search", "/responses"}, {"openai", "audio/speech", "/audio/speech"}, {"openai", "audio/transcriptions", "/audio/transcriptions"}, {"openai", "embeddings", "/embeddings"},
	} {
		t.Run(tc.route, func(t *testing.T) {
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.path || r.Header.Get("Authorization") != "Bearer test" {
					t.Error(r.URL)
				}
				data, _ := io.ReadAll(r.Body)
				if tc.path == "/responses" && !bytes.Contains(data, []byte(tc.route)) {
					t.Error(string(data))
				}
				if tc.path == "/tts" || tc.path == "/audio/speech" {
					w.Header().Set("Content-Type", "audio/mpeg")
					io.WriteString(w, "audio")
					return
				}
				if tc.route == "stt" || tc.route == "audio/transcriptions" {
					if !bytes.Contains(data, []byte("wavdata")) {
						t.Error("no audio")
					}
				}
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, `{"text":"demo"}`)
			}))
			defer up.Close()
			s := newTestServerNoAdapter(t)
			createPlatformAccount(t, s, tc.family, map[string]any{"api_key": "test", "base_url": up.URL, "models": []string{"demo"}})
			req := authRequest(t, "POST", "/v1/"+tc.route, `{"model":"`+tc.family+`/demo","input":"abc","query":"abc"}`)
			if tc.route == "stt" || tc.route == "audio/transcriptions" {
				var b bytes.Buffer
				mw := multipart.NewWriter(&b)
				mw.WriteField("model", tc.family+"/demo")
				file, _ := mw.CreateFormFile("file", "file.wav")
				file.Write([]byte("wavdata"))
				mw.Close()
				req = authRequest(t, "POST", "/v1/"+tc.route, b.String())
				req.Header.Set("Content-Type", mw.FormDataContentType())
			}
			res := httptest.NewRecorder()
			s.Handler().ServeHTTP(res, req)
			if res.Code != 200 || res.Body.Len() == 0 {
				t.Fatal(res.Code, res.Body.String())
			}
		})
	}
}
func TestAddonImagesAsync(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/images/edits" && r.URL.Path != "/images/generations" {
			t.Error(r.URL)
		}
		io.WriteString(w, `{"data":[{"url":"https://example.org/a.jpg"}]}`)
	}))
	defer up.Close()
	s := newTestServerNoAdapter(t)
	createPlatformAccount(t, s, "openai", map[string]any{"api_key": "test", "base_url": up.URL, "models": []string{"demo"}})
	body := `{"model":"openai/demo","prompt":"change","images":[{"image_url":"https://example.org/v"}]}`
	for _, route := range []string{"edits/async", "generations/async", "batches"} {
		payload := body
		if route == "batches" {
			payload = `{"requests":[` + body + "," + body + "]}"
		}
		r := callComplete(t, s, "POST", "/v1/images/"+route, payload)
		var res struct {
			ID  string
			IDs []string
		}
		if r.Code != 202 || json.Unmarshal(r.Body.Bytes(), &res) != nil {
			t.Fatal(r.Code, r.Body.String())
		}
		if res.ID != "" {
			res.IDs = []string{res.ID}
		}
		if len(res.IDs) < 1 {
			t.Fatal("missing task")
		}
		for _, id := range res.IDs {
			url := "/v1/images/tasks/" + id
			other, _, e := s.store.CreateAPIKey(t.Context(), "other")
			if e != nil {
				t.Fatal(e)
			}
			for _, verb := range []string{"GET", "DELETE"} {
				req := httptest.NewRequest(verb, url, nil)
				req.Header.Set("Authorization", "Bearer "+other)
				denied := httptest.NewRecorder()
				s.Handler().ServeHTTP(denied, req)
				if denied.Code != 404 {
					t.Fatal(denied.Code)
				}
			}
			for range 100 {
				r = callComplete(t, s, "GET", url, "")
				if !strings.Contains(r.Body.String(), "pending") {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if !strings.Contains(r.Body.String(), "a.jpg") {
				t.Fatal(route, r.Code, r.Body.String())
			}
			if callComplete(t, s, "DELETE", url, "").Code != 204 || callComplete(t, s, "GET", url, "").Code != 404 {
				t.Fatal("delete")
			}
		}
	}
}
func TestAddonSystemOneEndpoint(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/systemone" {
			t.Error(r.URL)
		}
		io.WriteString(w, `{"model":"jev-latest","answers":{"check":{"type":"noul","noul":0.8}},"usage":{"input_tokens":5}}`)
	}))
	defer up.Close()
	s := newTestServerNoAdapter(t)
	createPlatformAccount(t, s, "typesafe", map[string]any{"api_key": "demo", "base_url": up.URL, "models": []string{"jev-latest"}})
	r := callComplete(t, s, "POST", "/v1/systemone", `{"model":"jev-latest","state":"test","questions":{"check":{"type":"noul","instructions":"test?"}}}`)
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"noul":0.8`) {
		t.Fatal(r.Code, r.Body.String())
	}
}
func TestAddonPermissionIsolation(t *testing.T) {
	s := newTestServerNoAdapter(t)
	ids := []string{}
	for _, key := range []string{"one", "two"} {
		ids = append(ids, createPlatformAccount(t, s, "openai-compatible", map[string]any{"api_key": key, "models": []string{"demo"}, "base_url": "http://127.0.0.1:9/v1"}))
	}
	token, _, err := s.store.CreateAPIKeyWithPermissions(t.Context(), "restricted", store.KeyScopeAdmin, store.KeyPermissions{AccountIDs: ids[:1], AllModels: true})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/admin/pool/diagnose?model=openai-compatible/demo", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), ids[0]) || strings.Contains(w.Body.String(), ids[1]) {
		t.Fatal(w.Code, w.Body.String())
	}
}
func TestAddonImageUpload(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if !bytes.Contains(raw, []byte("data:image/png;base64,")) || !bytes.Contains(raw, []byte(`"model":"demo"`)) {
			t.Error(string(raw))
		}
		io.WriteString(w, `{"data":[{"b64_json":"YWJj"}]}`)
	}))
	defer up.Close()
	s := newTestServerNoAdapter(t)
	createPlatformAccount(t, s, "openai", map[string]any{"api_key": "test", "base_url": up.URL, "models": []string{"demo"}})
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	m.WriteField("model", "openai/demo")
	m.WriteField("prompt", "test")
	f, _ := m.CreateFormFile("image[]", "ref.png")
	f.Write([]byte("\x89PNG\r\n\x1a\nabc"))
	m.Close()
	req := authRequest(t, "POST", "/v1/images/edits", b.String())
	req.Header.Set("Content-Type", m.FormDataContentType())
	res := httptest.NewRecorder()
	s.Handler().ServeHTTP(res, req)
	if res.Code != 200 || !strings.Contains(res.Body.String(), "YWJj") {
		t.Fatal(res.Code, res.Body.String())
	}
}
func TestAddonEmbeddingsByChannel(t *testing.T) {
	for _, family := range []string{"openai", "openai-compatible", "siliconflow", "openrouter", "ollama", "ollama-cloud", "glm", "qwen", "doubao", "mistral"} {
		t.Run(family, func(t *testing.T) {
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var p struct{ Model, Input string }
				if r.URL.Path != "/embeddings" || r.Method != "POST" || json.NewDecoder(r.Body).Decode(&p) != nil || p.Model != "vector" || p.Input != "test" {
					t.Error(r.URL, p)
				}
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, `{"data":[{"embedding":[0.1,0.2]}]}`)
			}))
			defer up.Close()
			s := newTestServerNoAdapter(t)
			createPlatformAccount(t, s, family, map[string]any{"api_key": "fixture", "base_url": up.URL, "models": []string{"vector"}})
			r := callComplete(t, s, "POST", "/v1/embeddings", `{"model":"`+family+`/vector","input":"test"}`)
			if r.Code != 200 || !strings.Contains(r.Body.String(), "embedding") {
				t.Fatal(r.Code, r.Body.String())
			}
		})
	}
}
func TestAddonNoRetryAfterSubmissionError(t *testing.T) {
	var calls atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(503) }))
	defer up.Close()
	s := newTestServerNoAdapter(t)
	for _, key := range []string{"one", "two"} {
		createPlatformAccount(t, s, "doubao", map[string]any{"api_key": key, "base_url": up.URL, "models": []string{"seedance-demo"}})
	}
	r := callComplete(t, s, "POST", "/v1/videos", `{"model":"doubao/seedance-demo","prompt":"abc"}`)
	if r.Code < 400 || calls.Load() != 1 {
		t.Fatal(r.Code, calls.Load())
	}
}
