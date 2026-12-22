// Package proxy implements the MITM HTTP(S) proxy. Plain HTTP flows through
// ServeHTTP directly; HTTPS is intercepted by hijacking CONNECT tunnels,
// forging a leaf certificate via the CA, and then parsing cleartext HTTP
// off the decrypted TLS connection in a loop. The same port speaks SOCKS5
// (socks5.go); a tunnel that carries neither TLS nor HTTP is forwarded and
// recorded as a raw stream (tunnel.go).
package proxy

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bowen/peeling-machine/internal/breakpoint"
	"github.com/bowen/peeling-machine/internal/ca"
	"github.com/bowen/peeling-machine/internal/capture"
	"github.com/bowen/peeling-machine/internal/rewrite"
	"github.com/bowen/peeling-machine/internal/transport"
)

type Server struct {
	Addr     string
	CA       *ca.CA
	Store    capture.Store
	Upstream transport.RoundTripper
	BodyCap  int64
	Logger   *slog.Logger
	// Breakpoints pauses matching exchanges (see hold.go); nil disables them.
	Breakpoints *breakpoint.Manager
	// Rewrites changes matching exchanges (see rewrite.go); nil disables them.
	Rewrites *rewrite.Manager
	// Passthrough lists the hosts whose TLS is tunneled undecrypted
	// (passthrough.go); nil: every TLS tunnel is intercepted.
	Passthrough *Passthrough
	// SniffTimeout is how long a tunnel waits for the client to speak
	// before treating it as a raw stream; 0 means DefaultSniffTimeout.
	SniffTimeout time.Duration
	// MessageCap caps the messages kept per stream exchange (their bytes
	// are capped by BodyCap); 0 means capture.DefaultMaxMessages.
	MessageCap int
	// UDPIdleTimeout ends a SOCKS5 UDP flow after this long without a
	// datagram; 0 means DefaultUDPIdleTimeout.
	UDPIdleTimeout time.Duration
	// KeepAliveTimeout closes an HTTP connection waiting for its next
	// request (plain proxy keep-alive, an intercepted or plain-HTTP
	// tunnel) after this long; 0: never. New sets
	// DefaultKeepAliveTimeout. Set before Serve.
	KeepAliveTimeout time.Duration
	// StreamIdleTimeout closes a raw TCP stream, a TLS passthrough or an
	// upgraded connection (WebSocket, other 101s) after this long with no
	// bytes either way, recording ErrIdleTimeout; 0: never. New sets
	// DefaultStreamIdleTimeout.
	StreamIdleTimeout time.Duration
	// MaxUDPAssociations caps concurrent SOCKS5 UDP associations (each
	// holds up to maxUDPFlows+1 sockets); more are refused. 0: no limit.
	// New sets DefaultMaxUDPAssociations.
	MaxUDPAssociations int

	udpAssocs     atomic.Int32 // associations open now
	udpRefusedLog atomic.Int64 // unix ns of the last refusal logged

	// headerTimeout overrides readHeaderTimeout (tests); set before Serve.
	headerTimeout time.Duration

	mu   sync.Mutex
	http *http.Server
	// conns are the connections http.Server no longer tracks (conns.go).
	conns connSet
}

// readHeaderTimeout bounds how long a client may take to send a request
// head, so a stalled one doesn't hold a connection forever. Requests inside
// a tunnel and the time between requests are not bounded by it.
const readHeaderTimeout = 30 * time.Second

func New(addr string, c *ca.CA, store capture.Store, up transport.RoundTripper, bodyCap int64, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	return &Server{
		Addr:               addr,
		CA:                 c,
		Store:              store,
		Upstream:           up,
		BodyCap:            bodyCap,
		Logger:             log,
		KeepAliveTimeout:   DefaultKeepAliveTimeout,
		StreamIdleTimeout:  DefaultStreamIdleTimeout,
		MaxUDPAssociations: DefaultMaxUDPAssociations,
	}
}

// ListenAndServe listens on s.Addr and serves the proxy (Serve).
func (s *Server) ListenAndServe() error {
	ln, err := net.Listen("tcp", s.Addr)
	if err != nil {
		return err
	}
	return s.Serve(ln)
}

