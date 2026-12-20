package proxy

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bowen/peeling-machine/internal/capture"
)

// connectTLS opens a CONNECT tunnel through the rig and a TLS session to
// host inside it, trusting the rig's CA.
func connectTLS(t *testing.T, rig *socksRig, authority string) (*tls.Conn, *bufio.Reader) {
	t.Helper()
	c, err := net.Dial("tcp", rig.addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	io.WriteString(c, "CONNECT "+authority+" HTTP/1.1\r\nHost: "+authority+"\r\n\r\n")
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, nil)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("CONNECT: %v %v", resp, err)
	}
	host, _, _ := net.SplitHostPort(authority)
	tc := tls.Client(c, &tls.Config{RootCAs: rig.pool, ServerName: host, MinVersion: tls.VersionTLS12})
	if err := tc.Handshake(); err != nil {
		t.Fatal(err)
	}
	return tc, bufio.NewReader(tc)
}

func get(t *testing.T, tc *tls.Conn, br *bufio.Reader, authority, path string) *http.Response {
	t.Helper()
	io.WriteString(tc, "GET "+path+" HTTP/1.1\r\nHost: "+authority+"\r\n\r\n")
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

// A keep-alive tunnel waiting for its next request does not hold up
// Shutdown: it is closed at once, like an idle keep-alive connection.
func TestShutdownClosesIdleTunnels(t *testing.T) {
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "ok")
	}))
	defer origin.Close()
	rig := newSOCKSRig(t, origin)
	authority := strings.TrimPrefix(origin.URL, "https://")
	tc, br := connectTLS(t, rig, authority)
	resp := get(t, tc, br, authority, "/one")
	io.ReadAll(resp.Body)

	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rig.srv.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("Shutdown took %v with an idle tunnel", d)
	}
	if _, err := br.ReadByte(); err == nil {
		t.Fatal("idle tunnel still open")
	}
}

// A request in flight inside a tunnel finishes before Shutdown returns,
// and it is recorded whole.
func TestShutdownWaitsForTunneledRequest(t *testing.T) {
	started := make(chan struct{})
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		time.Sleep(300 * time.Millisecond)
		io.WriteString(w, "slow answer")
	}))
	defer origin.Close()
	rig := newSOCKSRig(t, origin)
	authority := strings.TrimPrefix(origin.URL, "https://")
	tc, br := connectTLS(t, rig, authority)

	got := make(chan string, 1)
	go func() {
		io.WriteString(tc, "GET /slow HTTP/1.1\r\nHost: "+authority+"\r\n\r\n")
		resp, err := http.ReadResponse(br, nil)
		if err != nil {
			got <- "error: " + err.Error()
			return
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 100))
		got <- string(b)
	}()
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rig.srv.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	// Nothing records after Shutdown: the exchange is already done.
	list := rig.store.List(0)
	if len(list) != 1 || list[0].State != capture.StateDone || string(list[0].RespBody) != "slow answer" {
		t.Fatalf("after Shutdown: %+v", list)
	}
	if b := <-got; b != "slow answer" {
		t.Fatalf("client got %q", b)
	}
}

// An open stream is cut when Shutdown's context ends, and recorded as cut;
// new tunnels are refused from the start of Shutdown.
func TestShutdownCutsOpenStreams(t *testing.T) {
	addr, _ := tcpServer(t, echo)
	rig := newSOCKSRig(t, nil)
	c := rig.dial(t, addr)
	io.WriteString(c, "ping")
	buf := make([]byte, 4)
	if _, err := io.ReadFull(c, buf); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	err := rig.srv.Shutdown(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Shutdown: %v, want the deadline", err)
	}
	list := rig.store.List(0)
	if len(list) != 1 {
		t.Fatalf("%d exchanges", len(list))
	}
	ex := list[0]
	if ex.State != capture.StateDone || ex.Error != ErrShutdownCut.Error() || len(ex.Messages) != 2 {
		t.Fatalf("cut stream: state %q error %q messages %d", ex.State, ex.Error, len(ex.Messages))
	}
	if _, err := c.Read(buf); err == nil {
		t.Fatal("client conn still open")
	}
}
