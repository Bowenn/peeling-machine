package proxy

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bowen/peeling-machine/internal/breakpoint"
	"github.com/bowen/peeling-machine/internal/capture"
	"github.com/bowen/peeling-machine/internal/rewrite"
)

// A tunnel mode is one way a client reaches an origin inside a tunnel:
// HTTP CONNECT or SOCKS5 CONNECT, carrying TLS (intercepted) or plain HTTP.
type tunnelMode struct {
	name  string
	socks bool
	tls   bool
}

var tunnelModes = []tunnelMode{
	{"connect-tls", false, true},
	{"connect-http", false, false},
	{"socks5-tls", true, true},
	{"socks5-http", true, false},
}

// forTunnels runs f once per tunnel mode.
func forTunnels(t *testing.T, f func(t *testing.T, m tunnelMode)) {
	for _, m := range tunnelModes {
		t.Run(m.name, func(t *testing.T) { f(t, m) })
	}
}

// newOrigin serves h over TLS or plain HTTP, as m needs.
func newOrigin(t *testing.T, m tunnelMode, h http.Handler) *httptest.Server {
	t.Helper()
	var o *httptest.Server
	if m.tls {
		o = httptest.NewTLSServer(h)
	} else {
		o = httptest.NewServer(h)
	}
	t.Cleanup(o.Close)
	return o
}

// withHolds gives the rig a breakpoint manager.
func withHolds(timeout time.Duration) rigOpt {
	return func(s *Server) { s.Breakpoints = breakpoint.NewManager(timeout) }
}

// withRules gives the rig rewrite rules (a rules file body).
func withRules(t *testing.T, rules string) rigOpt {
	return func(s *Server) {
		s.Rewrites = rewrite.NewManager()
		parsed, err := rewrite.ParseFile([]byte(rules))
		if err != nil {
			t.Fatalf("rules: %v", err)
		}
		if _, _, err := s.Rewrites.Put(parsed, 0); err != nil {
			t.Fatal(err)
		}
	}
}

// openVia opens a tunnel to origin through the rig the way m says.
func openVia(t *testing.T, r *socksRig, origin *httptest.Server, m tunnelMode) *rawClient {
	t.Helper()
	ou, _ := url.Parse(origin.URL)
	var raw net.Conn
	if m.socks {
		raw = r.dial(t, ou.Host)
	} else {
		c, err := net.Dial("tcp", r.addr)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		raw = c
		_, _ = io.WriteString(raw, "CONNECT "+ou.Host+" HTTP/1.1\r\nHost: "+ou.Host+"\r\n\r\n")
		var b [39]byte // "HTTP/1.1 200 Connection Established\r\n\r\n"
		if _, err := io.ReadFull(raw, b[:]); err != nil || !strings.HasPrefix(string(b[:]), "HTTP/1.1 200") {
			t.Fatalf("CONNECT: %q %v", b, err)
		}
	}
	_ = raw.SetDeadline(time.Now().Add(10 * time.Second))
	conn := raw
	if m.tls {
		conn = tls.Client(raw, &tls.Config{RootCAs: r.pool, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12})
	}
	return &rawClient{conn: conn, br: bufio.NewReader(conn), host: ou.Host}
}

// waitHeldOn waits until m holds n items.
func waitHeldOn(t *testing.T, m *breakpoint.Manager, n int) []breakpoint.Item {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if items := m.List(); len(items) >= n {
			return items
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("want %d held, got %d", n, len(m.List()))
	return nil
}

// doneWithin waits up to d for the store's first exchange to finish.
func doneWithin(t *testing.T, store capture.Store, d time.Duration) *capture.Exchange {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if exs := store.List(0); len(exs) > 0 && exs[len(exs)-1].State == capture.StateDone {
			return exs[len(exs)-1]
		}
		time.Sleep(5 * time.Millisecond)
	}
	exs := store.List(0)
	if len(exs) == 0 {
		t.Fatalf("no exchange after %v", d)
	}
	t.Fatalf("exchange still %q after %v", exs[len(exs)-1].State, d)
	return nil
}

func TestTunnelClientGoneDuringRequestHold(t *testing.T) {
	forTunnels(t, func(t *testing.T, m tunnelMode) {
		o := newRecordingOrigin(t, m.tls)
		r := newSOCKSRig(t, o.Server, withHolds(time.Minute))
		if _, err := r.srv.Breakpoints.AddRule(breakpoint.Rule{Enabled: true, Phase: breakpoint.PhaseRequest}); err != nil {
			t.Fatal(err)
		}
		c := openVia(t, r, o.Server, m)
		c.head("GET", "/gone")
		waitHeldOn(t, r.srv.Breakpoints, 1)
		c.conn.Close()
		ex := doneWithin(t, r.store, 3*time.Second)
		if len(ex.Holds) != 1 || ex.Holds[0].Outcome != "client_gone" {
			t.Fatalf("holds %+v", ex.Holds)
		}
		if !strings.Contains(ex.Error, "client went away") {
			t.Fatalf("error %q", ex.Error)
		}
		if n := len(r.srv.Breakpoints.List()); n != 0 {
			t.Fatalf("%d still held", n)
		}
		time.Sleep(50 * time.Millisecond)
		if seen := o.order(); len(seen) != 0 {
			t.Fatalf("origin saw %v", seen)
		}
	})
}