// Serve serves HTTP proxy requests and SOCKS5 on ln, telling them apart by
// their first byte (see listener.go).
func (s *Server) Serve(ln net.Listener) error {
	s.mu.Lock()
	if s.http == nil {
		// ErrorLog intentionally unset; errors surface via logger in handlers.
		timeout := readHeaderTimeout
		if s.headerTimeout > 0 {
			timeout = s.headerTimeout
		}
		s.http = &http.Server{
			Handler:           http.HandlerFunc(s.serve),
			ReadHeaderTimeout: timeout,
			// 0 with no ReadTimeout: keep-alive connections never time out.
			IdleTimeout: s.KeepAliveTimeout,
		}
	}
	srv := s.http
	s.mu.Unlock()
	return srv.Serve(newSniffListener(ln, s.serveSOCKS))
}

// Shutdown stops accepting connections and waits, until ctx ends, for the
// requests in flight and for the tunnels, upgrades and SOCKS5 connections
// (closing those idle between requests at once); then it cuts what is
// left, recording open streams as cut (conns.go). When it returns, nothing
// records anymore unless it had to give up on a handler (an error).
func (s *Server) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	srv := s.http
	s.mu.Unlock()
	var err error
	if srv != nil {
		err = srv.Shutdown(ctx)
	}
	if derr := s.conns.drain(ctx); err == nil {
		err = derr
	}
	return err
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	// Record who we're forwarding for; transport.GuardSelf refuses to send
	// clients on other machines into this machine's loopback. Both paths
	// (and every request inside a CONNECT tunnel) inherit this context.
	r = r.WithContext(transport.WithClientAddr(r.Context(), r.RemoteAddr))
	if r.Method == http.MethodConnect {
		s.handleConnect(w, r)
		return
	}
	s.handleHTTP(w, r)
}

// handleHTTP forwards a plain HTTP proxy request and records the exchange.
// The response body is streamed to the client (flushed per read) while a
// capped copy is kept for capture.
func (s *Server) handleHTTP(w http.ResponseWriter, r *http.Request) {
	out := r.Clone(r.Context())
	out.RequestURI = ""
	ex, upgrade, err := s.beginExchange("http", out, 0, true)
	if err != nil {
		http.Error(w, "read request body: "+err.Error(), http.StatusBadGateway)
		return
	}

	resp, plan, err := s.requestPhase(ex, out, upgrade)
	if errors.Is(err, errDropClient) {
		panic(http.ErrAbortHandler) // drop the client connection
	}
	if err != nil {
		http.Error(w, "upstream: "+err.Error(), http.StatusBadGateway)
		return
	}
	if upgrade && resp.StatusCode == http.StatusSwitchingProtocols {
		s.tunnelUpgradeHTTP(w, ex, resp)
		return
	}
	resp, handoff, err := s.responsePhase(ex, out, resp, plan)
	if err != nil {
		panic(http.ErrAbortHandler)
	}
	if handoff != nil {
		defer handoff()
	}
	defer resp.Body.Close()

	captured := resp.Header.Clone()
	stripHopByHop(resp.Header)
	copyHeader(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)
	if handoff != nil {
		// Send a released response's head now rather than with its first
		// body bytes, so it reaches the client before the handoff.
		_ = http.NewResponseController(w).Flush()
	}

	cb := s.liveCapture(ex, resp.StatusCode, captured)
	rec := &errRecorder{r: io.TeeReader(resp.Body, cb)}
	_, _ = io.Copy(flushWriter{w: w, rc: http.NewResponseController(w)}, rec)
	s.finishCapture(ex, resp.StatusCode, captured, cb.buf, rec.err)
	if rec.err != nil {
		// Upstream broke mid-body. Abort the client connection so it sees a
		// failure instead of a complete-looking short response.
		panic(http.ErrAbortHandler)
	}
}

// tunnelUpgradeHTTP completes a plain-HTTP protocol upgrade (ws://): relay
// the 101 to the client, then splice raw bytes both ways (recording the
// frames of a WebSocket).
func (s *Server) tunnelUpgradeHTTP(w http.ResponseWriter, ex *capture.Exchange, resp *http.Response) {
	upstream, ok := resp.Body.(io.ReadWriteCloser)
	if !ok {
		resp.Body.Close()
		s.Store.SetError(ex, errors.New("upstream 101 response body is not writable"))
		s.Store.Finish(ex)
		http.Error(w, "upstream upgrade failed", http.StatusBadGateway)
		return
	}
	if s.upgradeCapture(ex, resp) {
		defer s.Store.Finish(ex)
	}

	conn, brw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		upstream.Close()
		s.Logger.Error("hijack for upgrade", "err", err)
		return
	}
	t := s.conns.track(conn)
	if t == nil {
		conn.Close()
		upstream.Close()
		s.Store.SetError(ex, ErrShutdownCut)
		return
	}
	defer t.release()
	if err := writeHandshake(conn, resp); err != nil {
		conn.Close()
		upstream.Close()
		return
	}
	s.spliceUpgrade(ex, resp, conn, brw.Reader, upstream)
	s.recordCut(t, ex)
}

