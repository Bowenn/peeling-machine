package proxy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/bowen/peeling-machine/internal/breakpoint"
	"github.com/bowen/peeling-machine/internal/capture"
	"github.com/bowen/peeling-machine/internal/rewrite"
)

// Breakpoints pause exchanges at two seams, shared by the plain-HTTP path,
// the CONNECT loop and Replay:
//
//   - request phase: in forward, after the request is captured and before it
//     goes upstream;
//   - response phase: in holdResponse, after the upstream response headers
//     arrive and before anything is written to the client.
//
// A hold blocks only the goroutine serving that exchange (one connection);
// other connections and the capture fan-out carry on. Every hold ends: the
// breakpoint.Manager auto-releases it at its deadline.

// errDropClient is returned when a held exchange was aborted, or its client
// went away (while held, delayed or before the request went upstream). The
// exchange is already finished with the error; the caller must drop the
// client connection without writing a response.
var errDropClient = errors.New("exchange ended: dropping the client")

// target is what breakpoint rules match a request against.
func target(req *http.Request) breakpoint.Target {
	host := req.URL.Host
	if host == "" {
		host = req.Host
	}
	return breakpoint.Target{Method: req.Method, Host: host, Path: req.URL.Path}
}

// forward runs the request-phase breakpoint for ex (if one matches), then
// sends req upstream through send (rewrite delay / throttle / local answer
// from fx, then roundTrip). On errDropClient, or an upstream error, the
// exchange is finished; only the client still has to be told.
func (s *Server) forward(ex *capture.Exchange, req *http.Request, upgrade bool, fx rewrite.RequestEffects) (*http.Response, error) {
	rule, ok := s.Breakpoints.Match(breakpoint.PhaseRequest, target(req))
	if !ok {
		return s.send(ex, req, fx)
	}

	body := ex.ReqBody // written by this goroutine in beginExchange
	view := breakpoint.BodyView{Data: body, Truncated: ex.ReqTruncated, Complete: true}
	h := &breakpoint.Hold{
		ExchangeID:  ex.ID,
		Method:      req.Method,
		URL:         req.URL.String(),
		Headers:     append(capture.Header{{"Host", req.Host}}, sortedHeader(req.Header)...),
		BodyAllowed: true,
		Body:        func() breakpoint.BodyView { return view },
	}
	s.Breakpoints.Register(h, rule)
	s.Store.SetHeld(ex, holdInfo(h), nil)
	d := s.Breakpoints.Wait(req.Context(), h)

	switch d.Outcome {
	case breakpoint.OutcomeAborted, breakpoint.OutcomeClientGone:
		s.Store.EndHold(ex, string(d.Outcome))
		// The body is left unread: the caller drops the client connection,
		// and draining a streaming upload first could take without bound.
		s.abortExchange(req.Context(), ex, d.Outcome, breakpoint.PhaseRequest)
		d.Handoff()
		return nil, errDropClient
	case breakpoint.OutcomeEdited:
		scheme, newBody, bodySet := applyRequestEdit(req, d.Edit, upgrade)
		s.Store.SetRequest(ex, scheme, req, newBody, bodySet, s.BodyCap)
	}
	s.Store.EndHold(ex, string(d.Outcome))

	// The release is handed on once the request is on the wire, so an
	// ordered batch only lets the next one go after this one was written.
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
		WroteRequest: func(httptrace.WroteRequestInfo) { d.Handoff() },
	}))
	resp, err := s.send(ex, req, fx)
	d.Handoff() // also covers a local answer, which writes nothing upstream
	return resp, err
}

