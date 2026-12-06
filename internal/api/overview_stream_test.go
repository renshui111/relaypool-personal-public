package api

import (
	"context"
	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/store"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type overviewStreamProvider struct {
	*stubProvider
	frames string
}

func (p *overviewStreamProvider) ChatStream(_ context.Context, _ provider.Credential, _ *provider.ChatRequest) (*provider.Stream, error) {
	return &provider.Stream{Body: io.NopCloser(strings.NewReader(p.frames)), Model: "fixture"}, nil
}

// 经过真实 HTTP 流式入口核验落库用量、首字耗时和最终结果。
func TestOverviewLogsActualStreamMetadata(t *testing.T) {
	cases := []struct {
		name, frames string
		reported     bool
		status       string
		total        int
	}{
		{"正常用量", `data: {"model":"fixture-native","choices":[{"delta":{"content":"完成"}}]}` + "\n\n" + `data: {"usage":{"prompt_tokens":30,"prompt_tokens_details":{"cached_tokens":12},"completion_tokens":10,"total_tokens":40},"choices":[{"delta":{},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n", true, store.StatusOK, 40},
		{"明确零用量", `data: {"usage":{"total_tokens":0},"choices":[{"delta":{"content":"完成"},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n", true, store.StatusOK, 0},
		{"未报告用量", `data: {"usage":{},"choices":[{"delta":{"content":"完成"},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n", false, store.StatusOK, 0},
		{"后续空帧不抹掉计数", `data: {"usage":{"total_tokens":5},"choices":[{"delta":{"content":"完成"}}]}` + "\n\n" + `data: {"usage":{},"choices":[{"delta":{},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n", true, store.StatusOK, 5},
		{"中途断流", `data: {"choices":[{"delta":{"content":"不完整"}}]}` + "\n\n", false, store.StatusError, 0},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			adapter := &overviewStreamProvider{stubProvider: newStubProvider(), frames: tt.frames}
			server := newTestServerNoAdapter(t)
			server.registry.Register(adapter)
			seedCredential(t, server.store, "acc_test", adapter.family)
			server.pool.Upsert(poolItem("acc_test", adapter.family))
			h := httptest.NewServer(server.Handler())
			t.Cleanup(h.Close)
			resp := workspacePost(t, h.URL, "/admin/accounts/acc_test/chat/completions", `{"model":"fixture","messages":[{"role":"user","content":"测试"}],"stream":true}`)
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			rows, err := server.store.ListRequests(t.Context(), store.RequestLogFilter{Limit: 5})
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != 1 {
				t.Fatalf("缺少流式调用记录：%d", len(rows))
			}
			stats, err := server.store.OverviewStats(t.Context(), time.Now().Add(-time.Hour), 1, time.Hour)
			if err != nil || len(stats.Accounts) != 1 {
				t.Fatalf("account stats: %+v, %v", stats, err)
			}
			acc := stats.Accounts[0]
			if acc.AccountID != "acc_test" || acc.Requests != 1 {
				t.Fatal(acc)
			}
			if tt.total == 40 {
				if acc.CachedTokens != 12 || acc.SampleInputTokens != 30 || acc.CacheSamples != 1 {
					t.Fatal(acc)
				}
			} else if acc.CacheSamples != 0 {
				t.Fatal(acc)
			}
			row := rows[0]
			attempts, err := server.store.ListAttempts(t.Context(), row.ID)
			if err != nil || len(attempts) != 1 || attempts[0].Status != tt.status || attempts[0].AccountID != row.AccountID {
				t.Fatalf("stream attempts = %+v, err = %v", attempts, err)
			}
			if tt.status == store.StatusError && (attempts[0].ErrorKind != "stream_error" || attempts[0].ErrorMessage == "") {
				t.Fatalf("missing stream failure: %+v", attempts[0])
			}
			if row.Status != tt.status {
				t.Fatalf("最终状态错误：%s", row.Status)
			}
			if (row.TotalTokens != nil) != tt.reported || (tt.reported && *row.TotalTokens != tt.total) {
				t.Fatal("真实用量没有准确落库")
			}
			if row.TTFBMs == nil {
				t.Fatal("首段等待没有记录")
			}
		})
	}
}