// spliceUpgrade pipes an upgraded connection: through spliceWS for a
// WebSocket (an open ws exchange, see upgradeCapture), else uncaptured.
func (s *Server) spliceUpgrade(ex *capture.Exchange, resp *http.Response, client net.Conn, clientR io.Reader, upstream io.ReadWriteCloser) {
	if capture.KindOf(ex) == capture.KindWS {
		s.spliceWS(ex, client, clientR, upstream, resp.Header)
		return
	}
	splice(client, clientR, upstream, s.StreamIdleTimeout)
}

// handleConnect hijacks the client connection, answers the CONNECT and
// hands the tunnel to tunnel, which routes it by its first bytes (TLS is
// intercepted, HTTP served, anything else forwarded as a raw stream).
func (s *Server) handleConnect(w http.ResponseWriter, r *http.Request) {
	// r.Host is "host:port" (the tunnel target). Keep it with the port so
	// upstream dials succeed; SNI drives per-host cert selection.
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "hijack unsupported", http.StatusInternalServerError)
		return
	}
	clientConn, brw, err := hj.Hijack()
	if err != nil {
		s.Logger.Error("hijack", "err", err)
		return
	}
	defer clientConn.Close()
	t := s.conns.track(clientConn)
	if t == nil {
		return // shutting down
	}
	defer t.release()

	if _, err := clientConn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n")); err != nil {
		return
	}
	s.tunnel(withTracked(r.Context(), t), withReader(clientConn, brw.Reader), r.Host)
}

// serveTunnel reads cleartext HTTP requests in a loop off a tunnel (the
// decrypted TLS conn, or a tunnel carrying plain HTTP), forwards each, and
// writes responses back. scheme is "https" or "http"; authority is the
// tunnel's host:port, which every request is sent to. Reads go through a
// watchConn, which ends an exchange's context when the client leaves.
func (s *Server) serveTunnel(ctx context.Context, conn net.Conn, scheme, authority string) {
	wc := newWatchConn(conn, trackedFrom(ctx))
	br := bufio.NewReader(wc)
	for s.serveTunneled(ctx, wc, br, scheme, authority) {
	}
}

// serveTunneled serves the tunnel's next request and reports whether the
// tunnel can serve another.
func (s *Server) serveTunneled(ctx context.Context, conn *watchConn, br *bufio.Reader, scheme, authority string) bool {
	t := trackedFrom(ctx)
	// Waiting for the next request is bounded by the keep-alive timeout
	// (and ctx's deadline); the request's body and everything after it
	// are not.
	var dl time.Time
	if s.KeepAliveTimeout > 0 {
		dl = time.Now().Add(s.KeepAliveTimeout)
	}
	if d, ok := ctx.Deadline(); ok && (dl.IsZero() || d.Before(dl)) {
		dl = d
	}
	_ = conn.SetReadDeadline(dl)
	t.setIdle(true)
	req, err := http.ReadRequest(br)
	t.setIdle(false)
	_ = conn.SetReadDeadline(time.Time{})
	if err != nil {
		if err != io.EOF {
			s.Logger.Debug("read tunneled req", "authority", authority, "err", err)
		}
		return false
	}
	// The exchange's context ends when the client goes away (conn's
	// background read), as net/http's does on the plain path.
	reqCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	conn.setRequest(cancel)
	defer func() {
		conn.disarm()
		conn.setRequest(nil)
	}()

	req.URL.Scheme = scheme
	req.URL.Host = authority
	req.RequestURI = ""
	var tb *tunnelBody // nil for a request without a body
	if req.Body != http.NoBody {
		if expectsContinue(req) {
			// The client sends the body only after this, and the capture
			// peek is about to read it (net/http's server answers the
			// same on the plain path).
			if _, err := io.WriteString(conn, "HTTP/1.1 100 Continue\r\n\r\n"); err != nil {
				return false
			}
		}
		tb = &tunnelBody{rc: req.Body, length: req.ContentLength, onEOF: conn.arm}
		req.Body = tb
	}
	req = req.WithContext(withTunnelBody(reqCtx, tb))

	ex, upgrade, berr := s.beginExchange(scheme, req, 0, true)
	if berr != nil {
		return false
	}
	// From here on nothing reads the tunnel until the body is forwarded
	// (whose reads stop the watch; its end starts it again) or the next
	// request: watch for the client leaving.
	conn.arm()
	// Answered above (or moot without a body); the capture keeps it.
	req.Header.Del("Expect")
	resp, plan, err := s.requestPhase(ex, req, upgrade)
	if errors.Is(err, errDropClient) {
		return false // closing the conn is the abort
	}
	if err != nil {
		writeBadGateway(conn, err)
		return false
	}

	if upgrade && resp.StatusCode == http.StatusSwitchingProtocols {
		upstream, ok := resp.Body.(io.ReadWriteCloser)
		if !ok {
			resp.Body.Close()
			err := errors.New("upstream 101 response body is not writable")
			s.Store.SetError(ex, err)
			s.Store.Finish(ex)
			writeBadGateway(conn, err)
			return false
		}
		if !tb.finish() {
			// The upgraded stream would start inside the body.
			upstream.Close()
			s.Store.SetError(ex, errors.New("request body not fully sent before the protocol switch"))
			s.Store.Finish(ex)
			return false
		}
		if s.upgradeCapture(ex, resp) {
			defer s.Store.Finish(ex)
		}
		if err := writeHandshake(conn, resp); err != nil {
			upstream.Close()
			return false
		}
		// br may already hold bytes the client sent after the handshake.
		s.spliceUpgrade(ex, resp, conn, br, upstream)
		s.recordCut(t, ex)
		return false
	}

	resp, handoff, err := s.responsePhase(ex, req, resp, plan)
	if err != nil {
		return false
	}
	// A local answer that could not discard the request body ends the
	// tunnel (see send), and tells the client so.
	keep := s.writeStreamedResponse(conn, req, resp, ex, tb.gaveUp())
	if handoff != nil {
		handoff()
	}
	// The next request starts where this one's body ends. If the body
	// was not read to its end (an early answer, a replaced body), only a
	// small rest is discarded; otherwise the tunnel ends here.
	return keep && tb.finish()
}

