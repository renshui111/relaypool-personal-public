package api

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/relaypool/relaypool/internal/armor"
)

// handleReferenceCatalog serves only the reviewed offline reference set. It
// never fetches upstream repositories and never registers a preset; reading a
// document cannot change routing, bindings or API-key permissions.
func (s *Server) handleReferenceCatalog(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(query) > 128 || !utf8.ValidString(query) {
		writeError(w, 400, "invalid_query", "搜索词不能超过 128 字节")
		return
	}
	documents := armor.ReferenceDocuments(r.URL.Query().Get("source"), r.URL.Query().Get("category"), query)
	writeJSON(w, 200, map[string]any{
		"notice":     armor.ReferenceNotice(),
		"sources":    armor.ReferenceSources(),
		"documents":  documents,
		"total":      len(documents),
		"categories": armor.ReferenceCategories(),
	})
}

func (s *Server) handleReferenceExport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	catalog := armor.ReferenceExport()
	writeJSON(w, 200, map[string]any{
		"format": "relaypool.reference-export", "version": 1,
		"notice": armor.ReferenceNotice(), "sources": catalog.Sources, "documents": catalog.Documents,
		"total": len(catalog.Documents),
	})
}

func (s *Server) handleReferenceDocument(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	doc, ok := armor.ReferenceByID(r.PathValue("id"))
	if !ok {
		writeError(w, 404, "not_found", "参考文档不存在")
		return
	}
	writeJSON(w, 200, doc)
}
