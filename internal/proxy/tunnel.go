package proxy

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bowen/peeling-machine/internal/capture"
	"github.com/bowen/peeling-machine/internal/transport"
)

// A tunnel is a client connection to one destination (host:port) that the
// client opened with HTTP CONNECT or SOCKS5 CONNECT. What travels in it is
// decided by its first bytes:
//
//   - a TLS ClientHello: intercepted with a forged leaf (interceptTLS),
//     then the decrypted HTTP is served by serveTunnel; hosts on the
//     passthrough list are tunneled without decryption instead;
//   - an HTTP request line: served by serveTunnel as plain HTTP;
//   - anything else, or nothing within SniffTimeout (a protocol where the
//     server speaks first): a raw TCP stream (rawTunnel), forwarded as is
//     and recorded as a tcp exchange.

// DefaultSniffTimeout is how long a tunnel waits for the client's first
// bytes before it treats the stream as raw (server speaks first).
const DefaultSniffTimeout = 500 * time.Millisecond

type tunnelProto int

const (
	protoRaw tunnelProto = iota
	protoTLS
	protoHTTP
	protoClosed // the client left without sending anything
)

// tlsHandshakeTimeout bounds the client's TLS handshake in interceptTLS, so
// a client that sends the first byte of a ClientHello and stalls is not
// kept forever (tunnel contexts have no deadline).
const tlsHandshakeTimeout = 30 * time.Second

// sniffLimit is how many bytes sniff looks at to recognize HTTP.
const sniffLimit = 24

// tunnel routes a CONNECT tunnel by its first bytes (see above).
func (s *Server) tunnel(ctx context.Context, conn net.Conn, authority string) {
	conn, proto := sniff(conn, s.sniffTimeout())
	switch proto {
	case protoTLS:
		s.interceptTLS(ctx, conn, authority)
	case protoHTTP:
		s.serveTunnel(ctx, conn, "http", authority)
	case protoRaw:
		s.rawTunnel(ctx, conn, authority, capture.StreamInfo{})
	}
}

func (s *Server) sniffTimeout() time.Duration {
	if s.SniffTimeout > 0 {
		return s.SniffTimeout
	}
	return DefaultSniffTimeout
}

// sniff peeks at the first bytes of c, waiting at most wait for the first
// one. The returned conn replays what was peeked.
func sniff(c net.Conn, wait time.Duration) (net.Conn, tunnelProto) {
	br := bufio.NewReader(c)
	deadline := time.Now().Add(wait)
	_ = c.SetReadDeadline(deadline)
	defer c.SetReadDeadline(time.Time{})
	b, err := br.Peek(1)
	if err != nil {
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return withReader(c, br), protoRaw // the server speaks first
		}
		return c, protoClosed
	}
	if b[0] == 0x16 { // TLS record type: handshake
		return withReader(c, br), protoTLS
	}
	// An HTTP request line: METHOD SP ( "/" | "*" | "http" ). Read more of
	// it while it still looks like one.
	for n := 1; ; n++ {
		peek, err := br.Peek(min(max(n, br.Buffered()), sniffLimit))
		switch looksLikeHTTP(peek) {
		case httpYes:
			return withReader(c, br), protoHTTP
		case httpNo:
			return withReader(c, br), protoRaw
		}
		if err != nil || len(peek) >= sniffLimit {
			return withReader(c, br), protoRaw
		}
	}
}

type httpVerdict int

const (
	httpMaybe httpVerdict = iota
	httpYes
	httpNo
)

// looksLikeHTTP judges the start of a stream: an upper-case method token
// (but not the HTTP/2 preface's PRI, which serveTunnel can't speak), a
// space, then an origin-form path, "*" or an absolute URL.
func looksLikeHTTP(b []byte) httpVerdict {
	for i, c := range b {
		switch {
		case c >= 'A' && c <= 'Z' || c == '-' || c == '_':
			if i >= 16 {
				return httpNo
			}
		case c == ' ' && i >= 3:
			if string(b[:i]) == "PRI" {
				return httpNo
			}
			if i+1 >= len(b) {
				return httpMaybe
			}
			switch b[i+1] {
			case '/', '*', 'h':
				return httpYes
			}
			return httpNo
		default:
			return httpNo
		}
	}
	return httpMaybe
}

