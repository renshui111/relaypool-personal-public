package native

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"github.com/relaypool/relaypool/internal/provider"
	"io"
	"strings"
	"time"
)

func (c *Client) codexImages(ctx context.Context, cred provider.Credential, in provider.MediaRequest) (*provider.MediaResult, error) {
	if in.Kind != "image" || !provider.SupportsOperation("codex", in.Kind, in.Operation) {
		return nil, provider.MediaInvalid("Codex 仅支持图片生成与编辑")
	}
	tool := map[string]any{"type": "image_generation"}
	for key, val := range in.Params {
		switch key {
		case "model", "prompt", "images":
		case "quality", "size", "background", "output_format", "output_compression":
			tool[key] = val
		default:
			return nil, provider.MediaInvalid("Codex 不支持此图片参数")
		}
	}
	parts := []any{map[string]any{"type": "input_text", "text": in.Params["prompt"]}}
	if in.Operation == "edits" {
		var refs []struct {
			URL string `json:"image_url"`
		}
		if json.Unmarshal(in.Params["images"], &refs) != nil || len(refs) == 0 || len(refs) > 8 {
			return nil, provider.MediaInvalid("请提供 images 数组")
		}
		for _, ref := range refs {
			if !strings.HasPrefix(ref.URL, "https://") && !strings.HasPrefix(ref.URL, "data:image/") {
				return nil, provider.MediaInvalid("图片地址无效")
			}
			parts = append(parts, map[string]string{"type": "input_image", "image_url": ref.URL})
		}
	}
	body := marshal(map[string]any{"model": in.Model, "instructions": "Use the image generation tool for the requested image.", "input": []any{map[string]any{"role": "user", "content": parts}}, "tools": []any{tool}, "tool_choice": map[string]string{"type": "image_generation"}, "stream": true, "store": false})
	bound := 5 * time.Minute
	if c.timeout > 0 && c.timeout < bound {
		bound = c.timeout
	}
	ctx, cancel := context.WithTimeout(ctx, bound)
	defer cancel()
	res, err := c.request(ctx, cred, "POST", cred.Field("base_url")+"/responses", body, true)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	const max = 48 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, max+1))
	bad := &provider.Failure{Status: 502, Message: "未取得有效的 Codex 图片结果"}
	if err != nil || len(data) > max {
		return nil, bad
	}
	type imageItem struct{ Type, Result string }
	items := []imageItem{}
	for _, line := range bytes.Split(data, []byte{'\n'}) {
		if !bytes.HasPrefix(line, []byte("data:")) {
			continue
		}
		var msg struct {
			Type     string
			Item     imageItem
			Response struct{ Output []imageItem }
		}
		if json.Unmarshal(bytes.TrimSpace(line[5:]), &msg) != nil {
			continue
		}
		switch msg.Type {
		case "response.failed", "response.incomplete", "error":
			return nil, bad
		case "response.output_item.done":
			if msg.Item.Type == "image_generation_call" {
				items = append(items, msg.Item)
			}
		case "response.completed":
			if len(items) == 0 {
				items = msg.Response.Output
			}
		}
	}
	out := &provider.MediaResult{Created: time.Now().Unix(), Model: in.Model}
	for _, item := range items {
		if item.Type == "image_generation_call" {
			if b, e := base64.StdEncoding.DecodeString(item.Result); e != nil || len(b) == 0 {
				return nil, bad
			}
			out.Data = append(out.Data, provider.MediaAsset{Base64: item.Result})
		}
	}
	if len(out.Data) == 0 {
		return nil, bad
	}
	return out, nil
}
