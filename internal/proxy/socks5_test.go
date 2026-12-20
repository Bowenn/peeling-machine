package proxy

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	xproxy "golang.org/x/net/proxy"

	"github.com/bowen/peeling-machine/internal/ca"
	"github.com/bowen/peeling-machine/internal/capture"
	"github.com/bowen/peeling-machine/internal/rewrite"
	"github.com/bowen/peeling-machine/internal/transport"
)

// testUpstream is an upstream that trusts a test origin's certificate and
// also opens raw connections (transport.Dialer), as the real ones do.
type testUpstream struct {
	*http.Transport
	d net.Dialer
}

func (u *testUpstream) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	return u.d.DialContext(ctx, network, addr)
}

// socksRig is a proxy served on a real listener (Serve, so SOCKS5 is
// sniffed like in production), with a CA the clients trust.
type socksRig struct {
	srv   *Server
	store capture.Store
	addr  string
	pool  *x509.CertPool
}

type rigOpt func(*Server)

func newSOCKSRig(t *testing.T, origin *httptest.Server, opts ...rigOpt) *socksRig {
	t.Helper()
	c, err := ca.LoadOrCreate(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(c.Cert)
	up := &testUpstream{Transport: &http.Transport{ForceAttemptHTTP2: true}}
	if origin != nil && origin.TLS != nil {
		pool.AddCert(origin.Certificate())
		up.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	store := capture.NewRingStore(100)
	srv := New("", c, store, up, 1<<20, nil)
	srv.SniffTimeout = 100 * time.Millisecond
	for _, o := range opts {
		o(srv)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Shutdown(context.Background()); ln.Close() })
	return &socksRig{srv: srv, store: store, addr: ln.Addr().String(), pool: pool}
}

// httpClient goes through the rig as a SOCKS5 proxy.
func (r *socksRig) httpClient() *http.Client {
	return &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{
		Proxy:           http.ProxyURL(&url.URL{Scheme: "socks5", Host: r.addr}),
		TLSClientConfig: &tls.Config{RootCAs: r.pool, MinVersion: tls.VersionTLS12},
	}}
}

// dial opens a SOCKS5 CONNECT tunnel through the rig.
func (r *socksRig) dial(t *testing.T, target string) net.Conn {
	t.Helper()
	d, err := xproxy.SOCKS5("tcp", r.addr, nil, xproxy.Direct)
	if err != nil {
		t.Fatal(err)
	}
	c, err := d.Dial("tcp", target)
	if err != nil {
		t.Fatalf("socks dial %s: %v", target, err)
	}
	t.Cleanup(func() { c.Close() })
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	return c
}

// tcpServer serves each connection with handle; accepted counts them.
func tcpServer(t *testing.T, handle func(net.Conn)) (string, *atomic.Int32) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	var n atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			n.Add(1)
			go func() { defer c.Close(); handle(c) }()
		}
	}()
	return ln.Addr().String(), &n
}

// echo copies back what it reads, then half-closes (so a client that
// half-closes sees EOF after the last echo).
func echo(c net.Conn) {
	io.Copy(c, c)
	c.(*net.TCPConn).CloseWrite()
}

func waitStream(t *testing.T, store capture.Store, kind string) *capture.Exchange {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		p, _ := store.Search(capture.Query{Filter: capture.Filter{Kind: kind, State: "done"}})
		if len(p.Exchanges) > 0 {
			return p.Exchanges[0]
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no finished %s exchange; have %d exchanges", kind, len(store.List(0)))
	return nil
}

func TestSOCKS5HTTPSIsIntercepted(t *testing.T) {
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("secret"))
	}))
	defer origin.Close()
	rig := newSOCKSRig(t, origin)
	resp, err := rig.httpClient().Get(origin.URL + "/vault")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "secret" {
		t.Fatalf("body %q", body)
	}
	ex := waitForCapture(t, rig.store, 1)[0]
	if ex.Kind != capture.KindHTTP || ex.Scheme != "https" || ex.Path != "/vault" || string(ex.RespBody) != "secret" {
		t.Fatalf("capture %+v", ex)
	}
}

