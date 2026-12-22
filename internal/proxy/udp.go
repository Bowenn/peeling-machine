package proxy

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bowen/peeling-machine/internal/capture"
	"github.com/bowen/peeling-machine/internal/transport"
)

// SOCKS5 UDP ASSOCIATE: the proxy opens a UDP relay socket on the address
// the client reached it on and tells the client where it is. The client
// sends each datagram there wrapped in a small header naming its
// destination; the relay forwards the payload from a socket of its own per
// destination and wraps the answers the same way. The association lasts
// as long as the client keeps its TCP control connection open.
//
// Each destination is a flow, recorded as one udp exchange whose messages
// are the datagrams both ways. A flow ends (and its exchange finishes)
// after Server.UDPIdleTimeout without traffic, or with the association; a later
// datagram to the same destination starts a new flow. Destinations go
// through the upstream seam like everything else (transport.Dial, so
// GuardSelf refuses loopback for remote clients); UDP only goes direct, so
// with an HTTP or SOCKS5 upstream the flow fails and records why.

// DefaultUDPIdleTimeout ends a UDP flow with no datagram either way for
// this long (Server.UDPIdleTimeout).
const DefaultUDPIdleTimeout = 60 * time.Second

// maxUDPFlows bounds the destinations one association may have open.
const maxUDPFlows = 256

// DefaultMaxUDPAssociations is Server.MaxUDPAssociations' default: more
// than a developer's tools open at once, while 32 associations of 257
// sockets stay within common file descriptor limits (flows idle out after
// a minute, so real use is far below that).
const DefaultMaxUDPAssociations = 32

// takeUDPSlot reserves an association slot; false when the cap is reached
// (the caller refuses the association). release gives it back.
func (s *Server) takeUDPSlot() bool {
	if s.MaxUDPAssociations <= 0 {
		return true
	}
	if s.udpAssocs.Add(1) > int32(s.MaxUDPAssociations) {
		s.udpAssocs.Add(-1)
		return false
	}
	return true
}

func (s *Server) releaseUDPSlot() {
	if s.MaxUDPAssociations > 0 {
		s.udpAssocs.Add(-1)
	}
}

func (s *Server) serveUDPAssociate(ctx context.Context, c net.Conn) {
	if !s.takeUDPSlot() {
		// Logged at most once a minute: a client retrying must not flood
		// the log.
		now := time.Now().UnixNano()
		if last := s.udpRefusedLog.Load(); now-last > int64(time.Minute) && s.udpRefusedLog.CompareAndSwap(last, now) {
			s.Logger.Warn("socks5 udp associate refused: too many associations (--max-udp-associations)",
				"limit", s.MaxUDPAssociations, "client", c.RemoteAddr())
		}
		_ = writeSOCKSReply(c, socksRepFailure, nil)
		return
	}
	defer s.releaseUDPSlot()
	clientIP := addrIP(c.RemoteAddr())
	bindIP := addrIP(c.LocalAddr())
	if bindIP == nil {
		bindIP = net.IPv4(127, 0, 0, 1)
	}
	pc, err := net.ListenUDP("udp", &net.UDPAddr{IP: bindIP})
	if err != nil {
		s.Logger.Warn("socks5 udp associate: relay socket", "err", err)
		_ = writeSOCKSReply(c, socksRepFailure, nil)
		return
	}
	if err := writeSOCKSReply(c, socksRepSuccess, pc.LocalAddr()); err != nil {
		pc.Close()
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	r := s.newUDPRelay(ctx, pc, clientIP)
	done := make(chan struct{})
	go func() { r.run(); close(done) }()
	// The control connection carries nothing more; when it ends, so does
	// the association.
	_, _ = io.Copy(io.Discard, c)
	cancel()
	pc.Close()
	<-done
	r.closeFlows()
}

func (s *Server) newUDPRelay(ctx context.Context, pc *net.UDPConn, clientIP net.IP) *udpRelay {
	idle := s.UDPIdleTimeout
	if idle <= 0 {
		idle = DefaultUDPIdleTimeout
	}
	return &udpRelay{s: s, ctx: ctx, pc: pc, clientIP: clientIP, idle: idle, flows: map[string]*udpFlow{}}
}

func addrIP(a net.Addr) net.IP {
	switch a := a.(type) {
	case *net.TCPAddr:
		return a.IP
	case *net.UDPAddr:
		return a.IP
	}
	return nil
}

type udpRelay struct {
	s        *Server
	ctx      context.Context
	pc       *net.UDPConn
	clientIP net.IP
	idle     time.Duration
	client   atomic.Pointer[net.UDPAddr] // the client's UDP address, from its first datagram

	mu    sync.Mutex
	flows map[string]*udpFlow
	wg    sync.WaitGroup
}

type udpFlow struct {
	ex     *capture.Exchange
	conn   net.Conn // nil: the flow failed (ex records why) and stays failed until it expires
	last   atomic.Int64
	expire time.Time // failed flows only
}

// run reads the client's datagrams until the relay socket is closed.
func (r *udpRelay) run() {
	buf := make([]byte, 64<<10)
	for {
		n, from, err := r.pc.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if r.clientIP != nil && !r.clientIP.IsUnspecified() && !from.IP.Equal(r.clientIP) {
			continue // only the client that asked may use its relay
		}
		if cur := r.client.Load(); cur == nil {
			r.client.Store(from)
		} else if cur.Port != from.Port || !cur.IP.Equal(from.IP) {
			continue
		}
		dest, payload, ok := parseSOCKSUDP(buf[:n])
		if !ok {
			continue // fragmented or malformed: dropped, as RFC 1928 allows
		}
		r.forward(dest, payload)
	}
}

// parseSOCKSUDP splits a client datagram into its destination and payload.
func parseSOCKSUDP(b []byte) (string, []byte, bool) {
	if len(b) < 4 || b[2] != 0 { // RSV RSV FRAG; fragments are not supported
		return "", nil, false
	}
	r := bytes.NewReader(b[4:])
	host, err := readSOCKSAddr(r, b[3])
	if err != nil {
		return "", nil, false
	}
	var port [2]byte
	if _, err := io.ReadFull(r, port[:]); err != nil {
		return "", nil, false
	}
	payload := b[len(b)-r.Len():]
	return net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(port[:])))), payload, true
}

