package proxy

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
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

	"github.com/bowen/peeling-machine/internal/capture"
)

// testIdle is the idle timeout the tests run with; the "slow but alive"
// traffic moves every tick, well within it.
const (
	testIdle = 400 * time.Millisecond
	tick     = 100 * time.Millisecond
)

func withKeepAlive(d time.Duration) rigOpt { return func(s *Server) { s.KeepAliveTimeout = d } }
func withStreamIdle(d time.Duration) rigOpt {
	return func(s *Server) { s.StreamIdleTimeout = d }
}

// closedAfter waits for the proxy to close c (read through br) and
// returns how long that took; it fails when c is still open after 3 s or
// sends bytes.
func closedAfter(t *testing.T, c net.Conn, br *bufio.Reader) time.Duration {
	t.Helper()
	start := time.Now()
	_ = c.SetReadDeadline(start.Add(3 * time.Second))
	b, err := br.ReadByte()
	if err == nil {
		t.Fatalf("got %q, want the connection closed", b)
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatal("connection still open after 3 s")
	}
	return time.Since(start)
}

// stillOpen checks c stays open (and silent) for d.
func stillOpen(t *testing.T, c net.Conn, br *bufio.Reader, d time.Duration) {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(d))
	if b, err := br.ReadByte(); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("connection ended or spoke (%q, %v), want it open", b, err)
	}
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
}

func TestKeepAliveTimeoutClosesIdleTunnel(t *testing.T) {
	forTunnels(t, func(t *testing.T, m tunnelMode) {
		o := newRecordingOrigin(t, m.tls)
		t.Run("on", func(t *testing.T) {
			r := newSOCKSRig(t, o.Server, withKeepAlive(testIdle))
			c := openVia(t, r, o.Server, m)
			c.head("GET", "/one")
			if resp, body := c.response(t); resp.StatusCode != 200 || body != "origin:/one" {
				t.Fatalf("%d %q", resp.StatusCode, body)
			}
			if el := closedAfter(t, c.conn, c.br); el < testIdle-50*time.Millisecond {
				t.Fatalf("closed after %v, before the timeout", el)
			}
		})
		t.Run("off", func(t *testing.T) {
			r := newSOCKSRig(t, o.Server, withKeepAlive(0))
			c := openVia(t, r, o.Server, m)
			c.head("GET", "/one")
			c.response(t)
			stillOpen(t, c.conn, c.br, 3*testIdle)
			c.head("GET", "/two")
			if resp, body := c.response(t); resp.StatusCode != 200 || body != "origin:/two" {
				t.Fatalf("%d %q", resp.StatusCode, body)
			}
		})
	})
}

// The plain proxy path's keep-alive connections time out the same way.
func TestKeepAliveTimeoutPlainProxy(t *testing.T) {
	o := newRecordingOrigin(t, false)
	ou, _ := url.Parse(o.URL)
	r := newSOCKSRig(t, o.Server, withKeepAlive(testIdle))
	c, err := net.Dial("tcp", r.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	rc := &rawClient{conn: c, br: bufio.NewReader(c), host: ou.Host, plain: true}
	rc.head("GET", "/one")
	if resp, body := rc.response(t); resp.StatusCode != 200 || body != "origin:/one" {
		t.Fatalf("%d %q", resp.StatusCode, body)
	}
	closedAfter(t, c, rc.br)
}

// A response that keeps streaming is a request in flight, never idle,
// however long it takes.
func TestKeepAliveDoesNotCutSlowResponse(t *testing.T) {
	forTunnels(t, func(t *testing.T, m tunnelMode) {
		o := newOrigin(t, m, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			for i := range 12 {
				fmt.Fprintf(w, "data: %d\n\n", i)
				w.(http.Flusher).Flush()
				time.Sleep(tick)
			}
		}))
		r := newSOCKSRig(t, o, withKeepAlive(testIdle), withStreamIdle(testIdle))
		c := openVia(t, r, o, m)
		c.head("GET", "/events")
		_, body := c.response(t)
		if n := strings.Count(body, "data: "); n != 12 {
			t.Fatalf("%d events: %q", n, body)
		}
	})
}

