package api

import (
	"errors"
	"io"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/relaypool/relaypool/internal/armor"
	"github.com/relaypool/relaypool/internal/store"
)

func writeArmorSaveError(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrSettingChanged) {
		writeError(w, 412, "configuration_changed", "数据库已被其他实例修改，请刷新配置后重新预览")
		return
	}
	writeError(w, 500, "persist_failed", err.Error())
}

// Read-only paths do not reach the transactional compare-and-set. Check the
// same raw SQLite digest before reporting success. Caller holds armorMu.
func (s *Server) checkArmorBase(w http.ResponseWriter, r *http.Request) bool {
	raw, err := s.store.GetSetting(r.Context(), customizationSetting)
	var hash string
	switch {
	case err == nil:
		hash = armor.TextSHA256(raw)
	case !errors.Is(err, store.ErrSettingNotFound):
		writeError(w, 500, "configuration_unavailable", "无法核对当前配置，请稍后重试")
		return false
	}
	if hash != s.armorStoredHash {
		writeArmorSaveError(w, store.ErrSettingChanged)
		return false
	}
	return true
}

func (s *Server) handleArmorHistory(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	entries, err := s.store.SettingHistory(r.Context(), customizationSetting)
	if err != nil {
		writeError(w, 500, "history_unavailable", "无法读取预设历史")
		return
	}
	writeJSON(w, 200, map[string]any{"data": entries, "limit": store.SettingHistoryLimit})
}

// A restore always reads the snapshot from SQLite again. Do not trust a caller's
// copy of the preview, or let it override the restore mode.
func (s *Server) readArmorCandidate(w http.ResponseWriter, r *http.Request) (armorPack, string, bool) {
	mode := r.URL.Query().Get("mode")
	if mode == "" {
		mode = "merge"
	}
	if revision := r.PathValue("revision"); revision != "" {
		id, err := strconv.ParseInt(revision, 10, 64)
		if err != nil || id < 1 || r.ContentLength != 0 || r.URL.Query().Has("mode") {
			writeError(w, 400, "invalid_revision", "请选择有效历史版本；恢复不接受外部配置或导入方式")
			return armorPack{}, "", false
		}
		raw, err := s.store.SettingSnapshot(r.Context(), customizationSetting, id)
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeError(w, 404, "revision_missing", "此历史版本不存在或已过期，请刷新列表")
			return armorPack{}, "", false
		case errors.Is(err, store.ErrSnapshotInvalid):
			writeError(w, 409, "invalid_snapshot", "历史版本完整性校验失败，未修改当前配置")
			return armorPack{}, "", false
		case err != nil:
			writeError(w, 500, "history_unavailable", "无法读取预设历史")
			return armorPack{}, "", false
		}
		r = r.Clone(r.Context())
		r.Body = io.NopCloser(strings.NewReader(raw))
		mode = "replace"
	}
	p, err := decodeArmorPack(w, r)
	if err != nil {
		writeError(w, 400, "invalid_pack", err.Error())
		return armorPack{}, "", false
	}
	return p, mode, true
}

type armorChangeSet struct {
	Added   []string `json:"added"`
	Updated []string `json:"updated"`
	Removed []string `json:"removed"`
}

func armorDiff[T any](before, after map[string]T) armorChangeSet {
	changes := armorChangeSet{[]string{}, []string{}, []string{}}
	for name, value := range after {
		if old, ok := before[name]; !ok {
			changes.Added = append(changes.Added, name)
		} else if !reflect.DeepEqual(value, old) {
			changes.Updated = append(changes.Updated, name)
		}
	}
	for name := range before {
		if _, ok := after[name]; !ok {
			changes.Removed = append(changes.Removed, name)
		}
	}
	sort.Strings(changes.Added)
	sort.Strings(changes.Updated)
	sort.Strings(changes.Removed)
	return changes
}

func armorPackChanges(before, after armorPack) map[string]armorChangeSet {
	byName := func(p armorPack) map[string]armorPackPreset {
		out := make(map[string]armorPackPreset, len(p.Presets))
		for _, entry := range p.Presets {
			if len(entry.ModelPrefixes) == 0 {
				entry.ModelPrefixes = nil
			}
			out[entry.Name] = entry
		}
		return out
	}
	return map[string]armorChangeSet{
		"presets":  armorDiff(byName(before), byName(after)),
		"bindings": armorDiff(before.Bindings, after.Bindings),
	}
}
