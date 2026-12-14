package api

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// publishOnFlushWriter is a streaming ResponseWriter that runs onFlush the
// first time the handler flushes, i.e. the moment the client would see the
// response headers. That pins down the window between "headers sent" and
// "subscribed" without relying on scheduling luck.
type publishOnFlushWriter struct {
	mu      sync.Mutex
	header  http.Header
	buf     bytes.Buffer
	flushed bool
	onFlush func()
}

func (w *publishOnFlushWriter) Header() http.Header { return w.header }
func (w *publishOnFlushWriter) WriteHeader(int)     {}

func (w *publishOnFlushWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

func (w *publishOnFlushWriter) Flush() {
	w.mu.Lock()
	first := !w.flushed
	w.flushed = true
	w.mu.Unlock()
	if first {
		w.onFlush()
	}
}

func (w *publishOnFlushWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

// An exchange finished right after the stream's headers reach the client must
// still be delivered: the handler has to subscribe before it flushes.
func TestStreamDeliversFrameFinishedRightAfterHeaders(t *testing.T) {
	for _, path := range []string{"/api/stream", "/api/stream?live=1"} {
		t.Run(path, func(t *testing.T) {
			s, _ := newAPI(t)
			w := &publishOnFlushWriter{
				header:  http.Header{},
				onFlush: func() { finishFake(s.Store, "GET") },
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			req := httptest.NewRequest("GET", path, nil).WithContext(ctx)

			done := make(chan struct{})
			go func() {
				defer close(done)
				s.streamExchanges(w, req)
			}()

			deadline := time.Now().Add(time.Second)
			for !strings.Contains(w.String(), `"method":"GET"`) {
				if time.Now().After(deadline) {
					cancel()
					<-done
					t.Fatalf("frame published right after the headers was lost; body: %q", w.String())
				}
				time.Sleep(5 * time.Millisecond)
			}
			cancel()
			<-done
		})
	}
}
