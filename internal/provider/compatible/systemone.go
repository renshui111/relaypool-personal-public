package compatible

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
)

// System One evaluates named questions. Never convert a free-form conversation
// to a yes/no question or fabricate an assistant answer.
func (c *Client) evaluate(ctx context.Context, cred provider.Credential, req *provider.ChatRequest) (*provider.ChatResult, error) {
	invalid := &provider.Failure{Status: 400, KindHint: "invalid_request", Message: "TypeSafe 需要一条包含 state 和 questions 的用户 JSON 消息，不支持聊天参数或工具"}
	if len(req.Messages) != 1 || req.Messages[0].Role != "user" || len(req.Tools) > 0 || req.MaxTokens != nil || req.Temperature != nil || req.TopP != nil || len(req.Stop) > 0 {
		return nil, invalid
	}
	var input map[string]json.RawMessage
	if json.Unmarshal([]byte(req.Messages[0].ContentText()), &input) != nil || len(input["state"]) == 0 || string(input["state"]) == "null" {
		return nil, invalid
	}
	var questions map[string]struct{ Type string }
	if json.Unmarshal(input["questions"], &questions) != nil || len(questions) == 0 {
		return nil, invalid
	}
	for _, q := range questions {
		switch q.Type {
		case "noul", "score", "choice", "box":
		default:
			return nil, invalid
		}
	}
	input["model"], _ = json.Marshal(req.Model)
	body, err := json.Marshal(input)
	if err != nil {
		return nil, invalid
	}
	response, err := c.request(ctx, cred, "POST", "/systemone", body, false)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	var out struct {
		Model   string
		Answers map[string]json.RawMessage
		Usage   struct {
			Input  int `json:"input_tokens"`
			Output int `json:"output_tokens"`
		}
	}
	bad := &provider.Failure{Status: 502, Message: "TypeSafe 返回的答案无效或不完整"}
	if json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(&out) != nil || out.Model == "" || len(out.Answers) != len(questions) {
		return nil, bad
	}
	for name, q := range questions {
		var answer map[string]any
		if json.Unmarshal(out.Answers[name], &answer) != nil || answer["type"] != q.Type || len(answer) < 2 {
			return nil, bad
		}
		if q.Type == "noul" {
			if v, ok := answer["noul"].(float64); !ok || v < 0 || v > 1 {
				return nil, bad
			}
		}
	}
	answers, _ := json.Marshal(out.Answers)
	content, _ := json.Marshal(string(answers))
	return &provider.ChatResult{Model: out.Model, Created: time.Now().Unix(), Message: provider.Message{Role: "assistant", Content: content}, FinishReason: "stop", Usage: provider.Usage{PromptTokens: out.Usage.Input, CompletionTokens: out.Usage.Output, TotalTokens: out.Usage.Input + out.Usage.Output}}, nil
}

// This API has no incremental output. Emit one completed result as SSE.
func (c *Client) evaluationStream(ctx context.Context, cred provider.Credential, req *provider.ChatRequest) (*provider.Stream, error) {
	r, err := c.evaluate(ctx, cred, req)
	if err != nil {
		return nil, err
	}
	chunk, _ := json.Marshal(map[string]any{"object": "chat.completion.chunk", "model": r.Model, "created": r.Created, "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"role": "assistant", "content": r.Message.Content}, "finish_reason": "stop"}}, "usage": map[string]int{"prompt_tokens": r.Usage.PromptTokens, "completion_tokens": r.Usage.CompletionTokens, "total_tokens": r.Usage.TotalTokens}})
	data := append([]byte("data: "), chunk...)
	data = append(data, "\n\ndata: [DONE]\n\n"...)
	return &provider.Stream{Body: io.NopCloser(bytes.NewReader(data)), ContentType: "text/event-stream", Model: r.Model}, nil
}
