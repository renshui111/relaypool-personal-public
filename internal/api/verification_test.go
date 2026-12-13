package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/relaypool/relaypool/internal/store"
)

func TestOnlyValidRepliesProveModel(t *testing.T) {
	for _, mode := range []string{"refusal", "named-error-stream", "tool", "valid-stream", "partial-error", "filtered-stream", "empty-stream", "error-stream", "truncated", "empty-message", "blocked", "replacement", "positive", "probe-empty"} {
		t.Run(mode, func(t *testing.T) {
			s := newTestServerNoAdapter(t)
			mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch mode {
				case "refusal":
					io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"partial","refusal":"declined"},"finish_reason":"stop"}]}`)
				case "tool":
					io.WriteString(w, `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"call","type":"function","function":{"name":"read","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`)
				case "valid-stream", "partial-error", "filtered-stream", "named-error-stream":
					w.Header().Set("Content-Type", "text/event-stream")
					io.WriteString(w, `data: {"choices":[{"delta":{"content":"OK"}}]}`+"\n\n")
					if mode == "named-error-stream" {
						io.WriteString(w, "event: error\ndata: {}\n\n")
					}
					if mode == "partial-error" {
						io.WriteString(w, `data: {"error":{"message":"partial"}}`+"\n\n")
					}
					if mode == "filtered-stream" {
						io.WriteString(w, `data: {"choices":[{"delta":{},"finish_reason":"content_filter"}]}`+"\n\n")
					}
					io.WriteString(w, "data: [DONE]\n\n")
				case "error-stream":
					w.Header().Set("Content-Type", "text/event-stream")
					io.WriteString(w, "data: {\"error\":{\"message\":\"upstream unavailable\"}}\n\ndata: [DONE]\n\n")
				case "truncated":
					w.Header().Set("Content-Type", "text/event-stream")
					io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n")
				case "empty-stream":
					w.Header().Set("Content-Type", "text/event-stream")
					io.WriteString(w, "data: [DONE]\n\n")
				case "empty-message", "probe-empty":
					io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":""},"finish_reason":"stop"}]}`)
				case "blocked":
					io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":null},"finish_reason":"content_filter"}]}`)
				default:
					io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}]}`)
				}
			}))
			defer mock.Close()
			c := map[string]any{"api_key": "fixture-previous", "base_url": mock.URL, "models": []string{"sample", "second"}}
			id := createPlatformAccount(t, s, "openai-compatible", c)
			item, _ := s.pool.ByID(id)
			if mode == "probe-empty" {
				result := s.testAccount(t.Context(), item, "")
				t.Logf("probe status=%s model=%s", result.Status, result.Model)
			} else {
				request := map[string]any{"model": "openai-compatible/sample", "messages": []map[string]string{{"role": "user", "content": "test"}}, "stream": strings.HasSuffix(mode, "-stream") || mode == "partial-error" || mode == "truncated"}
				res := callComplete(t, s, "POST", "/v1/chat/completions", string(mustJSON(request)))
				t.Logf("chat status=%d", res.Code)
			}
			if strings.HasSuffix(mode, "-stream") || mode == "partial-error" || mode == "truncated" {
				r := s.verifyAccount(t.Context(), item, "sample", "manual", true)
				if (r.Status == "success") != (mode == "valid-stream") || !r.Stream {
					t.Fatal("stream verification", r)
				}
				history := callComplete(t, s, "GET", "/admin/accounts/"+id+"/inspect/verification", "")
				if !strings.Contains(history.Body.String(), `"stream":true`) {
					t.Fatal("missing stream history")
				}
			}
			if mode == "replacement" {
				old, _ := s.pool.ByID(id)
				if len(old.ProvenModels) != 1 {
					t.Fatal("old credential was never verified")
				}
				s.stateWriter.flush(t.Context())
				c["api_key"] = "fixture-replacement"
				res := callComplete(t, s, "PUT", "/admin/accounts/"+id+"/credential", string(mustJSON(map[string]any{"payload": c})))
				if res.Code != 200 {
					t.Fatal("replacement failed", res.Code)
				}
				s.pool.MarkAttemptOK(old, "second")
				if err := s.store.UpdatePoolRuntime(t.Context(), id, runtimeFromItem(old)); err == nil {
					t.Fatal("stale writer accepted")
				}
				saved, err := s.store.GetAccount(t.Context(), id)
				if err != nil || len(saved.Runtime.ProvenModels) != 0 {
					t.Fatal("stale proof on disk", err)
				}
			}
			item, _ = s.pool.ByID(id)
			view := callComplete(t, s, "GET", "/admin/accounts/"+id, "")
			t.Logf("ready=%v proven=%v adminShowsProven=%v", item.Ready != nil && *item.Ready, item.ProvenModels, strings.Contains(view.Body.String(), `"proven_models":["sample"]`))
			positive := mode == "positive" || mode == "valid-stream" || mode == "tool"
			if positive && len(item.ProvenModels) != 1 {
				t.Fatal("positive control failed")
			}
			if !positive && (len(item.ProvenModels) > 0 || item.Ready != nil && *item.Ready || strings.Contains(view.Body.String(), `"proven_models":["sample"]`)) {
				t.Fatal("unexpected proof of model availability")
			}
		})
	}
}

func TestInFlightVerificationCannotProveReplacement(t *testing.T) {
	s := newTestServerNoAdapter(t)
	started, finish := make(chan struct{}), make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-finish
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}]}`)
	}))
	defer upstream.Close()
	c := map[string]any{"api_key": "old", "base_url": upstream.URL, "models": []string{"sample"}}
	id := createPlatformAccount(t, s, "openai-compatible", c)
	item, _ := s.pool.ByID(id)
	done := make(chan accountTestResult, 1)
	go func() { done <- s.testAccount(t.Context(), item, "sample") }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		close(finish)
		t.Fatal("test did not start")
	}
	c["api_key"] = "new"
	response := callComplete(t, s, "PUT", "/admin/accounts/"+id+"/credential", string(mustJSON(map[string]any{"payload": c})))
	close(finish)
	result := <-done
	current, _ := s.pool.ByID(id)
	if response.Code != 200 || result.Status != "skipped" || result.Recovered || current.Ready != nil || len(current.ProvenModels) != 0 {
		t.Fatal(response.Code, result, current.ProvenModels)
	}
}