func TestTunnelClientGoneDuringResponseHold(t *testing.T) {
	forTunnels(t, func(t *testing.T, m tunnelMode) {
		o := newRecordingOrigin(t, m.tls)
		r := newSOCKSRig(t, o.Server, withHolds(time.Minute))
		if _, err := r.srv.Breakpoints.AddRule(breakpoint.Rule{Enabled: true, Phase: breakpoint.PhaseResponse}); err != nil {
			t.Fatal(err)
		}
		c := openVia(t, r, o.Server, m)
		c.head("GET", "/gone")
		waitHeldOn(t, r.srv.Breakpoints, 1)
		c.conn.Close()
		ex := doneWithin(t, r.store, 3*time.Second)
		if len(ex.Holds) != 1 || ex.Holds[0].Outcome != "client_gone" {
			t.Fatalf("holds %+v", ex.Holds)
		}
		if !strings.Contains(ex.Error, "client went away") {
			t.Fatalf("error %q", ex.Error)
		}
	})
}

func TestTunnelClientGoneDuringDelay(t *testing.T) {
	for _, phase := range []string{"request", "response"} {
		t.Run(phase, func(t *testing.T) {
			forTunnels(t, func(t *testing.T, m tunnelMode) {
				o := newRecordingOrigin(t, m.tls)
				r := newSOCKSRig(t, o.Server, withRules(t, `{"rules":[{"actions":[{"type":"delay","phase":"`+phase+`","ms":30000}]}]}`))
				c := openVia(t, r, o.Server, m)
				c.head("GET", "/slow")
				time.Sleep(150 * time.Millisecond)
				c.conn.Close()
				ex := doneWithin(t, r.store, 3*time.Second)
				if !strings.Contains(ex.Error, "client went away") {
					t.Fatalf("error %q", ex.Error)
				}
				if phase == "request" {
					time.Sleep(50 * time.Millisecond)
					if seen := o.order(); len(seen) != 0 {
						t.Fatalf("origin saw %v", seen)
					}
				}
			})
		})
	}
}

// bigOrigin answers with size bytes.
func bigOrigin(size int) http.Handler {
	payload := bytes.Repeat([]byte("b"), size)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(size))
		_, _ = w.Write(payload)
	})
}

func TestTunnelClientGoneDuringThrottle(t *testing.T) {
	forTunnels(t, func(t *testing.T, m tunnelMode) {
		o := newOrigin(t, m, bigOrigin(64<<10))
		r := newSOCKSRig(t, o, withRules(t, `{"rules":[{"actions":[{"type":"bandwidth","kbps":1}]}]}`))
		c := openVia(t, r, o, m)
		c.head("GET", "/big")
		if _, err := c.br.ReadString('\n'); err != nil {
			t.Fatal(err)
		}
		// Half-close: gone for the proxy (as for net/http), while writes to
		// the client still succeed, so only the throttle's wait can end.
		halfClose(t, c.conn)
		ex := doneWithin(t, r.store, 3*time.Second)
		if !strings.Contains(ex.Error, "client went away") {
			t.Fatalf("error %q", ex.Error)
		}
	})
}

// halfClose shuts c's sending side (close_notify under TLS).
func halfClose(t *testing.T, c net.Conn) {
	t.Helper()
	switch c := c.(type) {
	case *tls.Conn:
		if err := c.CloseWrite(); err != nil {
			t.Fatal(err)
		}
	case interface{ CloseWrite() error }:
		if err := c.CloseWrite(); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatalf("%T cannot half-close", c)
	}
}

// The plain path noticed a leaving client already during request holds
// (TestClientGoneWhileHeld); the response hold, delays and throttles too.
func TestClientGoneDuringResponseHold(t *testing.T) {
	o := newRecordingOrigin(t, false)
	r := newHoldRig(t, o.Server, time.Minute)
	r.rule(t, breakpoint.Rule{Phase: breakpoint.PhaseResponse})
	c := r.client()
	c.Timeout = 300 * time.Millisecond
	if g := recv(t, r.get(c, "GET", o.URL+"/gone", "")); g.err == nil {
		t.Fatal("expected client timeout")
	}
	ex := doneWithin(t, r.store, 3*time.Second)
	if len(ex.Holds) != 1 || ex.Holds[0].Outcome != "client_gone" {
		t.Fatalf("holds %+v", ex.Holds)
	}
}

func TestClientGoneDuringDelay(t *testing.T) {
	for _, phase := range []string{"request", "response"} {
		t.Run(phase, func(t *testing.T) {
			o := newRecordingOrigin(t, false)
			r := newRewriteRig(t, o.Server, 1<<20, `{"rules":[{"actions":[{"type":"delay","phase":"`+phase+`","ms":30000}]}]}`)
			c := r.client()
			c.Timeout = 300 * time.Millisecond
			if g := recv(t, r.get(c, "GET", o.URL+"/slow", "")); g.err == nil {
				t.Fatal("expected client timeout")
			}
			ex := doneWithin(t, r.store, 3*time.Second)
			if !strings.Contains(ex.Error, "client went away") {
				t.Fatalf("error %q", ex.Error)
			}
			if phase == "request" {
				if seen := o.order(); len(seen) != 0 {
					t.Fatalf("origin saw %v", seen)
				}
			}
		})
	}
}

