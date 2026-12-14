package compatible

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
)

func (c *Client) GenerateMedia(ctx context.Context, cred provider.Credential, in provider.MediaRequest) (*provider.MediaResult, error) {
	if c.family == "modelscope" && in.Kind == "image" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 4*time.Minute)
		defer cancel()
	}
	if c.family == "typesafe" && in.Kind == "systemone" {
		params, _ := json.Marshal(in.Params)
		content, _ := json.Marshal(string(params))
		out, err := c.evaluate(ctx, cred, &provider.ChatRequest{Model: in.Model, Messages: []provider.Message{{Role: "user", Content: content}}})
		if err != nil {
			return nil, err
		}
		b, err := json.Marshal(map[string]any{"model": out.Model, "answers": json.RawMessage(out.Message.ContentText()), "usage": map[string]int{"input_tokens": out.Usage.PromptTokens, "output_tokens": out.Usage.CompletionTokens}})
		if err != nil {
			return nil, provider.MediaInvalid("评估结果无效")
		}
		return &provider.MediaResult{Mime: "application/json", Content: io.NopCloser(bytes.NewReader(b))}, nil
	}
	if in.JobID == "" {
		if err := c.checkMuseDriver(ctx, cred); err != nil {
			return nil, err
		}
	}
	if (in.Kind == "video" || in.Kind == "image") && c.family == "qwen" {
		base := cred.Field("base_url")
		if !strings.HasSuffix(base, "/compatible-mode/v1") {
			return nil, provider.MediaInvalid("百炼媒体需要以 /compatible-mode/v1 结尾的地址")
		}
		cred.Fields = maps.Clone(cred.Fields)
		cred.Fields["base_url"] = strings.TrimSuffix(base, "/compatible-mode/v1") + "/api/v1"
	}
	if c.family == "glm" && strings.Contains(cred.Field("base_url"), "/coding/") && (in.Kind == "image" || in.Kind == "video") {
		return nil, provider.MediaInvalid("请使用智谱通用 API 地址进行媒体生成")
	}
	if c.family == "opencode-zen" {
		cred.Fields = maps.Clone(cred.Fields)
		base := strings.TrimSuffix(cred.Field("base_url"), "/v1")
		switch {
		case strings.HasPrefix(in.Model, "grok-imagine-"):
			cred.Fields["base_url"] = base + "/xai/v1"
		case in.Kind == "image" && strings.HasPrefix(in.Model, "gpt-image-"):
			cred.Fields["base_url"] = base + "/openai/v1"
		default:
			return nil, provider.MediaInvalid("Zen 媒体仅支持 grok-imagine 和 gpt-image 系列")
		}
	}
	out, err := provider.RequestMedia(c.family, in, func(method, path string, body []byte) (*http.Response, error) {
		if c.family == "modelscope" && in.Kind == "image" && path == "/images/generations" {
			return c.modelscopeImage(ctx, cred, body)
		}
		if in.Mime != "" {
			return c.requestWithMime(ctx, cred, method, path, body, false, in.Mime)
		}
		return c.request(ctx, cred, method, path, body, false)
	})
	if err != nil || !in.Download || c.family != "muse-app" || out.Video == nil {
		return out, err
	}
	// Only accept the bridge's local media naming convention. Construct the URL
	// from the configured base, without any original query, redirect or API key.
	base := cred.Field("base_url") + "/media/"
	name, ok := strings.CutPrefix(out.Video.URL, base)
	if !ok || !videoName.MatchString(name) {
		return nil, provider.MediaInvalid("该视频请通过任务结果中的链接访问")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+name, nil)
	if err != nil {
		return nil, err
	}
	client := *c.http
	client.Timeout = 5 * time.Minute
	res, err := client.Do(req)
	if err != nil {
		return nil, &provider.Failure{Status: 502, Message: "视频读取失败"}
	}
	if res.StatusCode != 200 || !strings.HasPrefix(strings.ToLower(res.Header.Get("Content-Type")), "video/mp4") {
		res.Body.Close()
		return nil, provider.MediaInvalid("视频未就绪、已过期或格式不受支持")
	}
	out.Content = res.Body
	return out, nil
}

var videoName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,160}\.mp4$`)

var imageTaskID = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9_.-]{0,254}$`)

func (c *Client) modelscopeImage(ctx context.Context, cred provider.Credential, body []byte) (*http.Response, error) {
	res, e := c.request(ctx, cred, "POST", "/images/generations", body, false)
	if e != nil {
		return nil, e
	}
	var task struct {
		ID string `json:"task_id"`
	}
	e = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&task)
	res.Body.Close()
	bad := &provider.Failure{Status: 502, Message: "魔搭图片任务失败或未返回有效结果"}
	if e != nil || !imageTaskID.MatchString(task.ID) {
		return nil, bad
	}
	for {
		res, e = c.request(ctx, cred, "GET", "/tasks/"+task.ID, nil, false)
		if e != nil {
			return nil, e
		}
		var status struct {
			Status string   `json:"task_status"`
			URLs   []string `json:"output_images"`
		}
		e = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&status)
		res.Body.Close()
		if e != nil {
			return nil, bad
		}
		switch status.Status {
		case "PENDING", "RUNNING", "QUEUED", "PROCESSING":
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(4 * time.Second):
			}
		case "SUCCEED", "SUCCEEDED":
			var assets []provider.MediaAsset
			for _, s := range status.URLs {
				assets = append(assets, provider.MediaAsset{URL: s})
			}
			data, _ := json.Marshal(map[string]any{"data": assets})
			return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data))}, nil
		default:
			return nil, bad
		}
	}
}
