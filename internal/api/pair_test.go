package api

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"image"
	"image/color"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/bowen/peeling-machine/internal/ca"
	"github.com/bowen/peeling-machine/internal/capture"
	"github.com/makiuchi-d/gozxing"
	gzqr "github.com/makiuchi-d/gozxing/qrcode"
)

// fakeIfaces is a multi-homed machine: link-local, loopback, a duplicate,
// a CGNAT (not private) address listed before the private ones, IPv6.
func fakeIfaces() ([]LANAddr, error) {
	return []LANAddr{
		{IP: net.ParseIP("fe80::1"), Iface: "en0"},
		{IP: net.ParseIP("100.64.0.2"), Iface: "utun3"},
		{IP: net.ParseIP("127.0.0.1"), Iface: "lo0"},
		{IP: net.ParseIP("169.254.10.1"), Iface: "en5"},
		{IP: net.ParseIP("192.168.1.5"), Iface: "en0"},
		{IP: net.ParseIP("fd00::5"), Iface: "en0"},
		{IP: net.ParseIP("10.0.0.7"), Iface: "en1"},
		{IP: net.ParseIP("192.168.1.5"), Iface: "en0"},
	}, nil
}

// newPairAPI builds a token-checking API listening at apiAddr with the
// proxy at proxyAddr; requests go through serve (a recorder), so tests
// choose RemoteAddr and Host.
func newPairAPI(t *testing.T, apiAddr, proxyAddr string, ifaces func() ([]LANAddr, error)) *Server {
	t.Helper()
	c, err := ca.LoadOrCreate(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := New(apiAddr, capture.NewRingStore(10), c)
	s.Token = testToken
	s.ProxyAddr = proxyAddr
	s.lanAddrs = ifaces
	return s
}

type pairReq struct {
	path   string
	remote string // RemoteAddr; default loopback
	host   string // Host header; default 127.0.0.1:9090
	header map[string]string
}

func serve(t *testing.T, s *Server, pr pairReq) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("GET", "http://x"+pr.path, nil)
	r.RemoteAddr = pr.remote
	if r.RemoteAddr == "" {
		r.RemoteAddr = "127.0.0.1:50000"
	}
	r.Host = pr.host
	if r.Host == "" {
		r.Host = "127.0.0.1:9090"
	}
	for k, v := range pr.header {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

const lanPeer = "192.168.1.20:51000"

func TestPairAuth(t *testing.T) {
	s := newPairAPI(t, "0.0.0.0:9090", "0.0.0.0:8080", fakeIfaces)
	lanHost := "192.168.1.5:9090"

	// This machine: served like a GUI page, and a navigation sets the cookie.
	w := serve(t, s, pairReq{path: "/pair", header: map[string]string{"Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}})
	if w.Code != 200 {
		t.Fatalf("loopback /pair: %d", w.Code)
	}
	if !strings.Contains(w.Header().Get("Set-Cookie"), "pm_session_9090=") {
		t.Errorf("loopback navigation got no session cookie: %q", w.Header().Get("Set-Cookie"))
	}

	// A LAN peer without a token gets the token page.
	w = serve(t, s, pairReq{path: "/pair", remote: lanPeer, host: lanHost})
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "Token required") {
		t.Fatalf("LAN /pair without token: %d %q", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "<svg") {
		t.Fatal("token page shows the QR")
	}
	if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self'") {
		t.Errorf("token page CSP: %q", csp)
	}
	// Its form sends the pasted token back to /pair, where the swap lands.
	if !strings.Contains(w.Body.String(), `<form method="get" action="/pair">`) {
		t.Errorf("token form doesn't return to /pair: %s", w.Body.String())
	}
	// Any other path goes to /, in particular ones browsers would read as
	// another origin once they drop tabs and line breaks.
	for _, p := range []string{"//evil.example/x", "/\\evil.example/x", "/\t/evil.example", "/\n/evil.example", "/pair/\t/x", "/exchanges"} {
		r := httptest.NewRequest("GET", "http://x/", nil)
		r.URL.Path = p
		r.RemoteAddr, r.Host = lanPeer, lanHost
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		if !strings.Contains(w.Body.String(), `action="/">`) {
			t.Errorf("%q: form action not /: %s", p, w.Body.String())
		}
	}

	// A wrong token stays out.
	w = serve(t, s, pairReq{path: "/pair?token=nope", remote: lanPeer, host: lanHost})
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("LAN /pair with a bad token: %d", w.Code)
	}

	// The token is swapped for the cookie and dropped from the URL; the
	// picker parameter stays.
	w = serve(t, s, pairReq{path: "/pair?ip=10.0.0.7&token=" + testToken, remote: lanPeer, host: lanHost})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("LAN /pair?token: %d", w.Code)
	}
	if loc := w.Header().Get("Location"); loc != "/pair?ip=10.0.0.7" {
		t.Errorf("redirect: %q", loc)
	}
	cookie := w.Result().Cookies()
	if len(cookie) != 1 {
		t.Fatalf("cookies: %v", cookie)
	}
	w = serve(t, s, pairReq{path: "/pair?ip=10.0.0.7", remote: lanPeer, host: lanHost,
		header: map[string]string{"Cookie": cookie[0].Name + "=" + cookie[0].Value}})
	if w.Code != 200 || !strings.Contains(w.Body.String(), "http://10.0.0.7:9090/setup") {
		t.Fatalf("LAN /pair with cookie: %d", w.Code)
	}

	// Bearer works too.
	w = serve(t, s, pairReq{path: "/pair", remote: lanPeer, host: lanHost,
		header: map[string]string{"Authorization": "Bearer " + testToken}})
	if w.Code != 200 {
		t.Fatalf("LAN /pair with bearer: %d", w.Code)
	}

	// /setup is the phone's page: public, and it hands out no cookie.
	w = serve(t, s, pairReq{path: "/setup", remote: lanPeer, host: lanHost})
	if w.Code != 200 {
		t.Fatalf("LAN /setup: %d", w.Code)
	}
	if c := w.Header().Get("Set-Cookie"); c != "" {
		t.Errorf("/setup set a cookie: %q", c)
	}
	w = serve(t, s, pairReq{path: "/setup", header: map[string]string{"Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}})
	if c := w.Header().Get("Set-Cookie"); c != "" {
		t.Errorf("loopback /setup set a cookie: %q", c)
	}
	// Only /setup itself is public.
	w = serve(t, s, pairReq{path: "/setup/x", remote: lanPeer, host: lanHost})
	if w.Code != http.StatusUnauthorized {
		t.Errorf("LAN /setup/x: %d", w.Code)
	}

	// DNS rebinding: a name that isn't ours is refused on both pages.
	for _, p := range []string{"/pair", "/setup"} {
		w = serve(t, s, pairReq{path: p, host: "evil.example:9090"})
		if w.Code != http.StatusForbidden {
			t.Errorf("%s with a foreign Host: %d", p, w.Code)
		}
	}
}

func TestPairHeaders(t *testing.T) {
	s := newPairAPI(t, "0.0.0.0:9090", "0.0.0.0:8080", fakeIfaces)
	for _, p := range []string{"/pair", "/setup"} {
		w := serve(t, s, pairReq{path: p})
		if w.Code != 200 {
			t.Fatalf("%s: %d", p, w.Code)
		}
		h := w.Header()
		if ct := h.Get("Content-Type"); ct != "text/html; charset=utf-8" {
			t.Errorf("%s content type: %q", p, ct)
		}
		if cc := h.Get("Cache-Control"); cc != "no-store" {
			t.Errorf("%s Cache-Control: %q", p, cc)
		}
		if csp := h.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "frame-ancestors 'none'") {
			t.Errorf("%s CSP: %q", p, csp)
		}
		if rp := h.Get("Referrer-Policy"); rp != "no-referrer" {
			t.Errorf("%s Referrer-Policy: %q", p, rp)
		}
		body := w.Body.String()
		if strings.Contains(body, testToken) {
			t.Errorf("%s shows the token", p)
		}
		if strings.Contains(body, "<script") {
			t.Errorf("%s has a script", p)
		}
	}
}

func TestPairLoopbackOnly(t *testing.T) {
	cases := []struct {
		name, api, proxy string
		want, notWant    []string
	}{
		{"both", "127.0.0.1:9191", "127.0.0.1:8181",
			[]string{"--proxy-addr 0.0.0.0:8181 --api-addr 0.0.0.0:9191", "the proxy listens on <code>127.0.0.1:8181</code>", "the API and this page listen on <code>127.0.0.1:9191</code>", "WARN: proxy listening on 0.0.0.0:8181"},
			[]string{"<svg", "/setup"}},
		{"proxy only", "0.0.0.0:9090", "localhost:8080",
			[]string{"the proxy listens on <code>localhost:8080</code>"},
			[]string{"<svg", "the API and this page listen on"}},
		{"api only", "[::1]:9090", "0.0.0.0:8080",
			[]string{"the API and this page listen on <code>[::1]:9090</code>"},
			[]string{"<svg", "the proxy listens on"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			called := false
			s := newPairAPI(t, c.api, c.proxy, func() ([]LANAddr, error) { called = true; return fakeIfaces() })
			body := serve(t, s, pairReq{path: "/pair"}).Body.String()
			for _, w := range c.want {
				if !strings.Contains(body, w) {
					t.Errorf("missing %q", w)
				}
			}
			for _, w := range c.notWant {
				if strings.Contains(body, w) {
					t.Errorf("unexpected %q", w)
				}
			}
			if called {
				t.Error("listed interfaces while on loopback")
			}
			if !strings.Contains(body, "This page changes no setting") {
				t.Error("no 'changes no setting' note")
			}
		})
	}
}

func TestPairLANView(t *testing.T) {
	s := newPairAPI(t, "0.0.0.0:9090", "0.0.0.0:8080", fakeIfaces)
	body := serve(t, s, pairReq{path: "/pair"}).Body.String()
	for _, w := range []string{
		"http://192.168.1.5:9090/setup",
		"api url --api-addr 192.168.1.5:9090",
		"The proxy port has no authentication",
		"No idle timeouts",
		"No global cap on UDP associations",
		"A client that leaves inside a tunnel",
		"Certificate Trust Settings",
		"Encryption &amp; credentials",
		"Firefox",
		caFingerprint(s.CA.Cert.Raw),
	} {
		if !strings.Contains(body, w) {
			t.Errorf("LAN view lacks %q", w)
		}
	}
	if got := decodeQR(t, body); got != "http://192.168.1.5:9090/setup" {
		t.Errorf("QR = %q", got)
	}
}

func TestPairPicker(t *testing.T) {
	s := newPairAPI(t, "0.0.0.0:9090", "0.0.0.0:8080", fakeIfaces)

	// Private addresses first, in interface order, then the rest; once
	// each; no loopback, link-local or IPv6.
	got, err := s.pairChoices(parseBind(s.Addr), parseBind(s.ProxyAddr))
	if err != nil {
		t.Fatal(err)
	}
	var hosts []string
	for _, c := range got {
		hosts = append(hosts, c.Host+"/"+c.Iface+"/"+c.Proxy)
	}
	want := "192.168.1.5/en0/192.168.1.5:8080 10.0.0.7/en1/10.0.0.7:8080 100.64.0.2/utun3/100.64.0.2:8080"
	if strings.Join(hosts, " ") != want {
		t.Errorf("choices:\n got %s\nwant %s", strings.Join(hosts, " "), want)
	}

	body := serve(t, s, pairReq{path: "/pair"}).Body.String()
	for _, w := range []string{`<strong>192.168.1.5 (en0)</strong>`, `<a href="/pair?ip=10.0.0.7">10.0.0.7 (en1)</a>`, `<a href="/pair?ip=100.64.0.2">`} {
		if !strings.Contains(body, w) {
			t.Errorf("picker lacks %q", w)
		}
	}

	body = serve(t, s, pairReq{path: "/pair?ip=10.0.0.7"}).Body.String()
	if got := decodeQR(t, body); got != "http://10.0.0.7:9090/setup" {
		t.Errorf("picked QR = %q", got)
	}
	if !strings.Contains(body, `<dd class="mono">10.0.0.7</dd>`) {
		t.Error("proxy server not the picked address")
	}

	// An address that isn't offered falls back to the first.
	body = serve(t, s, pairReq{path: "/pair?ip=8.8.8.8"}).Body.String()
	if got := decodeQR(t, body); got != "http://192.168.1.5:9090/setup" {
		t.Errorf("fallback QR = %q", got)
	}
}

func TestPairBoundAddresses(t *testing.T) {
	never := func() ([]LANAddr, error) { return nil, errors.New("must not list") }
	cases := []struct {
		name, api, proxy string
		ifaces           func() ([]LANAddr, error)
		setup, proxyHost string
	}{
		{"api bound", "192.168.1.5:9090", "0.0.0.0:8080", never, "http://192.168.1.5:9090/setup", "192.168.1.5"},
		{"proxy bound", "0.0.0.0:9090", "10.0.0.7:8080", never, "http://10.0.0.7:9090/setup", "10.0.0.7"},
		{"both bound apart", "192.168.1.5:9090", "10.0.0.7:8080", never, "http://192.168.1.5:9090/setup", "10.0.0.7"},
		{"ipv6 bound", "[fd00::5]:9090", "[fd00::5]:8080", never, "http://[fd00::5]:9090/setup", "fd00::5"},
		{"one interface", "0.0.0.0:9090", "[::]:8080", func() ([]LANAddr, error) {
			return []LANAddr{{IP: net.ParseIP("192.168.0.9"), Iface: "wlan0"}}, nil
		}, "http://192.168.0.9:9090/setup", "192.168.0.9"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newPairAPI(t, c.api, c.proxy, c.ifaces)
			body := serve(t, s, pairReq{path: "/pair"}).Body.String()
			if got := decodeQR(t, body); got != c.setup {
				t.Errorf("QR = %q, want %q", got, c.setup)
			}
			if strings.Contains(body, `class="picker"`) {
				t.Error("picker shown for one address")
			}
			if !strings.Contains(body, `<dt>Proxy server</dt><dd class="mono">`+c.proxyHost+`</dd>`) {
				t.Errorf("proxy server is not %s", c.proxyHost)
			}
		})
	}
}

func TestPairNoAddress(t *testing.T) {
	s := newPairAPI(t, "0.0.0.0:9090", "0.0.0.0:8080", func() ([]LANAddr, error) {
		return nil, errors.New("no interfaces for you")
	})
	body := serve(t, s, pairReq{path: "/pair"}).Body.String()
	if !strings.Contains(body, "No LAN address found") || !strings.Contains(body, "no interfaces for you") {
		t.Errorf("no-address view: %s", body)
	}
	s = newPairAPI(t, "0.0.0.0:9090", "0.0.0.0:8080", func() ([]LANAddr, error) {
		return []LANAddr{{IP: net.ParseIP("127.0.0.1")}, {IP: net.ParseIP("fe80::1")}}, nil
	})
	if body := serve(t, s, pairReq{path: "/pair"}).Body.String(); !strings.Contains(body, "No LAN address found") {
		t.Error("loopback / link-local only should find nothing")
	}
}

func TestSetupPage(t *testing.T) {
	cases := []struct {
		name, proxy, host string
		want, notWant     []string
	}{
		{"wildcard proxy: the host the phone used", "0.0.0.0:8080", "192.168.1.5:9090",
			[]string{`<dt>Server</dt><dd class="mono">192.168.1.5</dd><dt>Port</dt><dd class="mono">8080</dd>`}, []string{"loopback only"}},
		{"wildcard proxy, ipv6 host", "[::]:8181", "[FD00::5]:9090",
			[]string{`<dd class="mono">fd00::5</dd>`, `<dd class="mono">8181</dd>`}, nil},
		{"bound proxy", "10.0.0.7:8080", "192.168.1.5:9090",
			[]string{`<dd class="mono">10.0.0.7</dd>`}, []string{"192.168.1.5"}},
		{"loopback proxy", "127.0.0.1:8080", "192.168.1.5:9090",
			[]string{"loopback only", "--proxy-addr 0.0.0.0:8080"}, []string{"<dt>Server</dt>"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newPairAPI(t, "0.0.0.0:9090", c.proxy, func() ([]LANAddr, error) {
				t.Error("/setup listed interfaces")
				return nil, nil
			})
			w := serve(t, s, pairReq{path: "/setup", remote: lanPeer, host: c.host})
			body := w.Body.String()
			if w.Code != 200 {
				t.Fatalf("status %d", w.Code)
			}
			for _, x := range append(c.want, `href="/api/ca"`, caFingerprint(s.CA.Cert.Raw), "Certificate Trust Settings") {
				if !strings.Contains(body, x) {
					t.Errorf("missing %q", x)
				}
			}
			for _, x := range append(c.notWant, s.CA.CertPath(), "10.0.0.7:9090/setup") {
				if strings.Contains(body, x) {
					t.Errorf("unexpected %q", x)
				}
			}
		})
	}
}

// TestCADownloadForPhones: the type iOS installs as a profile, a .crt name
// Android's installer lists, and the PEM whose fingerprint the pages show.
func TestCADownloadForPhones(t *testing.T) {
	s := newPairAPI(t, "0.0.0.0:9090", "0.0.0.0:8080", fakeIfaces)
	w := serve(t, s, pairReq{path: "/api/ca", remote: lanPeer, host: "192.168.1.5:9090"})
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/x-x509-ca-cert" {
		t.Errorf("content type %q", ct)
	}
	if cd := w.Header().Get("Content-Disposition"); cd != `attachment; filename="peeling-machine-ca.crt"` {
		t.Errorf("disposition %q", cd)
	}
	blk, _ := pem.Decode(w.Body.Bytes())
	if blk == nil || blk.Type != "CERTIFICATE" {
		t.Fatal("not a PEM certificate")
	}
	cert, err := x509.ParseCertificate(blk.Bytes)
	if err != nil || !cert.IsCA {
		t.Fatalf("not a CA: %v", err)
	}
	sum := sha256.Sum256(blk.Bytes)
	want := strings.ToUpper(fmt.Sprintf("%x", sum[:]))
	if got := strings.ReplaceAll(caFingerprint(s.CA.Cert.Raw), ":", ""); got != want {
		t.Errorf("fingerprint %s, want %s", got, want)
	}
	if fp := caFingerprint(s.CA.Cert.Raw); len(fp) != 32*3-1 || fp[2] != ':' {
		t.Errorf("fingerprint format %q", fp)
	}
}

var (
	svgRe    = regexp.MustCompile(`<svg class="qr"[^>]*viewBox="0 0 (\d+) (\d+)"[\s\S]*?<path fill="#000" d="([^"]*)"`)
	moduleRe = regexp.MustCompile(`M(\d+),(\d+)h1v1h-1z`)
)

// decodeQR reads the QR code back out of a page's inline SVG and decodes it
// with a QR reader independent of the encoder.
func decodeQR(t *testing.T, body string) string {
	t.Helper()
	m := svgRe.FindStringSubmatch(body)
	if m == nil {
		t.Fatal("no QR svg in the page")
	}
	n, _ := strconv.Atoi(m[1])
	const scale = 8
	img := image.NewGray(image.Rect(0, 0, n*scale, n*scale))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	for _, mod := range moduleRe.FindAllStringSubmatch(m[3], -1) {
		x, _ := strconv.Atoi(mod[1])
		y, _ := strconv.Atoi(mod[2])
		for dy := 0; dy < scale; dy++ {
			for dx := 0; dx < scale; dx++ {
				img.SetGray(x*scale+dx, y*scale+dy, color.Gray{})
			}
		}
	}
	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		t.Fatal(err)
	}
	res, err := gzqr.NewQRCodeReader().Decode(bmp, nil)
	if err != nil {
		t.Fatalf("decode QR: %v", err)
	}
	return res.GetText()
}