func TestClientGoneDuringThrottle(t *testing.T) {
	o := httptest.NewServer(bigOrigin(64 << 10))
	t.Cleanup(o.Close)
	r := newRewriteRig(t, o, 1<<20, `{"rules":[{"actions":[{"type":"bandwidth","kbps":1}]}]}`)
	c := openTunnelOrPlain(t, r, o)
	c.head("GET", "/big")
	if _, err := c.br.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	c.conn.Close()
	ex := doneWithin(t, r.store, 3*time.Second)
	if ex.Error == "" {
		t.Fatal("throttled exchange of a gone client recorded no error")
	}
}

// Two requests sent in one write reach the origin and come back in order:
// the byte the watch reads ahead belongs to the second one.
func TestTunnelPipelinedRequestsSurviveWatch(t *testing.T) {
	forTunnels(t, func(t *testing.T, m tunnelMode) {
		o := newRecordingOrigin(t, m.tls)
		r := newSOCKSRig(t, o.Server, withHolds(time.Minute), withRules(t, `{"rules":[{"match":{"path":"/one"},"actions":[{"type":"delay","ms":150}]}]}`))
		c := openVia(t, r, o.Server, m)
		req := func(p string) string { return "GET " + p + " HTTP/1.1\r\nHost: " + c.host + "\r\n\r\n" }
		_, _ = io.WriteString(c.conn, req("/one")+req("/two"))
		for _, want := range []string{"origin:/one", "origin:/two"} {
			resp, body := c.response(t)
			if resp.StatusCode != 200 || body != want {
				t.Fatalf("got %d %q, want %q", resp.StatusCode, body, want)
			}
		}
	})
}

// A held upload larger than the capture cap (its rest still unread while
// the watch runs) reaches the origin whole once released, and the tunnel
// goes on.
func TestTunnelLargeHeldUploadIntact(t *testing.T) {
	forTunnels(t, func(t *testing.T, m tunnelMode) {
		var mu sync.Mutex
		var got []byte
		o := newOrigin(t, m, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			mu.Lock()
			got = b
			mu.Unlock()
			_, _ = io.WriteString(w, "ok")
		}))
		r := newSOCKSRig(t, o, withHolds(time.Minute), func(s *Server) { s.BodyCap = 1024 })
		if _, err := r.srv.Breakpoints.AddRule(breakpoint.Rule{Enabled: true, Phase: breakpoint.PhaseRequest, Path: "/up"}); err != nil {
			t.Fatal(err)
		}
		c := openVia(t, r, o, m)
		body := make([]byte, 256<<10)
		for i := range body {
			body[i] = byte(i % 251)
		}
		c.head("POST", "/up", fmt.Sprintf("Content-Length: %d", len(body)))
		go func() { _, _ = c.conn.Write(body) }()
		item := waitHeldOn(t, r.srv.Breakpoints, 1)[0]
		time.Sleep(200 * time.Millisecond)
		if _, err := r.srv.Breakpoints.Release(item.ID, nil); err != nil {
			t.Fatal(err)
		}
		resp, text := c.response(t)
		if resp.StatusCode != 200 || text != "ok" {
			t.Fatalf("got %d %q", resp.StatusCode, text)
		}
		mu.Lock()
		same := bytes.Equal(got, body)
		mu.Unlock()
		if !same {
			t.Fatalf("origin got %d bytes, not the upload", len(got))
		}
		c.head("GET", "/again")
		if resp, text := c.response(t); resp.StatusCode != 200 || text != "ok" {
			t.Fatalf("second request: %d %q", resp.StatusCode, text)
		}
	})
}

// Shutdown that has to cut a tunnel whose request is held ends the hold at
// once, and the exchange says the proxy cut it.
func TestShutdownEndsTunneledHold(t *testing.T) {
	o := newRecordingOrigin(t, true)
	r := newSOCKSRig(t, o.Server, withHolds(time.Minute))
	if _, err := r.srv.Breakpoints.AddRule(breakpoint.Rule{Enabled: true, Phase: breakpoint.PhaseRequest}); err != nil {
		t.Fatal(err)
	}
	c := openVia(t, r, o.Server, tunnelModes[0])
	c.head("GET", "/held")
	waitHeldOn(t, r.srv.Breakpoints, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := r.srv.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Shutdown: %v", err)
	}
	if el := time.Since(start); el > 3*time.Second {
		t.Fatalf("Shutdown took %v", el)
	}
	ex := doneWithin(t, r.store, time.Second)
	if ex.Error != ErrShutdownCut.Error() {
		t.Fatalf("error %q", ex.Error)
	}
	if len(o.order()) != 0 {
		t.Fatal("cut request reached the origin")
	}
}