// interceptTLS terminates the client's TLS with a leaf forged for its SNI
// and serves the decrypted HTTP; a host on the passthrough list is
// tunneled undecrypted instead.
func (s *Server) interceptTLS(ctx context.Context, conn net.Conn, authority string) {
	host, _, err := net.SplitHostPort(authority)
	if err != nil {
		host = authority
	}
	if s.Passthrough.Active() {
		var hello *tls.ClientHelloInfo
		hello, conn = readClientHello(conn)
		sni := ""
		if hello != nil {
			sni = hello.ServerName
		}
		if s.Passthrough.Match(authority, sni) {
			s.rawTunnel(ctx, conn, authority, capture.StreamInfo{SNI: sni, Passthrough: true})
			return
		}
	}
	tlsConf := &tls.Config{
		MinVersion: tls.VersionTLS12,
		GetCertificate: func(chi *tls.ClientHelloInfo) (*tls.Certificate, error) {
			name := chi.ServerName
			if name == "" {
				name = host
			}
			return s.CA.LeafFor(name)
		},
	}
	tlsConn := tls.Server(conn, tlsConf)
	_ = conn.SetDeadline(time.Now().Add(tlsHandshakeTimeout))
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		s.Logger.Debug("tls handshake", "host", host, "err", err)
		return
	}
	_ = conn.SetDeadline(time.Time{})
	defer tlsConn.Close()
	s.serveTunnel(ctx, tlsConn, "https", authority)
}

// rawTunnel connects to authority through the upstream seam and forwards
// bytes both ways untouched, recording them as a tcp exchange: each read
// as a message, unless info says it is a TLS passthrough (byte counts
// only).
func (s *Server) rawTunnel(ctx context.Context, client net.Conn, authority string, info capture.StreamInfo) {
	ex := s.Store.BeginStream(capture.KindTCP, "tcp", authority, info)
	up, err := transport.Dial(ctx, s.Upstream, "tcp", authority)
	if err != nil {
		s.Store.SetError(ex, err)
		s.Store.Finish(ex)
		abortConn(client)
		return
	}
	s.Store.OpenStream(ex, capture.KindTCP)
	s.pipe(ex, client, up, !info.Passthrough)
	s.recordCut(trackedFrom(ctx), ex)
	s.Store.Finish(ex)
}

func (s *Server) messageLimit() capture.MessageLimit {
	return capture.MessageLimit{Bytes: s.BodyCap, Count: s.MessageCap}
}

// pipe forwards bytes between client and up until both directions end,
// recording each read on ex (as a message when record is set). An end of
// stream is passed on as a half-close, so the other direction keeps
// flowing. An upstream failure resets the client connection and is the
// exchange's error; any other failure closes both sides. pipe closes both
// conns before it returns.
func (s *Server) pipe(ex *capture.Exchange, client, up net.Conn, record bool) {
	lim := s.messageLimit()
	var torn atomic.Bool
	var once sync.Once
	// teardown ends both sides once, recording why: an upstream failure
	// resets the client, an idle timeout closes it.
	teardown := func(why error, resetClient bool) {
		once.Do(func() {
			torn.Store(true)
			if why != nil {
				s.Store.SetError(ex, why)
			}
			if resetClient {
				abortConn(client)
			} else {
				client.Close()
			}
			up.Close()
		})
	}
	idle := newIdleWatch(s.StreamIdleTimeout, func() { teardown(idleErr(s.StreamIdleTimeout), false) })
	defer idle.stop()
	relay := func(dst, src net.Conn, from string) {
		buf := make([]byte, 32<<10)
		for {
			n, err := src.Read(buf)
			if n > 0 {
				idle.touch()
				// Record before forwarding: once dst has the bytes, the
				// other side may answer, and its reply must not be
				// recorded first.
				var msgs []capture.Message
				if record {
					msgs = []capture.Message{{Size: n, Data: buf[:n]}}
				}
				s.Store.AddStreamData(ex, from, n, msgs, lim)
				if _, werr := dst.Write(buf[:n]); werr != nil {
					teardown(nil, false)
					return
				}
				idle.touch()
			}
			if err == io.EOF {
				closeWrite(dst)
				return
			}
			if err != nil {
				if from == capture.FromServer && !torn.Load() {
					teardown(err, true)
				} else {
					teardown(nil, false)
				}
				return
			}
		}
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); relay(up, client, capture.FromClient) }()
	go func() { defer wg.Done(); relay(client, up, capture.FromServer) }()
	wg.Wait()
	teardown(nil, false)
}
