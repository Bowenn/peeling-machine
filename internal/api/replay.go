package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/bowen/peeling-machine/internal/capture"
	"github.com/bowen/peeling-machine/internal/transport"
)

// Replayer reissues a request upstream and records it as a new, finished
// exchange linked to replayOf (0 = none). *proxy.Server implements it, so
// replays go through the same capture path and upstream transport as live
// traffic.
type Replayer interface {
	Replay(req *http.Request, replayOf uint64) *capture.Exchange
}

// maxReplayRequest bounds the JSON body of POST /api/replay. Request bodies
// travel base64-encoded, so this allows roughly 48 MiB of payload.
const maxReplayRequest = 64 << 20

// ReplayRequest is the JSON body of POST /api/replay (see docs/api.md).
type ReplayRequest struct {
	Method   string         `json:"method"`              // default GET
	URL      string         `json:"url"`                 // absolute http:// or https:// URL
	Headers  capture.Header `json:"headers,omitempty"`   // ordered [name, value] pairs
	Body     []byte         `json:"body,omitempty"`      // base64 in JSON, like Exchange bodies
	ReplayOf uint64         `json:"replay_of,omitempty"` // links an edited resend to its original
}

// replayExchange handles POST /api/exchanges/{id}/replay: resend a captured
// request unchanged.
func (s *Server) replayExchange(w http.ResponseWriter, r *http.Request) {
	if !s.replayAvailable(w) {
		return
	}
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	src, ok := s.Store.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if k := capture.KindOf(src); k == capture.KindTCP || k == capture.KindUDP {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("exchange %d is a %s stream: only HTTP requests can be replayed", id, k))
		return
	}
	if src.ReqTruncated {
		allow, _ := strconv.ParseBool(r.URL.Query().Get("allow_truncated"))
		if !allow {
			writeError(w, http.StatusConflict, fmt.Sprintf(
				"exchange %d has a truncated request body (only the first %d bytes were captured); "+
					"pass allow_truncated=true to send those bytes anyway", id, len(src.ReqBody)))
			return
		}
	}
	s.doReplay(w, r, ReplayRequest{
		Method:   src.Method,
		URL:      sourceURL(src),
		Headers:  src.ReqHeaders,
		Body:     src.ReqBody,
		ReplayOf: src.ID,
	})
}

// replayAdHoc handles POST /api/replay: send a request described in JSON,
// typically an edited copy of a captured one.
func (s *Server) replayAdHoc(w http.ResponseWriter, r *http.Request) {
	if !s.replayAvailable(w) {
		return
	}
	var rr ReplayRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxReplayRequest))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rr); err != nil {
		writeError(w, http.StatusBadRequest, "invalid replay request: "+err.Error())
		return
	}
	s.doReplay(w, r, rr)
}

// replayAvailable answers 503 when no Replayer is wired. Who may replay is
// decided by the API guard (token; the GUI cookie only on same-origin
// requests), like every other /api/* route.
func (s *Server) replayAvailable(w http.ResponseWriter) bool {
	if s.Replayer == nil {
		writeError(w, http.StatusServiceUnavailable, "replay is not available on this server")
		return false
	}
	return true
}

func (s *Server) doReplay(w http.ResponseWriter, r *http.Request, rr ReplayRequest) {
	// Record the API caller as the client, so transport.GuardSelf treats a
	// replay like a proxied request: an API user on another machine (LAN
	// opt-in) cannot use replay to reach this machine's loopback.
	ctx := transport.WithClientAddr(r.Context(), r.RemoteAddr)
	origHost := ""
	if rr.ReplayOf != 0 {
		if src, ok := s.Store.Get(rr.ReplayOf); ok {
			origHost = src.Host
		}
	}
	req, err := buildReplayRequest(ctx, rr, origHost)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// The replay runs on the API request's context: if the caller goes away,
	// the upstream request is canceled and recorded with that error.
	writeJSON(w, http.StatusOK, s.Replayer.Replay(req, rr.ReplayOf))
}

// sourceURL rebuilds the absolute URL of a captured request. Host is what the
// client sent (Host header / absolute-form authority); Path includes the query.
func sourceURL(ex *capture.Exchange) string {
	return ex.Scheme + "://" + ex.Host + ex.Path
}

// buildReplayRequest validates rr and turns it into an outgoing request. A
// Host header overrides the URL's authority for the Host line only, except
// one naming origHost (the host of the exchange rr resends, "" if none)
// when the URL moved the request elsewhere: that is the original's stale
// Host (captured headers of a HAR import carry it), not an override.
// Content-Length and Transfer-Encoding are dropped because the body decides
// them. The proxy strips the remaining hop-by-hop headers.
func buildReplayRequest(ctx context.Context, rr ReplayRequest, origHost string) (*http.Request, error) {
	method := rr.Method
	if method == "" {
		method = http.MethodGet
	}
	if method == http.MethodConnect {
		return nil, errors.New("CONNECT cannot be replayed")
	}
	u, err := url.Parse(rr.URL)
	if err != nil {
		return nil, fmt.Errorf("invalid url: %v", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("url must be absolute http:// or https://, got %q", rr.URL)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("url %q has no host", rr.URL)
	}

	var body io.Reader
	if len(rr.Body) > 0 {
		body = bytes.NewReader(rr.Body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}
	for _, h := range rr.Headers {
		name, value := h[0], h[1]
		if !validHeaderName(name) {
			return nil, fmt.Errorf("invalid header name %q", name)
		}
		if !validHeaderValue(value) {
			return nil, fmt.Errorf("invalid value for header %q", name)
		}
		switch strings.ToLower(name) {
		case "host":
			if origHost == "" || strings.EqualFold(u.Host, origHost) || !strings.EqualFold(value, origHost) {
				req.Host = value
			}
		case "content-length", "transfer-encoding":
		default:
			req.Header.Add(name, value)
		}
	}
	return req, nil
}

// validHeaderName reports whether name is an RFC 9110 token.
func validHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0:
		default:
			return false
		}
	}
	return true
}

// validHeaderValue rejects control characters other than horizontal tab, so
// a value cannot smuggle extra header lines.
func validHeaderValue(v string) bool {
	for i := 0; i < len(v); i++ {
		if c := v[i]; (c < ' ' && c != '\t') || c == 0x7f {
			return false
		}
	}
	return true
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
