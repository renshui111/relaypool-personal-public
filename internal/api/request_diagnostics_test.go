package api

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/relaypool/relaypool/internal/executor"
	"github.com/relaypool/relaypool/internal/pool"
	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/store"
)

func TestGatewayRouteDiagnostics(t *testing.T) {
	for _, stream := range []string{"false", "true"} {
		t.Run(stream, func(t *testing.T) {
			stub := newStubProvider()
			stub.failuresBeforeSuccess = 1
			server, s := newTestServer(t, stub)
			addAccount(t, s, "acc_other", stub.family)
			raw := `{"model":"workbuddy/glm-5.2","messages":[{"role":"user","content":"no-chat-text-in-trace"}],"stream":` + stream + `}`
			req := authRequest(t, "POST", server.URL+"/v1/chat/completions", raw)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if resp.StatusCode != 200 || resp.Header.Get("X-RelayPool-Attempts") != "2" {
				t.Fatal(resp.StatusCode, resp.Header.Get("X-RelayPool-Attempts"))
			}
			rows, err := s.store.ListRequests(t.Context(), store.RequestLogFilter{ReplyState: "text"})
			if err != nil || len(rows) != 1 {
				t.Fatalf("log: %v %+v", err, rows)
			}
			row := rows[0]
			trace, ok := requestView(row)["route_trace"].(routeTrace)
			if !ok || row.RequestedModel != "workbuddy/glm-5.2" || row.MappedModel != "glm-5.2" || trace.Target != "glm-5.2" || trace.Different || len(trace.Steps) != 2 || trace.Steps[0].Candidates != 2 || trace.Steps[1].Candidates != 1 || trace.PriorMs == nil || trace.ChangedProvider {
				t.Fatalf("unexpected trace: %+v", row)
			}
			if strings.Contains(row.RouteTrace, "no-chat-text") || strings.Contains(row.RouteTrace, "acc_") || strings.Contains(row.RouteTrace, stub.reply) {
				t.Fatal("logged content or account")
			}
			none, err := s.store.ListRequests(t.Context(), store.RequestLogFilter{ReplyState: "empty"})
			if err != nil || len(none) != 0 {
				t.Fatal("quality filter ignored", err)
			}
		})
	}
}
func TestRequestAttemptCap(t *testing.T) {
	for _, tc := range []struct {
		value string
		calls int
	}{{"0", 0}, {"9", 0}, {"1,2", 0}, {"1", 1}, {"2", 2}, {"8", 2}} {
		t.Run(tc.value, func(t *testing.T) {
			stub := newStubProvider()
			stub.failuresBeforeSuccess = 1
			srv, s := newTestServer(t, stub)
			addAccount(t, s, "alt", stub.family)
			req := authRequest(t, "POST", srv.URL+"/v1/chat/completions", `{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}]}`)
			req.Header.Set("X-RelayPool-Max-Attempts", tc.value)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			io.Copy(io.Discard, res.Body)
			res.Body.Close()
			if stub.calls != tc.calls || tc.calls == 0 && res.StatusCode != 400 || tc.calls == 1 && res.StatusCode == 200 || tc.calls == 2 && res.StatusCode != 200 {
				t.Fatalf("status=%d calls=%d", res.StatusCode, stub.calls)
			}
		})
	}
}
func TestReplyDiagnostics(t *testing.T) {
	for _, tc := range []struct{ part, finish, want string }{
		{`"content":"好"`, "stop", "text"},
		{`"content":"partial"`, "length", "truncated"},
		{`"reasoning_content":"hidden"`, "stop", "reasoning_only"},
		{`"content":"  "`, "stop", "empty"},
		{`"content":"not empty"`, "content_filter", "filtered"},
		{`"tool_calls":[{"function":{"name":"weather"}}]`, "tool_calls", "tool_call"},
		{`"content":"ok"`, "vendor_unknown", "unconfirmed"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			raw := `{"choices":[{"delta":{` + tc.part + `},"finish_reason":"` + tc.finish + `"}]}`
			state := &streamState{}
			stream := &provider.Stream{Body: io.NopCloser(strings.NewReader("data: " + raw + "\n\ndata: [DONE]\n\n"))}
			if err := (&Server{}).pipeStream(t.Context(), nil, nil, stream, nil, state, nil); err != nil || state.replyState() != tc.want {
				t.Fatalf("stream=%s err=%v", state.replyState(), err)
			}
			c := &provider.ChatResult{Message: parseChatMessage(json.RawMessage("{" + tc.part + "}")), FinishReason: tc.finish}
			if got := bufferedReplyState(c); got != tc.want {
				t.Fatal("buffered", got)
			}
		})
	}
}
func TestRoutingModelDifferenceAndRenderFailureUsage(t *testing.T) {
	s := newTestServerNoAdapter(t)
	e := &requestLogEntry{id: "req_test_render", startedAt: time.Now(), mappedModel: "actual", upstreamCompleted: true, upstreamUsage: &provider.Usage{PromptTokens: 2, CompletionTokens: 1, TotalTokens: 3, Credits: 0.25}}
	e.recordRoute(pool.RouteStats{Strategy: "fixed"}, "")
	row := store.RequestLog{ID: e.id, Status: store.StatusOK, MappedModel: "returned"}
	e.diagnostics(&row, &executor.Result{})
	if !e.trace.Different {
		t.Fatal("reported model change not detected")
	}
	if err := s.store.StartRequest(t.Context(), row); err != nil {
		t.Fatal(err)
	}
	s.finishRequest(e, nil, io.ErrUnexpectedEOF)
	rows, err := s.store.ListRequests(t.Context(), store.RequestLogFilter{})
	if err != nil || len(rows) != 1 || rows[0].Status != "error" || rows[0].TotalTokens == nil || *rows[0].TotalTokens != 3 || rows[0].Credits == nil || *rows[0].Credits != 0.25 {
		t.Fatal(rows, err)
	}
}
func TestEmbeddedConsolePreflight(t *testing.T) {
	if n, err := CheckConsole(); err != nil || n < 4 {
		t.Fatal(n, err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(`<script src="missing.js"></script>`), 0600); err != nil {
		t.Fatal(err)
	}
	bad := os.DirFS(dir)
	if _, err := checkConsoleAssets(bad); err == nil {
		t.Fatal("accepted incomplete package")
	}
}
func TestParallelChoiceInputs(t *testing.T) {
	for _, parse := range []func([]byte) (*provider.ChatRequest, error){parseChatRequest, parseResponsesRequest} {
		req, err := parse(json.RawMessage(`{"model":"m","parallel_tool_calls":false}`))
		if err != nil || req.ParallelToolCalls == nil || *req.ParallelToolCalls {
			t.Fatal(req, err)
		}
	}
	req, err := parseAnthropicRequest(json.RawMessage(`{"model":"m","tool_choice":{"type":"auto","disable_parallel_tool_use":true}}`))
	if err != nil || req.ParallelToolCalls == nil || *req.ParallelToolCalls {
		t.Fatal(req, err)
	}
	req, err = parseAnthropicRequest(json.RawMessage(`{"model":"m"}`))
	if err != nil || req.ParallelToolCalls != nil {
		t.Fatal("default must be omitted")
	}
}
