package provider

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type MediaProvider interface {
	GenerateMedia(context.Context, Credential, MediaRequest) (*MediaResult, error)
}

type MediaRequest struct {
	Download           bool
	Operation          string
	Audio              []byte
	Mime               string
	Kind, Model, JobID string
	Params             map[string]json.RawMessage
}
type MediaAsset struct {
	URL    string `json:"url,omitempty"`
	Base64 string `json:"b64_json,omitempty"`
}
type MediaResult struct {
	Mime      string        `json:"-"`
	Content   io.ReadCloser `json:"-"`
	ID        string        `json:"id,omitempty"`
	Created   int64         `json:"created"`
	Model     string        `json:"model"`
	Status    string        `json:"status,omitempty"`
	RequestID string        `json:"request_id,omitempty"`
	Data      []MediaAsset  `json:"data,omitempty"`
	Video     *MediaAsset   `json:"video,omitempty"`
}

func MediaOnlyModel(family, model string) bool {
	m := strings.ToLower(model)
	switch family {
	case "glm":
		return strings.HasPrefix(m, "cogview") || strings.HasPrefix(m, "cogvideo") || strings.HasPrefix(m, "vidu") || strings.HasPrefix(m, "glm-image")
	case "qwen":
		return strings.HasPrefix(m, "wan2") || strings.HasPrefix(m, "wanx") || strings.HasPrefix(m, "qwen-image")
	case "minimax":
		return strings.HasPrefix(m, "image-") || strings.Contains(m, "hailuo") || strings.HasPrefix(m, "t2v-")
	case "gemini":
		return strings.HasPrefix(m, "veo-") || strings.HasPrefix(m, "imagen-") || strings.Contains(m, "-image")
	case "together", "modelscope", "deepinfra", "openrouter", "nebius", "stepfun":
		return strings.Contains(m, "flux") || strings.Contains(m, "/veo-") || strings.HasPrefix(m, "step-1x") || strings.Contains(m, "stable-diffusion")
	}
	return (family == "doubao" && (strings.Contains(m, "seedance") || strings.Contains(m, "seedream"))) || (family == "muse-app" && (strings.HasPrefix(m, "muse-image") || strings.HasPrefix(m, "muse-video"))) || (family == "muse" && strings.HasPrefix(m, "muse-image-")) || (family == "openai" && (strings.HasPrefix(m, "gpt-image-") || strings.HasPrefix(m, "dall-e-"))) || (family == "grok" && strings.HasPrefix(m, "grok-imagine-"))
}
func SupportsMedia(family, kind string) bool {
	switch family {
	case "muse-app", "grok", "openai-compatible", "siliconflow", "opencode-zen":
		return kind == "image" || kind == "video"
	case "glm", "qwen", "minimax", "openrouter", "gemini", "doubao":
		return kind == "video" || kind == "image"
	case "codex", "openai", "muse", "deepinfra", "modelscope", "together", "nebius", "stepfun":
		return kind == "image"
	}
	return false
}
func MediaInvalid(message string) error {
	return &Failure{Status: 400, KindHint: "invalid_request", Message: message}
}