// holdResponse runs the response-phase breakpoint for ex (if one matches)
// before anything of resp reaches the client. While held, the body is read
// ahead (up to the capture cap) so it can be shown and edited; a released
// body then streams on from where the read-ahead got to. handoff is nil when
// nothing was held; otherwise the caller must call it once the response has
// been written (holdResponse already calls it when the body read ahead has
// been written out; the caller's call covers body-less and failed writes).
// On errDropClient resp is closed and the exchange finished.
func (s *Server) holdResponse(ex *capture.Exchange, req *http.Request, resp *http.Response) (*http.Response, func(), error) {
	if resp.StatusCode == http.StatusSwitchingProtocols {
		return resp, nil, nil // upgrades are tunneled, never held
	}
	rule, ok := s.Breakpoints.Match(breakpoint.PhaseResponse, target(req))
	if !ok {
		return resp, nil, nil
	}

	allowed := bodyAllowed(req.Method, resp.StatusCode)
	var ra *readAhead
	view := func() breakpoint.BodyView { return breakpoint.BodyView{Complete: true} }
	if allowed {
		ra = newReadAhead(resp.Body, captureLimit(s.BodyCap))
		go ra.pump()
		resp.Body = ra
		view = func() breakpoint.BodyView { return ra.snapshot(s.BodyCap) }
	}
	hdr := resp.Header.Clone()
	stripHopByHop(hdr)
	h := &breakpoint.Hold{
		ExchangeID:  ex.ID,
		Method:      req.Method,
		URL:         req.URL.String(),
		Status:      resp.StatusCode,
		Headers:     sortedHeader(hdr),
		BodyAllowed: allowed,
		Body:        view,
	}
	s.Breakpoints.Register(h, rule)
	s.Store.SetHeld(ex, holdInfo(h), resp)
	d := s.Breakpoints.Wait(req.Context(), h)

	switch d.Outcome {
	case breakpoint.OutcomeAborted, breakpoint.OutcomeClientGone:
		s.Store.EndHold(ex, string(d.Outcome))
		resp.Body.Close()
		s.abortExchange(req.Context(), ex, d.Outcome, breakpoint.PhaseResponse)
		d.Handoff()
		return nil, nil, errDropClient
	case breakpoint.OutcomeEdited:
		applyResponseEdit(resp, d.Edit)
	}
	s.Store.EndHold(ex, string(d.Outcome))
	if ra != nil && resp.Body == io.ReadCloser(ra) {
		// Handed on once everything read ahead has been written out: the
		// next Read finding the buffer empty comes after that write.
		ra.setOnDrain(d.Handoff)
	}
	return resp, d.Handoff, nil
}

// abortExchange records an aborted hold as the exchange's error and
// finishes it. A hold ended by a shutdown cut (ctx's cause) says so.
func (s *Server) abortExchange(ctx context.Context, ex *capture.Exchange, o breakpoint.Outcome, phase breakpoint.Phase) {
	var err error
	switch {
	case o != breakpoint.OutcomeClientGone:
		err = fmt.Errorf("aborted at %s breakpoint", phase)
	case errors.Is(clientGoneErr(ctx), ErrShutdownCut):
		err = ErrShutdownCut
	default:
		err = fmt.Errorf("%w while held at %s breakpoint", errClientGone, phase)
	}
	s.Store.SetError(ex, err)
	s.Store.Finish(ex)
}

// endGone finishes ex because its client went away (or the proxy cut it)
// before what was to happen next.
func (s *Server) endGone(ex *capture.Exchange, gone error, before string) error {
	if errors.Is(gone, ErrShutdownCut) {
		s.Store.SetError(ex, gone)
	} else {
		s.Store.SetError(ex, fmt.Errorf("%w %s", gone, before))
	}
	s.Store.Finish(ex)
	return errDropClient
}

func holdInfo(h *breakpoint.Hold) capture.HoldInfo {
	return capture.HoldInfo{ID: h.ID, Phase: string(h.Phase), RuleID: h.RuleID, HeldAt: h.HeldAt, ExpiresAt: h.ExpiresAt}
}

// applyRequestEdit applies a validated edit to req. Headers replace the
// header set (a Host pair sets req.Host, unless the URL moved the request
// to another host and the pair still names the old one; Content-Length and
// Transfer-Encoding are dropped since the body decides them), then
// hop-by-hop headers are stripped again. It returns the scheme and, when the
// body was replaced, the new body for the capture.
func applyRequestEdit(req *http.Request, e *breakpoint.Edit, upgrade bool) (string, []byte, bool) {
	if e.Method != "" {
		req.Method = e.Method
	}
	oldHost, moved := req.Host, false
	if e.URL != "" {
		if u, err := url.Parse(e.URL); err == nil { // validated by the manager
			req.URL = u
			req.Host = u.Host
			moved = !strings.EqualFold(u.Host, oldHost)
		}
	}
	if e.Headers != nil {
		h := make(http.Header, len(*e.Headers))
		for _, kv := range *e.Headers {
			switch strings.ToLower(kv[0]) {
			case "host":
				// The held headers list the Host the request had; once the
				// URL names another host, that stale pair must not send
				// the request back. A different value is an override.
				if !moved || !strings.EqualFold(kv[1], oldHost) {
					req.Host = kv[1]
				}
			case "content-length", "transfer-encoding":
			default:
				h.Add(kv[0], kv[1])
			}
		}
		req.Header = h
	}
	if upgrade {
		stripHopByHopKeepUpgrade(req.Header)
	} else {
		stripHopByHop(req.Header)
	}
	if e.Body == nil {
		return req.URL.Scheme, nil, false
	}
	if req.Body != nil {
		req.Body.Close()
	}
	b := *e.Body
	if len(b) == 0 {
		req.Body = http.NoBody // see prepareRequestBody: never a non-nil empty reader
		req.ContentLength = 0
	} else {
		req.Body = io.NopCloser(bytes.NewReader(b))
		req.ContentLength = int64(len(b))
	}
	req.TransferEncoding = nil
	return req.URL.Scheme, b, true
}

