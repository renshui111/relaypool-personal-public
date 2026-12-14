package compatible

import (
	"maps"
	"strings"

	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/provider/native"
)

type protocolRoutes struct{ claude, gemini, openai *native.Client }

func newProtocolRoutes(family string, cfg Config) *protocolRoutes {
	switch family {
	case "muse", "muse-code", "muse-app", "grok":
		return &protocolRoutes{openai: native.NewOpenAI(native.Config{Timeout: cfg.Timeout, HeaderTimeout: cfg.HeaderTimeout, IdleTimeout: cfg.IdleTimeout, ProxyURL: cfg.ProxyURL})}
	case "opencode-zen", "opencode-go", "command-code", "antigravity":
		n := native.Config{Timeout: cfg.Timeout, HeaderTimeout: cfg.HeaderTimeout, IdleTimeout: cfg.IdleTimeout, ProxyURL: cfg.ProxyURL}
		return &protocolRoutes{native.NewClaude(n), native.NewGemini(n), native.NewOpenAI(n)}
	}
	return nil
}

// Use the same decision for discovery and inference, including manually pinned IDs.
// Never send credentials to URLs supplied by a model listing.
func protocolFor(family, model string) string {
	m := strings.ToLower(model)
	if strings.HasPrefix(m, "claude-") {
		return "messages"
	}
	if family == "command-code" {
		return "chat-completions"
	}
	if strings.HasPrefix(m, "gemini-") {
		return "generate-content"
	}
	if family == "antigravity" {
		return ""
	}
	if strings.HasPrefix(m, "gpt-") || strings.HasPrefix(m, "muse-") || strings.HasPrefix(m, "subq-") || strings.HasPrefix(m, "grok-") {
		return "responses"
	}
	if family == "opencode-go" && (strings.HasPrefix(m, "minimax-") || strings.HasPrefix(m, "qwen")) {
		return "messages"
	}
	if family == "opencode-zen" && strings.HasPrefix(m, "qwen") && m != "qwen3.8-max" {
		return "messages"
	}
	return "chat-completions"
}

func (c *Client) route(cred provider.Credential, model string) (*native.Client, provider.Credential, error) {
	if c.family == "grok" && cred.Field("mode") == "grok" {
		cred.Fields = maps.Clone(cred.Fields)
		cred.Fields["api_key"] = cred.Field("access_token")
		return c.routes.openai, cred, nil
	}
	if c.routes == nil || c.routes.claude == nil {
		return nil, cred, nil
	}
	if c.family == "antigravity" && cred.Field("mode") == "antigravity" {
		cred.Fields = maps.Clone(cred.Fields)
		cred.Fields["mode"] = "code_assist"
		return c.routes.gemini, cred, nil
	}
	protocol := protocolFor(c.family, model)
	base := cred.Field("base_url")
	cred.Fields = maps.Clone(cred.Fields)
	switch c.family {
	case "opencode-go", "opencode-zen":
		// Sub2API's /zen[/go]/v1 already exposes Responses directly.
		// Current /inference[/go]/v1 uses an extra /openai segment.
		if (protocol == "responses" || protocol == "chat-completions") && (strings.HasSuffix(base, "/zen/v1") || strings.HasSuffix(base, "/zen/go/v1") || strings.HasSuffix(base, "/openai/v1")) {
			break
		}
		suffix := map[string]string{"messages": "/anthropic/v1", "responses": "/openai/v1", "chat-completions": "/openai/v1", "generate-content": "/google/v1beta"}
		cred.Fields["base_url"] = strings.TrimSuffix(base, "/v1") + suffix[protocol]
	case "antigravity":
		if protocol == "" {
			return nil, cred, &provider.Failure{Status: 400, KindHint: "invalid_request", Message: "网关仅支持 claude- 和 gemini- 型号"}
		}
		cred.Fields["base_url"] = base + "/v1"
		if protocol == "generate-content" {
			cred.Fields["base_url"] = base + "/v1beta"
		}
	}
	switch protocol {
	case "messages":
		return c.routes.claude, cred, nil
	case "generate-content":
		return c.routes.gemini, cred, nil
	case "responses":
		return c.routes.openai, cred, nil
	}
	return nil, cred, nil
}
