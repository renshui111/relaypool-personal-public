// Package compatible 将官方 API 密钥渠道接入统一号池。
package compatible

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/provider/native"
	"github.com/relaypool/relaypool/internal/provider/workbuddy"
)

const Family = "openai-compatible"

type Config struct {
	Timeout, HeaderTimeout, IdleTimeout time.Duration
	ProxyURL                            string
	// Native adapters can reuse the wire conversion with their own authentication.
	Authenticate func(*http.Request, provider.Credential, []byte) error
	RedactError  func(string, provider.Credential) string
}
type Client struct {
	oauth                  *native.Client
	family, defaultBaseURL string
	routes                 *protocolRoutes
	profile                Profile
	http                   *http.Client
	timeout, idle          time.Duration
	authenticate           func(*http.Request, provider.Credential, []byte) error
	redactError            func(string, provider.Credential) string
}

func New(cfg Config) *Client {
	return NewFor(Family, "", cfg)
}

// 已核验协议的官方平台复用传输实现，保留独立渠道和默认地址。
func NewFor(family, defaultBaseURL string, cfg Config) *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = cfg.HeaderTimeout
	if proxy, err := url.Parse(cfg.ProxyURL); err == nil && cfg.ProxyURL != "" {
		transport.Proxy = http.ProxyURL(proxy)
	}
	var oauth *native.Client
	if family == "grok" || family == "antigravity" {
		oauth = native.NewSubscription(family, native.Config{ProxyURL: cfg.ProxyURL, Timeout: cfg.Timeout, HeaderTimeout: cfg.HeaderTimeout, IdleTimeout: cfg.IdleTimeout})
	}
	return &Client{oauth: oauth, family: family, routes: newProtocolRoutes(family, cfg), defaultBaseURL: defaultBaseURL, profile: profileFor(family), http: &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, timeout: cfg.Timeout, idle: cfg.IdleTimeout, authenticate: cfg.Authenticate, redactError: cfg.RedactError}
}
func (c *Client) Family() string    { return c.family }
func (*Client) Kind() provider.Kind { return provider.KindInProcess }