var taskID = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9_.-]{0,254}$`)

func safeAssetURL(value string) bool {
	u, err := url.Parse(value)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.User == nil
}
func validImage(a MediaAsset) bool {
	if a.URL != "" {
		return a.Base64 == "" && safeAssetURL(a.URL)
	}
	if a.Base64 == "" {
		return false
	}
	n, err := io.Copy(io.Discard, base64.NewDecoder(base64.StdEncoding, strings.NewReader(a.Base64)))
	return err == nil && n > 0
}

// RequestMedia never downloads a returned link or accepts a client-supplied polling URL.
func RequestMedia(family string, in MediaRequest, send func(method, path string, body []byte) (*http.Response, error)) (*MediaResult, error) {
	if in.Kind != "image" && in.Kind != "video" {
		return requestExtension(family, in, send)
	}
	if !SupportsMedia(family, in.Kind) || !SupportsOperation(family, in.Kind, in.Operation) {
		return nil, MediaInvalid("渠道不支持该媒体接口")
	}
	method, path := "POST", "/images/generations"
	params := in.Params
	if params == nil {
		params = map[string]json.RawMessage{}
	}
	params["model"], _ = json.Marshal(in.Model)
	if family == "minimax" || family == "qwen" || (in.Kind == "video" && (family == "glm" || family == "openrouter" || family == "gemini")) {
		return vendorMedia(family, in, send)
	}
	var body any = params
	if in.Kind == "video" {
		if in.JobID != "" && !taskID.MatchString(in.JobID) {
			return nil, MediaInvalid("任务编号无效")
		}
		if family == "doubao" {
			path = "/contents/generations/tasks"
			if in.JobID != "" {
				method, path, body = "GET", path+"/"+in.JobID, nil
				if in.Operation == "cancel" {
					method = "DELETE"
				}
			} else {
				if params["callback_url"] != nil {
					return nil, MediaInvalid("不支持任务回调地址")
				}
				if params["content"] == nil {
					params["content"], _ = json.Marshal([]any{map[string]any{"type": "text", "text": params["prompt"]}})
				}
				delete(params, "prompt")
			}
		} else if family == "siliconflow" {
			path = "/video/submit"
			if in.JobID != "" {
				path = "/video/status"
				body = map[string]string{"requestId": in.JobID}
			}
		} else {
			path = "/videos/generations"
			if in.Operation == "edits" || in.Operation == "extensions" {
				if params["video"] == nil {
					return nil, MediaInvalid("请提供源视频 video.url")
				}
				path = "/videos/" + in.Operation
			}
			if family == "muse-app" {
				path = "/videos"
			}
			if in.JobID != "" {
				method, path, body = "GET", "/videos/"+in.JobID, nil
			}
		}
	} else {
		if in.Operation == "edits" {
			if params["image"] == nil && params["images"] == nil {
				return nil, MediaInvalid("请提供源图片 image 或 images")
			}
			path = "/images/edits"
		}
		switch family {
		case "muse-app":
			if params["response_format"] == nil {
				params["response_format"] = json.RawMessage(`"b64_json"`)
			}
		case "siliconflow":
			if size := params["size"]; size != nil {
				params["image_size"] = size
				delete(params, "size")
			}
			if n := params["n"]; n != nil {
				params["batch_size"] = n
				delete(params, "n")
			}
		case "gemini", "openrouter":
			for key := range params {
				if key != "model" && key != "prompt" {
					return nil, MediaInvalid("该渠道目前仅支持 model 和 prompt 两个图片参数")
				}
			}
			if family == "gemini" {
				if !taskID.MatchString(in.Model) {
					return nil, MediaInvalid("Gemini 模型 ID 无效")
				}
				path = "/models/" + in.Model + ":generateContent"
				body = map[string]any{"contents": []any{map[string]any{"parts": []any{map[string]any{"text": params["prompt"]}}}}, "generationConfig": map[string]any{"responseModalities": []string{"TEXT", "IMAGE"}}}
			} else {
				path = "/chat/completions"
				body = map[string]any{"model": in.Model, "messages": []any{map[string]any{"role": "user", "content": params["prompt"]}}, "modalities": []string{"image", "text"}}
			}
		}
	}
	var data []byte
	if body != nil {
		var err error
		data, err = json.Marshal(body)
		if err != nil {
			return nil, MediaInvalid("媒体参数无效")
		}
	}
	res, err := send(method, path, data)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if in.Operation == "cancel" && in.JobID != "" {
		return &MediaResult{Created: time.Now().Unix(), Model: in.Model, Status: "cancelled"}, nil
	}
	const max = 32 << 20
	raw, err := io.ReadAll(io.LimitReader(res.Body, max+1))
	bad := &Failure{Status: 502, Message: "媒体响应无效、为空或超过 32 MiB"}
	if err != nil || len(raw) > max {
		return nil, bad
	}
	var out struct {
		Error        any
		Data, Images []MediaAsset
		Candidates   []struct {
			Content struct {
				Parts []struct {
					InlineData struct{ MimeType, Data string }
				}
			}
		}
		Choices []struct {
			Message struct {
				Images []struct {
					Image struct{ URL string } `json:"image_url"`
				}
			}
		}
		ID        string
		URL       string
		Result    MediaAsset
		RequestID string `json:"request_id"`
		Request   string `json:"requestId"`
		Status    string
		Content   struct {
			VideoURL string `json:"video_url"`
		}
		Video   MediaAsset
		Results struct{ Videos []MediaAsset }
	}
	if json.Unmarshal(raw, &out) != nil || (out.Error != nil && !(in.Kind == "video" && in.JobID != "" && strings.EqualFold(out.Status, "failed"))) {
		return nil, bad
	}
	result := &MediaResult{Created: time.Now().Unix(), Model: in.Model}
	if in.Kind == "image" {
		switch family {
		case "siliconflow":
			out.Data = out.Images
		case "gemini":
			for _, c := range out.Candidates {
				for _, p := range c.Content.Parts {
					if strings.HasPrefix(p.InlineData.MimeType, "image/") {
						out.Data = append(out.Data, MediaAsset{Base64: p.InlineData.Data})
					}
				}
			}
		case "openrouter":
			for _, c := range out.Choices {
				for _, img := range c.Message.Images {
					value := img.Image.URL
					if strings.HasPrefix(value, "data:image/") {
						_, b64, _ := strings.Cut(value, ";base64,")
						out.Data = append(out.Data, MediaAsset{Base64: b64})
					} else {
						out.Data = append(out.Data, MediaAsset{URL: value})
					}
				}
			}
		}
		if len(out.Data) == 0 {
			return nil, bad
		}
		for _, a := range out.Data {
			if !validImage(a) {
				return nil, bad
			}
		}
		result.Data = out.Data
		return result, nil
	}
	if in.JobID == "" {
		id := out.RequestID
		if family == "muse-app" || family == "doubao" || (family == "openai-compatible" && id == "") {
			id = out.ID
		}
		if family == "siliconflow" {
			id = out.Request
		}
		if !taskID.MatchString(id) {
			return nil, bad
		}
		result.RequestID = id
		result.Status = "pending"
		return result, nil
	}
	if family == "doubao" {
		out.Video.URL = out.Content.VideoURL
	}
	if family == "siliconflow" && len(out.Results.Videos) > 0 {
		out.Video = out.Results.Videos[0]
	}
	if family == "muse-app" && out.Video.URL == "" {
		out.Video = out.Result
		if out.Video.URL == "" {
			out.Video.URL = out.URL
		}
	}
	switch strings.ToLower(out.Status) {
	case "running", "inqueue", "inprogress", "pending", "processing", "queued", "in_progress":
		result.Status = "pending"
	case "failed", "expired", "cancelled", "canceled":
		result.Status = "failed"
	case "succeed", "done", "completed", "succeeded":
		if !safeAssetURL(out.Video.URL) {
			return nil, bad
		}
		result.Status = "done"
		result.Video = &MediaAsset{URL: out.Video.URL}
	default:
		return nil, bad
	}
	return result, nil
}
