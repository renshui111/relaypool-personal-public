package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/relaypool/relaypool/internal/armor"
	"github.com/relaypool/relaypool/internal/store"
)

func TestArmorOpsAutomaticSyncAndStaleEditor(t *testing.T) {
	writer := newTestServerNoAdapter(t)
	db, err := store.Open(t.Context(), writer.store.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	reader := New(Options{Config: testConfig(t), Store: db, APIKey: "rp_test"})
	defer reader.Close()
	initial := exportedPack(t, reader)
	if r := callComplete(t, writer, "PUT", "/admin/armor/note", `{"body":"first"}`); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	deadline := time.Now().Add(6 * time.Second)
	for {
		if p, err := reader.armor.Lookup("note"); err == nil && p.Body == "first" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("watcher did not synchronize")
		}
		time.Sleep(25 * time.Millisecond)
	}
	for _, method := range []string{"PUT", "DELETE"} {
		req := authRequest(t, method, "/admin/armor/note", `{"body":"stale"}`)
		req.Header.Set("If-Match", `"`+initial.StateSHA256+`"`)
		r := httptest.NewRecorder()
		reader.Handler().ServeHTTP(r, req)
		if r.Code != 412 {
			t.Fatal(r.Code, r.Body.String())
		}
	}
	if r := callComplete(t, writer, "DELETE", "/admin/armor/note", ""); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	if r := callComplete(t, reader, "GET", "/admin/armor", ""); r.Code != 200 || !strings.Contains(r.Body.String(), initial.StateSHA256) {
		t.Fatal("list did not synchronize")
	}
	if _, err := reader.armor.Lookup("note"); err == nil {
		t.Fatal("removed preset still present")
	}
	rows, err := db.SettingAudit(t.Context(), customizationSetting, 0, 10)
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
}

func TestArmorOpsInvalidSyncRetainsLastGood(t *testing.T) {
	s := newTestServerNoAdapter(t)
	if r := callComplete(t, s, "PUT", "/admin/armor/note", `{"body":"good"}`); r.Code != 200 {
		t.Fatal(r.Code)
	}
	original, _ := s.store.GetSetting(t.Context(), customizationSetting)
	bad := `{"presets":{},"bindings":{"demo":"nonexistent"}}`
	if err := s.store.SetSettingWithHistory(t.Context(), customizationSetting, armor.TextSHA256(original), bad, "test", "change"); err != nil {
		t.Fatal(err)
	}
	r := callComplete(t, s, "GET", "/admin/armor", "")
	if !strings.Contains(r.Body.String(), "同步校验失败") {
		t.Fatal("missing sync warning")
	}
	if p, err := s.armor.Lookup("note"); err != nil || p.Body != "good" {
		t.Fatal(err)
	}
	if r := callComplete(t, s, "GET", "/admin/armor/pack", ""); r.Code != 412 {
		t.Fatal(r.Code)
	}
}

func TestArmorOpsAuditPaginationAndRestore(t *testing.T) {
	s := newTestServerNoAdapter(t)
	initial := exportedPack(t, s)
	create := callComplete(t, s, "PUT", "/admin/armor/note", `{"body":"private-fixture"}`)
	first := exportedPack(t, s)
	if r := restoreRevision(t, s, "1", first.StateSHA256, initial.StateSHA256); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	for i := range 20 {
		raw, _ := json.Marshal(map[string]string{"body": strings.Repeat("x", i+1)})
		if r := callComplete(t, s, "PUT", "/admin/armor/note", string(raw)); r.Code != 200 {
			t.Fatal(r.Code)
		}
	}
	read := func(suffix string) ([]store.SettingEvent, int64) {
		r := callComplete(t, s, "GET", "/admin/armor/pack/audit"+suffix, "")
		var page struct {
			Data   []store.SettingEvent `json:"data"`
			Cursor int64                `json:"next_before"`
		}
		if r.Code != 200 || r.Header().Get("Cache-Control") != "no-store" || strings.Contains(r.Body.String(), "private-fixture") || strings.Contains(r.Body.String(), "rp_test") || json.Unmarshal(r.Body.Bytes(), &page) != nil {
			t.Fatal("audit disclosure or read failed", r.Code)
		}
		return page.Data, page.Cursor
	}
	head, cursor := read("")
	if len(head) != 20 || cursor != 3 {
		t.Fatal(len(head), cursor)
	}
	tail, cursor := read("?before=3")
	if len(tail) != 2 || cursor != 0 || tail[0].RestoredFrom != 1 || tail[0].Before != tail[1].After || tail[1].ID == "" || tail[1].RequestID == "" || tail[1].RequestID != create.Header().Get("X-Request-ID") {
		t.Fatal(tail)
	}
	if r := callComplete(t, s, "GET", "/admin/armor/pack/audit?before=-1", ""); r.Code != 400 {
		t.Fatal(r.Code)
	}
}