func TestVerificationPlanAndHistory(t *testing.T) {
	s := newTestServerNoAdapter(t)
	var calls atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"private-reply"},"finish_reason":"stop"}]}`)
	}))
	defer mock.Close()
	c := map[string]any{"api_key": "fixture-secret", "base_url": mock.URL, "models": []string{"sample"}}
	id := createPlatformAccount(t, s, "openai-compatible", c)
	path := "/admin/accounts/" + id + "/inspect/verification"
	read := func() string {
		res := callComplete(t, s, "GET", path, "")
		if res.Code != 200 || strings.Contains(res.Body.String(), "fixture-secret") || strings.Contains(res.Body.String(), "private-reply") {
			t.Fatal("history", res.Code)
		}
		return res.Body.String()
	}
	if !strings.Contains(read(), `"plan":null`) {
		t.Fatal("must be opt-in")
	}
	for _, model := range []string{"auto", "*", "claude/test"} {
		res := callComplete(t, s, "PUT", path, string(mustJSON(map[string]any{"enabled": true, "model": model, "interval_minutes": 15})))
		if res.Code != 400 {
			t.Fatal("invalid model", model, res.Code)
		}
	}
	for _, perm := range []store.KeyPermissions{{AllAccounts: false, AllModels: true}, {AllAccounts: true, Models: []string{"other"}}} {
		req := httptest.NewRequest("PUT", path, strings.NewReader(`{"enabled":true,"model":"sample","interval_minutes":15}`))
		req.SetPathValue("id", id)
		rec := httptest.NewRecorder()
		s.handleVerification(rec, req.WithContext(context.WithValue(req.Context(), keyPermissionsContextKey{}, store.APIKey{Permissions: perm})))
		if rec.Code != 403 {
			t.Fatal("restricted plan allowed", rec.Code)
		}
	}
	if callComplete(t, s, "PUT", path, `{"enabled":true,"model":"sample","interval_minutes":1}`).Code != 400 {
		t.Fatal("short interval accepted")
	}
	if callComplete(t, s, "PUT", path, `{"enabled":true,"model":"sample","interval_minutes":15,"stream":true}`).Code != 200 || !strings.Contains(read(), `"stream":true`) {
		t.Fatal("create plan")
	}
	item, _ := s.pool.ByID(id)
	s.verifyDue(t.Context())
	if calls.Load() != 0 {
		t.Fatal("ran early")
	}
	due := func() {
		if err := s.store.SetVerificationPlan(t.Context(), id, &store.VerificationPlan{Interval: 15, Model: "sample", NextRun: time.Now().Unix() - 1, Binding: item.Binding}); err != nil {
			t.Fatal(err)
		}
	}
	due()
	s.verifyDue(t.Context())
	s.verifyDue(t.Context())
	if calls.Load() != 1 || !strings.Contains(read(), `"source":"scheduled"`) || !strings.Contains(read(), `"status":"success"`) {
		t.Fatal(read(), calls.Load())
	}
	item, _ = s.pool.ByID(id)
	item.Enabled = false
	s.pool.Upsert(item)
	due()
	s.verifyDue(t.Context())
	if calls.Load() != 1 {
		t.Fatal("scheduled disabled account")
	}
	s.testAccount(t.Context(), item, "sample")
	if !strings.Contains(read(), `"source":"manual"`) {
		t.Fatal(read())
	}
	c["api_key"] = "new-key"
	if callComplete(t, s, "PUT", "/admin/accounts/"+id+"/credential", string(mustJSON(map[string]any{"payload": c}))).Code != 200 {
		t.Fatal("replace")
	}
	if !strings.Contains(read(), `"plan":null`) || strings.Contains(read(), `"current":true`) {
		t.Fatal(read())
	}
	before := calls.Load()
	if result := s.testAccount(t.Context(), item, "sample"); result.Status != "skipped" || calls.Load() != before {
		t.Fatal("stale verification used replacement credential", result)
	}
	current, _ := s.pool.ByID(id)
	if current.LastKind != "" || current.Ready != nil {
		t.Fatal("stale attempt changed health")
	}
	for range 52 {
		if err := s.store.RecordVerification(t.Context(), id, 0, store.Verification{}); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Count(read(), `"tested_at"`) != 50 {
		t.Fatal("history bound")
	}
}
