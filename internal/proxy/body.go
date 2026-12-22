package proxy

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Bodies are streamed between client and origin; only a capped copy is kept
// for capture. Memory per exchange is bounded by BodyCap regardless of how
// large the real body is.

// capBuffer keeps the first limit bytes written to it and discards the rest.
// Writes never fail, so it is safe as the side of a TeeReader. onGrow, when
// set, sees the buffer every time it grows (live capture updates); it must
// not keep a reference that it writes through.
type capBuffer struct {
	buf    []byte
	limit  int64
	onGrow func(buf []byte)
}

func (c *capBuffer) Write(p []byte) (int, error) {
	if room := c.limit - int64(len(c.buf)); room > 0 {
		if int64(len(p)) < room {
			room = int64(len(p))
		}
		c.buf = append(c.buf, p[:room]...)
		if c.onGrow != nil && room > 0 {
			c.onGrow(c.buf)
		}
	}
	return len(p), nil
}

// captureLimit is what a capBuffer must hold so that capture.truncate(buf,
// cap) can tell "exactly cap bytes" from "more than cap bytes".
func captureLimit(cap int64) int64 { return cap + 1 }

// errRecorder remembers the first non-EOF error from the wrapped reader, so
// callers can tell an upstream read failure from a client write failure.
type errRecorder struct {
	r   io.Reader
	err error
}

func (e *errRecorder) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if err != nil && err != io.EOF && e.err == nil {
		e.err = err
	}
	return n, err
}

type readCloser struct {
	io.Reader
	io.Closer
}

// prepareRequestBody peeks up to the capture limit of r's body for capture and
// rewires r.Body so the full body is still forwarded. A request with no body
// gets http.NoBody: a non-nil empty reader would make the HTTP/2 transport
// open a request body stream (HEADERS without END_STREAM + empty DATA), which
// some CDNs answer by resetting the stream mid-response.
func prepareRequestBody(r *http.Request, cap int64) ([]byte, error) {
	if r.Body == nil || r.Body == http.NoBody {
		r.Body = http.NoBody
		r.ContentLength = 0
		return nil, nil
	}
	orig := r.Body
	head, err := io.ReadAll(io.LimitReader(orig, captureLimit(cap)))
	if err != nil {
		orig.Close()
		return nil, err
	}
	switch {
	case len(head) == 0:
		orig.Close()
		r.Body = http.NoBody
		r.ContentLength = 0
	case int64(len(head)) < captureLimit(cap):
		// Whole body fits in the peek; the original is drained.
		orig.Close()
		r.Body = io.NopCloser(bytes.NewReader(head))
		r.ContentLength = int64(len(head))
	default:
		// Larger than the cap: replay the peeked head, then stream the rest.
		// ContentLength stays as the client sent it (-1 means chunked).
		r.Body = readCloser{io.MultiReader(bytes.NewReader(head), orig), orig}
	}
	return head, nil
}

// tunnelBody is the body of a request read off a tunnel (serveTunnel). It
// reads from the tunnel's bufio.Reader, which the next http.ReadRequest
// reads too, while the upstream transport reads the body on its own
// goroutine and may still be at it after the response is back (an origin
// answering an upload early, e.g. 413). So reads are serialized, and the
// tunnel calls finish before it reads on: later reads fail instead of
// racing the next request. Close does nothing, as draining there could read
// without bound, and from the transport's goroutine; finish decides.
type tunnelBody struct {
	mu       sync.Mutex // held for every read of rc
	rc       io.ReadCloser
	length   int64       // the request's Content-Length; -1 when chunked
	n        int64       // bytes read from rc, under mu
	eof      atomic.Bool // rc returned io.EOF
	detached atomic.Bool // finish was called: reads fail
	// onEOF, when set, runs when rc first returns io.EOF, before eof is
	// set (so finish seeing eof implies it ran): the tunnel watches for
	// its client leaving again (watchConn.arm).
	onEOF func()

	done, inSync bool // finish's result; only the tunnel's goroutine
}

// errBodyDetached fails reads of a tunneled request body after the tunnel
// moved on.
var errBodyDetached = errors.New("request body no longer readable: the tunnel moved on")

// maxDrain bounds how much of an unread request body finish discards to
// keep a tunnel in sync; net/http's server uses the same threshold for the
// same decision.
const maxDrain = 256 << 10

func (b *tunnelBody) Read(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.detached.Load() {
		return 0, errBodyDetached
	}
	n, err := b.rc.Read(p)
	b.n += int64(n)
	if err == io.EOF && !b.eof.Load() {
		if b.onEOF != nil {
			b.onEOF()
		}
		b.eof.Store(true)
	}
	return n, err
}