// applyResponseEdit applies a validated edit to resp. A replaced body drops
// the upstream body (the read-ahead goroutine stops) and gets an exact
// Content-Length; otherwise the original length (or chunking) is kept. A
// status that cannot carry a body (1xx, 204, 304) gets none, and no length.
func applyResponseEdit(resp *http.Response, e *breakpoint.Edit) {
	if e.Status != 0 {
		resp.StatusCode = e.Status
		resp.Status = fmt.Sprintf("%d %s", e.Status, http.StatusText(e.Status))
	}
	if e.Headers != nil {
		h := make(http.Header, len(*e.Headers))
		for _, kv := range *e.Headers {
			switch strings.ToLower(kv[0]) {
			case "content-length", "transfer-encoding":
			default:
				h.Add(kv[0], kv[1])
			}
		}
		resp.Header = h
	}
	if !bodyAllowed(http.MethodGet, resp.StatusCode) {
		resp.Body.Close()
		resp.Body = http.NoBody
		resp.ContentLength = 0
		resp.TransferEncoding = nil
		resp.Header.Del("Content-Length")
		return
	}
	if e.Body != nil {
		resp.Body.Close()
		resp.Body = io.NopCloser(bytes.NewReader(*e.Body))
		resp.ContentLength = int64(len(*e.Body))
		resp.TransferEncoding = nil
	}
	resp.Header.Del("Content-Length")
	if resp.ContentLength >= 0 {
		resp.Header.Set("Content-Length", strconv.FormatInt(resp.ContentLength, 10))
	}
}

// sortedHeader flattens h with names sorted, for a stable display order.
func sortedHeader(h http.Header) capture.Header {
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make(capture.Header, 0, len(h))
	for _, k := range keys {
		for _, v := range h[k] {
			out = append(out, [2]string{k, v})
		}
	}
	return out
}

// readAhead reads a held response body from upstream into a bounded buffer
// (limit bytes) on its own goroutine, so the held body can be shown while
// nothing reaches the client. After release it is the body the proxy
// streams from: a bounded pipe between upstream and the client, so memory
// stays O(limit) and a stream keeps flowing. Only pump reads src.
type readAhead struct {
	src   io.ReadCloser
	limit int

	mu      sync.Mutex
	cond    *sync.Cond
	buf     []byte // read from src, not yet consumed
	total   int64  // bytes read from src so far
	err     error  // src's terminal error (io.EOF at the end)
	closed  bool
	onDrain func()
}

// minReadAhead is the least a readAhead buffers, so a tiny capture cap
// (--body-cap 0) doesn't make it stream the body a byte per read.
const minReadAhead = 32 << 10

func newReadAhead(src io.ReadCloser, limit int64) *readAhead {
	r := &readAhead{src: src, limit: int(max(limit, minReadAhead))}
	r.cond = sync.NewCond(&r.mu)
	return r
}

func (r *readAhead) pump() {
	chunk := make([]byte, 32<<10)
	for {
		r.mu.Lock()
		for len(r.buf) >= r.limit && !r.closed {
			r.cond.Wait()
		}
		if r.closed {
			r.mu.Unlock()
			return
		}
		room := min(r.limit-len(r.buf), len(chunk))
		r.mu.Unlock()

		n, err := r.src.Read(chunk[:room])

		r.mu.Lock()
		r.buf = append(r.buf, chunk[:n]...)
		r.total += int64(n)
		if err != nil {
			r.err = err
		}
		r.cond.Broadcast()
		r.mu.Unlock()
		if err != nil {
			return
		}
	}
}

// snapshot is the body read ahead so far, capped at bodyCap.
func (r *readAhead) snapshot(bodyCap int64) breakpoint.BodyView {
	r.mu.Lock()
	defer r.mu.Unlock()
	data := r.buf
	truncated := false
	if bodyCap > 0 && int64(len(data)) > bodyCap {
		data, truncated = data[:bodyCap], true
	}
	return breakpoint.BodyView{
		Data:      bytes.Clone(data),
		Truncated: truncated,
		Complete:  r.err != nil || truncated,
	}
}

func (r *readAhead) setOnDrain(f func()) {
	r.mu.Lock()
	r.onDrain = f
	r.mu.Unlock()
}

func (r *readAhead) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for len(r.buf) == 0 {
		if f := r.onDrain; f != nil {
			r.onDrain = nil
			f()
		}
		if r.err != nil {
			return 0, r.err
		}
		if r.closed {
			return 0, io.ErrClosedPipe
		}
		r.cond.Wait()
	}
	n := copy(p, r.buf)
	r.buf = r.buf[n:]
	r.cond.Broadcast()
	return n, nil
}

// Close stops the pump and closes the upstream body (which also unblocks a
// pump stuck in Read).
func (r *readAhead) Close() error {
	r.mu.Lock()
	already := r.closed
	r.closed = true
	r.cond.Broadcast()
	r.mu.Unlock()
	if already {
		return nil
	}
	return r.src.Close()
}
