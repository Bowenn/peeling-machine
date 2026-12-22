package proxy

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/bowen/peeling-machine/internal/capture"
	"github.com/bowen/peeling-machine/internal/transport"
)

// udpEcho answers every datagram with "re:" + the datagram.
func udpEcho(t *testing.T) *net.UDPAddr {
	t.Helper()
	pc, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		buf := make([]byte, 64<<10)
		for {
			n, from, err := pc.ReadFromUDP(buf)
			if err != nil {
				return
			}
			pc.WriteToUDP(append([]byte("re:"), buf[:n]...), from)
		}
	}()
	return pc.LocalAddr().(*net.UDPAddr)
}

// udpAssociate opens a SOCKS5 UDP association through the rig and returns
// the control connection and the relay's address.
func udpAssociate(t *testing.T, rig *socksRig) (net.Conn, *net.UDPAddr) {
	t.Helper()
	c, err := net.Dial("tcp", rig.addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(5 * time.Second))
	c.Write([]byte{5, 1, 0, 5, socksCmdUDPAssociate, 0, socksAtypIPv4, 0, 0, 0, 0, 0, 0})
	reply := make([]byte, 2+10)
	if _, err := io.ReadFull(c, reply); err != nil {
		t.Fatal(err)
	}
	if reply[2+1] != socksRepSuccess || reply[2+3] != socksAtypIPv4 {
		t.Fatalf("associate reply %x", reply)
	}
	c.SetDeadline(time.Time{})
	return c, &net.UDPAddr{IP: net.IP(reply[2+4 : 2+8]), Port: int(binary.BigEndian.Uint16(reply[2+8:]))}
}

func socksUDPDatagram(dest *net.UDPAddr, payload string) []byte {
	b := appendSOCKSAddr([]byte{0, 0, 0}, dest)
	return append(b, payload...)
}

