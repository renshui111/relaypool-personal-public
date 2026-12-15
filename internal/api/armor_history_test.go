package api

import (
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/relaypool/relaypool/internal/store"
)

const historyPath = "/admin/armor/pack/history"

func restoreRevision(t *testing.T, s *Server, revision, base, target string) *httptest.ResponseRecorder {
	t.Helper()
	req := authRequest(t, "PUT", historyPath+"/"+revision+"/restore", "")
	if base != "" {
		req.Header.Set("If-Match", `"`+base+`"`)
	}
	if target != "" {
		req.Header.Set("X-Expected-State-SHA256", target)
	}
	r := httptest.NewRecorder()
	s.Handler().ServeHTTP(r, req)
	return r
}

func TestArmorHistoryPreviewRestoreUndoAndRestart(t *testing.T) {
	s := newTestServerNoAdapter(t)
	empty := exportedPack(t, s)
	if r := callComplete(t, s, "PUT", "/admin/armor/note", `{"body":"private-fixture"}`); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	first := exportedPack(t, s)
	if r := callComplete(t, s, "PUT", "/admin/armor/bindings", `{"model":"demo","preset":"note"}`); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	second := exportedPack(t, s)
	s.Close()
	s = New(Options{Config: testConfig(t), Store: s.store, APIKey: "rp_test"})
	defer s.Close()
	list := callComplete(t, s, "GET", historyPath, "")
	var history struct {
		Data []store.SettingRevision `json:"data"`
	}
	if list.Code != 200 || list.Header().Get("Cache-Control") != "no-store" || strings.Contains(list.Body.String(), "private-fixture") || json.Unmarshal(list.Body.Bytes(), &history) != nil || len(history.Data) != 2 || history.Data[0].Action != "binding" {
		t.Fatal(list.Body.String())
	}
	preview := callComplete(t, s, "POST", historyPath+"/2/preview", "")
	if preview.Code != 200 || strings.Contains(preview.Body.String(), "private-fixture") || !strings.Contains(preview.Body.String(), `"removed":["demo"]`) || !strings.Contains(preview.Body.String(), first.StateSHA256) {
		t.Fatal(preview.Body.String())
	}
	for _, tc := range []struct {
		base, target string
		code         int
	}{
		{"", first.StateSHA256, 428}, {second.StateSHA256, "", 428}, {empty.StateSHA256, first.StateSHA256, 412}, {second.StateSHA256, empty.StateSHA256, 412},
	} {
		if r := restoreRevision(t, s, "2", tc.base, tc.target); r.Code != tc.code {
			t.Fatal(r.Code, r.Body.String())
		}
	}
	if exportedPack(t, s).StateSHA256 != second.StateSHA256 {
		t.Fatal("preview or rejection changed config")
	}
	if r := restoreRevision(t, s, "2", second.StateSHA256, first.StateSHA256); r.Code != 200 || strings.Contains(r.Body.String(), "private-fixture") || exportedPack(t, s).StateSHA256 != first.StateSHA256 {
		t.Fatal(r.Body.String())
	}
	if r := restoreRevision(t, s, "3", first.StateSHA256, second.StateSHA256); r.Code != 200 || exportedPack(t, s).StateSHA256 != second.StateSHA256 {
		t.Fatal("undo failed", r.Body.String())
	}
	if r := restoreRevision(t, s, "1", second.StateSHA256, empty.StateSHA256); r.Code != 200 || exportedPack(t, s).StateSHA256 != empty.StateSHA256 {
		t.Fatal("empty snapshot failed", r.Body.String())
	}
	if _, err := s.armor.Lookup("note"); err == nil || testKeyArmor(t, s) {
		t.Fatal("runtime inconsistent")
	}
}

func TestArmorHistoryRejectsUnknownAndUntrustedInput(t *testing.T) {
	s := newTestServerNoAdapter(t)
	for _, tc := range []struct {
		path, body string
		code       int
	}{
		{"/1/preview", "", 404}, {"/0/preview", "", 400}, {"/x/preview", "", 400}, {"/1/preview", "{}", 400}, {"/1/preview?mode=merge", "", 400},
	} {
		if r := callComplete(t, s, "POST", historyPath+tc.path, tc.body); r.Code != tc.code {
			t.Fatal(r.Code, r.Body.String())
		}
	}
	p := exportedPack(t, s)
	p.Bindings["demo"] = "off"
	if r := submitArmorPack(t, s, "POST", "replace", "", p); r.Code != 400 {
		t.Fatal("accepted modified export")
	}
	if r := callComplete(t, s, "POST", "/admin/armor/pack/preview?mode=replace", `{"format":"relaypool.armor-pack","version":1}`); r.Code != 400 {
		t.Fatal("accepted accidental empty replacement")
	}
}

func TestArmorHistoryDiffAndNoOp(t *testing.T) {
	s := newTestServerNoAdapter(t)
	p := testArmorPack()
	if r := submitArmorPack(t, s, "PUT", "merge", exportedPack(t, s).StateSHA256, p); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	current := exportedPack(t, s)
	if r := submitArmorPack(t, s, "PUT", "replace", current.StateSHA256, current); r.Code != 200 || !strings.Contains(r.Body.String(), `"unchanged":true`) {
		t.Fatal(r.Body.String())
	}
	p.Presets[0].Description = "metadata only"
	p.Presets[1].Name = "another"
	preview := submitArmorPack(t, s, "POST", "replace", "", p)
	if preview.Code != 200 || !strings.Contains(preview.Body.String(), `"added":["another"],"updated":["owned-gpt"],"removed":["owned-gpt-version"]`) {
		t.Fatal(preview.Body.String())
	}
	if entries, err := s.store.SettingHistory(t.Context(), customizationSetting); err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
}

