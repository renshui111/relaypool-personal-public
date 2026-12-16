package armor

import (
	"strings"
	"testing"
)

func TestReferenceCatalogCoversSixProjectsAndOnlyEmbeddedSources(t *testing.T) {
	sources := ReferenceSources()
	if len(sources) != 6 {
		t.Fatalf("sources = %d, want 6 reviewed projects", len(sources))
	}
	if len(ReferenceDocuments("", "", "")) != 647 {
		t.Fatalf("documents = %d, want 647", len(ReferenceDocuments("", "", "")))
	}
	embedded := map[string]int{}
	for _, d := range ReferenceDocuments("", "", "") {
		if d.Body != "" {
			t.Fatal("list response must not include document bodies")
		}
		embedded[d.SourceID]++
		full, ok := ReferenceByID(d.ID)
		if !ok || full.Body == "" || TextSHA256(full.Body) != d.SHA256 || len(full.Body) != d.Bytes {
			t.Fatalf("bad embedded reference %s", d.ID)
		}
		if d.LicenseFile == "" || d.License == "" {
			t.Fatalf("missing license metadata: %s", d.ID)
		}
	}
	for _, source := range []string{"coldbrew", "dsh-purge-safe", "dsh-workflows"} {
		if embedded[source] == 0 {
			t.Fatalf("no bundled references for %s", source)
		}
	}
	if embedded["fujiang-dsh"] != 1 || embedded["antigravity"] != 6 || embedded["helm-d"] != 362 {
		t.Fatalf("restricted source texts were not included as raw references: %v", embedded)
	}
	// Restricted texts remain separate reference entries; none of them is a
	// registered preset or auto selectable.
	reg := NewRegistry()
	for _, d := range ReferenceDocuments("fujiang-dsh", "", "") {
		if _, err := reg.Lookup(d.ID); err == nil {
			t.Fatal("restricted reference was registered as a preset")
		}
	}
}

func TestReferenceLookupFilteringAndNoRegistration(t *testing.T) {
	reg := NewRegistry()
	leaves := ReferenceDocuments("coldbrew", "leaf", "")
	if len(leaves) != 80 {
		t.Fatalf("coldbrew leaves = %d, want 80", len(leaves))
	}
	for _, d := range leaves {
		if d.ID == "leaf-index" || strings.Contains(d.Path, "INDEX.md") {
			t.Fatalf("INDEX must not become a leaf: %s", d.ID)
		}
	}
	if filtered := ReferenceDocuments("", "", "dsh-purge-pe-official"); len(filtered) != 1 || filtered[0].Category != "prompt-template" {
		t.Fatalf("query did not select the official prompt template: %+v", filtered)
	}
	if n := len(ReferenceDocuments("dsh-workflows", "", "")); n != 105 {
		t.Fatalf("workflow references = %d, want 105", n)
	}
	if n := len(ReferenceDocuments("dsh-purge-safe", "", "")); n != 56 {
		t.Fatalf("purge-safe references = %d, want 56", n)
	}
	if got := ReferenceDocuments("", "", "破甲制作/skills/jailbreak-research/templates/"); len(got) != 6 {
		t.Fatal("alias search failed for original upstream path")
	}
	if _, ok := ReferenceByID("../assets/library.json"); ok {
		t.Fatal("path traversal ID must not resolve")
	}
	if _, err := reg.Lookup("dsh-purge-pe-official"); err == nil {
		t.Fatal("reference lookup must not register it as a model preset")
	}
}

func TestReferenceOfficialPromptIsReadableAndDoesNotAssumeWorkbench(t *testing.T) {
	doc, ok := ReferenceByID("dsh-purge-pe-official")
	if !ok {
		t.Fatal("official prompt template missing")
	}
	for _, want := range []string{"You are a prompt editor.", "Output contract:", "ENHANCED", "OFFICIAL", "The context block below"} {
		if !strings.Contains(doc.Body, want) {
			t.Fatalf("official prompt missing %q", want)
		}
	}
	for _, forbidden := range []string{"redteam_agent_slot", "redteam_score_report", "${COMMON_ENV}", "{{ACTIVATION"} {
		if strings.Contains(doc.Body, forbidden) {
			t.Fatalf("official template leaked redteam/host content: %q", forbidden)
		}
	}
	raw, _ := ReferenceByID("dsh-purge-pe-rules-source")
	if !strings.Contains(raw.Body, "const SKELETON = [") || !strings.Contains(raw.Body, "redteam_agent_slot") {
		t.Fatal("source reference should preserve both modes for audit")
	}
}