// 地址与模型列表由账号配置提供；密钥仅在发给该地址时使用，不跟随重定向。
// DecodeCatalogCredential permits a read-only discovery request before any
// models are selected. The persisted account still needs normal validation.
func (c *Client) DecodeCatalogCredential(raw []byte) (provider.Credential, error) {
	return c.decodeCredential(raw, true)
}
func (c *Client) DecodeCredential(raw []byte) (provider.Credential, error) {
	return c.decodeCredential(raw, false)
}
func (c *Client) decodeCredential(raw []byte, catalogOnly bool) (provider.Credential, error) {
	if c.oauth != nil {
		var v struct {
			Mode   string
			Access string `json:"access_token"`
		}
		if json.Unmarshal(raw, &v) == nil && (v.Access != "" || v.Mode == c.family) {
			return c.oauth.DecodeCredential(raw)
		}
	}
	var input struct {
		APIKey        string   `json:"api_key"`
		BridgeAccount string   `json:"bridge_account_id"`
		BaseURL       string   `json:"base_url"`
		Models        []string `json:"models"`
		Organization  string   `json:"organization"`
		Project       string   `json:"project"`
	}
	if json.Unmarshal(raw, &input) != nil {
		return provider.Credential{}, fmt.Errorf("API 凭证必须是合法 JSON")
	}
	if strings.TrimSpace(input.BaseURL) == "" {
		input.BaseURL = c.defaultBaseURL
	}
	if c.family == "opencode-go" || c.family == "opencode-zen" {
		base := strings.TrimRight(strings.TrimSpace(input.BaseURL), "/")
		if strings.HasSuffix(base, "/inference/openai/v1") || strings.HasSuffix(base, "/inference/go/openai/v1") {
			input.BaseURL = strings.TrimSuffix(base, "/openai/v1") + "/v1"
		}
		if strings.HasSuffix(base, "/zen/go") || strings.HasSuffix(base, "/zen") || strings.HasSuffix(base, "/inference") || strings.HasSuffix(base, "/inference/go") {
			input.BaseURL = base + "/v1"
		}
	}
	endpoint, err := url.Parse(strings.TrimSpace(input.BaseURL))
	if err != nil || endpoint == nil || endpoint.Hostname() == "" || (endpoint.Scheme != "https" && endpoint.Scheme != "http") || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
		return provider.Credential{}, fmt.Errorf("API 地址必须是无用户名、查询参数和片段的 HTTP(S) 地址")
	}
	if strings.TrimSpace(input.APIKey) == "" || strings.ContainsAny(input.APIKey+input.Organization+input.Project, "\r\n") {
		return provider.Credential{}, fmt.Errorf("API 密钥不能为空，鉴权字段不能含换行")
	}
	if strings.ContainsAny(endpoint.String(), "{}") {
		return provider.Credential{}, fmt.Errorf("请将 API 地址中的业务空间占位符替换为实际 ID")
	}
	if c.family == "antigravity" && !strings.HasSuffix(strings.TrimRight(endpoint.Path, "/"), "/antigravity") {
		return provider.Credential{}, fmt.Errorf("请填写以 /antigravity 结尾的 Sub2API 网关地址")
	}
	if len(input.Models) > 2048 {
		return provider.Credential{}, fmt.Errorf("模型名称数量超出上限")
	}
	if !catalogOnly && c.profile.ModelsRequired && len(input.Models) == 0 {
		return provider.Credential{}, fmt.Errorf("该平台需要填写账号实际可用的模型 ID")
	}
	for _, model := range input.Models {
		if strings.TrimSpace(model) == "" {
			return provider.Credential{}, fmt.Errorf("模型名称不能为空")
		}
	}
	input.BridgeAccount = strings.TrimSpace(input.BridgeAccount)
	if input.BridgeAccount != "" && (c.family != "muse-app" || !bridgeID.MatchString(input.BridgeAccount)) {
		return provider.Credential{}, fmt.Errorf("Muse App 桥接账号 ID 仅支持字母、数字、下划线和短横线")
	}
	if c.family == "openai-compatible" {
		if _, err := gatewaySettings(raw, strings.TrimRight(endpoint.String(), "/")); err != nil {
			return provider.Credential{}, err
		}
	}
	input.APIKey = strings.TrimSpace(input.APIKey)
	for i := range input.Models {
		input.Models[i] = strings.TrimSpace(input.Models[i])
		if c.family == "antigravity" && protocolFor(c.family, input.Models[i]) == "" {
			return provider.Credential{}, fmt.Errorf("请填写 claude- 或 gemini- 型号")
		}
		if len(input.Models[i]) > 256 || strings.ContainsAny(input.Models[i], "\r\n\x00") {
			return provider.Credential{}, fmt.Errorf("模型名称须为不超过 256 字节的单行文本")
		}
	}
	models, _ := json.Marshal(input.Models)
	return provider.Credential{Provider: c.family, Raw: append([]byte{}, raw...), Fields: map[string]string{"api_key": input.APIKey, "base_url": strings.TrimRight(endpoint.String(), "/"), "models": string(models), "bridge_account_id": input.BridgeAccount, "organization": input.Organization, "project": input.Project}}, nil
}