func TestArmorHistoryOtherInstanceDoesNotOverwrite(t *testing.T) {
	s := newTestServerNoAdapter(t)
	if err := s.store.SetSetting(t.Context(), customizationSetting, `{"presets":{},"bindings":{"new":"off"}}`); err != nil {
		t.Fatal(err)
	}
	if r := callComplete(t, s, "PUT", "/admin/armor/note", `{"body":"test"}`); r.Code != 412 {
		t.Fatal(r.Code, r.Body.String())
	}
	if _, err := s.armor.Lookup("note"); err == nil {
		t.Fatal("stale write was applied")
	}
	if raw, _ := s.store.GetSetting(t.Context(), customizationSetting); !strings.Contains(raw, `"new":"off"`) {
		t.Fatal("overwrote another instance")
	}
}

func TestArmorHistoryDeleteAndRestore(t *testing.T) {
	s := newTestServerNoAdapter(t)
	for _, body := range []string{`{"body":"original"}`, `{"body":"changed"}`} {
		if r := callComplete(t, s, "PUT", "/admin/armor/note", body); r.Code != 200 {
			t.Fatal(r.Body.String())
		}
	}
	beforeDelete := exportedPack(t, s)
	if r := callComplete(t, s, "DELETE", "/admin/armor/note", ""); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	empty := exportedPack(t, s)
	if r := restoreRevision(t, s, "3", empty.StateSHA256, beforeDelete.StateSHA256); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	if p, err := s.armor.Lookup("note"); err != nil || p.Body != "changed" {
		t.Fatal("wrong revision after delete")
	}
	history, err := s.store.SettingHistory(t.Context(), customizationSetting)
	if err != nil || len(history) != 4 || history[0].Action != "restore" || history[1].Action != "delete" {
		t.Fatal(history, err)
	}
}

func TestArmorHistoryStaleInstanceCannotReportSuccess(t *testing.T) {
	s := newTestServerNoAdapter(t)
	initial := exportedPack(t, s)
	other := New(Options{Config: testConfig(t), Store: s.store, APIKey: "rp_test"})
	defer other.Close()
	if r := callComplete(t, other, "PUT", "/admin/armor/note", `{"body":"other-instance"}`); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	current := exportedPack(t, other)
	for name, r := range map[string]*httptest.ResponseRecorder{
		"export":          callComplete(t, s, "GET", "/admin/armor/pack", ""),
		"preview":         submitArmorPack(t, s, "POST", "replace", "", initial),
		"noop import":     submitArmorPack(t, s, "PUT", "replace", initial.StateSHA256, initial),
		"preview restore": callComplete(t, s, "POST", historyPath+"/1/preview", ""),
		"noop restore":    restoreRevision(t, s, "1", initial.StateSHA256, initial.StateSHA256),
	} {
		if r.Code != 412 || !strings.Contains(r.Body.String(), `"configuration_changed"`) || r.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: expected non-cacheable conflict, got %d", name, r.Code)
		}
	}
	if exportedPack(t, other).StateSHA256 != current.StateSHA256 {
		t.Fatal("overwrote other instance")
	}
	if history, err := s.store.SettingHistory(t.Context(), customizationSetting); err != nil || len(history) != 1 {
		t.Fatal(history, err)
	}
}

func TestArmorHistoryCorruptionAfterPreview(t *testing.T) {
	s := newTestServerNoAdapter(t)
	initial := exportedPack(t, s)
	if r := callComplete(t, s, "PUT", "/admin/armor/note", `{"body":"current"}`); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	current := exportedPack(t, s)
	if r := callComplete(t, s, "POST", historyPath+"/1/preview", ""); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	db, err := sql.Open("sqlite", s.store.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE setting_history SET snapshot='damaged-fixture' WHERE seq=1`); err != nil {
		t.Fatal(err)
	}
	r := restoreRevision(t, s, "1", current.StateSHA256, initial.StateSHA256)
	if r.Code != 409 || !strings.Contains(r.Body.String(), `"invalid_snapshot"`) || strings.Contains(r.Body.String(), "damaged-fixture") {
		t.Fatal(r.Code, r.Body.String())
	}
	if exportedPack(t, s).StateSHA256 != current.StateSHA256 {
		t.Fatal("corrupted restore changed config")
	}
	if history, err := s.store.SettingHistory(t.Context(), customizationSetting); err != nil || len(history) != 1 {
		t.Fatal(history, err)
	}
}

func TestArmorHistoryReadFailureDoesNotExportCachedData(t *testing.T) {
	s := newTestServerNoAdapter(t)
	if r := callComplete(t, s, "PUT", "/admin/armor/note", `{"body":"private-fixture"}`); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	s.store.Close()
	// Invoke the handler directly; HTTP authentication would also need the closed DB.
	r := httptest.NewRecorder()
	s.handleExportArmorPack(r, authRequest(t, "GET", "/admin/armor/pack", ""))
	if r.Code != 500 || !strings.Contains(r.Body.String(), `"configuration_unavailable"`) || strings.Contains(r.Body.String(), "private-fixture") || r.Header().Get("ETag") != "" {
		t.Fatal(r.Code, r.Body.String())
	}
}
