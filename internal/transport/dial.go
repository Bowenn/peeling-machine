package transport

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Dialer is the raw-connection half of the upstream seam: the TCP streams
// the proxy forwards without parsing them as HTTP (raw tunnels, TLS
// passthrough) and the UDP flows of SOCKS5 UDP ASSOCIATE. Every
// RoundTripper this package builds implements it with the same routing as
// its RoundTrip (direct, an HTTP upstream via CONNECT, a SOCKS5 upstream,
// per-host rules), and GuardSelf applies its checks to it as well. network
// is "tcp" or "udp"; UDP only goes direct.
type Dialer interface {
	DialContext(ctx context.Context, network, addr string) (net.Conn, error)
}

// ErrUDPUnsupported is returned for a UDP flow whose route is an HTTP or
// SOCKS5 upstream: neither carries UDP here.
var ErrUDPUnsupported = errors.New("UDP can only go direct, not through an HTTP or SOCKS5 upstream")

// Dial opens a raw connection through rt, which must implement Dialer.
func Dial(ctx context.Context, rt RoundTripper, network, addr string) (net.Conn, error) {
	d, ok := rt.(Dialer)
	if !ok {
		return nil, fmt.Errorf("the upstream (%T) cannot open raw connections", rt)
	}
	return d.DialContext(ctx, network, addr)
}

func isUDP(network string) bool { return strings.HasPrefix(network, "udp") }

// DialContext dials straight to addr; for a client on another machine the
// dialled address is checked for loopback, as Direct's RoundTrip does.
func (s *splitByClient) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	if clientIsRemote(ctx) {
		return s.remoteDial.DialContext(ctx, network, addr)
	}
	return s.localDial.DialContext(ctx, network, addr)
}

// httpUpstream is HTTP(): an http.Transport using the upstream proxy, which
// also tunnels raw connections with CONNECT.
type httpUpstream struct {
	*http.Transport
	proxy     *url.URL
	handshake time.Duration // bounds DialContext's connect, TLS and CONNECT
}

// DialContext asks the upstream proxy for a CONNECT tunnel to addr.
func (h *httpUpstream) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	if isUDP(network) {
		return nil, ErrUDPUnsupported
	}
	ctx, cancel := context.WithTimeout(ctx, h.handshake)
	defer cancel()
	d := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", h.proxyAddr())
	if err != nil {
		return nil, fmt.Errorf("upstream proxy: %w", err)
	}
	if h.proxy.Scheme == "https" {
		tc := tls.Client(conn, &tls.Config{MinVersion: tls.VersionTLS12, ServerName: h.proxy.Hostname()})
		if err := tc.HandshakeContext(ctx); err != nil {
			conn.Close()
			return nil, fmt.Errorf("upstream proxy: %w", err)
		}
		conn = tc
	}
	stop := context.AfterFunc(ctx, func() { conn.SetDeadline(time.Unix(1, 0)) })
	defer stop()
	req := &http.Request{Method: http.MethodConnect, URL: &url.URL{Opaque: addr}, Host: addr, Header: http.Header{}}
	if u := h.proxy.User; u != nil {
		pw, _ := u.Password()
		req.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(u.Username()+":"+pw)))
	}
	if err := req.Write(conn); err != nil {
		conn.Close()
		return nil, fmt.Errorf("upstream proxy: %w", err)
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("upstream proxy: %w", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		conn.Close()
		return nil, fmt.Errorf("upstream proxy refused CONNECT %s: %s", addr, resp.Status)
	}
	if !stop() {
		conn.Close()
		return nil, ctx.Err()
	}
	if br.Buffered() > 0 {
		return &bufferedConn{Conn: conn, r: br}, nil
	}
	return conn, nil
}

func (h *httpUpstream) proxyAddr() string {
	if h.proxy.Port() != "" {
		return h.proxy.Host
	}
	port := "80"
	if h.proxy.Scheme == "https" {
		port = "443"
	}
	return net.JoinHostPort(h.proxy.Hostname(), port)
}

// bufferedConn reads what a bufio.Reader already took off the conn first.
type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (b *bufferedConn) Read(p []byte) (int, error) { return b.r.Read(p) }
func (b *bufferedConn) NetConn() net.Conn          { return b.Conn }

// socksUpstream is SOCKS5(): an http.Transport dialing through the SOCKS5
// proxy, which dials raw TCP connections the same way.
type socksUpstream struct {
	*http.Transport
	dial func(ctx context.Context, network, addr string) (net.Conn, error)
}

func (s *socksUpstream) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	if isUDP(network) {
		return nil, ErrUDPUnsupported
	}
	return s.dial(ctx, network, addr)
}

// DialContext dispatches by addr's host, like RoundTrip.
func (rs *Ruleset) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	for i := range rs.Rules {
		if hostGlobMatch(rs.Rules[i].HostGlob, host) {
			return Dial(ctx, rs.Rules[i].rt, network, addr)
		}
	}
	return Dial(ctx, rs.Default, network, addr)
}

// DialContext uses the current ruleset.
func (w *WatchedRules) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	return w.cur.Load().DialContext(ctx, network, addr)
}

// DialContext applies GuardSelf's checks to a raw connection: no TCP
// connection to our own listeners, and nothing from a client on another
// machine to this machine's loopback (by name, literal or the guard's own
// lookup).
func (g *selfGuard) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", addr, err)
	}
	if err := g.check(ctx, normHost(host), port, !isUDP(network)); err != nil {
		return nil, err
	}
	return Dial(ctx, g.rt, network, addr)
}
