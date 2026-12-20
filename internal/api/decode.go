package api

import (
	"net/http"
	"strings"

	"github.com/bowen/peeling-machine/internal/capture"
	"github.com/bowen/peeling-machine/internal/decode"
)

// decodeCap bounds the decoded output per body. A capture is at most BodyCap
// (1 MiB by default) but a compressed body can expand far beyond that.
const decodeCap = 8 << 20

// exchangeDetail is an Exchange plus, on request (?decode=1), its bodies with
// Content-Encoding undone. Decoding is done here, on demand, so list and SSE
// payloads stay the size of the capture.
type exchangeDetail struct {
	*capture.Exchange
	ReqDecoded  *capture.DecodedBody `json:"req_decoded,omitempty"`
	RespDecoded *capture.DecodedBody `json:"resp_decoded,omitempty"`
	// Decoded is a tcp exchange's frames, decoded with the protocol
	// decoders that match it (docs/protocols.md); omitted when none does.
	Decoded *decode.Result `json:"decoded,omitempty"`
}

func wantDecode(r *http.Request) bool {
	switch strings.ToLower(r.URL.Query().Get("decode")) {
	case "1", "true", "yes":
		return true
	}
	return false
}

func (s *Server) withDecoded(ex *capture.Exchange) exchangeDetail {
	return exchangeDetail{
		Exchange:    ex,
		ReqDecoded:  decodeSide(ex.ReqHeaders, ex.ReqBody),
		RespDecoded: decodeSide(ex.RespHeaders, ex.RespBody),
		// Decoded here, on read, from the captured messages: the proxy
		// path never runs a decoder, and an edited protocols file applies
		// to earlier captures too.
		Decoded: s.Protocols.Decode(ex),
	}
}

// decodeSide returns nil when there is nothing to undo: no body, or no
// Content-Encoding other than identity.
func decodeSide(h capture.Header, body []byte) *capture.DecodedBody {
	enc := strings.Join(h.Values("Content-Encoding"), ", ")
	if len(body) == 0 || !capture.HasContentCoding(enc) {
		return nil
	}
	out, trunc, err := capture.DecodeBody(enc, body, decodeCap)
	d := &capture.DecodedBody{Encoding: enc, Body: out, Truncated: trunc}
	if err != nil {
		d.Error = err.Error()
	}
	return d
}
