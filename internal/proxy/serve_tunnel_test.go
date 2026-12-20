package proxy

import (
	"bufio"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/bowen/peeling-machine/internal/breakpoint"
	"github.com/bowen/peeling-machine/internal/capture"
)

// rawClient is a hand-driven client connection through the proxy: either a
// CONNECT tunnel (TLS to a TLS origin, cleartext HTTP to a plain one) or,
// with plain set, plain proxy requests in absolute form.
type rawClient struct {
	conn  net.Conn
	br    *bufio.Reader
	host  string // the origin's host:port
	plain bool
}

func openTunnel(t *testing.T, r *holdRig, origin *httptest.Server) *rawClient {
	t.Helper()
	ou, _ := url.Parse(origin.URL)
	raw, err := net.Dial("tcp", r.pu.Host)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	_ = raw.SetDeadline(time.Now().Add(10 * time.Second))
	_, _ = io.WriteString(raw, "CONNECT "+ou.Host+" HTTP/1.1\r\nHost: "+ou.Host+"\r\n\r\n")
	br := bufio.NewReader(raw)
	if cresp, err := http.ReadResponse(br, nil); err != nil || cresp.StatusCode != 200 {
		t.Fatalf("CONNECT: %v %v", cresp, err)
	}
	if br.Buffered() != 0 {
		t.Fatal("bytes after the CONNECT answer")
	}
	var conn net.Conn = raw
	if origin.TLS != nil {
		conn = tls.Client(raw, &tls.Config{RootCAs: r.pool, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12})
	}
	return &rawClient{conn: conn, br: bufio.NewReader(conn), host: ou.Host}
}

// openTunnelOrPlain is openTunnel for a TLS origin, plain proxy requests
// otherwise (the two paths forBoth runs).
func openTunnelOrPlain(t *testing.T, r *holdRig, origin *httptest.Server) *rawClient {
	t.Helper()
	if origin.TLS != nil {
		return openTunnel(t, r, origin)
	}
	ou, _ := url.Parse(origin.URL)
	conn, err := net.Dial("tcp", r.pu.Host)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	return &rawClient{conn: conn, br: bufio.NewReader(conn), host: ou.Host, plain: true}
}

// head writes a request head (extra headers given as raw lines).
func (c *rawClient) head(method, path string, lines ...string) {
	target := path
	if c.plain {
		target = "http://" + c.host + path
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s HTTP/1.1\r\nHost: %s\r\n", method, target, c.host)
	for _, l := range lines {
		b.WriteString(l + "\r\n")
	}
	b.WriteString("\r\n")
	_, _ = io.WriteString(c.conn, b.String())
}

func (c *rawClient) response(t *testing.T) (*http.Response, string) {
	t.Helper()
	resp, err := http.ReadResponse(c.br, nil)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return resp, string(b)
}

// closed asserts the proxy ended the connection rather than leaving the
// client waiting.
func (c *rawClient) closed(t *testing.T) {
	t.Helper()
	_ = c.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, err := c.br.ReadByte()
	if err == nil {
		t.Fatal("got bytes, want the connection closed")
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatal("connection still open: the proxy is stuck")
	}
}

// An origin that answers an upload before reading it (413) must not leave
// the upstream transport reading the request body off the tunnel while the
// tunnel parses the next request from the same reader.
func TestEarlyAnswerToTunneledUpload(t *testing.T) {
	forBoth(t, func(t *testing.T, tlsOrigin bool) {
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/upload" {
				w.WriteHeader(http.StatusRequestEntityTooLarge)
				return
			}
			_, _ = io.ReadAll(r.Body)
			_, _ = io.WriteString(w, "origin:"+r.URL.Path)
		})
		var origin *httptest.Server
		if tlsOrigin {
			origin = httptest.NewTLSServer(h)
		} else {
			origin = httptest.NewServer(h)
		}
		t.Cleanup(origin.Close)
		r := newRewriteRig(t, origin, 1024, "")
		// Both are tunnels here: TLS, and cleartext HTTP inside CONNECT.
		c := openTunnel(t, r, origin)
		big := strings.Repeat("u", 3<<20)
		go func() {
			c.head("POST", "/upload", fmt.Sprintf("Content-Length: %d", len(big)))
			_, _ = io.WriteString(c.conn, big)
			c.head("GET", "/next")
		}()
		resp, _ := c.response(t)
		if resp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Fatalf("status %d", resp.StatusCode)
		}
		// The rest of the upload was never read: the tunnel cannot find the
		// next request, so it must end (net/http's server does the same).
		c.closed(t)
	})
}

