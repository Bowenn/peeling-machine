package transport

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// echoServer accepts TCP connections, writes greeting (a server-first
// banner) and echoes what it reads.
func echoServer(t *testing.T, greeting string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				if greeting != "" {
					c.Write([]byte(greeting))
				}
				io.Copy(c, c)
			}()
		}
	}()
	return ln.Addr().String()
}

// connectProxy is a minimal HTTP proxy that only tunnels CONNECT; it
// records each target and Proxy-Authorization, and greets the tunnel with
// early bytes when asked (they must reach the caller, not be lost in a
// buffer).
type connectProxy struct {
	mu      sync.Mutex
	targets []string
	auth    []string
}

func (p *connectProxy) start(t *testing.T) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				req, err := http.ReadRequest(bufio.NewReader(c))
				if err != nil || req.Method != http.MethodConnect {
					return
				}
				p.mu.Lock()
				p.targets = append(p.targets, req.Host)
				p.auth = append(p.auth, req.Header.Get("Proxy-Authorization"))
				p.mu.Unlock()
				up, err := net.Dial("tcp", req.Host)
				if err != nil {
					c.Write([]byte("HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n"))
					return
				}
				defer up.Close()
				c.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))
				go io.Copy(up, c)
				io.Copy(c, up)
			}()
		}
	}()
	return ln.Addr().String()
}

func (p *connectProxy) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.targets)
}

func roundTripEcho(t *testing.T, c net.Conn, greeting string) {
	t.Helper()
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	want := greeting + "ping"
	if _, err := c.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(want))
	if _, err := io.ReadFull(c, got); err != nil || string(got) != want {
		t.Fatalf("read %q (%v), want %q", got, err, want)
	}
}

