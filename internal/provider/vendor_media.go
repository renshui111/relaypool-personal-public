package provider

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type mediaSend func(string, string, []byte) (*http.Response, error)

var generatedFile = regexp.MustCompile(`^/v1beta/files/([a-zA-Z0-9_-]+):download$`)

func mediaJSON(send mediaSend, method, path string, body any, target any) error {
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			return MediaInvalid("请求参数无法编码")
		}
	}
	response, err := send(method, path, raw)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	const limit = 32 << 20
	raw, err = io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || len(raw) > limit || json.Unmarshal(raw, target) != nil {
		return invalidMedia()
	}
	return nil
}
func invalidMedia() error {
	return &Failure{Status: 502, Message: "上游媒体响应无效、缺少成品或任务状态不明确"}
}

func vendorMedia(family string, in MediaRequest, send mediaSend) (*MediaResult, error) {
	if in.JobID != "" && !taskID.MatchString(in.JobID) {
		return nil, MediaInvalid("任务编号无效")
	}
	if in.Params["callback_url"] != nil || in.Params["webhook_url"] != nil {
		return nil, MediaInvalid("此接口不接受外部回调")
	}
	result := &MediaResult{Created: time.Now().Unix(), Model: in.Model}
	prompt := in.Params["prompt"]
	params := map[string]json.RawMessage{}
	for k, v := range in.Params {
		if k != "prompt" && k != "model" {
			params[k] = v
		}
	}
	if family == "gemini" {
		if !taskID.MatchString(in.Model) {
			return nil, MediaInvalid("请提供具体 Veo 模型")
		}
		prefix := "/models/" + in.Model
		if in.JobID == "" {
			var job struct{ Name string }
			payload := map[string]any{"instances": []any{map[string]any{"prompt": prompt}}, "parameters": params}
			if e := mediaJSON(send, "POST", prefix+":predictLongRunning", payload, &job); e != nil {
				return nil, e
			}
			id, ok := strings.CutPrefix(job.Name, prefix[1:]+"/operations/")
			if !ok || !taskID.MatchString(id) {
				return nil, invalidMedia()
			}
			result.Status = "pending"
			result.RequestID = id
			return result, nil
		}
		var op struct {
			Name     string
			Done     bool
			Error    any
			Response struct {
				GenerateVideoResponse struct {
					GeneratedSamples []struct{ Video struct{ URI string } }
				}
			}
		}
		path := prefix + "/operations/" + in.JobID
		if e := mediaJSON(send, "GET", path, nil, &op); e != nil {
			return nil, e
		}
		if op.Name != path[1:] {
			return nil, invalidMedia()
		}
		if op.Error != nil {
			result.Status = "failed"
			return result, nil
		}
		if !op.Done {
			result.Status = "pending"
			return result, nil
		}
		samples := op.Response.GenerateVideoResponse.GeneratedSamples
		if len(samples) == 0 {
			return nil, invalidMedia()
		}
		u, e := url.Parse(samples[0].Video.URI)
		if e != nil || u.Scheme != "https" || u.Host != "generativelanguage.googleapis.com" || u.User != nil || !generatedFile.MatchString(u.Path) {
			return nil, invalidMedia()
		}
		result.Status = "done"
		result.Video = &MediaAsset{}
		if in.Download {
			// Rebuild the path from a validated file ID, never forward keys to a returned URL.
			res, e := send("GET", strings.TrimPrefix(u.Path, "/v1beta")+"?alt=media", nil)
			if e != nil {
				return nil, e
			}
			if !strings.HasPrefix(res.Header.Get("Content-Type"), "video/mp4") {
				res.Body.Close()
				return nil, invalidMedia()
			}
			result.Content = res.Body
			result.Mime = "video/mp4"
		}
		return result, nil
	}
	method := "POST"
	path := "/videos/generations"
	var payload any = in.Params
	switch family {
	case "glm":
		if in.JobID != "" {
			path = "/async-result/" + in.JobID
		}
	case "openrouter":
		path = "/videos"
		if in.JobID != "" {
			path += "/" + in.JobID
		}
	case "minimax":
		path = "/video_generation"
		if in.Kind == "image" {
			path = "/image_generation"
			if string(params["response_format"]) == "\"b64_json\"" {
				in.Params["response_format"] = json.RawMessage(`"base64"`)
			}
		}
		if in.JobID != "" {
			path = "/query/video_generation?task_id=" + in.JobID
		}
	case "qwen":
		path = "/services/aigc/video-generation/video-synthesis"
		input := map[string]any{"prompt": prompt}
		if in.Kind == "image" {
			path = "/services/aigc/multimodal-generation/generation"
			input = map[string]any{"messages": []any{map[string]any{"role": "user", "content": []any{map[string]any{"text": prompt}}}}}
		}
		payload = map[string]any{"model": in.Model, "input": input, "parameters": params}
		if in.JobID != "" {
			path = "/tasks/" + in.JobID
		}
	}
	if in.JobID != "" {
		method = "GET"
		payload = nil
	}
	var r struct {
		ID     string
		Task   string `json:"task_id"`
		State  string `json:"task_status"`
		Status string
		File   string       `json:"file_id"`
		URLs   []string     `json:"unsigned_urls"`
		Videos []MediaAsset `json:"video_result"`
		Base   struct {
			Code int `json:"status_code"`
		} `json:"base_resp"`
		Data struct {
			URLs    []string `json:"image_urls"`
			Encoded []string `json:"image_base64"`
		}
		Output struct {
			Task    string `json:"task_id"`
			Status  string `json:"task_status"`
			URL     string `json:"video_url"`
			Choices []struct {
				Message struct{ Content []struct{ Image string } }
			}
		}
	}
	if e := mediaJSON(send, method, path, payload, &r); e != nil {
		return nil, e
	}
	if r.Base.Code != 0 {
		return nil, invalidMedia()
	}
	if in.Kind == "image" {
		for _, s := range r.Data.URLs {
			result.Data = append(result.Data, MediaAsset{URL: s})
		}
		for _, s := range r.Data.Encoded {
			result.Data = append(result.Data, MediaAsset{Base64: s})
		}
		for _, c := range r.Output.Choices {
			for _, part := range c.Message.Content {
				if part.Image != "" {
					result.Data = append(result.Data, MediaAsset{URL: part.Image})
				}
			}
		}
		if len(result.Data) == 0 {
			return nil, invalidMedia()
		}
		for _, asset := range result.Data {
			if !validImage(asset) {
				return nil, invalidMedia()
			}
		}
		return result, nil
	}
	id, status, link := r.ID, r.Status, ""
	switch family {
	case "glm":
		status = r.State
		if len(r.Videos) > 0 {
			link = r.Videos[0].URL
		}
	case "qwen":
		id, status, link = r.Output.Task, r.Output.Status, r.Output.URL
	case "openrouter":
		if len(r.URLs) > 0 {
			link = r.URLs[0]
		}
	case "minimax":
		id = r.Task
	}
	if in.JobID == "" {
		if !taskID.MatchString(id) {
			return nil, invalidMedia()
		}
		result.RequestID = id
		result.Status = "pending"
		return result, nil
	}
	if id != "" && id != in.JobID {
		return nil, invalidMedia()
	}
	switch strings.ToLower(status) {
	case "fail", "failed", "cancelled", "canceled", "expired":
		result.Status = "failed"
	case "pending", "processing", "preparing", "queueing", "queued", "running", "in_progress", "submitted":
		result.Status = "pending"
	case "success", "succeeded", "completed":
		if family == "minimax" {
			if !taskID.MatchString(r.File) {
				return nil, invalidMedia()
			}
			var f struct {
				File struct {
					URL string `json:"download_url"`
				}
			}
			if e := mediaJSON(send, "GET", "/files/retrieve?file_id="+r.File, nil, &f); e != nil {
				return nil, e
			}
			link = f.File.URL
		}
		if !safeAssetURL(link) {
			return nil, invalidMedia()
		}
		result.Status = "done"
		result.Video = &MediaAsset{URL: link}
	default:
		return nil, invalidMedia()
	}
	return result, nil
}
