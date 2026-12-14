package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"github.com/relaypool/relaypool/internal/executor"
	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/store"
)

func implicitMediaProvider(model string) string {
	switch {
	case model == "muse-image" || model == "muse-video":
		return "muse-app"
	case strings.HasPrefix(model, "muse-image-"):
		return "muse"
	case strings.HasPrefix(model, "gpt-image-"):
		return "openai"
	case strings.HasPrefix(model, "grok-imagine-"):
		return "grok"
	}
	return ""
}
func (s *Server) handleMedia(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	key := keyFromRequest(r)
	ctx := r.Context()
	in := provider.MediaRequest{Kind: "image"}
	ark := strings.HasPrefix(r.URL.Path, "/api/v3/contents/")
	switch r.URL.Path {
	case "/v1/audio/transcriptions", "/v1/stt":
		in.Kind = "stt"
	case "/v1/audio/speech", "/v1/tts":
		in.Kind = "tts"
	case "/v1/systemone", "/v1/embeddings", "/v1/web_search", "/v1/x_search":
		in.Kind = strings.TrimPrefix(r.URL.Path, "/v1/")
	}
	if ark || strings.HasPrefix(r.URL.Path, "/v1/videos") {
		in.Kind = "video"
	}
	id := r.PathValue("id")
	var taskOperation string
	if r.Method == "DELETE" {
		in.Operation = "cancel"
	} else if id == "" {
		if strings.HasSuffix(r.URL.Path, "/edits") {
			in.Operation = "edits"
		}
		if strings.HasSuffix(r.URL.Path, "/extensions") {
			in.Operation = "extensions"
		}
	}
	req := executor.Request{ID: requestIDFrom(ctx)}
	if id != "" {
		job, err := s.store.VideoJob(ctx, id, key.ID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			writeError(w, 500, "internal_error", "无法读取任务")
			return
		}
		item, ok := s.pool.ByID(job.AccountID)
		if err != nil || !ok || item.Binding != job.Binding || !key.Permissions.AllowsAccount(item.ID) || !s.keyAllowsModel(key.Permissions, job.Model, item.Provider) {
			writeError(w, 404, "not_found", "任务不存在、已过期或无权读取")
			return
		}
		if !provider.SupportsOperation(item.Provider, in.Kind, in.Operation) || (ark && item.Provider != "doubao") {
			writeError(w, 400, "invalid_request", "该任务不支持此操作")
			return
		}
		in.Download = strings.HasSuffix(r.URL.Path, "/content")
		if in.Download && item.Provider != "muse-app" && item.Provider != "gemini" {
			writeError(w, 400, "invalid_request", "此渠道返回视频链接，请查询任务状态")
			return
		}
		req.ProviderFilter, req.OnlyAccount, req.ExpectedAccount = item.Provider, item.ID, &item
		ctx = context.WithValue(ctx, verificationBindingKey{}, job.Binding)
		in.Model, in.JobID = job.Model, job.UpstreamID
		taskOperation = job.Operation
	} else {
		var model, prompt string
		var stream bool
		if in.Kind == "stt" {
			r.Body = http.MaxBytesReader(w, r.Body, 25<<20)
			if r.ParseMultipartForm(25<<20) != nil {
				writeError(w, 400, "invalid_request", "需要 multipart 音频文件，最多 25 MiB")
				return
			}
			defer r.MultipartForm.RemoveAll()
			model = r.PostForm.Get("model")
		} else {
			if isImageUpload(r) {
				p, e := readImageEdits(w, r)
				if e != nil {
					writeError(w, 400, "invalid_request", e.Error())
					return
				}
				in.Params = p
			} else if decodeJSONBody(w, r, &in.Params, 24<<20) != nil {
				writeError(w, 400, "invalid_request", "请提供 JSON 参数")
				return
			}
			if raw := in.Params["model"]; raw != nil && json.Unmarshal(raw, &model) != nil {
				writeError(w, 400, "invalid_request", "模型 ID 无效")
				return
			}
		}
		if model == "" && (r.URL.Path == "/v1/tts" || r.URL.Path == "/v1/stt") {
			model = "grok/grok-" + in.Kind
		}
		var content []json.RawMessage
		hasContent := ark && json.Unmarshal(in.Params["content"], &content) == nil && len(content) > 0
		if (in.Kind == "image" || in.Kind == "video") && !hasContent && (json.Unmarshal(in.Params["prompt"], &prompt) != nil || strings.TrimSpace(prompt) == "") || len(model) > 256 || strings.ContainsAny(model, "\r\n\x00") {
			writeError(w, 400, "invalid_request", "请填写渠道/型号及非空 prompt")
			return
		}
		if raw := in.Params["stream"]; raw != nil && (json.Unmarshal(raw, &stream) != nil || stream) {
			writeError(w, 400, "invalid_request", "媒体接口只支持非流式返回")
			return
		}
		delete(in.Params, "stream")
		if _, ok := in.Params["async"]; ok {
			writeError(w, 400, "invalid_request", "该入口不支持 async 参数")
			return
		}
		in.Model, req.ProviderFilter = s.modelRoute(model)
		if req.ProviderFilter == "" && (r.URL.Path == "/v1/audio/speech" || r.URL.Path == "/v1/audio/transcriptions" || in.Kind == "embeddings") {
			req.ProviderFilter = "openai"
		}
		if req.ProviderFilter == "" && in.Kind == "systemone" {
			req.ProviderFilter = "typesafe"
		}
		if req.ProviderFilter == "" && (in.Kind == "x_search" || in.Kind == "web_search" || r.URL.Path == "/v1/tts" || r.URL.Path == "/v1/stt") {
			req.ProviderFilter = "grok"
		}
		if ark && req.ProviderFilter == "" {
			req.ProviderFilter = "doubao"
		}
		if req.ProviderFilter == "" {
			req.ProviderFilter = implicitMediaProvider(model)
		}
		if ark && req.ProviderFilter != "doubao" || (!provider.SupportsMedia(req.ProviderFilter, in.Kind) && !provider.SupportsExtension(req.ProviderFilter, in.Kind)) || !provider.SupportsOperation(req.ProviderFilter, in.Kind, in.Operation) || in.Model == "" || in.Model == "auto" {
			writeError(w, 400, "invalid_request", "请指定支持该媒体接口的渠道和具体模型 ID")
			return
		}
		allowed, ok := s.permittedRouteAccounts(w, r, in.Model, req.ProviderFilter)
		if !ok {
			return
		}
		req.AllowedAccounts = allowed
		if in.Kind == "stt" {
			src, h, err := r.FormFile("file")
			if err != nil || h.Size == 0 {
				if src != nil {
					src.Close()
				}
				writeError(w, 400, "invalid_request", "缺少音频 file")
				return
			}
			defer src.Close()
			var b bytes.Buffer
			mw := multipart.NewWriter(&b)
			if req.ProviderFilter != "grok" || in.Model != "grok-stt" {
				mw.WriteField("model", in.Model)
			}
			for _, k := range []string{"language", "prompt", "response_format", "diarize", "format"} {
				if v := r.PostForm.Get(k); v != "" && len(v) < 4096 {
					mw.WriteField(k, v)
				}
			}
			dst, e := mw.CreateFormFile("file", h.Filename)
			if e == nil {
				_, e = io.Copy(dst, src)
			}
			if e != nil || mw.Close() != nil {
				writeError(w, 400, "invalid_request", "无法读取音频")
				return
			}
			in.Audio, in.Mime = b.Bytes(), mw.FormDataContentType()
		}
		if target := strings.TrimSpace(r.Header.Get("X-RelayPool-Account")); target != "" {
			item, exists := s.pool.ByID(target)
			if !exists || item.Provider != req.ProviderFilter || !key.Permissions.AllowsAccount(target) || !s.keyAllowsModel(key.Permissions, in.Model, item.Provider) {
				writeError(w, 403, "key_permission_denied", "无权使用该账号或渠道不匹配")
				return
			}
			req.OnlyAccount = target
			req.ExpectedAccount = &item
			ctx = context.WithValue(ctx, verificationBindingKey{}, item.Binding)
		}
	}
	limit, valid := attemptLimit(w, r)
	if !valid {
		return
	}
	req.AttemptLimit = limit
	req.Chat = &provider.ChatRequest{Model: in.Model}
	protocol := in.Kind + ".generations"
	if in.Operation != "" {
		protocol = in.Kind + "." + in.Operation
	} else if id != "" {
		protocol = "video.status"
	}
	entry := s.beginRequest(r, req.ID, protocol, req.Chat, in.Model)
	req.OnAttempt = entry.recordAttempt
	if s.store != nil && s.cfg.Logging.RequestLogEnabled {
		req.OnRoute = entry.recordRoute
	}
	result, err := s.executor.Media(ctx, req, in)
	if err != nil {
		s.failRequest(w, entry, chatCompletionsEnvelope{}, err)
		return
	}
	media := result.Media
	if provider.SupportsExtension(result.Provider, in.Kind) {
		if result.Stream == nil {
			s.finishRequest(entry, result, errors.New("missing body"))
			writeError(w, 502, "bad_response", "上游没有正文")
			return
		}
		defer result.Stream.Close()
		setRelayHeaders(w, result.AccountID, result.Provider, result.AttemptCount)
		w.Header().Set("Content-Type", media.Mime)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, err = io.Copy(w, result.Stream.Body)
		s.finishRequest(entry, result, err)
		return
	}
	if in.Download {
		if result.Stream == nil {
			err = errors.New("video not ready")
			s.finishRequest(entry, result, err)
			writeError(w, 409, "video_not_ready", "视频尚未生成或生成失败")
			return
		}
		defer result.Stream.Close()
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Disposition", `attachment; filename="video.mp4"`)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, err = io.Copy(w, result.Stream.Body)
		s.finishRequest(entry, result, err)
		return
	}
	if in.Kind == "video" {
		if id == "" {
			// Persist the mapping even if the submitting client disconnects after billing.
			saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			id, err = s.store.SaveVideoJob(saveCtx, store.VideoJob{AccountID: result.AccountID, KeyID: key.ID, Binding: result.AttemptItem.Binding, Model: in.Model, Operation: in.Operation, UpstreamID: media.RequestID})
			cancel()
			if err != nil {
				s.finishRequest(entry, result, err)
				writeError(w, 502, "video_tracking_failed", "上游已接受请求，但任务关联保存失败，请勿重复提交")
				return
			}
		}
		if media.Video != nil && media.Video.URL == "" && (result.Provider == "muse-app" || result.Provider == "gemini") {
			media.Video.URL = "/v1/videos/" + id + "/content"
		}
		media.RequestID = id
		media.ID = id
	}
	if len(media.Data) > 0 || media.Video != nil && media.Status == "done" {
		capability := in.Kind
		if taskOperation != "" {
			capability += "." + taskOperation
		}
		if in.Operation != "" {
			capability += "." + in.Operation
		}
		_ = s.store.RecordMediaVerification(ctx, result.AccountID, result.AttemptItem.Binding, store.Verification{Capability: capability, TestedAt: time.Now().Unix(), Source: "media", Model: in.Model, Status: "success"}, id)
	}
	s.finishRequest(entry, result, nil)
	setRelayHeaders(w, result.AccountID, result.Provider, result.AttemptCount)
	writeJSON(w, 200, media)
}