// Plain HTTP inside a SOCKS5 tunnel goes through the HTTP path, rewrites
// included.
func TestSOCKS5PlainHTTPGoesThroughRewrites(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("plain:" + r.Header.Get("X-Added")))
	}))
	defer origin.Close()
	rig := newSOCKSRig(t, origin, func(s *Server) {
		s.Rewrites = rewrite.NewManager()
		rules, err := rewrite.ParseFile([]byte(`{"rules":[{"match":{},"actions":[
			{"type":"set-header","phase":"request","name":"X-Added","value":"yes"},
			{"type":"set-header","phase":"response","name":"X-Rewritten","value":"1"}]}]}`))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.Rewrites.Put(rules, 0); err != nil {
			t.Fatal(err)
		}
	})
	resp, err := rig.httpClient().Get(origin.URL + "/p?q=1")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "plain:yes" || resp.Header.Get("X-Rewritten") != "1" {
		t.Fatalf("body %q, X-Rewritten %q", body, resp.Header.Get("X-Rewritten"))
	}
	ex := waitForCapture(t, rig.store, 1)[0]
	if ex.Kind != capture.KindHTTP || ex.Scheme != "http" || ex.Path != "/p?q=1" || len(ex.Rewrites) != 1 {
		t.Fatalf("capture %+v", ex)
	}

	// The same port still serves HTTP proxy requests.
	pu, _ := url.Parse("http://" + rig.addr)
	c := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(pu)}}
	resp, err = c.Get(origin.URL + "/via-http-proxy")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("HTTP proxy request on the SOCKS port: %d", resp.StatusCode)
	}
}

func TestSOCKS5RawStreamIsRecorded(t *testing.T) {
	addr, _ := tcpServer(t, echo)
	rig := newSOCKSRig(t, nil)
	c := rig.dial(t, addr)
	if _, err := c.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 5)
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "hello" {
		t.Fatalf("echo %q %v", buf, err)
	}
	// Half-close: the server sees EOF, and its EOF comes back.
	c.(interface{ CloseWrite() error }).CloseWrite()
	if rest, err := io.ReadAll(c); err != nil || len(rest) != 0 {
		t.Fatalf("after half-close: %q %v", rest, err)
	}
	ex := waitStream(t, rig.store, capture.KindTCP)
	if ex.Host != addr || ex.Scheme != "tcp" || ex.Error != "" || len(ex.Messages) != 2 ||
		ex.Messages[0].From != capture.FromClient || string(ex.Messages[0].Data) != "hello" ||
		ex.Messages[1].From != capture.FromServer || string(ex.Messages[1].Data) != "hello" {
		t.Fatalf("capture %+v", ex)
	}
	if ex.Stream.ClientBytes != 5 || ex.Stream.ServerBytes != 5 {
		t.Fatalf("counts %+v", ex.Stream)
	}
}

// A protocol where the server speaks first works: after SniffTimeout with
// no client bytes, the tunnel is raw.
func TestSOCKS5ServerSpeaksFirst(t *testing.T) {
	addr, _ := tcpServer(t, func(c net.Conn) {
		c.Write([]byte("220 ready\r\n"))
		echo(c)
	})
	rig := newSOCKSRig(t, nil)
	c := rig.dial(t, addr)
	br := bufio.NewReader(c)
	line, err := br.ReadString('\n')
	if err != nil || line != "220 ready\r\n" {
		t.Fatalf("banner %q %v", line, err)
	}
	c.Write([]byte("QUIT\r\n"))
	if line, err = br.ReadString('\n'); err != nil || line != "QUIT\r\n" {
		t.Fatalf("echo %q %v", line, err)
	}
	c.Close()
	ex := waitStream(t, rig.store, capture.KindTCP)
	if len(ex.Messages) < 2 || ex.Messages[0].From != capture.FromServer || string(ex.Messages[0].Data) != "220 ready\r\n" {
		t.Fatalf("messages %+v", ex.Messages)
	}
}

