package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"github.com/relaypool/relaypool/internal/provider"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Jobs live only in this process. Never store the caller's key with a result.
type imageTask struct {
	owner, account, model, family, status string
	until                                 time.Time
	data                                  json.RawMessage
	cancel                                context.CancelFunc
}
type imageTasks struct {
	mu     sync.Mutex
	wg     sync.WaitGroup
	ctx    context.Context
	jobs   map[string]*imageTask
	closed bool
}

func (q *imageTasks) stop() {
	q.mu.Lock()
	q.closed = true
	for _, v := range q.jobs {
		v.cancel()
	}
	q.mu.Unlock()
	q.wg.Wait()
}
func (q *imageTasks) expire(now time.Time) {
	for id, v := range q.jobs {
		if !v.until.IsZero() && !v.until.After(now) {
			delete(q.jobs, id)
		}
	}
}

type imageWriter struct {
	head http.Header
	code int
	bytes.Buffer
}

func (w *imageWriter) Header() http.Header  { return w.head }
func (w *imageWriter) WriteHeader(code int) { w.code = code }

func (s *Server) handleImageTask(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	q := &s.images
	caller := keyFromRequest(r)
	if r.Method != "POST" {
		id := r.PathValue("id")
		q.mu.Lock()
		q.expire(time.Now())
		v := q.jobs[id]
		if v == nil || v.owner != caller.ID || (v.account != "" && (!caller.Permissions.AllowsAccount(v.account) || !s.keyAllowsModel(caller.Permissions, v.model, v.family))) {
			q.mu.Unlock()
			writeError(w, 404, "not_found", "任务不存在或已过期")
			return
		}
		if r.Method == "DELETE" {
			v.cancel()
			delete(q.jobs, id)
			q.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
			return
		}
		result := map[string]any{"id": id, "status": v.status, "result": v.data}
		q.mu.Unlock()
		writeJSON(w, 200, result)
		return
	}
	var raw json.RawMessage
	if isImageUpload(r) {
		p, e := readImageEdits(w, r)
		if e != nil {
			writeError(w, 400, "invalid_request", e.Error())
			return
		}
		raw, _ = json.Marshal(p)
	} else if decodeJSONBody(w, r, &raw, 16<<20) != nil {
		writeError(w, 400, "invalid_request", "需要图片请求 JSON")
		return
	}
	path := strings.TrimSuffix(r.URL.Path, "/async")
	batch := path == "/v1/images/batches"
	bodies := []json.RawMessage{raw}
	if batch {
		var req struct{ Requests []json.RawMessage }
		if json.Unmarshal(raw, &req) != nil || len(req.Requests) < 1 || len(req.Requests) > 4 {
			writeError(w, 400, "invalid_request", "requests 应包含 1 到 4 个图片生成请求")
			return
		}
		bodies = req.Requests
		path = "/v1/images/generations"
	}
	for _, data := range bodies {
		var p struct{ Model, Prompt string }
		if json.Unmarshal(data, &p) != nil || p.Model == "" || strings.TrimSpace(p.Prompt) == "" {
			writeError(w, 400, "invalid_request", "缺少模型或提示词")
			return
		}
		model, family := s.modelRoute(p.Model)
		if family == "" {
			family = implicitMediaProvider(p.Model)
		}
		if !provider.SupportsMedia(family, "image") || model == "auto" || (path == "/v1/images/edits" && !provider.SupportsOperation(family, "image", "edits")) {
			writeError(w, 400, "invalid_request", "该渠道或型号不支持指定的图片操作")
			return
		}
		if _, ok := s.permittedRouteAccounts(w, r, model, family); !ok {
			return
		}
		if target := strings.TrimSpace(r.Header.Get("X-RelayPool-Account")); target != "" && !caller.Permissions.AllowsAccount(target) {
			writeError(w, 403, "forbidden", "无权使用该账号")
			return
		}
	}
	q.mu.Lock()
	q.expire(time.Now())
	if q.closed || len(q.jobs)+len(bodies) > 8 {
		q.mu.Unlock()
		writeError(w, 429, "queue_full", "本机最多保留 8 项，请删除已取回的结果")
		return
	}
	if q.jobs == nil {
		q.jobs = map[string]*imageTask{}
	}
	ids := []string{}
	for _, data := range bodies {
		id := "img_" + rand.Text()
		ids = append(ids, id)
		ctx, cancel := context.WithTimeout(q.ctx, 5*time.Minute)
		v := &imageTask{owner: caller.ID, status: "pending", cancel: cancel}
		q.jobs[id] = v
		req := r.Clone(context.WithValue(ctx, ctxKeyRequestID, id))
		req.URL.Path = path
		req.Header.Set("Content-Type", "application/json")
		req.Body = io.NopCloser(bytes.NewReader(data))
		req.ContentLength = int64(len(data))
		q.wg.Add(1)
		go func() {
			defer q.wg.Done()
			defer cancel()
			out := &imageWriter{head: make(http.Header), code: 200}
			// Authenticate again at execution to enforce revocation and permissions.
			s.auth(http.HandlerFunc(s.handleMedia)).ServeHTTP(out, req)
			q.mu.Lock()
			defer q.mu.Unlock()
			if q.jobs[id] != v {
				return
			}
			v.status = "failed"
			v.until = time.Now().Add(10 * time.Minute)
			if out.code == 200 && json.Valid(out.Bytes()) {
				v.account = out.head.Get("X-RelayPool-Account")
				v.family = out.head.Get("X-RelayPool-Provider")
				var m struct{ Model string }
				json.Unmarshal(out.Bytes(), &m)
				v.model = m.Model
				if v.account != "" && v.model != "" {
					v.status = "done"
					v.data = out.Bytes()
				}
			}
			time.AfterFunc(10*time.Minute, func() { q.mu.Lock(); q.expire(time.Now()); q.mu.Unlock() })
		}()
	}
	q.mu.Unlock()
	if batch {
		writeJSON(w, 202, map[string]any{"ids": ids})
		return
	}
	writeJSON(w, 202, map[string]any{"id": ids[0], "status": "pending"})
}