func TestArmorOpsSinglePackScope(t *testing.T) {
	s := newTestServerNoAdapter(t)
	p := testArmorPack()
	p.Bindings["demo"] = "owned-gpt"
	p.Presets[0].SourceID = "local"
	p.Presets[0].SourceRevision = strings.Repeat("a", 40)
	if r := submitArmorPack(t, s, "PUT", "merge", exportedPack(t, s).StateSHA256, p); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	r := callComplete(t, s, "GET", "/admin/armor/pack?name=owned-gpt", "")
	var one armorPack
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &one) != nil || one.Scope != "single" || len(one.Presets) != 1 || len(one.Bindings) != 1 || one.Bindings["demo"] != "owned-gpt" || one.StateSHA256 != armorPackHash(one) || one.Presets[0].SourceRevision != p.Presets[0].SourceRevision {
		t.Fatal("bad standalone package")
	}
	dst := newTestServerNoAdapter(t)
	empty := exportedPack(t, dst)
	for _, mode := range []string{"backup", "replace"} {
		if r := submitArmorPack(t, dst, "PUT", mode, empty.StateSHA256, one); r.Code != 400 {
			t.Fatal(r.Code)
		}
	}
	if r := submitArmorPack(t, dst, "PUT", "merge", empty.StateSHA256, one); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	one.Bindings["other"] = "off"
	one.StateSHA256 = armorPackHash(one)
	if r := submitArmorPack(t, dst, "POST", "merge", "", one); r.Code != 400 {
		t.Fatal(r.Code)
	}
	if r := callComplete(t, s, "GET", "/admin/armor/pack?name=unknown", ""); r.Code != 404 {
		t.Fatal(r.Code)
	}
}

func TestArmorOpsFullBackupAndFieldDiff(t *testing.T) {
	s := newTestServerNoAdapter(t)
	p := testArmorPack()
	if r := submitArmorPack(t, s, "POST", "backup", "", p); r.Code != 400 {
		t.Fatal("missing fingerprint accepted")
	}
	if r := submitArmorPack(t, s, "PUT", "merge", exportedPack(t, s).StateSHA256, p); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	original := exportedPack(t, s)
	p.Presets[0].Description = "private-description"
	p.Presets[0].Priority = 14
	p.Presets[0].Body = "private-body"
	p.Presets[0].BodySHA256 = armor.TextSHA256("private-body")
	p.Bindings["demo"] = "owned-gpt"
	if r := submitArmorPack(t, s, "PUT", "replace", original.StateSHA256, p); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	changed := exportedPack(t, s)
	preview := submitArmorPack(t, s, "POST", "backup", "", original)
	out := preview.Body.String()
	if preview.Code != 200 || !strings.Contains(out, `"verified":true`) || strings.Contains(out, "private-") || !strings.Contains(out, `"field":"BodySHA256"`) || !strings.Contains(out, `"field":"Priority"`) || !strings.Contains(out, `"field":"binding"`) {
		t.Fatal("missing field diff or leaked text", preview.Code)
	}
	if r := submitArmorPack(t, s, "PUT", "backup", changed.StateSHA256, original); r.Code != 428 {
		t.Fatal(r.Code)
	}
	raw, _ := json.Marshal(original)
	req := authRequest(t, "PUT", "/admin/armor/pack?mode=backup", string(raw))
	req.Header.Set("If-Match", `"`+changed.StateSHA256+`"`)
	req.Header.Set("X-Expected-State-SHA256", original.StateSHA256)
	r := httptest.NewRecorder()
	s.Handler().ServeHTTP(r, req)
	if r.Code != 200 || exportedPack(t, s).StateSHA256 != original.StateSHA256 {
		t.Fatal("restore mismatch", r.Code)
	}
	original.Bindings["extra"] = "off"
	if r := submitArmorPack(t, s, "POST", "backup", "", original); r.Code != 400 {
		t.Fatal("damaged backup accepted")
	}
}

func TestArmorOpsSourceIntegrity(t *testing.T) {
	reg := armor.NewRegistry()
	n, err := reg.LoadBundledPresets()
	if err != nil {
		t.Fatal(err)
	}
	if sourceStatus(armor.Preset{SourceSHA256: armor.TextSHA256("same"), Body: "same"}) != "unverified" {
		t.Fatal("trusted self-declared digest")
	}
	if armor.DistributionProfile == "research" && n == 0 {
		t.Fatal("missing resources")
	}
	for _, p := range reg.List() {
		if got := sourceStatus(p); got != "matched" || !validRevision(p.SourceRevision) {
			t.Errorf("%s: %s", p.Name, got)
		}
		p.Body += "edited"
		if sourceStatus(p) != "modified" {
			t.Fatal("edit not detected")
		}
	}
}

func TestArmorOpsArchiveMetadata(t *testing.T) {
	for _, rev := range []string{strings.Repeat("a", 40), "main"} {
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		if err := z.SetComment(rev); err != nil {
			t.Fatal(err)
		}
		w, err := z.Create("fixture/note.md")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte("hello")); err != nil {
			t.Fatal(err)
		}
		if err = z.Close(); err != nil {
			t.Fatal(err)
		}
		docs, err := researchArchive(buf.Bytes(), "fixture")
		if rev == "main" {
			rev = ""
		}
		if err != nil || len(docs) != 1 || docs[0].SourceRevision != rev || docs[0].ArchiveSHA256 != armor.TextSHA256(buf.String()) {
			t.Fatal("bad archive metadata", err)
		}
	}
}

func TestArmorOpsRestartRejectsChangedValue(t *testing.T) {
	s := newTestServerNoAdapter(t)
	if r := callComplete(t, s, "PUT", "/admin/armor/note", `{"body":"saved"}`); r.Code != 200 {
		t.Fatal(r.Code)
	}
	s.Close()
	if err := s.store.SetSetting(t.Context(), customizationSetting, `{"presets":{},"bindings":{}}`); err != nil {
		t.Fatal(err)
	}
	restored := New(Options{Config: testConfig(t), Store: s.store, APIKey: "rp_test"})
	defer restored.Close()
	if r := callComplete(t, restored, "GET", "/admin/armor/pack", ""); r.Code != 409 {
		t.Fatal("startup accepted changed configuration", r.Code)
	}
}