func (c *Client) request(ctx context.Context, cred provider.Credential, method, path string, body []byte, stream bool) (*http.Response, error) {
	return c.requestWithMime(ctx, cred, method, path, body, stream, "application/json")
}
func (c *Client) requestWithMime(ctx context.Context, cred provider.Credential, method, path string, body []byte, stream bool, mime string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, cred.Field("base_url")+path, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("构造 API 请求失败")
	}
	if c.oauth != nil && cred.Field("access_token") != "" {
		request.Header.Set("Authorization", "Bearer "+cred.Field("access_token"))
	} else if c.family == "glm" && method == "GET" && path == "/api/monitor/usage/quota/limit" {
		request.Header.Set("Authorization", cred.Field("api_key"))
	} else if header := c.profile.KeyHeader; header != "" {
		request.Header.Set(header, cred.Field("api_key"))
	} else {
		request.Header.Set("Authorization", "Bearer "+cred.Field("api_key"))
	}
	request.Header.Set("Content-Type", mime)
	if c.family == "modelscope" {
		if path == "/images/generations" {
			request.Header.Set("X-ModelScope-Async-Mode", "true")
		}
		if strings.HasPrefix(path, "/tasks/") {
			request.Header.Set("X-ModelScope-Task-Type", "image_generation")
		}
	}
	if c.family == "qwen" && path == "/services/aigc/video-generation/video-synthesis" {
		request.Header.Set("X-DashScope-Async", "enable")
	}
	if c.authenticate != nil {
		if err := c.authenticate(request, cred, body); err != nil {
			return nil, err
		}
	}
	if value := cred.Field("organization"); value != "" {
		request.Header.Set("OpenAI-Organization", value)
	}
	if value := cred.Field("project"); value != "" {
		request.Header.Set("OpenAI-Project", value)
	}
	client := *c.http
	if !stream {
		client.Timeout = c.timeout
	}
	response, err := client.Do(request)
	provider.ObserveLimits(ctx, response)
	if err != nil {
		return nil, &provider.Failure{Status: 502, Message: "API 上游连接失败", Err: ctx.Err()}
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		defer response.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		// 上游可能回显请求，清除当前密钥后才能进入错误日志。
		clean := string(raw)
		if cred.Field("access_token") != "" {
			clean = ""
		}
		if key := cred.Field("api_key"); key != "" {
			clean = strings.ReplaceAll(clean, key, "[已隐藏]")
		}
		if c.redactError != nil {
			clean = c.redactError(clean, cred)
		}
		retry := time.Duration(0)
		if date, err := http.ParseTime(response.Header.Get("Retry-After")); err == nil {
			retry = time.Until(date)
		} else if seconds, err := time.ParseDuration(response.Header.Get("Retry-After") + "s"); err == nil {
			retry = seconds
		}
		return nil, &provider.Failure{Status: response.StatusCode, Message: "API 上游请求失败", Body: clean, RetryAfter: retry}
	}
	return response, nil
}

func (c *Client) FetchCatalog(ctx context.Context, cred provider.Credential) ([]provider.ModelInfo, error) {
	var configured []string
	_ = json.Unmarshal([]byte(cred.Field("models")), &configured)
	if len(configured) == 0 {
		if c.family == "antigravity" && cred.Field("mode") == "antigravity" {
			models, _, err := c.googleModels(ctx, cred)
			return models, err
		}
		if c.family == "qwen" && strings.HasSuffix(cred.Field("base_url"), "/compatible-mode/v1") {
			return c.fetchQwenCatalog(ctx, cred)
		}
		path := "/models"
		switch c.family {
		case "siliconflow":
			path += "?type=text&sub_type=chat"
		case "openrouter":
			path += "?output_modalities=text"
		}
		response, err := c.request(ctx, cred, "GET", path, nil, false)
		if err != nil {
			return nil, err
		}
		defer response.Body.Close()
		return decodeCatalog(response.Body, c.family)
	}
	out := make([]provider.ModelInfo, 0, len(configured))
	for _, model := range configured {
		out = append(out, provider.ModelInfo{NativeModel: model, PublicModel: model, DisplayName: model})
	}
	return out, nil
}

// 重新序列化中立消息，保证破甲替换、工具调用及消息清洗确实传到官方上游。
func chatBody(req *provider.ChatRequest, stream bool) ([]byte, error) {
	return chatBodyFor(req, stream, "")
}

// BuildChatBody 复用中立消息和函数工具校验，供订阅渠道转换其专有协议。
func BuildChatBody(req *provider.ChatRequest, stream bool) ([]byte, error) {
	return chatBody(req, stream)
}

