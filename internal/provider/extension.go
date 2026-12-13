package provider

import (
	"encoding/json"
	"net/http"
	"strings"
)

func SupportsOperation(family, kind, op string) bool {
	if op == "" {
		return true
	}
	switch op {
	case "cancel":
		return kind == "video" && family == "doubao"
	case "edits":
		return family == "grok" || family == "openai-compatible" || (kind == "image" && (family == "openai" || family == "codex"))
	case "extensions":
		return kind == "video" && (family == "grok" || family == "openai-compatible")
	}
	return false
}

func SupportsExtension(family, kind string) bool {
	switch kind {
	case "tts", "stt":
		return family == "openai" || family == "openai-compatible" || family == "grok"
	case "systemone":
		return family == "typesafe"
	case "x_search", "web_search":
		return family == "grok"
	case "embeddings":
		switch family {
		case "openai", "openai-compatible", "siliconflow", "openrouter", "ollama", "ollama-cloud", "glm", "qwen", "doubao", "mistral":
			return true
		}
	}
	return false
}

func requestExtension(family string, in MediaRequest, send func(string, string, []byte) (*http.Response, error)) (*MediaResult, error) {
	if !SupportsExtension(family, in.Kind) {
		return nil, MediaInvalid("渠道不支持此功能")
	}
	path := "/" + in.Kind
	params := in.Params
	if params == nil {
		params = map[string]json.RawMessage{}
	}
	params["model"], _ = json.Marshal(in.Model)
	var body []byte
	switch in.Kind {
	case "stt":
		if len(in.Audio) == 0 || !strings.HasPrefix(in.Mime, "multipart/form-data;") {
			return nil, MediaInvalid("需要音频文件")
		}
		if family != "grok" {
			path = "/audio/transcriptions"
		}
		body = in.Audio
	case "tts":
		if family == "grok" {
			if params["text"] == nil {
				params["text"] = params["input"]
				delete(params, "input")
			}
			if params["voice_id"] == nil && params["voice"] != nil {
				params["voice_id"] = params["voice"]
				delete(params, "voice")
			}
			if in.Model == "grok-tts" {
				delete(params, "model")
			}
		} else {
			path = "/audio/speech"
		}
	case "web_search", "x_search":
		path = "/responses"
		var query string
		if json.Unmarshal(params["query"], &query) != nil || strings.TrimSpace(query) == "" {
			return nil, MediaInvalid("请填写搜索 query")
		}
		body, _ = json.Marshal(map[string]any{"input": query, "model": in.Model, "tools": []any{map[string]string{"type": in.Kind}}, "tool_choice": "required", "store": false})
	}
	if body == nil {
		body, _ = json.Marshal(params)
	}
	res, err := send("POST", path, body)
	if err != nil {
		return nil, err
	}
	typ := strings.ToLower(strings.TrimSpace(strings.Split(res.Header.Get("Content-Type"), ";")[0]))
	if (in.Kind == "tts" && (strings.HasPrefix(typ, "audio/") || typ == "application/octet-stream")) || (in.Kind != "tts" && typ == "application/json") {
		return &MediaResult{Content: res.Body, Mime: typ}, nil
	}
	res.Body.Close()
	return nil, &Failure{Status: 502, Message: "上游媒体或数据格式不匹配"}
}