// HTTP CONNECT tunnels are routed the same way: raw bytes become a tcp
// exchange instead of a failed TLS handshake.
func TestConnectRawStream(t *testing.T) {
	addr, _ := tcpServer(t, echo)
	rig := newSOCKSRig(t, nil)
	c, err := net.Dial("tcp", rig.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	io.WriteString(c, "CONNECT "+addr+" HTTP/1.1\r\nHost: "+addr+"\r\n\r\n")
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, nil)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("CONNECT: %v %v", resp, err)
	}
	io.WriteString(c, "\x00\x01binary")
	buf := make([]byte, 8)
	if _, err := io.ReadFull(br, buf); err != nil || string(buf) != "\x00\x01binary" {
		t.Fatalf("echo %q %v", buf, err)
	}
	c.Close()
	ex := waitStream(t, rig.store, capture.KindTCP)
	if ex.Host != addr || len(ex.Messages) != 2 {
		t.Fatalf("capture %+v", ex)
	}
}

// Only the captured copy is capped: forwarded bytes are intact.
func TestRawStreamCaps(t *testing.T) {
	addr, _ := tcpServer(t, echo)
	rig := newSOCKSRig(t, nil, func(s *Server) { s.BodyCap = 16; s.MessageCap = 3 })
	c := rig.dial(t, addr)
	payload := bytes.Repeat([]byte("0123456789abcdef"), 64<<10) // 1 MiB
	go func() {
		c.Write(payload)
		c.(interface{ CloseWrite() error }).CloseWrite()
	}()
	got, err := io.ReadAll(c)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("forwarded %d bytes (%v), want %d intact", len(got), err, len(payload))
	}
	ex := waitStream(t, rig.store, capture.KindTCP)
	total := 0
	for _, m := range ex.Messages {
		total += len(m.Data)
	}
	if len(ex.Messages) != 3 || total > 16 || !ex.MessagesTruncated {
		t.Fatalf("captured %d messages, %d bytes, truncated=%v", len(ex.Messages), total, ex.MessagesTruncated)
	}
	if ex.Stream.ClientBytes != int64(len(payload)) || ex.Stream.ServerBytes != int64(len(payload)) {
		t.Fatalf("counts %+v, want %d each way", ex.Stream, len(payload))
	}
}

// An upstream that fails mid-stream (reset) resets the client too, and
// the exchange records the error; so does one that cannot be reached.
func TestRawUpstreamFailureSurfaces(t *testing.T) {
	addr, _ := tcpServer(t, func(c net.Conn) {
		buf := make([]byte, 4)
		io.ReadFull(c, buf)
		c.Write([]byte("part"))
		c.(*net.TCPConn).SetLinger(0) // reset
	})
	rig := newSOCKSRig(t, nil)
	c := rig.dial(t, addr)
	c.Write([]byte("ping"))
	got, err := io.ReadAll(c)
	if err == nil {
		t.Fatalf("client saw a clean end after %q; want a reset", got)
	}
	ex := waitStream(t, rig.store, capture.KindTCP)
	if ex.Error == "" {
		t.Fatalf("no error recorded: %+v", ex)
	}

	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	dead := ln.Addr().String()
	ln.Close()
	rig2 := newSOCKSRig(t, nil)
	c = rig2.dial(t, dead)
	c.Write([]byte("hi"))
	if _, err := io.ReadAll(c); err == nil {
		t.Fatal("unreachable upstream: clean end, want a reset")
	}
	ex = waitStream(t, rig2.store, capture.KindTCP)
	if ex.Error == "" || len(ex.Messages) != 0 {
		t.Fatalf("unreachable upstream: %+v", ex)
	}
}

// fakeRemote is a conn whose peer claims to be on the LAN.
type fakeRemote struct {
	net.Conn
	remote net.Addr
}

func (f fakeRemote) RemoteAddr() net.Addr { return f.remote }

