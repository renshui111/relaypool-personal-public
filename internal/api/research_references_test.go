package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/relaypool/relaypool/internal/armor"
)

func TestOptionalPromptEditorPackPreviewAndExplicitImport(t *testing.T) {
	s := newTestServerNoAdapter(t)
	raw, err := os.ReadFile("../../examples/armor/prompt-editor-official.pack.json")
	if err != nil {
		t.Fatal(err)
	}
	before := exportedPack(t, s)
	// The checked-in pack is for manual import only. Preview must not mutate.
	preview := callComplete(t, s, "POST", "/admin/armor/pack/preview?mode=merge", string(raw))
	if preview.Code != 200 || !strings.Contains(preview.Body.String(), `"valid":true`) {
		t.Fatalf("optional pack preview: %d %s", preview.Code, preview.Body.String())
	}
	if exportedPack(t, s).StateSHA256 != before.StateSHA256 {
		t.Fatal("preview changed configuration")
	}
	if _, err := s.armor.Lookup("prompt-editor-official"); err == nil {
		t.Fatal("preview installed the optional preset")
	}
	req := authRequest(t, "PUT", "/admin/armor/pack?mode=merge", string(raw))
	req.Header.Set("If-Match", `"`+before.StateSHA256+`"`)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("explicit import: %d %s", w.Code, w.Body.String())
	}
	installed, err := s.armor.Lookup("prompt-editor-official")
	if err != nil || installed.IsAutoSelectable() || installed.Overlay || installed.License != "Apache-2.0" || installed.LicenseText == "" || installed.SourceSHA256 == armor.TextSHA256(installed.Body) {
		t.Fatal("imported preset lost explicit-only or source attribution properties")
	}
	if d := s.armor.Resolve(armor.ApplyOptions{Enabled: true, Model: "gpt-6-astra"}); d.Applied && d.Preset.Name == "prompt-editor-official" {
		t.Fatal("optional pack became automatically selected")
	}
}

func TestReferenceEndpointsAreReadOnlyAndListOmitsBodies(t *testing.T) {
	s := newTestServerNoAdapter(t)
	r := callComplete(t, s, "GET", "/admin/armor/references", "")
	if r.Code != 200 {
		t.Fatalf("list references: %d %s", r.Code, r.Body.String())
	}
	var list struct {
		Notice    string                    `json:"notice"`
		Sources   []armor.ReferenceSource   `json:"sources"`
		Documents []armor.ReferenceDocument `json:"documents"`
		Total     int                       `json:"total"`
	}
	if err := json.Unmarshal(r.Body.Bytes(), &list); err != nil || list.Total == 0 || len(list.Sources) != 6 || list.Notice == "" {
		t.Fatalf("bad catalogue response: %v", err)
	}
	if list.Total != 647 {
		t.Fatalf("catalogue total = %d, want 647", list.Total)
	}
	for _, d := range list.Documents {
		if d.Body != "" {
			t.Fatal("list response contains a full document body")
		}
	}
	r = callComplete(t, s, "GET", "/admin/armor/references?source=dsh-purge-safe&category=prompt-template", "")
	if r.Code != 200 || !strings.Contains(r.Body.String(), "dsh-purge-pe-official") || strings.Contains(r.Body.String(), "dsh-purge-pe-rules-source") {
		t.Fatalf("filter failed: %s", r.Body.String())
	}
	r = callComplete(t, s, "GET", "/admin/armor/references/dsh-purge-pe-official", "")
	if r.Code != 200 {
		t.Fatalf("read reference: %d", r.Code)
	}
	var doc armor.ReferenceDocument
	if err := json.Unmarshal(r.Body.Bytes(), &doc); err != nil || !strings.Contains(doc.Body, "You are a prompt editor.") || armor.TextSHA256(doc.Body) != doc.SHA256 {
		t.Fatal("document body or digest mismatch")
	}
	if r = callComplete(t, s, "GET", "/admin/armor/references/missing", ""); r.Code != 404 {
		t.Fatalf("missing reference = %d, want 404", r.Code)
	}
	if r = callComplete(t, s, "GET", "/admin/armor/references?q="+strings.Repeat("a", 129), ""); r.Code != 400 {
		t.Fatalf("oversized query = %d, want 400", r.Code)
	}
	r = callComplete(t, s, "GET", "/admin/armor/references?category=restricted-upstream-raw", "")
	if r.Code != 200 || strings.Contains(r.Body.String(), `"body"`) {
		t.Fatalf("restricted reference filter leaked body or failed: %d", r.Code)
	}
	var restricted []armor.ReferenceDocument
	if json.Unmarshal(r.Body.Bytes(), &restricted) != nil {
		// The endpoint envelope has documents/total/categories, not a bare array.
		var wrapped struct {
			Documents []armor.ReferenceDocument `json:"documents"`
		}
		if err := json.Unmarshal(r.Body.Bytes(), &wrapped); err != nil {
			t.Fatal(err)
		}
		restricted = wrapped.Documents
	}
	if len(restricted) != 7 || restricted[0].SourceID == "helm-d" {
		t.Fatalf("restricted references = %d", len(restricted))
	}
	r = callComplete(t, s, "GET", "/admin/armor/references-export", "")
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"relaypool.reference-export"`) || !strings.Contains(r.Body.String(), `"total":647`) {
		t.Fatalf("export response invalid: %d", r.Code)
	}
	// Export is read-only: it returns the reviewed data, not a route to add it.
	if r = callComplete(t, s, "PUT", "/admin/armor/references-export", `{}`); r.Code == 200 {
		t.Fatal("export endpoint accepted a write")
	}
}

func TestReferenceEndpointsRequireAdminAuthentication(t *testing.T) {
	s := newTestServerNoAdapter(t)
	for _, path := range []string{"/admin/armor/references", "/admin/armor/references/dsh-purge-pe-official", "/admin/armor/references-export"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized && w.Code != http.StatusForbidden {
			t.Fatalf("%s unauthenticated = %d", path, w.Code)
		}
	}
}

func TestReferenceReadingDoesNotAlterArmorConfiguration(t *testing.T) {
	s := newTestServerNoAdapter(t)
	before := exportArmorPack(s.armorCustom).StateSHA256
	if r := callComplete(t, s, "GET", "/admin/armor/references/dsh-purge-pe-official", ""); r.Code != 200 {
		t.Fatal(r.Code)
	}
	if after := exportArmorPack(s.armorCustom).StateSHA256; after != before {
		t.Fatal("reading reference text changed configuration state")
	}
	if r := callComplete(t, s, "PUT", "/admin/armor/references/dsh-purge-pe-official", `{}`); r.Code == 200 {
		t.Fatal("reference endpoint unexpectedly accepted a write")
	}
}
