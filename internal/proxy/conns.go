package proxy

import (
	"context"
	"errors"
	"net"
	"sync"
	"time"

	"github.com/bowen/peeling-machine/internal/capture"
)

// http.Server.Shutdown waits for the requests it serves, but a hijacked
// connection (a CONNECT tunnel, a plain-path upgrade) and a SOCKS5
// connection are no longer its business: without more, Shutdown returns
// while they still record, and the store would be closed under them.
// conns tracks those connections, so Shutdown can let them finish, close
// the idle ones (a keep-alive tunnel between requests) and, when its
// context runs out, cut the rest, whose open streams are then recorded as
// cut (ErrShutdownCut).

// ErrShutdownCut is the error of a stream the proxy cut while shutting
// down.
var ErrShutdownCut = errors.New("cut: the proxy shut down")

// cutGrace is how long Shutdown waits, after cutting the remaining
// connections, for their handlers to record the cut.
const cutGrace = 2 * time.Second

type connSet struct {
	mu      sync.Mutex
	conns   map[*tracked]struct{}
	closing bool
	wg      sync.WaitGroup
}

// tracked is one detached connection.
type tracked struct {
	set  *connSet
	conn net.Conn
	idle bool // between requests of a tunnel; closed at once on shutdown
	cut  bool // closed by Shutdown
}

// track registers c; release must be called when its handler is done. It
// returns nil when the proxy is shutting down: the caller closes c.
func (cs *connSet) track(c net.Conn) *tracked {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cs.closing {
		return nil
	}
	if cs.conns == nil {
		cs.conns = map[*tracked]struct{}{}
	}
	t := &tracked{set: cs, conn: c}
	cs.conns[t] = struct{}{}
	cs.wg.Add(1)
	return t
}

func (t *tracked) release() {
	if t == nil {
		return
	}
	t.set.mu.Lock()
	delete(t.set.conns, t)
	t.set.mu.Unlock()
	t.set.wg.Done()
}

// setIdle marks a tunnel waiting for its next request (or not). An idle
// tunnel of a proxy that is shutting down is closed at once, as
// http.Server closes idle keep-alive connections.
func (t *tracked) setIdle(idle bool) {
	if t == nil {
		return
	}
	t.set.mu.Lock()
	defer t.set.mu.Unlock()
	t.idle = idle
	if idle && t.set.closing {
		t.cut = true
		_ = t.conn.Close()
	}
}

// wasCut reports whether Shutdown closed the connection.
func (t *tracked) wasCut() bool {
	if t == nil {
		return false
	}
	t.set.mu.Lock()
	defer t.set.mu.Unlock()
	return t.cut
}

// drain stops new connections, closes the idle ones and waits for the rest
// until ctx ends; then it closes them and waits up to cutGrace for their
// handlers to record that. It reports ctx's error when it had to cut.
func (cs *connSet) drain(ctx context.Context) error {
	cs.mu.Lock()
	cs.closing = true
	for t := range cs.conns {
		if t.idle {
			t.cut = true
			_ = t.conn.Close()
		}
	}
	cs.mu.Unlock()

	done := make(chan struct{})
	go func() { cs.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
	}
	cs.mu.Lock()
	for t := range cs.conns {
		t.cut = true
		_ = t.conn.Close()
	}
	cs.mu.Unlock()
	select {
	case <-done:
	case <-time.After(cutGrace):
	}
	return ctx.Err()
}

type trackedKey struct{}

func withTracked(ctx context.Context, t *tracked) context.Context {
	return context.WithValue(ctx, trackedKey{}, t)
}

func trackedFrom(ctx context.Context) *tracked {
	t, _ := ctx.Value(trackedKey{}).(*tracked)
	return t
}

// recordCut marks ex as cut when Shutdown closed its connection.
func (s *Server) recordCut(t *tracked, ex *capture.Exchange) {
	if t.wasCut() {
		s.Store.SetError(ex, ErrShutdownCut)
	}
}
