package api

import (
	"encoding/json"
	"strings"

	"github.com/relaypool/relaypool/internal/executor"
	"github.com/relaypool/relaypool/internal/pool"
	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/store"
)

// No prompt, response content, session identifier, or unselected account IDs.
type routeStep struct {
	pool.RouteStats
	Reason string `json:"reason,omitempty"`
}
type routeTrace struct {
	Steps           []routeStep `json:"steps,omitempty"`
	Omitted         int         `json:"omitted,omitempty"`
	Target          string      `json:"target_model,omitempty"`
	Different       bool        `json:"reported_model_differs,omitempty"`
	PriorMs         *int        `json:"prior_ms,omitempty"`
	ChangedProvider bool        `json:"changed_provider,omitempty"`
}

func (e *requestLogEntry) recordRoute(stats pool.RouteStats, reason string) {
	if len(e.trace.Steps) >= 16 {
		e.trace.Omitted++
		return
	}
	e.trace.Steps = append(e.trace.Steps, routeStep{stats, reason})
}

// Reply status is advisory. It must never trigger a retry or change billing.
func replyState(reason string, text, tools, thinking, refused, malformed bool) string {
	switch strings.ToLower(strings.TrimSpace(reason)) {
	case "length", "max_tokens", "max_output_tokens":
		return "truncated"
	case "content_filter", "refusal", "safety", "blocked":
		return "filtered"
	}
	switch {
	case refused:
		return "filtered"
	case malformed || !provider.ValidCompletion(reason):
		return "unconfirmed"
	case tools:
		return "tool_call"
	case text:
		return "text"
	case thinking:
		return "reasoning_only"
	default:
		return "empty"
	}
}

func (s *streamState) replyState() string {
	if s.NativeProtocol != "" && !s.HasOutput && !s.HasReasoning && !s.Refused && s.FinishReason == "" {
		return "unconfirmed"
	}
	return replyState(s.FinishReason, s.HasText, s.HasTools, s.HasReasoning, s.Refused, s.InvalidOutput)
}

func bufferedReplyState(c *provider.ChatResult) string {
	text := strings.TrimSpace(c.Message.ContentText()) != ""
	tools := false
	if len(c.Message.ToolCalls) > 0 {
		var calls []struct{ Function struct{ Name string } }
		if json.Unmarshal(c.Message.ToolCalls, &calls) == nil {
			for _, c := range calls {
				if strings.TrimSpace(c.Function.Name) != "" {
					tools = true
					break
				}
			}
		}
	}
	nativeOnly := !text && !tools && (len(c.NativeOutput) > 2 || len(c.Message.NativeContent) > 2)
	return replyState(c.FinishReason, text, tools, strings.TrimSpace(c.Message.ReasoningContent) != "", false, nativeOnly)
}

func (e *requestLogEntry) diagnostics(r *store.RequestLog, result *executor.Result) {
	if r.Status == store.StatusOK && result != nil {
		if result.Chat != nil {
			r.ReplyState = bufferedReplyState(result.Chat)
		} else {
			r.ReplyState = e.reply
		}
	}
	if len(e.trace.Steps) == 0 {
		return
	}
	r.Routing = e.trace.Steps[0].Strategy
	if result != nil && result.Media == nil {
		e.trace.Target = pool.NativeModelID(result.AttemptItem, e.mappedModel)
		e.trace.Different = r.MappedModel != "" && e.trace.Target != "" && pool.CanonicalModelID(r.MappedModel) != pool.CanonicalModelID(e.trace.Target)
	}
	if n := len(e.attempts); n > 1 {
		prior := 0
		for _, a := range e.attempts[:n-1] {
			if a.LatencyMs != nil {
				prior += *a.LatencyMs
			}
			if a.Provider != r.Provider {
				e.trace.ChangedProvider = true
			}
		}
		e.trace.PriorMs = &prior
	}
	b, _ := json.Marshal(e.trace)
	r.RouteTrace = string(b)
}