// sendPartialUpload starts a 3 MiB upload and sends only its first 64 KiB,
// then stalls, as a slow or paused client would.
func sendPartialUpload(c *rawClient, path string) {
	c.head("POST", path, fmt.Sprintf("Content-Length: %d", 3<<20))
	_, _ = io.WriteString(c.conn, strings.Repeat("u", 64<<10))
}

// Aborting a held upload must not wait for the rest of the body.
func TestAbortHeldUploadDoesNotDrain(t *testing.T) {
	forBoth(t, func(t *testing.T, tlsOrigin bool) {
		o := newRecordingOrigin(t, tlsOrigin)
		r := newRewriteRig(t, o.Server, 1024, "")
		r.rule(t, breakpoint.Rule{Phase: breakpoint.PhaseRequest})
		c := openTunnelOrPlain(t, r, o.Server)
		sendPartialUpload(c, "/up")
		item := r.waitHeld(t, 1)[0]
		done := make(chan error, 1)
		go func() { _, err := r.bp.Abort(item.ID); done <- err }()
		c.closed(t)
		ex := captured(t, r.store, item.ExchangeID)
		if !strings.Contains(ex.Error, "aborted at request breakpoint") {
			t.Fatalf("error %q", ex.Error)
		}
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("abort still waiting for the handoff")
		}
	})
}

// A mocked answer to a large upload is sent without reading the rest of the
// body; the tunnel then ends, and the answer says so.
func TestMockedStalledUploadInTunnel(t *testing.T) {
	o := newRecordingOrigin(t, true)
	r := newRewriteRig(t, o.Server, 1024, `{"rules":[{"match":{"path":"/mock"},"actions":[{"type":"return-status","status":202}]}]}`)
	c := openTunnel(t, r, o.Server)
	sendPartialUpload(c, "/mock")
	_ = c.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	resp, _ := c.response(t)
	if resp.StatusCode != 202 || !resp.Close {
		t.Fatalf("status %d, close %v", resp.StatusCode, resp.Close)
	}
	c.closed(t)
}

// A tunneled request with Expect: 100-continue gets its 100 from the
// proxy, which needs the body to go on; Expect is not sent upstream.
func TestTunnelExpectContinue(t *testing.T) {
	forBoth(t, func(t *testing.T, tlsOrigin bool) {
		o := newRecordingOrigin(t, tlsOrigin)
		r := newRewriteRig(t, o.Server, 1024, "")
		c := openTunnel(t, r, o.Server)
		c.head("POST", "/up", "Content-Length: 5", "Expect: 100-continue")
		_ = c.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		resp, err := http.ReadResponse(c.br, nil)
		if err != nil || resp.StatusCode != http.StatusContinue {
			t.Fatalf("want 100 Continue: %v %v", resp, err)
		}
		_, _ = io.WriteString(c.conn, "hello")
		resp, body := c.response(t)
		if resp.StatusCode != 200 || body != "origin:/up" {
			t.Fatalf("response %d %q", resp.StatusCode, body)
		}
		o.mu.Lock()
		got, expect := o.body, o.last.Header.Get("Expect")
		o.mu.Unlock()
		if got != "hello" || expect != "" {
			t.Fatalf("origin saw body %q, Expect %q", got, expect)
		}
		ex := waitForCapture(t, r.store, 1)[0]
		if string(ex.ReqBody) != "hello" {
			t.Fatalf("captured body %q", ex.ReqBody)
		}
		// The tunnel goes on.
		c.head("GET", "/next")
		if resp, body := c.response(t); resp.StatusCode != 200 || body != "origin:/next" {
			t.Fatalf("next: %d %q", resp.StatusCode, body)
		}
	})
}

