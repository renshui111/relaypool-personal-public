package api

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"reflect"
	"strconv"
	"time"

	"github.com/relaypool/relaypool/internal/armor"
)

func (s *Server) watchArmorChanges(ctx context.Context) {
	defer close(s.armorSyncDone)
	timer := time.NewTicker(2 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if !s.armorMu.TryLock() {
				continue
			}
			read, cancel := context.WithTimeout(ctx, time.Second)
			s.syncArmorLocked(read)
			cancel()
			s.armorMu.Unlock()
		}
	}
}

// Startup errors are deliberately not cleared here. Only a committed and
// validated change may replace the current last-known-good runtime state.
func (s *Server) syncArmorLocked(ctx context.Context) {
	if s.store == nil || s.armorConfigError != "" {
		return
	}
	raw, digest, err := s.store.NewerSetting(ctx, customizationSetting, s.armorStoredHash)
	if err != nil {
		s.armorSyncError = "配置同步失败，保留上次有效版本，请检查数据库和审计记录"
		return
	}
	if digest != s.armorStoredHash {
		var state armorCustomization
		s.armorSyncError = "配置同步校验失败，保留上次有效版本，请核对内置资源和配置"
		if len(raw) > 8<<20 || json.Unmarshal([]byte(raw), &state) != nil || state.Presets == nil || state.Bindings == nil || len(state.Presets) > 64 || len(state.Bindings) > 256 {
			return
		}
		for name, p := range state.Presets {
			if name != p.Name {
				return
			}
		}
		for model := range state.Bindings {
			if armor.ModelBindingKey(model) != model {
				return
			}
		}
		if _, err := s.prepareArmorPack(exportArmorPack(state), "replace"); err != nil {
			return
		}
		s.applyArmorState(s.armorCustom, state)
		s.armorCustom = state
		s.armorStoredHash = digest
	}
	s.armorSyncError = ""
}

func (s *Server) applyArmorState(old, state armorCustomization) {
	names := make([]string, 0, len(old.Presets))
	for name := range old.Presets {
		names = append(names, name)
	}
	entries := make([]armor.Preset, 0, len(state.Presets))
	for _, p := range state.Presets {
		entries = append(entries, p)
	}
	s.armor.ApplyCustomization(names, entries, state.Bindings)
}

func (s *Server) checkEditBase(w http.ResponseWriter, r *http.Request) bool {
	if match := r.Header.Get("If-Match"); match != "" && match != `"`+exportArmorPack(s.armorCustom).StateSHA256+`"` {
		writeError(w, 412, "configuration_changed", "此页面的配置已过期，请刷新后再编辑")
		return false
	}
	return true
}

func (s *Server) handleArmorAudit(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var before int64
	if v := r.URL.Query().Get("before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 {
			writeError(w, 400, "invalid_cursor", "审计游标无效")
			return
		}
		before = n
	}
	const page = 20
	rows, err := s.store.SettingAudit(r.Context(), customizationSetting, before, page+1)
	if err != nil {
		writeError(w, 500, "audit_unavailable", "无法读取审计记录")
		return
	}
	var cursor int64
	if len(rows) > page {
		rows = rows[:page]
		cursor = rows[page-1].Seq
	}
	writeJSON(w, 200, map[string]any{"data": rows, "next_before": cursor})
}

func validRevision(rev string) bool {
	if len(rev) != 40 && len(rev) != 64 {
		return false
	}
	_, err := hex.DecodeString(rev)
	return err == nil
}

// Never treat a matching self-reported digest as proof of provenance.
func sourceStatus(p armor.Preset) string {
	if p.SourceSHA256 == "" {
		return "unknown"
	}
	if p.SourceSHA256 != armor.TextSHA256(p.Body) {
		return "modified"
	}
	if !validRevision(p.SourceRevision) || p.SourceID == "" {
		return "unverified"
	}
	for _, doc := range armor.BundledResearchFiles(p.SourceID) {
		if doc.SourceRevision == p.SourceRevision && doc.SHA256 == p.SourceSHA256 && doc.Body == p.Body && doc.License == p.License && doc.LicenseText == p.LicenseText {
			return "matched"
		}
	}
	return "unverified"
}

type armorFieldChange struct {
	Name   string `json:"name"`
	Field  string `json:"field"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// Show values for non-text fields. Freeform text and license text are only
// compared by digest, including for historical snapshots.
func armorFieldChanges(a, b armorPack, bindings armorChangeSet) []armorFieldChange {
	out := []armorFieldChange{}

	for _, names := range [][]string{bindings.Added, bindings.Updated, bindings.Removed} {
		for _, k := range names {
			out = append(out, armorFieldChange{k, "binding", a.Bindings[k], b.Bindings[k]})
		}
	}
	old := map[string]armorPackPreset{}
	for _, p := range a.Presets {
		old[p.Name] = p
	}
	for _, p := range b.Presets {
		prev, ok := old[p.Name]
		if !ok {
			continue
		}
		left, right := reflect.ValueOf(prev), reflect.ValueOf(p)
		for i := 0; i < left.NumField(); i++ {
			field := left.Type().Field(i).Name
			if field == "Body" || reflect.DeepEqual(left.Field(i).Interface(), right.Field(i).Interface()) {
				continue
			}
			if field == "ModelPrefixes" && left.Field(i).Len() == 0 && right.Field(i).Len() == 0 {
				continue
			}
			format := func(v reflect.Value) string {
				switch field {
				case "BodySHA256", "SourceSHA256", "SourceRevision", "Family", "Priority", "Auto", "ModelPrefixes", "Overlay":
					if v.Kind() == reflect.String {
						return v.String()
					}
					data, _ := json.Marshal(v.Interface())
					return string(data)
				default:
					if v.IsZero() {
						return ""
					}
					return armor.TextSHA256(v.String())
				}
			}
			out = append(out, armorFieldChange{p.Name, field, format(left.Field(i)), format(right.Field(i))})
		}
	}
	return out
}