func (r *udpRelay) forward(dest string, payload []byte) {
	f := r.flow(dest)
	if f == nil || f.conn == nil {
		return
	}
	f.last.Store(time.Now().UnixNano())
	// Recorded before it is sent, so the reply can't be recorded first.
	r.s.Store.AddStreamData(f.ex, capture.FromClient, len(payload),
		[]capture.Message{{Size: len(payload), Data: payload}}, r.s.messageLimit())
	_, _ = f.conn.Write(payload) // on failure the read loop sees it too
}

// flow returns dest's flow, starting it on the first datagram.
func (r *udpRelay) flow(dest string) *udpFlow {
	r.mu.Lock()
	defer r.mu.Unlock()
	if f, ok := r.flows[dest]; ok {
		if f.conn != nil || time.Now().Before(f.expire) {
			return f
		}
		delete(r.flows, dest)
	}
	if len(r.flows) >= maxUDPFlows || r.ctx.Err() != nil {
		return nil
	}
	ex := r.s.Store.BeginStream(capture.KindUDP, "udp", dest, capture.StreamInfo{})
	f := &udpFlow{ex: ex}
	r.flows[dest] = f
	conn, err := transport.Dial(r.ctx, r.s.Upstream, "udp", dest)
	if err != nil {
		r.s.Store.SetError(ex, err)
		r.s.Store.Finish(ex)
		f.expire = time.Now().Add(r.idle)
		return f
	}
	f.conn = conn
	f.last.Store(time.Now().UnixNano())
	r.s.Store.OpenStream(ex, capture.KindUDP)
	r.wg.Add(1)
	go r.readLoop(dest, f)
	return f
}

// readLoop relays dest's answers to the client until the flow idles out,
// fails or the association ends, then finishes the flow's exchange. A
// failed flow (a closed port answers with ICMP unreachable) is replaced by
// a failed entry that drops datagrams until the idle timeout, like a
// failed dial, so a client retrying doesn't make one exchange per datagram.
func (r *udpRelay) readLoop(dest string, f *udpFlow) {
	defer r.wg.Done()
	failed := false
	defer func() {
		r.mu.Lock()
		if r.flows[dest] == f {
			if failed {
				r.flows[dest] = &udpFlow{ex: f.ex, expire: time.Now().Add(r.idle)}
			} else {
				delete(r.flows, dest)
			}
		}
		r.mu.Unlock()
		f.conn.Close()
		r.s.Store.Finish(f.ex)
	}()
	buf := make([]byte, 64<<10)
	hdr := make([]byte, 0, 22)
	for {
		idleUntil := time.Unix(0, f.last.Load()).Add(r.idle)
		_ = f.conn.SetReadDeadline(idleUntil)
		n, err := f.conn.Read(buf)
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() && r.ctx.Err() == nil &&
				time.Unix(0, f.last.Load()).Add(r.idle).After(time.Now()) {
				continue // traffic from the client moved the deadline on
			}
			if !(errors.As(err, &ne) && ne.Timeout()) && r.ctx.Err() == nil {
				r.s.Store.SetError(f.ex, err)
				failed = true
			}
			return
		}
		f.last.Store(time.Now().UnixNano())
		r.s.Store.AddStreamData(f.ex, capture.FromServer, n,
			[]capture.Message{{Size: n, Data: buf[:n]}}, r.s.messageLimit())
		client := r.client.Load()
		if client == nil {
			continue
		}
		hdr = appendSOCKSAddr(append(hdr[:0], 0, 0, 0), f.conn.RemoteAddr())
		_, _ = r.pc.WriteToUDP(append(hdr, buf[:n]...), client)
	}
}

// closeFlows ends every flow and waits until their exchanges are finished.
func (r *udpRelay) closeFlows() {
	r.mu.Lock()
	for _, f := range r.flows {
		if f.conn != nil {
			f.conn.Close()
		}
	}
	r.mu.Unlock()
	r.wg.Wait()
}
