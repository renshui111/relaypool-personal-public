package compatible

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/relaypool/relaypool/internal/provider"
)

type catalogModel struct {
	AliasOf            string   `json:"alias_of"`
	SupportedEndpoints []string `json:"supported_endpoints"`
	API                map[string]json.RawMessage
	Limit              struct{ Context, Output int }
	Modalities         struct{ Input, Output []string }
	ID                 string
	Name               string
	Type               string
	Active             *bool
	Context            int      `json:"context_length"`
	MaxContext         int      `json:"max_context_length"`
	ContextWindow      int      `json:"context_window"`
	MaxOutput          int      `json:"max_output_length"`
	MaxCompletion      int      `json:"max_completion_tokens"`
	Parameters         []string `json:"supported_parameters"`
	Inputs             []string `json:"input_modalities"`
	Outputs            []string `json:"output_modalities"`
	Architecture       struct {
		Inputs  []string `json:"input_modalities"`
		Outputs []string `json:"output_modalities"`
	} `json:"architecture"`
	Top struct {
		MaxCompletion int `json:"max_completion_tokens"`
	} `json:"top_provider"`
	Capabilities   json.RawMessage
	Features       []string `json:"supported_features"`
	Providers      json.RawMessage
	Metadata       json.RawMessage
	DisplayName    string          `json:"display_name"`
	ContextSize    int             `json:"context_size"`
	OutputTokens   int             `json:"max_output_tokens"`
	NovitaFeatures json.RawMessage `json:"features"`
}

