package api

import (
	"net/http"

	"github.com/bowen/peeling-machine/internal/i18n"
)

// Language endpoints (see docs/api.md "Languages" and docs/i18n.md): the
// languages the GUI can offer, built-in and from the --locales folder, and
// one language's merged gui catalog. Read-only: nothing here writes a
// language file, and {code} is looked up in the loaded set, never on disk.

type localesBody struct {
	Locales []i18n.Language `json:"locales"`
}

type localeBody struct {
	Code string                `json:"code"`
	GUI  map[string]i18n.Value `json:"gui"`
}

// GET /api/locales
func (s *Server) getLocales(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	writeJSON(w, http.StatusOK, localesBody{Locales: s.locales().Languages()})
}

// GET /api/locales/{code}
func (s *Server) getLocale(w http.ResponseWriter, r *http.Request) {
	set := s.locales()
	code := r.PathValue("code")
	if !set.Has(code) {
		writeError(w, http.StatusNotFound, "unknown language")
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	writeJSON(w, http.StatusOK, localeBody{Code: code, GUI: set.GUI(code)})
}
