package proxy

import (
	"context"
	"errors"
	"net"
	"sync"
	"time"
)

// On the plain path net/http cancels a request's context when its client
// goes away, and holds, rewrite delays and throttle waits end on it. A
// tunnel (HTTP CONNECT or SOCKS5) is a hijacked connection whose requests
// serveTunnel reads itself, so nothing would notice: watchConn does the
// same as net/http's connection reader. While an exchange is being
// processed it keeps one 1-byte read pending on the tunnel; when that read
// fails (the client closed, reset, or the proxy cut the connection) it
// cancels the exchange's context. A byte it reads instead (a pipelined
// next request, the rest of an upload) is kept and handed to the next Read,
// so the byte stream stays whole and in order. Any Read first stops the
// pending one (a read deadline in the past), so the background read never
// races the request, body or upgrade reads.
//
// As with net/http, a client that half-closes its sending side while it
// waits for an answer counts as gone.

// errClientGone is the cause of a tunneled exchange's context when its
// client went away.
var errClientGone = errors.New("client went away")

// aLongTimeAgo is a read deadline in the past, which makes a pending Read
// return at once.
var aLongTimeAgo = time.Unix(1, 0)

// watchConn wraps the client side of a tunnel under serveTunnel's
// bufio.Reader.
type watchConn struct {
	net.Conn
	t *tracked // to tell a shutdown cut from a client leaving

	mu       sync.Mutex
	cond     *sync.Cond
	cancel   context.CancelCauseFunc // the current exchange's
	armed    bool                    // a background read is pending
	aborting bool                    // disarm is stopping it
	reading  bool                    // a foreground Read is in progress
	hasByte  bool
	b        [1]byte
	err      error     // the background read's error, for the next Read
	deadline time.Time // the read deadline the owner asked for
}

func newWatchConn(c net.Conn, t *tracked) *watchConn {
	w := &watchConn{Conn: c, t: t}
	w.cond = sync.NewCond(&w.mu)
	return w
}

// setRequest names the context to cancel when the client goes away (nil:
// none, between exchanges).
func (w *watchConn) setRequest(cancel context.CancelCauseFunc) {
	w.mu.Lock()
	w.cancel = cancel
	w.mu.Unlock()
}

// arm starts the background read, unless one is pending, a Read is in
// progress, or a byte or an error is already waiting for the next Read.
func (w *watchConn) arm() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.armed || w.reading || w.hasByte || w.err != nil {
		return
	}
	w.armed = true
	go w.backgroundRead()
}

func (w *watchConn) backgroundRead() {
	n, err := w.Conn.Read(w.b[:])
	w.mu.Lock()
	defer w.mu.Unlock()
	if n == 1 {
		w.hasByte = true
	}
	var ne net.Error
	if err != nil && !(w.aborting && errors.As(err, &ne) && ne.Timeout()) {
		w.err = err
		cause := errClientGone
		if w.t.wasCut() {
			cause = ErrShutdownCut
		}
		if w.cancel != nil {
			w.cancel(cause)
		}
	}
	w.armed = false
	w.cond.Broadcast()
}

// disarm stops a pending background read and waits for it; the owner's
// read deadline is back in place when it returns. Callers hold w.mu.
func (w *watchConn) disarmLocked() {
	if !w.armed {
		return
	}
	w.aborting = true
	_ = w.Conn.SetReadDeadline(aLongTimeAgo)
	for w.armed {
		w.cond.Wait()
	}
	w.aborting = false
	_ = w.Conn.SetReadDeadline(w.deadline)
}

func (w *watchConn) disarm() {
	w.mu.Lock()
	w.disarmLocked()
	w.mu.Unlock()
}

// Read stops a pending background read, then returns what it kept (a byte,
// or its error) before reading on.
func (w *watchConn) Read(p []byte) (int, error) {
	w.mu.Lock()
	w.disarmLocked()
	if len(p) > 0 && w.hasByte {
		p[0] = w.b[0]
		w.hasByte = false
		w.mu.Unlock()
		return 1, nil
	}
	if w.err != nil {
		err := w.err
		w.mu.Unlock()
		return 0, err
	}
	w.reading = true
	w.mu.Unlock()
	n, err := w.Conn.Read(p)
	w.mu.Lock()
	w.reading = false
	w.mu.Unlock()
	return n, err
}

// SetReadDeadline sets the deadline for the owner's reads; a pending
// background read is stopped first, and disarm restores this deadline.
func (w *watchConn) SetReadDeadline(t time.Time) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.disarmLocked()
	w.deadline = t
	return w.Conn.SetReadDeadline(t)
}

func (w *watchConn) SetDeadline(t time.Time) error {
	if err := w.SetReadDeadline(t); err != nil {
		return err
	}
	return w.Conn.SetWriteDeadline(t)
}

// NetConn is the wrapped conn (closeWrite, abortConn).
func (w *watchConn) NetConn() net.Conn { return w.Conn }

// clientGoneErr is nil while ctx is live; once it ended, the reason: the
// client went away (errClientGone, also for the plain path's plain
// cancellation) or the proxy cut the connection (ErrShutdownCut).
func clientGoneErr(ctx context.Context) error {
	if ctx.Err() == nil {
		return nil
	}
	if c := context.Cause(ctx); errors.Is(c, ErrShutdownCut) || errors.Is(c, errClientGone) {
		return c
	}
	return errClientGone
}