func TestSOCKS5UDPAssociate(t *testing.T) {
	echoAddr := udpEcho(t)
	rig := newSOCKSRig(t, nil)
	ctrl, relay := udpAssociate(t, rig)
	uc, err := net.DialUDP("udp", nil, relay)
	if err != nil {
		t.Fatal(err)
	}
	defer uc.Close()
	uc.SetDeadline(time.Now().Add(5 * time.Second))

	buf := make([]byte, 1024)
	for _, msg := range []string{"one", "two"} {
		uc.Write(socksUDPDatagram(echoAddr, msg))
		n, err := uc.Read(buf)
		if err != nil {
			t.Fatal(err)
		}
		dest, payload, ok := parseSOCKSUDP(buf[:n])
		if !ok || dest != echoAddr.String() || string(payload) != "re:"+msg {
			t.Fatalf("reply %q from %s (ok=%v)", payload, dest, ok)
		}
	}
	// Malformed and fragmented datagrams are dropped, not fatal.
	uc.Write([]byte{0, 0, 1, 1, 127, 0, 0, 1, 0, 1, 'x'})
	uc.Write([]byte{0})

	// Live while the association is open.
	deadline := time.Now().Add(2 * time.Second)
	for {
		p, _ := rig.store.Search(capture.Query{Filter: capture.Filter{Kind: "udp"}})
		if len(p.Exchanges) == 1 && p.Exchanges[0].State == capture.StateReceiving && len(p.Exchanges[0].Messages) == 4 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("live udp flow: %+v", p.Exchanges)
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Closing the control connection ends the association and the flow.
	ctrl.Close()
	ex := waitStream(t, rig.store, capture.KindUDP)
	if ex.Host != echoAddr.String() || ex.Scheme != "udp" || ex.Error != "" || len(ex.Messages) != 4 ||
		ex.Messages[0].From != capture.FromClient || string(ex.Messages[0].Data) != "one" ||
		ex.Stream.ServerMessages != 2 || ex.Stream.ServerBytes != int64(len("re:one")+len("re:two")) {
		t.Fatalf("udp exchange %+v", ex)
	}
}

// A flow ends after the idle timeout; the next datagram starts a new one.
func TestSOCKS5UDPFlowIdlesOut(t *testing.T) {
	echoAddr := udpEcho(t)
	rig := newSOCKSRig(t, nil, func(s *Server) { s.UDPIdleTimeout = 150 * time.Millisecond })
	_, relay := udpAssociate(t, rig)
	uc, err := net.DialUDP("udp", nil, relay)
	if err != nil {
		t.Fatal(err)
	}
	defer uc.Close()
	uc.SetDeadline(time.Now().Add(5 * time.Second))
	buf := make([]byte, 1024)
	uc.Write(socksUDPDatagram(echoAddr, "a"))
	uc.Read(buf)
	first := waitStream(t, rig.store, capture.KindUDP) // finished by the idle timeout
	uc.Write(socksUDPDatagram(echoAddr, "b"))
	uc.Read(buf)
	deadline := time.Now().Add(2 * time.Second)
	for {
		p, _ := rig.store.Search(capture.Query{Filter: capture.Filter{Kind: "udp"}})
		if p.Total == 2 && p.Exchanges[0].ID != first.ID {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no second flow: %d udp exchanges", p.Total)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Flows go through the upstream seam: GuardSelf refuses loopback for a
// client on another machine, and an upstream without UDP records why.
func TestSOCKS5UDPFlowRefusals(t *testing.T) {
	echoAddr := udpEcho(t)
	for _, c := range []struct {
		name   string
		client string
		up     func(transport.RoundTripper) transport.RoundTripper
		want   error
	}{
		{"remote to loopback", "192.168.1.20:5000", func(rt transport.RoundTripper) transport.RoundTripper {
			return transport.GuardSelf(rt, "127.0.0.1:9090")
		}, transport.ErrLoopbackFromRemote},
		{"http upstream", "127.0.0.1:5000", func(transport.RoundTripper) transport.RoundTripper {
			rt, _ := transport.HTTP("http://127.0.0.1:1")
			return rt
		}, transport.ErrUDPUnsupported},
	} {
		t.Run(c.name, func(t *testing.T) {
			rig := newSOCKSRig(t, nil, func(s *Server) { s.Upstream = c.up(s.Upstream) })
			pc, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				t.Fatal(err)
			}
			defer pc.Close()
			ctx := transport.WithClientAddr(context.Background(), c.client)
			r := rig.srv.newUDPRelay(ctx, pc, nil)
			if f := r.flow(echoAddr.String()); f == nil || f.conn != nil {
				t.Fatalf("flow opened: %+v", f)
			}
			ex := waitStream(t, rig.store, capture.KindUDP)
			if !strings.Contains(ex.Error, c.want.Error()) {
				t.Fatalf("error %q, want %v", ex.Error, c.want)
			}
			// A failed flow stays failed: no new exchange per datagram.
			r.flow(echoAddr.String())
			if p, _ := rig.store.Search(capture.Query{}); p.Total != 1 {
				t.Fatalf("%d exchanges after a second datagram", p.Total)
			}
		})
	}
}

// A flow whose destination refuses (ICMP port unreachable) stays failed
// until the idle timeout: more datagrams make no new exchanges.
func TestSOCKS5UDPRefusedFlowStaysFailed(t *testing.T) {
	pc, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	closed := pc.LocalAddr().(*net.UDPAddr)
	pc.Close()

	rig := newSOCKSRig(t, nil)
	_, relay := udpAssociate(t, rig)
	uc, err := net.DialUDP("udp", nil, relay)
	if err != nil {
		t.Fatal(err)
	}
	defer uc.Close()
	uc.Write(socksUDPDatagram(closed, "first"))
	ex := waitStream(t, rig.store, capture.KindUDP)
	if ex.Error == "" {
		t.Fatalf("refused flow recorded no error: %+v", ex)
	}
	for i := 0; i < 5; i++ {
		uc.Write(socksUDPDatagram(closed, "again"))
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	if p, _ := rig.store.Search(capture.Query{Filter: capture.Filter{Kind: "udp"}}); p.Total != 1 {
		t.Fatalf("%d udp exchanges for one refused destination, want 1", p.Total)
	}
}

// associateReply asks the rig for a UDP association and returns the reply
// code and the control connection.
func associateReply(t *testing.T, rig *socksRig) (byte, net.Conn) {
	t.Helper()
	c, err := net.Dial("tcp", rig.addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(5 * time.Second))
	c.Write([]byte{5, 1, 0, 5, socksCmdUDPAssociate, 0, socksAtypIPv4, 0, 0, 0, 0, 0, 0})
	reply := make([]byte, 2+10)
	if _, err := io.ReadFull(c, reply); err != nil {
		t.Fatal(err)
	}
	return reply[2+1], c
}

func TestSOCKS5UDPAssociationCap(t *testing.T) {
	rig := newSOCKSRig(t, nil, func(s *Server) { s.MaxUDPAssociations = 2 })
	first, _ := udpAssociate(t, rig)
	udpAssociate(t, rig)
	rep, c := associateReply(t, rig)
	if rep != socksRepFailure {
		t.Fatalf("third association: reply %#x, want %#x", rep, socksRepFailure)
	}
	if _, err := c.Read(make([]byte, 1)); err == nil {
		t.Fatal("refused association's connection still open")
	}
	// Ending one frees its slot.
	first.Close()
	deadline := time.Now().Add(2 * time.Second)
	for {
		rep, c := associateReply(t, rig)
		if rep == socksRepSuccess {
			c.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("slot never freed")
		}
		time.Sleep(20 * time.Millisecond)
	}

	unlimited := newSOCKSRig(t, nil, func(s *Server) { s.MaxUDPAssociations = 0 })
	for range 5 {
		udpAssociate(t, unlimited)
	}
	if DefaultMaxUDPAssociations != 32 || New("", nil, nil, nil, 0, nil).MaxUDPAssociations != DefaultMaxUDPAssociations {
		t.Fatal("default cap")
	}
}
