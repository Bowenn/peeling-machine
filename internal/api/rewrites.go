package api

import (
	"errors"
	"net/http"

	"github.com/bowen/peeling-machine/internal/rewrite"
)

// Rewrite rule endpoints (see docs/api.md "Rewrite rules" and
// docs/rewrites.md). The whole rule list is read and replaced at once.

// rewritesBody is the shape of GET /api/rewrites and of a PUT.
type rewritesBody struct {
	Rules []rewrite.Rule `json:"rules"`
	// Version identifies this rule set. A PUT may send the version it read
	// to fail with 409 if the rules changed meanwhile (another client, or
	// an edit of the rules file).
	Version uint64 `json:"version,omitempty"`
	// Path is the rules file (--rewrites); omitted when the rules live in
	// memory only. Ignored on PUT.
	Path string `json:"path,omitempty"`
}

func (s *Server) rewritesAvailable(w http.ResponseWriter) bool {
	if s.Rewrites == nil {
		writeError(w, http.StatusServiceUnavailable, "rewrite rules are not available on this server")
		return false
	}
	return true
}

func (s *Server) rewritesResponse(rules []rewrite.Rule, version uint64) rewritesBody {
	if rules == nil {
		rules = []rewrite.Rule{}
	}
	return rewritesBody{Rules: rules, Version: version, Path: s.Rewrites.Path()}
}

// GET /api/rewrites
func (s *Server) getRewrites(w http.ResponseWriter, r *http.Request) {
	if !s.rewritesAvailable(w) {
		return
	}
	rules, v := s.Rewrites.Rules()
	writeJSON(w, http.StatusOK, s.rewritesResponse(rules, v))
}

// PUT /api/rewrites
func (s *Server) putRewrites(w http.ResponseWriter, r *http.Request) {
	if !s.rewritesAvailable(w) {
		return
	}
	var body rewritesBody
	if !decodeStrict(w, r, &body) {
		return
	}
	if body.Rules == nil {
		writeError(w, http.StatusBadRequest, `"rules" is required (send [] to remove every rule)`)
		return
	}
	rules, v, err := s.Rewrites.Put(body.Rules, body.Version)
	var ve *rewrite.ValidationError
	switch {
	case errors.As(err, &ve):
		writeError(w, http.StatusBadRequest, ve.Error())
		return
	case errors.Is(err, rewrite.ErrConflict):
		writeError(w, http.StatusConflict, err.Error())
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, "save rewrite rules: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.rewritesResponse(rules, v))
}