func decodeCatalog(reader io.Reader, family string) ([]provider.ModelInfo, error) {
	const limit = 8 << 20
	raw, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil || len(raw) > limit {
		return nil, fmt.Errorf("模型目录读取失败或超过 8 MiB")
	}
	raw = bytes.TrimSpace(raw)
	var listing struct{ Data, Models []catalogModel }
	// Together returns a bare array. OpenAI-compatible APIs usually wrap it in data.
	if len(raw) > 0 && raw[0] == '[' {
		err = json.Unmarshal(raw, &listing.Data)
	} else {
		err = json.Unmarshal(raw, &listing)
	}
	if family == "typesafe" {
		listing.Data = listing.Models
		for i := range listing.Data {
			listing.Data[i].ID = listing.Data[i].Name
		}
	}
	if err != nil || listing.Data == nil {
		return nil, fmt.Errorf("API 模型目录格式无效")
	}
	var out []provider.ModelInfo
	seen := map[string]bool{}
	for _, m := range listing.Data {
		id := strings.TrimSpace(m.ID)
		if id == "" || seen[id] || len(id) > 256 || strings.ContainsAny(id, "\r\n\x00") || (m.Active != nil && !*m.Active) {
			continue
		}
		if family == "muse-app" && m.AliasOf != "" {
			continue
		}
		if family == "muse-code" {
			var meta struct {
				Code struct {
					Name       string
					Hidden     bool `json:"is_hidden"`
					Tools      bool `json:"tool_call"`
					Reasoning  bool
					Modalities struct{ Input, Output []string }
					Limit      struct{ Context, Output int }
				} `json:"muse-code"`
			}
			if len(m.Metadata) > 0 && json.Unmarshal(m.Metadata, &meta) != nil {
				continue
			}
			data := meta.Code
			if data.Hidden {
				continue
			}
			if data.Name != "" {
				m.Name = data.Name
			}
			if len(data.Modalities.Input) > 0 {
				m.Inputs = data.Modalities.Input
			}
			if len(data.Modalities.Output) > 0 {
				m.Outputs = data.Modalities.Output
			}
			if data.Tools {
				m.Parameters = append(m.Parameters, "tools")
			}
			if data.Reasoning {
				m.Parameters = append(m.Parameters, "reasoning")
			}
			m.Context = max(m.Context, data.Limit.Context)
			m.MaxOutput = max(m.MaxOutput, data.Limit.Output)
		}
		if family == "muse" || family == "muse-app" || family == "muse-code" {
			if strings.HasPrefix(id, "muse-image") || strings.HasPrefix(id, "muse-video") {
				m.Type = "image_output"
				m.Outputs = nil
				m.Architecture.Outputs = nil
			}
			if strings.HasPrefix(id, "muse-voice-") || strings.HasPrefix(id, "sam-") {
				continue
			}
		}
		switch strings.ToLower(m.Type) {
		case "embedding", "embeddings", "audio", "image", "rerank", "moderation", "video":
			continue
		}
		if family == "opencode-go" || family == "opencode-zen" {
			if len(m.API) > 0 && m.API[protocolFor(family, id)] == nil {
				continue
			}
			m.Inputs, m.Outputs = m.Modalities.Input, m.Modalities.Output
			m.Context, m.MaxOutput = m.Limit.Context, m.Limit.Output
		}
		if family == "command-code" && len(m.SupportedEndpoints) > 0 {
			path := "/chat/completions"
			if protocolFor(family, id) == "messages" {
				path = "/messages"
			}
			if !slices.Contains(m.SupportedEndpoints, path) && !(strings.HasPrefix(id, "gpt-") && slices.Contains(m.SupportedEndpoints, "/responses")) {
				continue
			}
		}
		if len(m.Outputs) == 0 {
			m.Outputs = m.Architecture.Outputs
		}
		if len(m.Inputs) == 0 {
			m.Inputs = m.Architecture.Inputs
		}
		if len(m.Outputs) > 0 && !slices.Contains(m.Outputs, "text") {
			continue
		}
		var caps struct {
			Chat      *bool `json:"completion_chat"`
			Tools     bool  `json:"function_calling"`
			Vision    bool  `json:"vision"`
			Reasoning bool  `json:"reasoning"`
		}
		if family == "opencode-zen" || family == "opencode-go" {
			var features struct{ Tools, Reasoning struct{ Supported bool } }
			_ = json.Unmarshal(m.Capabilities, &features)
			caps.Tools, caps.Reasoning = features.Tools.Supported, features.Reasoning.Supported
			for _, kind := range m.Inputs {
				if strings.HasPrefix(kind, "image/") {
					caps.Vision = true
				}
			}
		} else {
			_ = json.Unmarshal(m.Capabilities, &caps)
		}
		if caps.Chat != nil && !*caps.Chat {
			continue
		}
		// Hugging Face may route a model to multiple live backends.
		// Advertise only the capabilities common to all live candidates.
		var routes []struct {
			Status     string
			Context    int      `json:"context_length"`
			Output     int      `json:"max_completion_tokens"`
			Tools      bool     `json:"supports_tools"`
			Parameters []string `json:"supported_parameters"`
		}
		if family == "huggingface" && json.Unmarshal(m.Providers, &routes) == nil && len(routes) > 0 {
			live := 0
			for _, r := range routes {
				if r.Status != "live" {
					continue
				}
				reasoning := slices.Contains(r.Parameters, "reasoning") || slices.Contains(r.Parameters, "reasoning_effort")
				if live == 0 {
					m.Context, m.MaxOutput, caps.Tools, caps.Reasoning = r.Context, r.Output, r.Tools, reasoning
				} else {
					m.Context = min(m.Context, r.Context)
					m.MaxOutput = min(m.MaxOutput, r.Output)
					caps.Tools = caps.Tools && r.Tools
					caps.Reasoning = caps.Reasoning && reasoning
				}
				live++
			}
			if live == 0 {
				continue
			}
		}
		switch family {
		case "chutes":
			m.Parameters = append(m.Parameters, m.Features...)
		case "novita":
			var features []string
			if json.Unmarshal(m.NovitaFeatures, &features) == nil {
				caps.Tools = caps.Tools || slices.Contains(features, "function-calling")
				m.Parameters = append(m.Parameters, features...)
			}
			if m.Name == "" {
				m.Name = m.DisplayName
			}
			m.Context = max(m.Context, m.ContextSize)
			m.MaxOutput = max(m.MaxOutput, m.OutputTokens)
		case "deepinfra":
			var meta struct {
				Context int `json:"context_length"`
				Output  int `json:"max_tokens"`
				Tags    []string
			}
			if json.Unmarshal(m.Metadata, &meta) == nil {
				if len(meta.Tags) > 0 && !slices.Contains(meta.Tags, "chat") {
					continue
				}
				m.Context = max(m.Context, meta.Context)
				m.MaxOutput = max(m.MaxOutput, meta.Output)
				caps.Vision = caps.Vision || slices.Contains(meta.Tags, "vision")
				m.Parameters = append(m.Parameters, meta.Tags...)
			}
		case "nvidia":
			// Some NIM entries have only an ID, with no task field.
			lower := strings.ToLower(id)
			if strings.Contains(lower, "-embed") || strings.Contains(lower, "/embed") || strings.HasSuffix(lower, "/nvclip") {
				continue
			}
		}
		seen[id] = true
		if m.Name == "" {
			m.Name = id
		}
		out = append(out, provider.ModelInfo{
			NativeModel: id, PublicModel: id, DisplayName: m.Name,
			ContextWindow: max(m.Context, m.MaxContext, m.ContextWindow),
			MaxOutput:     max(m.MaxOutput, m.MaxCompletion, m.Top.MaxCompletion),
			Tools:         caps.Tools || slices.Contains(m.Parameters, "tools"),
			Images:        caps.Vision || slices.Contains(m.Inputs, "image"),
			Reasoning:     caps.Reasoning || slices.Contains(m.Parameters, "reasoning") || slices.Contains(m.Parameters, "reasoning_effort"),
		})
		if len(out) > 2048 {
			return nil, fmt.Errorf("模型目录过大，请手动选择型号")
		}
	}
	return out, nil
}