// A held response edited to a status that cannot carry a body loses the
// body and its Content-Length, and the connection stays usable.
func TestResponseEditToBodilessStatus(t *testing.T) {
	forBoth(t, func(t *testing.T, tlsOrigin bool) {
		for _, status := range []int{http.StatusNoContent, http.StatusNotModified} {
			o := newRecordingOrigin(t, tlsOrigin)
			r := newHoldRig(t, o.Server, time.Minute)
			r.rule(t, breakpoint.Rule{Phase: breakpoint.PhaseResponse, Path: "/r"})
			c := openTunnelOrPlain(t, r, o.Server)
			c.head("GET", "/r")
			item := r.waitHeld(t, 1)[0]
			if _, err := r.bp.Release(item.ID, &breakpoint.Edit{Status: status}); err != nil {
				t.Fatal(err)
			}
			resp, _ := c.response(t)
			if resp.StatusCode != status || resp.Header.Get("Content-Length") != "" {
				t.Fatalf("%d: got %d, Content-Length %q", status, resp.StatusCode, resp.Header.Get("Content-Length"))
			}
			c.head("GET", "/next")
			if resp, body := c.response(t); resp.StatusCode != 200 || body != "origin:/next" {
				t.Fatalf("next: %d %q", resp.StatusCode, body)
			}
			ex := captured(t, r.store, item.ExchangeID)
			if ex.Status != status || len(ex.RespBody) != 0 {
				t.Fatalf("capture: %d %q", ex.Status, ex.RespBody)
			}
		}
	})
}

// Moving a held request to another host while editing its headers sends it
// with the new Host: the held header list still carries the old one.
func TestRequestEditURLToAnotherHost(t *testing.T) {
	forBoth(t, func(t *testing.T, tlsOrigin bool) {
		o1 := newRecordingOrigin(t, tlsOrigin)
		o2 := headerOrigin(tlsOrigin)
		t.Cleanup(o2.Close)
		r := newHoldRig(t, o1.Server, time.Minute)
		r.rule(t, breakpoint.Rule{Phase: breakpoint.PhaseRequest, Path: "/a"})
		ch := r.get(r.client(), "GET", o1.URL+"/a", "")
		item := r.waitHeld(t, 1)[0]
		full, _ := r.bp.Get(item.ID)
		hdr := append(capture.Header{}, full.Headers...)
		hdr = append(hdr, [2]string{"X-Debug", "1"})
		if _, err := r.bp.Release(item.ID, &breakpoint.Edit{URL: o2.URL + "/b", Headers: &hdr}); err != nil {
			t.Fatal(err)
		}
		g := recv(t, ch)
		o2u, _ := url.Parse(o2.URL)
		if g.err != nil || g.header.Get("X-Seen-Host") != o2u.Host || g.header.Get("X-Seen-Debug") != "1" {
			t.Fatalf("response: %+v", g)
		}

		// A Host other than the old one is an explicit override and wins.
		ch = r.get(r.client(), "GET", o1.URL+"/a", "")
		item = r.waitHeld(t, 1)[0]
		hdr = capture.Header{{"Host", "override.test"}}
		if _, err := r.bp.Release(item.ID, &breakpoint.Edit{URL: o2.URL + "/b", Headers: &hdr}); err != nil {
			t.Fatal(err)
		}
		if g := recv(t, ch); g.err != nil || g.header.Get("X-Seen-Host") != "override.test" {
			t.Fatalf("override: %+v", g)
		}
	})
}

