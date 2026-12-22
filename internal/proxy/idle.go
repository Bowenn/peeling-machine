package proxy

import (
	"errors"
	"fmt"
	"io"
	"sync/atomic"
	"time"
)

// Idle timeouts close connections nobody uses, which matters once the
// proxy is open to a LAN (B5). Two classes:
//
//   - between requests (Server.KeepAliveTimeout): a plain proxy keep-alive
//     connection (http.Server.IdleTimeout) and a tunnel serving HTTP
//     (serveTunnel: a read deadline while it waits for the next request
//     head). Nothing is recorded: no exchange is open.
//   - streams (Server.StreamIdleTimeout): raw TCP, TLS passthrough,
//     WebSocket and other upgraded connections, after that long with no
//     bytes either way; the exchange records ErrIdleTimeout.
//
// A stream's clock is an idleWatch: every read and every completed write
// stamps the time (one atomic store), and one timer per connection checks
// the stamp when it fires, re-arming itself for the rest of the period. So
// the hot path allocates nothing and a stream that still moves is never
// cut. A write blocked for the whole period (a reader slower than one
// chunk per period) counts as idle.

// DefaultKeepAliveTimeout is Server.KeepAliveTimeout's default: browsers
// keep a used idle connection about as long, and closing one only costs a
// reconnect. Long polls and server-sent events are requests in flight,
// never idle.
const DefaultKeepAliveTimeout = 5 * time.Minute

// DefaultStreamIdleTimeout is Server.StreamIdleTimeout's default: an hour
// of silence either way. Middleboxes on the internet drop silent
// connections far sooner (load balancers after a minute or two), so
// anything that works through them keeps traffic flowing well within it,
// while connections a device forgot are still reclaimed.
const DefaultStreamIdleTimeout = time.Hour

// ErrIdleTimeout is the error of a stream closed after StreamIdleTimeout
// without traffic (wrapped with the duration).
var ErrIdleTimeout = errors.New("closed: idle timeout")

func idleErr(d time.Duration) error {
	return fmt.Errorf("%w: no bytes either way for %s", ErrIdleTimeout, d)
}

// idleWatch calls onIdle once a connection saw no touch for d.
type idleWatch struct {
	d       time.Duration
	start   time.Time    // monotonic origin of last
	last    atomic.Int64 // ns since start of the last touch
	stopped atomic.Bool
	timer   *time.Timer
	onIdle  func()
}

// newIdleWatch starts a watch; nil (a no-op watch) when d <= 0.
func newIdleWatch(d time.Duration, onIdle func()) *idleWatch {
	if d <= 0 {
		return nil
	}
	w := &idleWatch{d: d, start: time.Now(), onIdle: onIdle}
	w.timer = time.AfterFunc(d, w.check)
	return w
}

func (w *idleWatch) touch() {
	if w != nil {
		w.last.Store(int64(time.Since(w.start)))
	}
}

func (w *idleWatch) check() {
	if w.stopped.Load() {
		return
	}
	quiet := time.Since(w.start) - time.Duration(w.last.Load())
	if quiet < w.d {
		w.timer.Reset(w.d - quiet)
		return
	}
	w.onIdle()
}

// stop ends the watch; an onIdle already running may still finish.
func (w *idleWatch) stop() {
	if w != nil {
		w.stopped.Store(true)
		w.timer.Stop()
	}
}

// idleReader / idleWriter touch w after every read / completed write.
type idleReader struct {
	r io.Reader
	w *idleWatch
}

func (r idleReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if n > 0 {
		r.w.touch()
	}
	return n, err
}

type idleWriter struct {
	wr io.Writer
	w  *idleWatch
}

func (w idleWriter) Write(p []byte) (int, error) {
	n, err := w.wr.Write(p)
	if n > 0 {
		w.w.touch()
	}
	return n, err
}