func TestDialDirect(t *testing.T) {
	addr := echoServer(t, "")
	c, err := Dial(context.Background(), Direct(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	roundTripEcho(t, c, "")

	// A client on another machine never reaches loopback, even unguarded.
	ctx := WithClientAddr(context.Background(), lanClient)
	if _, err := Dial(ctx, Direct(), "tcp", addr); !errors.Is(err, ErrLoopbackFromRemote) {
		t.Fatalf("remote client to loopback: %v", err)
	}
}

func TestDialThroughHTTPUpstream(t *testing.T) {
	addr := echoServer(t, "220 hello\r\n")
	p := &connectProxy{}
	proxyAddr := p.start(t)
	rt, err := HTTP("http://alice:s3cret@" + proxyAddr)
	if err != nil {
		t.Fatal(err)
	}
	c, err := Dial(context.Background(), rt, "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	roundTripEcho(t, c, "220 hello\r\n")
	p.mu.Lock()
	targets, auth := p.targets, p.auth
	p.mu.Unlock()
	if len(targets) != 1 || targets[0] != addr {
		t.Fatalf("CONNECT targets %v, want [%s]", targets, addr)
	}
	if auth[0] != "Basic YWxpY2U6czNjcmV0" {
		t.Fatalf("Proxy-Authorization %q", auth[0])
	}

	// A refused CONNECT is an error, not a connection.
	if _, err := Dial(context.Background(), rt, "tcp", "127.0.0.1:1"); err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("refused CONNECT: %v", err)
	}
}

func TestDialUDPOnlyDirect(t *testing.T) {
	h, _ := HTTP("http://127.0.0.1:1")
	s, _ := SOCKS5("127.0.0.1:1")
	for _, rt := range []RoundTripper{h, s} {
		if _, err := Dial(context.Background(), rt, "udp", "192.0.2.1:53"); !errors.Is(err, ErrUDPUnsupported) {
			t.Errorf("%T: udp: %v", rt, err)
		}
	}
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	c, err := Dial(context.Background(), Direct(), "udp", pc.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Write([]byte("dgram"))
	buf := make([]byte, 16)
	pc.SetReadDeadline(time.Now().Add(2 * time.Second))
	if n, _, err := pc.ReadFrom(buf); err != nil || string(buf[:n]) != "dgram" {
		t.Fatalf("datagram: %q %v", buf[:n], err)
	}
	// A recordRT has no Dialer: refused, not panicking.
	if _, err := Dial(context.Background(), &recordRT{}, "tcp", "a:1"); err == nil {
		t.Fatal("dial through a RoundTripper without a Dialer")
	}
}

func TestDialRulesDispatch(t *testing.T) {
	addr := echoServer(t, "")
	p := &connectProxy{}
	proxyAddr := p.start(t)
	rs, err := parseRuleset([]byte(`{"rules":[{"match":{"host":"127.0.0.1"},"via":"http://` + proxyAddr + `"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	c, err := Dial(context.Background(), rs, "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	roundTripEcho(t, c, "")
	if p.count() != 1 {
		t.Fatalf("rule not used: %d CONNECTs", p.count())
	}
	// No rule for localhost: the default, direct.
	_, port, _ := net.SplitHostPort(addr)
	c, err = Dial(context.Background(), rs, "tcp", "localhost:"+port)
	if err != nil {
		t.Fatal(err)
	}
	roundTripEcho(t, c, "")
	if p.count() != 1 {
		t.Fatalf("default route went through the rule: %d CONNECTs", p.count())
	}
}

// recordDialer is a RoundTripper + Dialer that counts dials.
type recordDialer struct {
	recordRT
	dials int
}

func (r *recordDialer) DialContext(context.Context, string, string) (net.Conn, error) {
	r.dials++
	a, b := net.Pipe()
	b.Close()
	return a, nil
}

func TestGuardSelfDial(t *testing.T) {
	cases := []struct {
		client, network, addr string
		want                  error // nil: passes
	}{
		{"", "tcp", "127.0.0.1:9090", ErrSelfRequest},
		{"", "tcp", "localhost:8080", ErrSelfRequest},
		{"", "tcp", "[::1]:9090", ErrSelfRequest},
		{"", "udp", "127.0.0.1:9090", nil}, // our listeners are TCP
		{"", "tcp", "127.0.0.1:5432", nil}, // a local service, for a local client
		{"", "tcp", "public.test:9090", nil},
		{lanClient, "tcp", "127.0.0.1:5432", ErrLoopbackFromRemote},
		{lanClient, "udp", "localhost:53", ErrLoopbackFromRemote},
		{lanClient, "tcp", "127.0.0.1.nip.io:22", ErrLoopbackFromRemote},
		{lanClient, "udp", "mixed.test:53", ErrLoopbackFromRemote},
		{lanClient, "tcp", "public.test:443", nil},
		{lanClient, "udp", "lan.test:53", nil},
	}
	for _, c := range cases {
		inner := &recordDialer{}
		g := guardSelf(inner, newFakeDNS().lookup, "127.0.0.1:9090", "127.0.0.1:8080")
		ctx := context.Background()
		if c.client != "" {
			ctx = WithClientAddr(ctx, c.client)
		}
		conn, err := Dial(ctx, g, c.network, c.addr)
		if conn != nil {
			conn.Close()
		}
		if c.want == nil {
			if err != nil || inner.dials != 1 {
				t.Errorf("%s %s from %q: want a dial, got %v (%d dials)", c.network, c.addr, c.client, err, inner.dials)
			}
			continue
		}
		if !errors.Is(err, c.want) || inner.dials != 0 {
			t.Errorf("%s %s from %q: want %v and no dial, got %v (%d dials)", c.network, c.addr, c.client, c.want, err, inner.dials)
		}
	}
}

// silentServer accepts TCP connections and never answers.
func silentServer(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var conns []net.Conn
	t.Cleanup(func() {
		ln.Close()
		mu.Lock()
		for _, c := range conns {
			c.Close()
		}
		mu.Unlock()
	})
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
		}
	}()
	return ln.Addr().String()
}

// An upstream that accepts and never answers fails the dial after the
// handshake timeout, even with a context that never ends (tunnels have
// none).
func TestDialUpstreamHandshakeTimeout(t *testing.T) {
	silent := silentServer(t)
	h, err := newHTTP("http://"+silent, 200*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	hs, err := newHTTP("https://"+silent, 200*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	s, err := newSOCKS5(silent, 200*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	for name, rt := range map[string]RoundTripper{"http": h, "https": hs, "socks5": s} {
		done := make(chan error, 1)
		go func() {
			c, err := Dial(context.Background(), rt, "tcp", "192.0.2.1:80")
			if c != nil {
				c.Close()
			}
			done <- err
		}()
		select {
		case err := <-done:
			if err == nil {
				t.Errorf("%s: dial through a silent upstream succeeded", name)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: dial through a silent upstream still blocked after 5 s", name)
		}
	}
}

// The handshake timeout leaves no deadline on the conn it returns.
func TestDialUpstreamNoDeadlineLeft(t *testing.T) {
	addr := echoServer(t, "")
	p := &connectProxy{}
	rt, err := newHTTP("http://"+p.start(t), 200*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	c, err := Dial(context.Background(), rt, "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	time.Sleep(300 * time.Millisecond)
	if _, err := c.Write([]byte("ping")); err != nil {
		t.Fatalf("write after the handshake timeout: %v", err)
	}
	got := make([]byte, 4)
	if _, err := io.ReadFull(c, got); err != nil || string(got) != "ping" {
		t.Fatalf("read after the handshake timeout: %q %v", got, err)
	}
}