// expectsContinue reports whether req waits for a 100 Continue before
// sending its body.
func expectsContinue(req *http.Request) bool {
	return req.ProtoAtLeast(1, 1) && strings.EqualFold(strings.TrimSpace(req.Header.Get("Expect")), "100-continue")
}

// writeStreamedResponse relays resp to the decrypted client conn as HTTP/1.1,
// streaming the body (chunked when the length is unknown) while capturing a
// capped copy. It reports whether the connection can serve another request;
// closeAfter makes the answer say Connection: close and end the connection.
func (s *Server) writeStreamedResponse(conn net.Conn, req *http.Request, resp *http.Response, ex *capture.Exchange, closeAfter bool) bool {
	defer resp.Body.Close()
	captured := resp.Header.Clone()
	stripHopByHop(resp.Header)

	cb := s.liveCapture(ex, resp.StatusCode, captured)
	rec := &errRecorder{r: io.TeeReader(resp.Body, cb)}
	out := &http.Response{
		Status:        resp.Status,
		StatusCode:    resp.StatusCode,
		Proto:         "HTTP/1.1", // client side is always HTTP/1.1, whatever upstream spoke
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        resp.Header,
		ContentLength: resp.ContentLength,
		Body:          io.NopCloser(rec),
		Request:       req,
		Close:         req.Close || closeAfter,
	}
	if !bodyAllowed(req.Method, resp.StatusCode) {
		out.Body = http.NoBody
		if out.ContentLength < 0 {
			out.ContentLength = 0
		}
	} else if resp.ContentLength < 0 {
		out.TransferEncoding = []string{"chunked"}
	}

	// Writes go straight to the TLS conn, so each chunk reaches the client
	// as soon as upstream produces it (SSE, long-poll, streamed downloads).
	werr := out.Write(conn)
	s.finishCapture(ex, resp.StatusCode, captured, cb.buf, rec.err)
	// On an upstream read error the response is incomplete (no final chunk /
	// short Content-Length); closing the conn makes the client see a failure.
	return werr == nil && rec.err == nil && !out.Close
}

// liveCapture publishes the response head and returns the capture buffer for
// the body, which keeps the store's copy current while the body streams.
func (s *Server) liveCapture(ex *capture.Exchange, status int, hdr http.Header) *capBuffer {
	s.Store.SetResponseHead(ex, status, hdr)
	return &capBuffer{
		limit:  captureLimit(s.BodyCap),
		onGrow: func(buf []byte) { s.Store.UpdateRespBody(ex, buf, s.BodyCap) },
	}
}