// The keep-alive deadline covers waiting for a request head only, not the
// body after it.
func TestKeepAliveDeadlineClearedForBody(t *testing.T) {
	forTunnels(t, func(t *testing.T, m tunnelMode) {
		o := newOrigin(t, m, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			fmt.Fprintf(w, "%d:%s", len(b), b)
		}))
		r := newSOCKSRig(t, o, withKeepAlive(testIdle))
		c := openVia(t, r, o, m)
		c.head("GET", "/warm")
		c.response(t)
		c.head("POST", "/slow-upload", "Content-Length: 8")
		for _, piece := range []string{"ab", "cd", "ef", "gh"} {
			time.Sleep(testIdle / 2)
			_, _ = io.WriteString(c.conn, piece)
		}
		if resp, body := c.response(t); resp.StatusCode != 200 || body != "8:abcdefgh" {
			t.Fatalf("%d %q", resp.StatusCode, body)
		}
	})
}

// silent serves a connection by waiting for the client to end it.
func silent(c net.Conn) { _, _ = io.Copy(io.Discard, c) }

func TestStreamIdleTimeoutRawTCP(t *testing.T) {
	t.Run("silent", func(t *testing.T) {
		addr, _ := tcpServer(t, silent)
		r := newSOCKSRig(t, nil, withStreamIdle(testIdle))
		c := r.dial(t, addr)
		closedAfter(t, c, bufio.NewReader(c))
		ex := waitStream(t, r.store, capture.KindTCP)
		if !strings.Contains(ex.Error, "closed: idle timeout") {
			t.Fatalf("error %q", ex.Error)
		}
	})
	t.Run("slow stream", func(t *testing.T) {
		// Only the server talks, a byte a tick: one direction is enough.
		addr, _ := tcpServer(t, func(c net.Conn) {
			for range 15 {
				if _, err := c.Write([]byte{'.'}); err != nil {
					return
				}
				time.Sleep(tick)
			}
			_, _ = io.Copy(io.Discard, c)
		})
		r := newSOCKSRig(t, nil, withStreamIdle(testIdle))
		c := r.dial(t, addr)
		buf := make([]byte, 15)
		if _, err := io.ReadFull(c, buf); err != nil {
			t.Fatalf("slow stream cut: %v", err)
		}
		c.Close()
		if ex := waitStream(t, r.store, capture.KindTCP); ex.Error != "" {
			t.Fatalf("error %q", ex.Error)
		}
	})
	t.Run("slow client", func(t *testing.T) {
		addr, _ := tcpServer(t, echo)
		r := newSOCKSRig(t, nil, withStreamIdle(testIdle))
		c := r.dial(t, addr)
		buf := make([]byte, 1)
		for range 15 {
			_, _ = c.Write([]byte{'x'})
			if _, err := io.ReadFull(c, buf); err != nil {
				t.Fatalf("slow echo cut: %v", err)
			}
			time.Sleep(tick)
		}
	})
	t.Run("off", func(t *testing.T) {
		addr, _ := tcpServer(t, silent)
		r := newSOCKSRig(t, nil, withStreamIdle(0))
		c := r.dial(t, addr)
		stillOpen(t, c, bufio.NewReader(c), 3*testIdle)
	})
}

func TestStreamIdleTimeoutPassthrough(t *testing.T) {
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer origin.Close()
	pinned := x509.NewCertPool()
	pinned.AddCert(origin.Certificate())
	list, _ := NewPassthrough([]string{"example.com"})
	r := newSOCKSRig(t, origin, func(s *Server) { s.Passthrough = list }, withStreamIdle(testIdle))
	ou, _ := url.Parse(origin.URL)
	tc := tls.Client(r.dial(t, ou.Host), &tls.Config{RootCAs: pinned, ServerName: "example.com", MinVersion: tls.VersionTLS12})
	if err := tc.Handshake(); err != nil {
		t.Fatal(err)
	}
	closedAfter(t, tc, bufio.NewReader(tc))
	ex := waitStream(t, r.store, capture.KindTCP)
	if !ex.Stream.Passthrough || !strings.Contains(ex.Error, "closed: idle timeout") {
		t.Fatalf("passthrough %v, error %q", ex.Stream.Passthrough, ex.Error)
	}
}

