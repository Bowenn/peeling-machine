package main

import (
	"bytes"
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bowen/peeling-machine/internal/config"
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
	shutdown(defaultShutdownBudget, a, b)
	if d := time.Since(start); d > 550*time.Millisecond {
		t.Fatalf("took %v: sequential", d)
	}
	if !a.stopped.Load() || !b.stopped.Load() {
		t.Fatal("returned before both stopped")
	}
}

// Beyond loopback, the API warning names the token links only on a
// terminal: a log (a file, docker logs, CI) would keep the token.
func TestNonLoopbackWarningKeepsTokenOutOfLogs(t *testing.T) {
	var buf bytes.Buffer
	cfg := config.Config{ProxyAddr: "127.0.0.1:8080", APIAddr: "0.0.0.0:9090", CADir: "/data"}
	warnNonLoopback(&buf, cfg, "s3cret-token")
	out := buf.String()
	if strings.Contains(out, "s3cret-token") || !strings.Contains(out, "WARN: API listening on 0.0.0.0:9090") || !strings.Contains(out, "peeling-machine api url --ca-dir /data") ||
		!strings.Contains(out, "to pair a phone, open on this machine: http://127.0.0.1:9090/pair") {
		t.Fatalf("%s", out)
	}
	buf.Reset()
	warnNonLoopback(&buf, config.Config{ProxyAddr: "0.0.0.0:8080"}, "s3cret-token")
	if out := buf.String(); !strings.Contains(out, "WARN: proxy listening") || strings.Contains(out, "API") {
		t.Fatalf("no API: %s", out)
	}
}

func TestNegativeConnectionFlagsRefused(t *testing.T) {
	for _, f := range []string{"--keepalive-timeout=-1s", "--stream-idle-timeout=-1s", "--max-udp-associations=-1"} {
		name := strings.SplitN(strings.TrimPrefix(f, "--"), "=", 2)[0]
		err := run([]string{f, "--ca-dir", t.TempDir()})
		if err == nil || !strings.Contains(err.Error(), "--"+name) {
			t.Errorf("%s: err = %v", f, err)
		}
	}
}
