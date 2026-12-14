package native

import (
	"context"
	"github.com/relaypool/relaypool/internal/provider"
	"net/http"
)

func (c *Client) GenerateMedia(ctx context.Context, cred provider.Credential, in provider.MediaRequest) (*provider.MediaResult, error) {
	if in.Kind == "video" && c.family == "gemini" && cred.Field("mode") == "vertex" {
		return nil, provider.MediaInvalid("当前 Veo 任务仅支持 Gemini API Key")
	}
	if c.family == "codex" {
		return c.codexImages(ctx, cred, in)
	}
	if cred.Field("api_key") == "" && cred.Field("mode") != "vertex" {
		return nil, provider.MediaInvalid("媒体生成需要平台 API Key")
	}
	return provider.RequestMedia(c.family, in, func(method, path string, body []byte) (*http.Response, error) {
		if in.Mime != "" {
			return c.requestWithMime(ctx, cred, method, cred.Field("base_url")+path, body, false, in.Mime)
		}
		return c.request(ctx, cred, method, cred.Field("base_url")+path, body, false)
	})
}
