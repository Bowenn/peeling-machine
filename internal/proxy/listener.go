package proxy

import (
	"bufio"
	"crypto/tls"
	"errors"
	"net"
	"sync"
	"time"
)

// The proxy port speaks two protocols: HTTP proxy requests (absolute-form
// requests and CONNECT) and SOCKS5. Both are client-first, and a SOCKS5
// greeting starts with its version byte 0x05, which no HTTP request line
// can, so one peeked byte tells them apart. sniffListener sits between the
// TCP listener and the http.Server: SOCKS5 connections go to the SOCKS
// handler, everything else is handed to the http.Server as if it came
// straight from Accept.

// socksVersion is the first byte of every SOCKS5 greeting.
const socksVersion = 0x05

// firstByteTimeout bounds how long an accepted connection may stay silent
// before the proxy gives up on it.
const firstByteTimeout = time.Minute

type sniffListener struct {
	net.Listener
	socks func(net.Conn)

	conns     chan net.Conn
	done      chan struct{}
	closeOnce sync.Once

	failed  chan struct{}
	errOnce sync.Once
	err     error
}

func newSniffListener(ln net.Listener, socks func(net.Conn)) *sniffListener {
	l := &sniffListener{
		Listener: ln,
		socks:    socks,
		conns:    make(chan net.Conn),
		done:     make(chan struct{}),
		failed:   make(chan struct{}),
	}
	go l.acceptLoop()
	return l
}

func (l *sniffListener) acceptLoop() {
	var delay time.Duration
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				// Out of file descriptors and the like: back off, as
				// http.Server does.
				delay = min(max(2*delay, 5*time.Millisecond), time.Second)
				time.Sleep(delay)
				continue
			}
			l.errOnce.Do(func() { l.err = err; close(l.failed) })
			return
		}
		delay = 0
		go l.route(c)
	}
}

// route peeks the first byte of c (on its own goroutine, so a silent
// client never holds up Accept) and hands c on.
func (l *sniffListener) route(c net.Conn) {
	_ = c.SetReadDeadline(time.Now().Add(firstByteTimeout))
	br := bufio.NewReader(c)
	b, err := br.Peek(1)
	_ = c.SetReadDeadline(time.Time{})
	if err != nil {
		c.Close()
		return
	}
	pc := withReader(c, br)
	if b[0] == socksVersion {
		l.socks(pc)
		return
	}
	select {
	case l.conns <- pc:
	case <-l.done:
		c.Close()
	}
}

func (l *sniffListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.failed:
		return nil, l.err
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *sniffListener) Close() error {
	var err error
	l.closeOnce.Do(func() {
		close(l.done)
		err = l.Listener.Close()
	})
	return err
}

// peekedConn is a conn whose first bytes were already read off it: Read
// returns them (prefix) before reading on.
type peekedConn struct {
	net.Conn
	prefix []byte
}

func (p *peekedConn) Read(b []byte) (int, error) {
	if len(p.prefix) > 0 {
		n := copy(b, p.prefix)
		p.prefix = p.prefix[n:]
		return n, nil
	}
	return p.Conn.Read(b)
}

// NetConn is the conn underneath (for closeWrite / abortConn).
func (p *peekedConn) NetConn() net.Conn { return p.Conn }

// withReader returns c reading what r holds first, when r has bytes taken
// off c (a bufio.Reader left over from a hijack or a sniff); else c. Only
// the buffered bytes are kept, not r: a bufio.Reader whose Peek timed out
// would hand that timeout to the next reader.
func withReader(c net.Conn, r *bufio.Reader) net.Conn {
	if r == nil || r.Buffered() == 0 {
		return c
	}
	b, _ := r.Peek(r.Buffered())
	return &peekedConn{Conn: c, prefix: append([]byte(nil), b...)}
}

// netConner is implemented by conns that wrap another (*tls.Conn,
// peekedConn, the transport's buffered conns).
type netConner interface{ NetConn() net.Conn }

// closeWrite half-closes c's sending side (TCP FIN), so the peer reads
// EOF while the other direction keeps flowing. Conns that cannot
// half-close are closed.
func closeWrite(c net.Conn) {
	for inner := c; inner != nil; {
		switch tc := inner.(type) {
		case *net.TCPConn:
			_ = tc.CloseWrite()
			return
		case *tls.Conn:
			_ = tc.CloseWrite() // close_notify: never FIN under a TLS session
			return
		}
		nc, ok := inner.(netConner)
		if !ok {
			break
		}
		inner = nc.NetConn()
	}
	c.Close()
}

// abortConn closes c with a TCP reset where it can, so the peer sees a
// failure rather than a clean end of stream (an upstream failure must
// surface as a client failure).
func abortConn(c net.Conn) {
	inner := c
	for {
		if tc, ok := inner.(*net.TCPConn); ok {
			_ = tc.SetLinger(0)
			break
		}
		nc, ok := inner.(netConner)
		if !ok {
			break
		}
		inner = nc.NetConn()
	}
	c.Close()
}
