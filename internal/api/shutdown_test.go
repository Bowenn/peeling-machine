package api

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/bowen/peeling-machine/internal/capture"
)

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

func serveAsync(s *Server) <-chan error {
	done := make(chan error, 1)
	go func() { done <- s.ListenAndServe() }()
	return done
}

func waitServed(t *testing.T, done <-chan error) {
	t.Helper()
	select {
	case err := <-done:
		if !errors.Is(err, http.ErrServerClosed) {
			t.Fatalf("ListenAndServe: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("API still serving after Shutdown")
	}
}

// A signal can arrive before the API goroutine has started serving:
// Shutdown must still stop it.
func TestShutdownBeforeListen(t *testing.T) {
	s := New(freeAddr(t), capture.NewRingStore(10), nil)
	if err := s.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitServed(t, serveAsync(s))
}

func TestShutdownWhileStarting(t *testing.T) {
	for range 20 {
		s := New(freeAddr(t), capture.NewRingStore(10), nil)
		done := serveAsync(s)
		if err := s.Shutdown(context.Background()); err != nil {
			t.Fatal(err)
		}
		waitServed(t, done)
	}
}

// An open /api/stream (a GUI tab) ends when the server shuts down, so
// Shutdown doesn't wait out its timeout.
func TestShutdownEndsStreams(t *testing.T) {
	for _, path := range []string{"/api/stream", "/api/stream?live=1"} {
		addr := freeAddr(t)
		s := New(addr, capture.NewRingStore(10), nil)
		done := serveAsync(s)
		var resp *http.Response
		for start := time.Now(); ; {
			var err error
			if resp, err = http.Get("http://" + addr + path); err == nil {
				break
			}
			if time.Since(start) > 3*time.Second {
				t.Fatal(err)
			}
			time.Sleep(10 * time.Millisecond)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		start := time.Now()
		err := s.Shutdown(ctx)
		cancel()
		if err != nil || time.Since(start) > 2*time.Second {
			t.Fatalf("%s: Shutdown took %v: %v", path, time.Since(start), err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		waitServed(t, done)
	}
}
