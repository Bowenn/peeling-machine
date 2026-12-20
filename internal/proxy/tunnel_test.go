package proxy

import (
	"context"
	"crypto/tls"
	"net"
	"sync"
	"testing"
	"time"
)

// deadlineConn records the deadlines set on it.
type deadlineConn struct {
	net.Conn
	mu  sync.Mutex
	set []time.Time
}

func (c *deadlineConn) SetDeadline(t time.Time) error {
	c.mu.Lock()
	c.set = append(c.set, t)
	c.mu.Unlock()
	return c.Conn.SetDeadline(t)
}

func (c *deadlineConn) deadlines() []time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]time.Time(nil), c.set...)
}

// A client that starts a TLS handshake and stalls is not kept forever:
// interceptTLS sets a deadline for the handshake and clears it after.
func TestInterceptTLSHandshakeDeadline(t *testing.T) {
	rig := newSOCKSRig(t, nil)

	// Stalled: one byte of a TLS record, then nothing.
	client, server := net.Pipe()
	dc := &deadlineConn{Conn: server}
	done := make(chan struct{})
	go func() { rig.srv.interceptTLS(context.Background(), dc, "example.test:443"); close(done) }()
	go client.Write([]byte{0x16})
	deadline := time.Now().Add(2 * time.Second)
	for len(dc.deadlines()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("no deadline set on a TLS handshake")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if d := time.Until(dc.deadlines()[0]); d < tlsHandshakeTimeout-5*time.Second || d > tlsHandshakeTimeout {
		t.Fatalf("handshake deadline in %v, want about %v", d, tlsHandshakeTimeout)
	}
	client.Close()
	<-done

	// Completed: the deadline is cleared for the tunnel's traffic.
	client, server = net.Pipe()
	dc = &deadlineConn{Conn: server}
	done = make(chan struct{})
	go func() { rig.srv.interceptTLS(context.Background(), dc, "example.test:443"); close(done) }()
	tc := tls.Client(client, &tls.Config{ServerName: "example.test", RootCAs: rig.pool, MinVersion: tls.VersionTLS12})
	tc.SetDeadline(time.Now().Add(5 * time.Second))
	if err := tc.Handshake(); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for {
		ds := dc.deadlines()
		if len(ds) >= 2 && !ds[0].IsZero() && ds[len(ds)-1].IsZero() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("handshake deadline not cleared: %v", ds)
		}
		time.Sleep(10 * time.Millisecond)
	}
	tc.Close()
	<-done
}
