package main

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestNegativeBodyCapRefused(t *testing.T) {
	err := run([]string{"--body-cap=-1", "--ca-dir", t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "--body-cap") {
		t.Fatalf("err = %v", err)
	}
}

type slowServer struct {
	delay   time.Duration
	stopped atomic.Bool
}

func (s *slowServer) Shutdown(ctx context.Context) error {
	select {
	case <-time.After(s.delay):
	case <-ctx.Done():
	}
	s.stopped.Store(true)
	return nil
}

// Both servers stop at once, and shutdown returns only when both have.
func TestShutdownInParallel(t *testing.T) {
	a, b := &slowServer{delay: 300 * time.Millisecond}, &slowServer{delay: 300 * time.Millisecond}
	start := time.Now()
	shutdown(a, b)
	if d := time.Since(start); d > 550*time.Millisecond {
		t.Fatalf("took %v: sequential", d)
	}
	if !a.stopped.Load() || !b.stopped.Load() {
		t.Fatal("returned before both stopped")
	}
}