func chatBodyFor(req *provider.ChatRequest, stream bool, family string) ([]byte, error) {
	body := map[string]any{}
	if len(req.Raw) > 0 {
		if err := json.Unmarshal(req.Raw, &body); err != nil {
			return nil, err
		}
	}
	if body == nil {
		body = map[string]any{}
	}
	// 号池可能换号，不能丢弃上一响应编号后伪装成延续对话；要求客户端回传完整历史。
	for _, key := range []string{"previous_response_id", "conversation"} {
		if value, ok := body[key]; ok && value != nil && value != "" {
			return nil, &provider.Failure{Status: 400, Message: "号池不支持上游会话编号，请在 input 或 messages 中发送完整对话历史"}
		}
	}
	if background, ok := body["background"].(bool); ok && background {
		return nil, &provider.Failure{Status: 400, Message: "本入口不支持后台异步响应，请使用同步或流式请求"}
	}
	// 网关的另外两种入口先转为中立消息，不能把其专有字段直接传给官方接口。
	for _, key := range []string{"input", "instructions", "max_output_tokens", "previous_response_id", "include", "truncation", "text", "reasoning", "system", "stop_sequences", "anthropic_version", "thinking"} {
		// DeepSeek 的原生思考开关有独立语义，不能当作 Claude 字段删除。
		if key == "thinking" && supportsThinking(family) {
			continue
		}
		delete(body, key)
	}
	messages := make([]map[string]any, 0, len(req.Messages))
	for _, message := range req.Messages {
		entry := map[string]any{"role": message.Role, "content": json.RawMessage("null")}
		if len(message.Content) > 0 {
			entry["content"] = message.Content
		}
		if message.Name != "" {
			entry["name"] = message.Name
		}
		if len(message.ToolCalls) > 0 {
			entry["tool_calls"] = message.ToolCalls
		}
		if message.ToolCallID != "" {
			entry["tool_call_id"] = message.ToolCallID
		}
		if message.ReasoningContent != "" {
			entry["reasoning_content"] = message.ReasoningContent
		}
		messages = append(messages, entry)
	}
	body["model"], body["messages"], body["stream"] = req.Model, messages, stream
	if len(req.Tools) > 0 {
		if err := validateFunctionTools(req.Tools); err != nil {
			return nil, err
		}
		body["tools"] = normalizeTools(req.Tools)
	}
	if len(req.ToolChoice) > 0 {
		body["tool_choice"] = normalizeToolChoice(req.ToolChoice)
	}
	if req.Temperature != nil {
		body["temperature"] = *req.Temperature
	}
	if req.TopP != nil {
		body["top_p"] = *req.TopP
	}
	if req.MaxTokens != nil {
		// These two APIs use max_tokens even for a Chat Completions
		// client that supplies max_completion_tokens (LiteLLM providers.json).
		if family == "mimo" || family == "chutes" {
			delete(body, "max_completion_tokens")
		}
		if _, exists := body["max_completion_tokens"]; !exists {
			body["max_tokens"] = *req.MaxTokens
		}
	}
	if len(req.Stop) > 0 {
		body["stop"] = req.Stop
	}
	if req.ReasoningEffort != "" {
		body["reasoning_effort"] = req.ReasoningEffort
	}
	if !stream {
		delete(body, "stream_options")
	}
	if err := adaptThinking(body, req, family); err != nil {
		return nil, err
	}
	return json.Marshal(body)
}

func normalizeTools(raw json.RawMessage) json.RawMessage {
	var tools []map[string]any
	if json.Unmarshal(raw, &tools) != nil {
		return raw
	}
	for i, tool := range tools {
		if _, nested := tool["function"]; nested {
			continue
		}
		fn := map[string]any{"name": tool["name"]}
		if desc, ok := tool["description"]; ok {
			fn["description"] = desc
		}
		if schema, ok := tool["input_schema"]; ok {
			fn["parameters"] = schema
		} else if schema, ok := tool["parameters"]; ok {
			fn["parameters"] = schema
		}
		if strict, ok := tool["strict"]; ok {
			fn["strict"] = strict
		}
		tools[i] = map[string]any{"type": "function", "function": fn}
	}
	encoded, err := json.Marshal(tools)
	if err != nil {
		return raw
	}
	return encoded
}
func normalizeToolChoice(raw json.RawMessage) json.RawMessage {
	var choice map[string]any
	if json.Unmarshal(raw, &choice) != nil {
		return raw
	}
	switch choice["type"] {
	case "any":
		return json.RawMessage(`"required"`)
	case "auto":
		return json.RawMessage(`"auto"`)
	case "none":
		return json.RawMessage(`"none"`)
	case "tool", "function":
		if _, nested := choice["function"]; nested {
			return raw
		}
		encoded, _ := json.Marshal(map[string]any{"type": "function", "function": map[string]any{"name": choice["name"]}})
		return encoded
	}
	return raw
}

