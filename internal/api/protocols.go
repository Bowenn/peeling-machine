package api

import (
	"errors"
	"net/http"

	"github.com/bowen/peeling-machine/internal/decode"
)

// Protocol decoder endpoints (see docs/api.md "Protocol decoders" and
// docs/protocols.md). The whole list is read and replaced at once, like
// the rewrite rules.

// protocolsBody is the shape of GET /api/protocols and of a PUT.
type protocolsBody struct {
	Protocols []decode.Protocol `json:"protocols"`
	// Version identifies this set; a PUT may send the version it read to
	// fail with 409 if the protocols changed meanwhile.
	Version uint64 `json:"version,omitempty"`
	// Path is the protocols file (--protocols); omitted when they live in
	// memory only. Ignored on PUT.
	Path string `json:"path,omitempty"`
}

func (s *Server) protocolsAvailable(w http.ResponseWriter) bool {
	if s.Protocols == nil {
		writeError(w, http.StatusServiceUnavailable, "protocol decoders are not available on this server")
		return false
	}
	return true
}

func (s *Server) protocolsResponse(ps []decode.Protocol, version uint64) protocolsBody {
	if ps == nil {
		ps = []decode.Protocol{}
	}
	return protocolsBody{Protocols: ps, Version: version, Path: s.Protocols.Path()}
}

// GET /api/protocols
func (s *Server) getProtocols(w http.ResponseWriter, r *http.Request) {
	if !s.protocolsAvailable(w) {
		return
	}
	ps, v := s.Protocols.Protocols()
	writeJSON(w, http.StatusOK, s.protocolsResponse(ps, v))
}

// PUT /api/protocols
func (s *Server) putProtocols(w http.ResponseWriter, r *http.Request) {
	if !s.protocolsAvailable(w) {
		return
	}
	var body protocolsBody
	if !decodeStrict(w, r, &body) {
		return
	}
	if body.Protocols == nil {
		writeError(w, http.StatusBadRequest, `"protocols" is required (send [] to remove every protocol)`)
		return
	}
	ps, v, err := s.Protocols.Put(body.Protocols, body.Version)
	var ve *decode.ValidationError
	switch {
	case errors.As(err, &ve):
		writeError(w, http.StatusBadRequest, ve.Error())
		return
	case errors.Is(err, decode.ErrConflict):
		writeError(w, http.StatusConflict, err.Error())
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, "save protocols: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.protocolsResponse(ps, v))
}
