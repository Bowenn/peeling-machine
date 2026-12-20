package proxy

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"path"
	"strings"
	"sync/atomic"
	"time"

	"github.com/bowen/peeling-machine/internal/filewatch"
)

// Passthrough is the TLS passthrough list: hosts whose TLS is tunneled
// without decryption, for apps that pin their certificates and would fail
// against a forged leaf. It applies to HTTP CONNECT and SOCKS5 tunnels
// alike. A match is recorded as a tcp exchange with the tunnel's host, the
// ClientHello's SNI and byte counts, never its (encrypted) bytes.
//
// Entries are host globs with the same rules as the capture filter's host
// (Go path.Match, case-insensitive, '*' spans dots): "*.example.com"
// matches subdomains only, "*example.com" also example.com itself, and an
// entry with a port ("example.com:8443") matches only that port. A tunnel
// matches by its target host or by the SNI its client sends.
//
// The list comes from --tls-passthrough (globs) and, optionally,
// --tls-passthrough-file: one glob per line, '#' starts a comment,
// reloaded when the file changes. A broken edit keeps the previous list.
type Passthrough struct {
	flag []string                 // from the flag; never changes
	cur  atomic.Pointer[[]string] // flag + file
	fw   *filewatch.Watcher
}

// NewPassthrough returns a fixed list of globs.
func NewPassthrough(globs []string) (*Passthrough, error) {
	clean, err := parsePassthroughGlobs(globs)
	if err != nil {
		return nil, err
	}
	p := &Passthrough{flag: clean}
	p.cur.Store(&clean)
	return p, nil
}

// PassthroughFromFile is NewPassthrough plus the globs in path, reloaded
// when it changes (every interval; 0 means filewatch.DefaultInterval). A
// file that does not exist (yet) adds nothing; a broken one fails here.
func PassthroughFromFile(path string, globs []string, interval time.Duration, log *slog.Logger) (*Passthrough, error) {
	p, err := NewPassthrough(globs)
	if err != nil {
		return nil, err
	}
	p.fw = filewatch.New(path, "tls passthrough list", interval, log, func() error {
		raw, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			p.set(nil)
			return nil
		}
		if err != nil {
			return err
		}
		file, err := parsePassthroughFile(raw)
		if err != nil {
			return err
		}
		p.set(file)
		return nil
	})
	if err := p.fw.Reload(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	p.fw.Start()
	return p, nil
}

func (p *Passthrough) set(file []string) {
	all := append(append([]string(nil), p.flag...), file...)
	p.cur.Store(&all)
}

// Stop ends the file watcher, if any.
func (p *Passthrough) Stop() {
	if p != nil && p.fw != nil {
		p.fw.Stop()
	}
}

// Globs is the current list.
func (p *Passthrough) Globs() []string {
	if p == nil {
		return nil
	}
	return *p.cur.Load()
}

// Active reports whether any host is on the list (nil: none).
func (p *Passthrough) Active() bool { return len(p.Globs()) > 0 }

// Match reports whether the tunnel to authority (host:port), whose client
// asked for sni (may be empty), is on the list.
func (p *Passthrough) Match(authority, sni string) bool {
	globs := p.Globs()
	if len(globs) == 0 {
		return false
	}
	host, port, err := net.SplitHostPort(authority)
	if err != nil {
		host = authority
	}
	targets := []string{host}
	if sni != "" && !strings.EqualFold(sni, host) {
		targets = append(targets, sni)
	}
	for _, t := range targets {
		t = strings.ToLower(strings.TrimSuffix(t, "."))
		withPort := t
		if port != "" {
			withPort = net.JoinHostPort(t, port)
		}
		for _, g := range globs {
			target := t
			if _, _, err := net.SplitHostPort(g); err == nil {
				target = withPort
			}
			if g == target {
				return true
			}
			if ok, _ := path.Match(g, target); ok {
				return true
			}
		}
	}
	return false
}

func parsePassthroughGlobs(globs []string) ([]string, error) {
	var out []string
	for _, g := range globs {
		g = strings.ToLower(strings.TrimSpace(g))
		if g == "" {
			continue
		}
		if _, err := path.Match(g, ""); err != nil {
			return nil, fmt.Errorf("tls passthrough: invalid host glob %q", g)
		}
		out = append(out, g)
	}
	return out, nil
}

func parsePassthroughFile(raw []byte) ([]string, error) {
	var globs []string
	sc := bufio.NewScanner(bytes.NewReader(raw))
	n := 0
	for sc.Scan() {
		n++
		line, _, _ := strings.Cut(sc.Text(), "#")
		for _, g := range strings.FieldsFunc(line, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
			if _, err := path.Match(strings.ToLower(g), ""); err != nil {
				return nil, fmt.Errorf("line %d: invalid host glob %q", n, g)
			}
			globs = append(globs, strings.ToLower(g))
		}
	}
	return globs, sc.Err()
}

// readClientHello reads the client's TLS ClientHello off c without
// answering it, and returns it with a conn that replays every byte read.
// hello is nil when the bytes are not a ClientHello (the caller's
// handshake then fails as it would have).
func readClientHello(c net.Conn) (*tls.ClientHelloInfo, net.Conn) {
	var seen bytes.Buffer
	rc := &recordingConn{Conn: c, r: io.TeeReader(c, &seen)}
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	defer c.SetReadDeadline(time.Time{})
	var hello *tls.ClientHelloInfo
	_ = tls.Server(rc, &tls.Config{GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
		hello = &tls.ClientHelloInfo{ServerName: h.ServerName}
		return nil, errHelloRead
	}}).Handshake()
	return hello, &peekedConn{Conn: c, prefix: seen.Bytes()}
}

var errHelloRead = errors.New("client hello read")

// recordingConn reads through r and swallows writes (the alert the
// aborted handshake sends must not reach the client).
type recordingConn struct {
	net.Conn
	r io.Reader
}

func (c *recordingConn) Read(b []byte) (int, error)  { return c.r.Read(b) }
func (c *recordingConn) Write(b []byte) (int, error) { return len(b), nil }
