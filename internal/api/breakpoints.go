package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/bowen/peeling-machine/internal/breakpoint"
)

// Breakpoint and hold-queue endpoints (see docs/api.md "Breakpoints"). They
// drive the breakpoint.Manager the proxy pauses exchanges on.

// maxHoldRequest bounds JSON bodies here; an edited body travels base64.
const maxHoldRequest = 64 << 20

func (s *Server) breakpointsAvailable(w http.ResponseWriter) bool {
	if s.Breakpoints == nil {
		writeError(w, http.StatusServiceUnavailable, "breakpoints are not available on this server")
		return false
	}
	return true
}

func decodeStrict(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxHoldRequest))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return false
	}
	return true
}

func pathID(w http.ResponseWriter, r *http.Request) (uint64, bool) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return 0, false
	}
	return id, true
}

// GET /api/breakpoints
func (s *Server) listBreakpoints(w http.ResponseWriter, r *http.Request) {
	if !s.breakpointsAvailable(w) {
		return
	}
	rules := s.Breakpoints.Rules()
	if rules == nil {
		rules = []breakpoint.Rule{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"rules":              rules,
		"default_timeout_ms": s.Breakpoints.DefaultTimeout.Milliseconds(),
	})
}

// POST /api/breakpoints
func (s *Server) addBreakpoint(w http.ResponseWriter, r *http.Request) {
	if !s.breakpointsAvailable(w) {
		return
	}
	var rule breakpoint.Rule
	if !decodeStrict(w, r, &rule) {
		return
	}
	out, err := s.Breakpoints.AddRule(rule)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

// PUT /api/breakpoints/{id}
func (s *Server) updateBreakpoint(w http.ResponseWriter, r *http.Request) {
	if !s.breakpointsAvailable(w) {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var rule breakpoint.Rule
	if !decodeStrict(w, r, &rule) {
		return
	}
	out, err := s.Breakpoints.UpdateRule(id, rule)
	switch {
	case errors.Is(err, breakpoint.ErrRuleNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case err != nil:
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeJSON(w, http.StatusOK, out)
	}
}

// DELETE /api/breakpoints/{id}
func (s *Server) deleteBreakpoint(w http.ResponseWriter, r *http.Request) {
	if !s.breakpointsAvailable(w) {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !s.Breakpoints.DeleteRule(id) {
		writeError(w, http.StatusNotFound, breakpoint.ErrRuleNotFound.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/breakpoints
func (s *Server) clearBreakpoints(w http.ResponseWriter, r *http.Request) {
	if !s.breakpointsAvailable(w) {
		return
	}
	s.Breakpoints.ClearRules()
	w.WriteHeader(http.StatusNoContent)
}

// GET /api/held
func (s *Server) listHeld(w http.ResponseWriter, r *http.Request) {
	if !s.breakpointsAvailable(w) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"held": s.Breakpoints.List()})
}

// GET /api/held/{id}
func (s *Server) getHeld(w http.ResponseWriter, r *http.Request) {
	if !s.breakpointsAvailable(w) {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	it, found := s.Breakpoints.Get(id)
	if !found {
		writeError(w, http.StatusNotFound, "not held")
		return
	}
	writeJSON(w, http.StatusOK, it)
}

// POST /api/held/{id}/release, optional body: breakpoint.Edit
func (s *Server) releaseHeld(w http.ResponseWriter, r *http.Request) {
	if !s.breakpointsAvailable(w) {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var edit *breakpoint.Edit
	if r.ContentLength != 0 {
		edit = new(breakpoint.Edit)
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxHoldRequest))
		dec.DisallowUnknownFields()
		switch err := dec.Decode(edit); {
		case errors.Is(err, io.EOF): // empty chunked body: no edit
			edit = nil
		case err != nil:
			writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
			return
		}
	}
	res, err := s.Breakpoints.Release(id, edit)
	writeHoldResult(w, res, err)
}

// POST /api/held/{id}/abort
func (s *Server) abortHeld(w http.ResponseWriter, r *http.Request) {
	if !s.breakpointsAvailable(w) {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	res, err := s.Breakpoints.Abort(id)
	writeHoldResult(w, res, err)
}

// POST /api/held/release {"order": [ids…]}
func (s *Server) releaseHeldInOrder(w http.ResponseWriter, r *http.Request) {
	if !s.breakpointsAvailable(w) {
		return
	}
	var body struct {
		Order []uint64 `json:"order"`
	}
	if !decodeStrict(w, r, &body) {
		return
	}
	res, err := s.Breakpoints.ReleaseInOrder(body.Order)
	var nh *breakpoint.NotHeldError
	switch {
	case errors.As(err, &nh):
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "not_held": nh.IDs})
	case err != nil:
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeJSON(w, http.StatusOK, map[string]any{"released": res})
	}
}

func writeHoldResult(w http.ResponseWriter, res breakpoint.Result, err error) {
	var nh *breakpoint.NotHeldError
	switch {
	case errors.As(err, &nh):
		writeError(w, http.StatusNotFound, "not held (already released, aborted or timed out)")
	case err != nil:
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeJSON(w, http.StatusOK, res)
	}
}