func (b *tunnelBody) Close() error { return nil }

// finish detaches b and reports whether the tunnel can read its next
// request: the body was read to its end, or what is left (at most
// maxDrain bytes) could be discarded now. Only the tunnel's goroutine calls
// it; a nil b (a request without a body) is in sync.
func (b *tunnelBody) finish() bool {
	if b == nil {
		return true
	}
	if b.done {
		return b.inSync
	}
	b.done = true
	b.detached.Store(true)
	if b.eof.Load() {
		b.inSync = true
		return true
	}
	// A read in flight holds mu: an upstream write still waiting for the
	// client's bytes. Give up on the tunnel rather than wait for it.
	if !b.mu.TryLock() {
		return false
	}
	defer b.mu.Unlock()
	if b.length >= 0 && b.length-b.n > maxDrain {
		return false // known too big: don't wait for a client that may stall
	}
	_, err := io.CopyN(io.Discard, b.rc, maxDrain+1)
	b.inSync = err == io.EOF
	return b.inSync
}

// gaveUp reports whether finish already found b out of sync.
func (b *tunnelBody) gaveUp() bool { return b != nil && b.done && !b.inSync }

type tunnelBodyKey struct{}

// withTunnelBody puts b in ctx, for send to settle a body that a local
// answer leaves unread.
func withTunnelBody(ctx context.Context, b *tunnelBody) context.Context {
	if b == nil {
		return ctx
	}
	return context.WithValue(ctx, tunnelBodyKey{}, b)
}

func tunnelBodyFrom(ctx context.Context) *tunnelBody {
	b, _ := ctx.Value(tunnelBodyKey{}).(*tunnelBody)
	return b
}

// hopByHop headers per RFC 7230 §6.1. Not forwarded.
var hopByHop = []string{
	"Connection",
	"Proxy-Connection",
	"Keep-Alive",
	"Proxy-Authenticate",
	"Proxy-Authorization",
	"Te",
	"Trailer",
	"Transfer-Encoding",
	"Upgrade",
}

// stripHopByHop removes the hop-by-hop headers: the fixed list, and the
// ones the Connection header names (RFC 7230 §6.1).
func stripHopByHop(h http.Header) {
	for _, v := range h.Values("Connection") {
		for _, name := range strings.Split(v, ",") {
			if name = strings.TrimSpace(name); name != "" {
				h.Del(name)
			}
		}
	}
	for _, k := range hopByHop {
		h.Del(k)
	}
}

// stripHopByHopKeepUpgrade is stripHopByHop for a protocol-upgrade exchange:
// Upgrade and Connection are the handshake itself and must be forwarded
// (RFC 7230 §6.7). Connection is reduced to just "Upgrade".
func stripHopByHopKeepUpgrade(h http.Header) {
	upgrade := h.Values("Upgrade")
	stripHopByHop(h)
	for _, v := range upgrade {
		h.Add("Upgrade", v)
	}
	h.Set("Connection", "Upgrade")
}

// isUpgrade reports whether h asks for a protocol switch (e.g. WebSocket).
func isUpgrade(h http.Header) bool {
	if h.Get("Upgrade") == "" {
		return false
	}
	for _, v := range h.Values("Connection") {
		for _, tok := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(tok), "upgrade") {
				return true
			}
		}
	}
	return false
}

// bodyAllowed mirrors net/http's rule: 1xx, 204 and 304 never carry a body,
// and neither does any response to HEAD.
func bodyAllowed(method string, status int) bool {
	if method == http.MethodHead {
		return false
	}
	return !(status >= 100 && status <= 199) && status != http.StatusNoContent && status != http.StatusNotModified
}

func copyHeader(dst, src http.Header) {
	for k, vs := range src {
		for _, v := range vs {
			dst.Add(k, v)
		}
	}
}

// splice pipes bytes both ways until either side ends, or both are silent
// for idle (0: no limit), then closes both. clientR carries any bytes the
// client already sent past the handshake.
func splice(client io.ReadWriteCloser, clientR io.Reader, upstream io.ReadWriteCloser, idle time.Duration) {
	var once sync.Once
	closeBoth := func() {
		once.Do(func() {
			client.Close()
			upstream.Close()
		})
	}
	w := newIdleWatch(idle, closeBoth)
	defer w.stop()
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(idleWriter{upstream, w}, idleReader{clientR, w})
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(idleWriter{client, w}, idleReader{upstream, w})
		done <- struct{}{}
	}()
	<-done
	closeBoth()
	<-done
}