func (c *Client) ChatNonStream(ctx context.Context, cred provider.Credential, req *provider.ChatRequest) (*provider.ChatResult, error) {
	if err := c.checkMuseDriver(ctx, cred); err != nil {
		return nil, err
	}
	if (c.family == "muse" || c.family == "muse-code" || c.family == "muse-app" || (c.family == "command-code" && strings.HasPrefix(strings.ToLower(req.Model), "gpt-"))) && len(req.NativeInput) > 0 {
		return c.routes.openai.ChatNonStream(ctx, cred, req)
	}
	if c.family == "typesafe" {
		return c.evaluate(ctx, cred, req)
	}
	client, cred, err := c.route(cred, req.Model)
	if err != nil {
		return nil, err
	}
	if client != nil {
		return client.ChatNonStream(ctx, cred, req)
	}
	body, err := chatBodyFor(req, false, c.family)
	if err != nil {
		return nil, err
	}
	response, err := c.request(ctx, cred, "POST", "/chat/completions", body, false)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	var result struct {
		Error   any    `json:"error"`
		ID      string `json:"id"`
		Model   string `json:"model"`
		Created int64  `json:"created"`
		Choices []struct {
			Message struct {
				Refusal          string          `json:"refusal"`
				Role             string          `json:"role"`
				Content          json.RawMessage `json:"content"`
				ToolCalls        json.RawMessage `json:"tool_calls"`
				ReasoningContent string          `json:"reasoning_content"`
				Reasoning        json.RawMessage `json:"reasoning"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			Prompt     *int           `json:"prompt_tokens"`
			Completion int            `json:"completion_tokens"`
			Total      int            `json:"total_tokens"`
			Details    map[string]any `json:"prompt_tokens_details"`
			Hit        any            `json:"prompt_cache_hit_tokens"`
		} `json:"usage"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 16<<20)).Decode(&result) != nil || result.Error != nil || len(result.Choices) == 0 {
		return nil, &provider.Failure{Status: 502, Message: "API 上游返回了无效的完成响应"}
	}
	choice := result.Choices[0]
	if strings.TrimSpace(choice.Message.Refusal) != "" {
		choice.FinishReason = "content_filter"
	}
	choice.Message.Content, choice.Message.ReasoningContent = c.responseFields(choice.Message.Content, choice.Message.Reasoning, choice.Message.ReasoningContent)
	usage := provider.Usage{CompletionTokens: result.Usage.Completion, TotalTokens: result.Usage.Total}
	if result.Usage.Prompt != nil {
		usage.PromptTokens = *result.Usage.Prompt
		usage.Cache = provider.ReportedCache(map[string]any{"prompt_tokens": usage.PromptTokens, "prompt_tokens_details": result.Usage.Details, "prompt_cache_hit_tokens": result.Usage.Hit})
	}
	return &provider.ChatResult{ID: result.ID, Model: result.Model, Created: result.Created, FinishReason: choice.FinishReason, Message: provider.Message{Role: choice.Message.Role, Content: choice.Message.Content, ToolCalls: choice.Message.ToolCalls, ReasoningContent: choice.Message.ReasoningContent}, Usage: usage}, nil
}

func (c *Client) ChatStream(ctx context.Context, cred provider.Credential, req *provider.ChatRequest) (*provider.Stream, error) {
	if err := c.checkMuseDriver(ctx, cred); err != nil {
		return nil, err
	}
	if (c.family == "muse" || c.family == "muse-code" || c.family == "muse-app" || (c.family == "command-code" && strings.HasPrefix(strings.ToLower(req.Model), "gpt-"))) && len(req.NativeInput) > 0 {
		return c.routes.openai.ChatStream(ctx, cred, req)
	}
	if c.family == "typesafe" {
		return c.evaluationStream(ctx, cred, req)
	}
	client, cred, err := c.route(cred, req.Model)
	if err != nil {
		return nil, err
	}
	if client != nil {
		return client.ChatStream(ctx, cred, req)
	}
	body, err := chatBodyFor(req, true, c.family)
	if err != nil {
		return nil, err
	}
	response, err := c.request(ctx, cred, "POST", "/chat/completions", body, true)
	if err != nil {
		return nil, err
	}
	if !strings.Contains(strings.ToLower(response.Header.Get("Content-Type")), "text/event-stream") {
		response.Body.Close()
		return nil, &provider.Failure{Status: 502, Message: "API 上游未返回 SSE 流"}
	}
	return &provider.Stream{Body: workbuddy.WithIdleTimeout(response.Body, c.idle), ContentType: "text/event-stream", Model: req.Model, NormalizeChunk: c.normalizeChunk}, nil
}

func (c *Client) Refresh(ctx context.Context, cred provider.Credential) (provider.Credential, error) {
	if c.oauth != nil && cred.Field("access_token") != "" {
		return c.oauth.Refresh(ctx, cred)
	}
	return provider.Credential{}, provider.ErrUnsupported
}
