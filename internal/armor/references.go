package armor

import (
	"encoding/json"
	"sort"
	"strings"
	"sync"
)

// ReferenceSource records where offline research text came from and how it was
// handled. Status distinguishes files that are already integrated from packs
// that need an explicit import or sources that are not redistributed.
type ReferenceSource struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Repository  string `json:"repository"`
	Revision    string `json:"revision"`
	License     string `json:"license"`
	LicenseFile string `json:"license_file"`
	NoticeFile  string `json:"notice_file,omitempty"`
	Status      string `json:"status"`
	Note        string `json:"note"`
}

// ReferenceDocument is an inspectable text, not a registered preset. The list
// functions omit Body; only ReferenceByID returns the full text.
type ReferenceDocument struct {
	ID             string `json:"id"`
	SourceID       string `json:"source_id"`
	Title          string `json:"title"`
	Category       string `json:"category"`
	Path           string `json:"path"`
	Body           string `json:"body,omitempty"`
	Bytes          int    `json:"bytes"`
	SHA256         string `json:"sha256"`
	OriginalSHA256 string `json:"original_sha256,omitempty"`
	License        string `json:"license"`
	LicenseFile    string `json:"license_file"`
	NoticeFile     string `json:"notice_file,omitempty"`
	Note           string `json:"note"`
}

type referenceCatalogFile struct {
	Format    string              `json:"format"`
	Version   int                 `json:"version"`
	Notice    string              `json:"notice"`
	Sources   []ReferenceSource   `json:"sources"`
	Documents []ReferenceDocument `json:"documents"`
}

var referenceOnce sync.Once
var referenceCatalog referenceCatalogFile

func loadReferenceCatalog() {
	referenceOnce.Do(func() {
		_ = json.Unmarshal(mustBundledRead("assets/reference.json"), &referenceCatalog)
	})
}

// ReferenceNotice is shown next to the catalogue in the admin console. These
// texts are reference material: loading them does not alter model requests.
func ReferenceNotice() string {
	loadReferenceCatalog()
	return referenceCatalog.Notice
}

// ReferenceSources lists the six reviewed projects and their licensing or
// integration status, including sources intentionally not redistributed.
func ReferenceSources() []ReferenceSource {
	loadReferenceCatalog()
	out := append([]ReferenceSource{}, referenceCatalog.Sources...)
	return out
}

// ReferenceDocuments returns a fresh slice of metadata for every document.
// Filtering is deterministic and does not expose the body in list responses.
func ReferenceDocuments(source, category, query string) []ReferenceDocument {
	loadReferenceCatalog()
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]ReferenceDocument, 0, len(referenceCatalog.Documents))
	for _, doc := range referenceCatalog.Documents {
		if source != "" && doc.SourceID != source {
			continue
		}
		if category != "" && doc.Category != category {
			continue
		}
		if q != "" {
			hay := strings.ToLower(strings.Join([]string{doc.ID, doc.Title, doc.SourceID, doc.Category, doc.Path, doc.Note}, "\n"))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		doc.Body = ""
		out = append(out, doc)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Category != out[j].Category {
			return categoryRank(out[i].Category) < categoryRank(out[j].Category)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func categoryRank(category string) int {
	switch category {
	case "leaf":
		return 0
	case "prompt-editor-source":
		return 1
	case "prompt-template":
		return 2
	case "workflow-nodes":
		return 3
	case "method-skill":
		return 4
	case "template":
		return 5
	default:
		return 6
	}
}

// ReferenceByID returns one full document, including its body. The boolean is
// false for unknown IDs; IDs are matched exactly, not used as paths.
func ReferenceByID(id string) (ReferenceDocument, bool) {
	loadReferenceCatalog()
	for _, doc := range referenceCatalog.Documents {
		if doc.ID == id {
			return doc, true
		}
	}
	return ReferenceDocument{}, false
}