// readAhead reads in sizeable chunks even when the capture cap is tiny.
func TestReadAheadMinimumChunk(t *testing.T) {
	src := &countingReader{r: strings.NewReader(strings.Repeat("x", 256<<10))}
	ra := newReadAhead(io.NopCloser(src), captureLimit(0))
	go ra.pump()
	b, err := io.ReadAll(ra)
	if err != nil || len(b) != 256<<10 {
		t.Fatalf("read %d bytes: %v", len(b), err)
	}
	if src.reads > 64 {
		t.Fatalf("%d reads for 256 KiB", src.reads)
	}
}

type countingReader struct {
	r     io.Reader
	reads int // only the pump reads
}

func (c *countingReader) Read(p []byte) (int, error) {
	c.reads++
	return c.r.Read(p)
}

// Headers the Connection header names are hop-by-hop too.
func TestConnectionListedHeadersStripped(t *testing.T) {
	h := http.Header{}
	h.Set("Connection", "keep-alive, X-Hop")
	h.Add("Connection", "x-other")
	h.Set("X-Hop", "1")
	h.Set("X-Other", "1")
	h.Set("X-Kept", "1")
	stripHopByHop(h)
	if len(h) != 1 || h.Get("X-Kept") != "1" {
		t.Fatalf("after strip: %v", h)
	}

	h = http.Header{}
	h.Set("Connection", "Upgrade, X-Hop")
	h.Set("Upgrade", "websocket")
	h.Set("X-Hop", "1")
	h.Set("Sec-WebSocket-Key", "k")
	stripHopByHopKeepUpgrade(h)
	if h.Get("X-Hop") != "" || h.Get("Upgrade") != "websocket" || h.Get("Connection") != "Upgrade" || h.Get("Sec-WebSocket-Key") != "k" {
		t.Fatalf("after upgrade strip: %v", h)
	}
}

func TestConnectionListedHeadersNotForwarded(t *testing.T) {
	forBoth(t, func(t *testing.T, tlsOrigin bool) {
		o := headerOrigin(tlsOrigin)
		t.Cleanup(o.Close)
		r := newHoldRig(t, o, time.Minute)
		c := openTunnelOrPlain(t, r, o)
		c.head("GET", "/x", "Connection: X-Debug", "X-Debug: hop")
		resp, _ := c.response(t)
		if resp.StatusCode != 200 || resp.Header.Get("X-Seen-Debug") != "" {
			t.Fatalf("origin saw X-Debug %q", resp.Header.Get("X-Seen-Debug"))
		}
	})
}

// A client that starts a request head and stalls is dropped.
func TestStalledRequestHeadIsDropped(t *testing.T) {
	_, store, rootCA, _ := newTestProxy(t)
	srv := New("", rootCA, store, http.DefaultTransport, 1<<20, nil)
	srv.headerTimeout = 200 * time.Millisecond
	srv.SniffTimeout = 3 * time.Second // the quiet tunnel below must not turn raw
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Shutdown(t.Context()) })
	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_, _ = io.WriteString(conn, "GET http://example.test/ HTTP/1.1\r\nHost: exa")
	c := &rawClient{conn: conn, br: bufio.NewReader(conn)}
	c.closed(t)

	// A tunnel is not bound by it: a quiet one stays open.
	o := newRecordingOrigin(t, false)
	ou, _ := url.Parse(o.URL)
	tc, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer tc.Close()
	_ = tc.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = io.WriteString(tc, "CONNECT "+ou.Host+" HTTP/1.1\r\nHost: "+ou.Host+"\r\n\r\n")
	c = &rawClient{conn: tc, br: bufio.NewReader(tc), host: ou.Host}
	if resp, err := http.ReadResponse(c.br, nil); err != nil || resp.StatusCode != 200 {
		t.Fatalf("CONNECT: %v %v", resp, err)
	}
	time.Sleep(500 * time.Millisecond)
	c.head("GET", "/late")
	if resp, body := c.response(t); resp.StatusCode != 200 || body != "origin:/late" {
		t.Fatalf("late request: %d %q", resp.StatusCode, body)
	}
}