// wsOpen upgrades to a WebSocket at origin through the rig: in a CONNECT
// tunnel to a TLS origin, as a plain proxy request otherwise.
func wsOpen(t *testing.T, r *socksRig, origin *httptest.Server) (net.Conn, *bufio.Reader) {
	t.Helper()
	ou, _ := url.Parse(origin.URL)
	raw, err := net.Dial("tcp", r.addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	_ = raw.SetDeadline(time.Now().Add(10 * time.Second))
	conn, target := raw, origin.URL+"/ws"
	if origin.TLS != nil {
		_, _ = io.WriteString(raw, "CONNECT "+ou.Host+" HTTP/1.1\r\nHost: "+ou.Host+"\r\n\r\n")
		var b [39]byte
		if _, err := io.ReadFull(raw, b[:]); err != nil {
			t.Fatal(err)
		}
		conn = tls.Client(raw, &tls.Config{RootCAs: r.pool, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12})
		target = "/ws"
	}
	_, _ = io.WriteString(conn, upgradeRequest(target, ou.Host))
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil || resp.StatusCode != 101 {
		t.Fatalf("handshake: %v %v", resp, err)
	}
	return conn, br
}

// wsPushOrigin upgrades, then sends n text frames a tick apart while the
// client says nothing, then waits for the client to leave.
func wsPushOrigin(n int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		conn, brw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		for i := range n {
			if _, err := conn.Write(wsFrame(wsOpText, true, false, false, []byte(fmt.Sprint(i)))); err != nil {
				return
			}
			time.Sleep(tick)
		}
		_, _ = io.Copy(io.Discard, brw)
	}
}

func TestStreamIdleTimeoutWebSocket(t *testing.T) {
	forBoth(t, func(t *testing.T, tlsOrigin bool) {
		m := tunnelMode{tls: tlsOrigin}
		t.Run("silent", func(t *testing.T) {
			o := newOrigin(t, m, wsPushOrigin(0))
			r := newSOCKSRig(t, o, withStreamIdle(testIdle))
			c, br := wsOpen(t, r, o)
			closedAfter(t, c, br)
			ex := waitStream(t, r.store, capture.KindWS)
			if !strings.Contains(ex.Error, "closed: idle timeout") {
				t.Fatalf("error %q", ex.Error)
			}
		})
		t.Run("server pushes", func(t *testing.T) {
			o := newOrigin(t, m, wsPushOrigin(12))
			r := newSOCKSRig(t, o, withStreamIdle(testIdle))
			_, br := wsOpen(t, r, o)
			for i := range 12 {
				if _, p, err := readWSFrame(br); err != nil || string(p) != fmt.Sprint(i) {
					t.Fatalf("frame %d: %q %v", i, p, err)
				}
			}
		})
	})
}

// A 101 to another protocol is spliced uncaptured, and closed when idle
// too.
func TestStreamIdleTimeoutOtherUpgrade(t *testing.T) {
	o := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, brw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: other\r\nConnection: Upgrade\r\n\r\n")
		_, _ = io.Copy(io.Discard, brw)
	}))
	defer o.Close()
	ou, _ := url.Parse(o.URL)
	r := newSOCKSRig(t, o, withStreamIdle(testIdle))
	c, err := net.Dial("tcp", r.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = io.WriteString(c, "GET "+o.URL+"/x HTTP/1.1\r\nHost: "+ou.Host+"\r\nConnection: Upgrade\r\nUpgrade: other\r\n\r\n")
	br := bufio.NewReader(c)
	if resp, err := http.ReadResponse(br, nil); err != nil || resp.StatusCode != 101 {
		t.Fatalf("handshake: %v %v", resp, err)
	}
	closedAfter(t, c, br)
}

func TestIdleWatch(t *testing.T) {
	var none *idleWatch // d <= 0
	if newIdleWatch(0, func() { t.Fatal("fired") }) != nil {
		t.Fatal("a zero timeout made a watch")
	}
	none.touch()
	none.stop()

	fired := make(chan time.Time, 1)
	start := time.Now()
	w := newIdleWatch(150*time.Millisecond, func() { fired <- time.Now() })
	for range 6 { // touched for ~300 ms: never quiet for 150 ms
		time.Sleep(50 * time.Millisecond)
		w.touch()
	}
	select {
	case at := <-fired:
		if el := at.Sub(start); el < 400*time.Millisecond {
			t.Fatalf("fired after %v while touched", el)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("never fired")
	}

	w = newIdleWatch(50*time.Millisecond, func() { fired <- time.Now() })
	w.stop()
	select {
	case <-fired:
		t.Fatal("fired after stop")
	case <-time.After(150 * time.Millisecond):
	}
}