// A SOCKS5 client never reaches our own ports, nor (from another
// machine) this machine's loopback: destinations go through GuardSelf.
func TestSOCKS5GuardSelf(t *testing.T) {
	api, apiHits := tcpServer(t, echo) // stands in for the API port
	svc, svcHits := tcpServer(t, echo) // a loopback-only service
	rig := newSOCKSRig(t, nil, func(s *Server) {
		s.Upstream = transport.GuardSelf(s.Upstream, api)
	})

	// Raw bytes to the API port: refused, nothing reaches it.
	c := rig.dial(t, api)
	c.Write([]byte("GET? no"))
	if _, err := io.ReadAll(c); err == nil {
		t.Fatal("tunnel to our own port ended cleanly; want a reset")
	}
	// HTTP to the API port: a 502 inside the tunnel.
	resp, err := rig.httpClient().Get("http://" + api + "/api/exchanges")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("HTTP to our own port: %d", resp.StatusCode)
	}
	if n := apiHits.Load(); n != 0 {
		t.Fatalf("own port reached %d times", n)
	}

	// A client on the LAN, to a loopback service: refused. A local one
	// gets through.
	try := func(remote string) error {
		a, b := net.Pipe()
		defer a.Close()
		go rig.srv.serveSOCKS(fakeRemote{Conn: b, remote: &net.TCPAddr{IP: net.ParseIP(remote), Port: 50000}})
		a.SetDeadline(time.Now().Add(5 * time.Second))
		d, _ := xproxy.SOCKS5("tcp", "unused", nil, pipeDialer{a})
		c, err := d.Dial("tcp", svc)
		if err != nil {
			return err
		}
		c.Write([]byte("hey!"))
		buf := make([]byte, 4)
		_, err = io.ReadFull(c, buf)
		return err
	}
	if err := try("192.168.1.20"); err == nil {
		t.Fatal("LAN client reached a loopback service")
	}
	if n := svcHits.Load(); n != 0 {
		t.Fatalf("LAN client: loopback service reached %d times", n)
	}
	if err := try("127.0.0.1"); err != nil {
		t.Fatalf("local client: %v", err)
	}
}

// pipeDialer hands out one prepared conn.
type pipeDialer struct{ c net.Conn }

func (p pipeDialer) Dial(string, string) (net.Conn, error) { return p.c, nil }

func TestSOCKS5Refusals(t *testing.T) {
	rig := newSOCKSRig(t, nil)
	talk := func(send []byte, want int) []byte {
		t.Helper()
		c, err := net.Dial("tcp", rig.addr)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(3 * time.Second))
		c.Write(send)
		got := make([]byte, want)
		if _, err := io.ReadFull(c, got); err != nil {
			t.Fatalf("reply to %x: %v", send, err)
		}
		return got
	}
	// Only username/password offered: no acceptable method.
	if got := talk([]byte{5, 1, 2}, 2); !bytes.Equal(got, []byte{5, 0xFF}) {
		t.Fatalf("auth refusal %x", got)
	}
	// BIND: command not supported.
	if got := talk([]byte{5, 1, 0, 5, 2, 0, 1, 127, 0, 0, 1, 0, 80}, 12); got[3] != socksRepCmdUnsupported {
		t.Fatalf("BIND reply %x", got)
	}
	// Unknown address type.
	if got := talk([]byte{5, 1, 0, 5, 1, 0, 9}, 12); got[3] != socksRepAtypUnsupported {
		t.Fatalf("bad atyp reply %x", got)
	}
}

func TestLooksLikeHTTP(t *testing.T) {
	for in, want := range map[string]httpVerdict{
		"GET / HTTP/1.1": httpYes, "OPTIONS * HTTP/1.1": httpYes, "PROPFIND /x": httpYes,
		"GET http://a/": httpYes, "GE": httpMaybe, "GET": httpMaybe, "GET ": httpMaybe,
		"PRI * HTTP/2.0": httpNo, "SET a b": httpNo, "get / HTTP/1.1": httpNo, "\x00\x01": httpNo,
		"PING\r\n": httpNo, "AB /": httpNo,
	} {
		if got := looksLikeHTTP([]byte(in)); got != want {
			t.Errorf("%q: %v, want %v", in, got, want)
		}
	}
}
