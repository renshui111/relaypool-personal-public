package api

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// Convert multipart reference files to bounded data URLs. The upstream only sees
// a model selected by the normal routing checks, never a second form model field.
func readImageEdits(w http.ResponseWriter, r *http.Request) (map[string]json.RawMessage, error) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
	bad := fmt.Errorf("编辑需提交 1 至 8 张 PNG、JPEG 或 WebP 图片，请求总计不超过 16 MiB")
	if r.ParseMultipartForm(16<<20) != nil {
		return nil, bad
	}
	defer r.MultipartForm.RemoveAll()
	params := map[string]json.RawMessage{}
	for k, v := range r.MultipartForm.Value {
		if len(v) != 1 {
			return nil, bad
		}
		switch k {
		case "n", "output_compression":
			n, e := strconv.Atoi(v[0])
			if e != nil {
				return nil, bad
			}
			params[k], _ = json.Marshal(n)
		case "stream":
			if v[0] != "false" {
				return nil, bad
			}
		case "image", "images", "image[]", "mask":
			return nil, bad
		default:
			params[k], _ = json.Marshal(v[0])
		}
	}
	var refs []map[string]string
	for k, files := range r.MultipartForm.File {
		if k != "image" && k != "image[]" && k != "mask" {
			return nil, bad
		}
		for _, h := range files {
			f, e := h.Open()
			if e != nil {
				return nil, bad
			}
			data, e := io.ReadAll(f)
			f.Close()
			if e != nil {
				return nil, bad
			}
			media := http.DetectContentType(data)
			switch media {
			case "image/png", "image/jpeg", "image/webp":
			default:
				return nil, bad
			}
			ref := map[string]string{"image_url": "data:" + media + ";base64," + base64.StdEncoding.EncodeToString(data)}
			if k == "mask" {
				if params["mask"] != nil {
					return nil, bad
				}
				params["mask"], _ = json.Marshal(ref)
			} else {
				refs = append(refs, ref)
			}
		}
	}
	if len(refs) == 0 || len(refs) > 8 {
		return nil, bad
	}
	params["images"], _ = json.Marshal(refs)
	return params, nil
}
func isImageUpload(r *http.Request) bool {
	return strings.HasPrefix(r.URL.Path, "/v1/images/edits") && strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data")
}
