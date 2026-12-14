package rewrite

import (
	"io"
	"time"
)

// Throttle wraps a body so it is read at most bps bytes per second on
// average. It is a token bucket holding up to 50 ms of transfer (at least
// 64 bytes): after an idle spell the next read goes through at once, so the
// first event of a quiet stream (SSE, long poll) is not held back, and a
// busy stream settles at the rate. Reads only wait before asking the
// wrapped body for more; errors (an upstream failure mid-body) and EOF pass
// through unchanged, and Close closes the wrapped body.
//
// Throttling reads is what shapes the transfer: the proxy writes each chunk
// to the other side as soon as it is read, and TCP backpressure slows the
// sender down to match.
func Throttle(rc io.ReadCloser, bps int64) io.ReadCloser {
	if bps <= 0 {
		return rc
	}
	burst := bps / 20
	if burst < 64 {
		burst = 64
	}
	return &throttled{rc: rc, rate: float64(bps), burst: burst}
}

type throttled struct {
	rc      io.ReadCloser
	rate    float64 // bytes per second
	burst   int64   // bucket size, and the most one Read asks for
	tokens  float64
	last    time.Time
	started bool
}

func (t *throttled) refill(now time.Time) {
	t.tokens += now.Sub(t.last).Seconds() * t.rate
	if t.tokens > float64(t.burst) {
		t.tokens = float64(t.burst)
	}
	t.last = now
}

func (t *throttled) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return t.rc.Read(p)
	}
	now := time.Now()
	if !t.started {
		t.started, t.tokens, t.last = true, float64(t.burst), now
	} else {
		t.refill(now)
	}
	want := min(int64(len(p)), t.burst)
	if short := float64(want) - t.tokens; short > 0 {
		time.Sleep(time.Duration(short / t.rate * float64(time.Second)))
		t.refill(time.Now())
	}
	n, err := t.rc.Read(p[:want])
	t.tokens -= float64(n)
	return n, err
}

func (t *throttled) Close() error { return t.rc.Close() }