// Replay sends req upstream with no client connection attached and records
// it as a new exchange whose ReplayOf is replayOf (0 for none). It is the
// request-reissuing path behind the API's replay endpoints and goes through
// the same seams as live traffic: beginExchange (capture, http.NoBody for an
// empty body, hop-by-hop stripping), rewrites, breakpoints and the upstream
// RoundTripper.
//
// Upgrades are not tunneled: Upgrade/Connection are stripped like any other
// hop-by-hop header. The response body is read only up to the capture cap —
// nobody is waiting for the rest, so a stream (SSE, long download) ends the
// replay once the cap is hit and the capture is marked truncated. Cancel
// req's context to give up earlier. The returned exchange is already
// finished and published; its Error says whether the replay failed.
func (s *Server) Replay(req *http.Request, replayOf uint64) *capture.Exchange {
	req.RequestURI = ""
	ex, _, err := s.beginExchange(req.URL.Scheme, req, replayOf, false)
	if err != nil {
		return ex
	}
	resp, plan, err := s.requestPhase(ex, req, false)
	if err != nil {
		return ex
	}
	resp, handoff, err := s.responsePhase(ex, req, resp, plan)
	if err != nil {
		return ex
	}
	if handoff != nil {
		defer handoff()
	}
	defer resp.Body.Close()
	var body []byte
	var rerr error
	if bodyAllowed(req.Method, resp.StatusCode) {
		body, rerr = io.ReadAll(io.LimitReader(resp.Body, captureLimit(s.BodyCap)))
	}
	s.finishCapture(ex, resp.StatusCode, resp.Header.Clone(), body, rerr)
	return ex
}

// beginExchange records the request half of a new exchange and readies req
// for the upstream: the body is peeked for capture (http.NoBody when empty)
// and hop-by-hop headers are stripped — except Upgrade/Connection when
// allowUpgrade is set and req asks for a protocol switch, which it reports.
// On error the exchange is already finished with that error.
func (s *Server) beginExchange(scheme string, req *http.Request, replayOf uint64, allowUpgrade bool) (*capture.Exchange, bool, error) {
	ex := s.Store.Begin(scheme, req)
	ex.ReplayOf = replayOf
	body, err := prepareRequestBody(req, s.BodyCap)
	if err != nil {
		s.Store.SetError(ex, err)
		s.Store.Finish(ex)
		return ex, false, err
	}
	s.Store.SetReqBody(ex, body, s.BodyCap)

	upgrade := allowUpgrade && isUpgrade(req.Header)
	if upgrade {
		stripHopByHopKeepUpgrade(req.Header)
	} else {
		stripHopByHop(req.Header)
	}
	return ex, upgrade, nil
}

// roundTrip forwards req through the upstream seam. On failure the exchange
// is finished with the error and the caller only has to tell its client.
func (s *Server) roundTrip(ex *capture.Exchange, req *http.Request) (*http.Response, error) {
	resp, err := s.Upstream.RoundTrip(req)
	if err != nil {
		s.Store.SetError(ex, err)
		s.Store.Finish(ex)
	}
	return resp, err
}

// finishCapture records the response half of an exchange and publishes it.
func (s *Server) finishCapture(ex *capture.Exchange, status int, hdr http.Header, body []byte, upErr error) {
	s.Store.SetResponse(ex, &http.Response{StatusCode: status, Header: hdr}, body, s.BodyCap)
	if upErr != nil {
		s.Store.SetError(ex, upErr)
	}
	s.Store.Finish(ex)
}

// --- helpers ---

// flushWriter flushes after every write so streamed bodies reach the client
// as they arrive.
type flushWriter struct {
	w  http.ResponseWriter
	rc *http.ResponseController
}

func (f flushWriter) Write(p []byte) (int, error) {
	n, err := f.w.Write(p)
	if err == nil {
		err = f.rc.Flush()
	}
	return n, err
}

// writeHandshake relays an upstream 101 Switching Protocols to the client.
func writeHandshake(w io.Writer, resp *http.Response) error {
	h := resp.Header.Clone()
	stripHopByHopKeepUpgrade(h)
	var b bytes.Buffer
	fmt.Fprintf(&b, "HTTP/1.1 %d %s\r\n", resp.StatusCode, http.StatusText(resp.StatusCode))
	_ = h.Write(&b)
	b.WriteString("\r\n")
	_, err := w.Write(b.Bytes())
	return err
}

func writeBadGateway(w io.Writer, err error) {
	msg := fmt.Sprintf("peeling-machine: upstream failed: %v", err)
	_, _ = fmt.Fprintf(w,
		"HTTP/1.1 502 Bad Gateway\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
		len(msg), msg,
	)
}
