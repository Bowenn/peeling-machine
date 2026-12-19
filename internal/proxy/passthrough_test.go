package proxy

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/bowen/peeling-machine/internal/capture"
)

func TestPassthroughMatch(t *testing.T) {
	p, err := NewPassthrough([]string{"*.pinned.test", "*bank.test", "API.Other.test:8443", ""})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		authority, sni string
		want           bool
	}{
		{"a.pinned.test:443", "", true},
		{"pinned.test:443", "", false}, // "*." needs a subdomain
		{"bank.test:443", "", true},
		{"www.bank.test:443", "", true},
		{"api.other.test:8443", "", true},
		{"api.other.test:443", "", false},       // the entry names a port
		{"10.0.0.5:443", "x.pinned.test", true}, // by SNI (SOCKS5 to an IP)
		{"10.0.0.5:443", "API.OTHER.TEST", false},
		{"10.0.0.5:8443", "api.other.test", true},
		{"example.test:443", "", false},
	} {
		if got := p.Match(c.authority, c.sni); got != c.want {
			t.Errorf("Match(%q, %q) = %v, want %v", c.authority, c.sni, got, c.want)
		}
	}
	var nilList *Passthrough
	if nilList.Active() || nilList.Match("a.pinned.test:443", "") {
		t.Fatal("a nil list matches")
	}
	if _, err := NewPassthrough([]string{"[bad"}); err == nil {
		t.Fatal("bad glob accepted")
	}
}

func TestPassthroughFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "passthrough.txt")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	p, err := PassthroughFromFile(path, []string{"flag.test"}, time.Hour, log)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Stop()
	if !slices.Equal(p.Globs(), []string{"flag.test"}) {
		t.Fatalf("missing file: %v", p.Globs())
	}
	write := func(body string, mtime time.Time) {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(path, mtime, mtime)
		p.fw.Check()
	}
	now := time.Now()
	write("# pinned apps\n*.Pinned.test  # comment\n\nbank.test, other.test\n", now.Add(-time.Minute))
	if want := []string{"flag.test", "*.pinned.test", "bank.test", "other.test"}; !slices.Equal(p.Globs(), want) {
		t.Fatalf("loaded %v, want %v", p.Globs(), want)
	}
	// A broken edit keeps the previous list.
	write("good.test\n[bad\n", now)
	if !p.Match("a.pinned.test:443", "") || p.Match("good.test:443", "") {
		t.Fatalf("after a broken edit: %v", p.Globs())
	}
	if _, err := PassthroughFromFile(path, nil, time.Hour, log); err == nil {
		t.Fatal("a broken file at startup was accepted")
	}
}

// A host on the passthrough list is tunneled undecrypted, over HTTP
// CONNECT and SOCKS5 alike: a client that trusts only the origin's own
// certificate (as a pinning app does) gets through, and the capture is a
// tcp exchange with the SNI and byte counts. Other hosts are intercepted.
func TestPassthroughTunnelsUndecrypted(t *testing.T) {
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("pinned ok"))
	}))
	defer origin.Close()
	pinned := x509.NewCertPool()
	pinned.AddCert(origin.Certificate())
	pinnedTLS := &tls.Config{RootCAs: pinned, ServerName: "example.com", MinVersion: tls.VersionTLS12}

	list, _ := NewPassthrough([]string{"example.com"}) // httptest's certificate names example.com
	rig := newSOCKSRig(t, origin, func(s *Server) { s.Passthrough = list })
	ou, _ := url.Parse(origin.URL)

	get := func(conn net.Conn) string {
		t.Helper()
		tc := tls.Client(conn, pinnedTLS)
		io.WriteString(tc, "GET / HTTP/1.1\r\nHost: example.com\r\nConnection: close\r\n\r\n")
		resp, err := http.ReadResponse(bufio.NewReader(tc), nil)
		if err != nil {
			t.Fatalf("pinned client through the proxy: %v", err)
		}
		b, _ := io.ReadAll(resp.Body)
		tc.Close()
		return string(b)
	}

	// SOCKS5 to the origin's IP: matched by SNI.
	if got := get(rig.dial(t, ou.Host)); got != "pinned ok" {
		t.Fatalf("socks5: %q", got)
	}
	// HTTP CONNECT.
	raw, err := net.Dial("tcp", rig.addr)
	if err != nil {
		t.Fatal(err)
	}
	raw.SetDeadline(time.Now().Add(5 * time.Second))
	io.WriteString(raw, "CONNECT "+ou.Host+" HTTP/1.1\r\nHost: "+ou.Host+"\r\n\r\n")
	br := bufio.NewReader(raw)
	if resp, err := http.ReadResponse(br, nil); err != nil || resp.StatusCode != 200 {
		t.Fatalf("CONNECT: %v %v", resp, err)
	}
	if got := get(raw); got != "pinned ok" {
		t.Fatalf("connect: %q", got)
	}

	deadline := time.Now().Add(3 * time.Second)
	var p capture.Page
	for time.Now().Before(deadline) {
		p, _ = rig.store.Search(capture.Query{Filter: capture.Filter{State: "done"}})
		if p.Total == 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if p.Total != 2 {
		t.Fatalf("%d finished exchanges, want 2 passthroughs", p.Total)
	}
	for _, ex := range p.Exchanges {
		if ex.Kind != capture.KindTCP || !ex.Stream.Passthrough || ex.Stream.SNI != "example.com" || ex.Host != ou.Host ||
			len(ex.Messages) != 0 || ex.Stream.ClientBytes == 0 || ex.Stream.ServerBytes == 0 {
			t.Fatalf("passthrough capture %+v", ex)
		}
	}

	// A host not on the list is intercepted: the pinning client refuses
	// our forged leaf.
	other, _ := NewPassthrough([]string{"other.test"})
	rig2 := newSOCKSRig(t, origin, func(s *Server) { s.Passthrough = other })
	tc := tls.Client(rig2.dial(t, ou.Host), pinnedTLS)
	if err := tc.Handshake(); err == nil {
		t.Fatal("a host off the list was not intercepted")
	}
}
