package api

// The phone pairing pages (B5).
//
// GET /pair is for the computer running Peeling Machine and follows the
// GUI's rule in guard: free from loopback, the token or session cookie from
// anywhere else. It lists the LAN addresses this machine answers on, with a
// QR code per address that opens GET /setup on the phone, the CA's SHA-256
// fingerprint, per-platform steps and what the LAN opt-in exposes. While
// either port is on loopback it explains the opt-in instead.
//
// GET /setup is public (publicPagePaths in auth.go): it is what the phone
// sees before it has any token. It shows only what a device that can reach
// the API port already learns from the public /api/ca and the open proxy
// port: the proxy address for the Host it used, the CA download and the
// CA's fingerprint. No token, no traffic, no list of this machine's
// addresses.
//
// Both are server-rendered html/template pages, so they work when the SPA
// bundle is missing or broken. Neither shows the token, and neither changes
// a setting: listen addresses and the token stay what the command line made
// them.

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/skip2/go-qrcode"
)

// LANAddr is one address of a network interface of this machine.
type LANAddr struct {
	IP    net.IP
	Iface string // interface name, e.g. en0
}

// interfaceAddrs lists the addresses of this machine's interfaces that are
// up and not loopback; the default for Server.lanAddrs.
func interfaceAddrs() ([]LANAddr, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var out []LANAddr
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok {
				out = append(out, LANAddr{IP: n.IP, Iface: ifc.Name})
			}
		}
	}
	return out, nil
}

// lanCandidates keeps the IPv4 addresses a phone could reach (not
// loopback, link-local or unspecified), once each, private ranges
// (10/8, 172.16/12, 192.168/16) first and otherwise in interface order.
// Phones' Wi-Fi proxy settings want an IPv4 address in practice.
func lanCandidates(addrs []LANAddr) []LANAddr {
	seen := map[string]bool{}
	var out []LANAddr
	for _, a := range addrs {
		ip := a.IP.To4()
		if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
			continue
		}
		if seen[ip.String()] {
			continue
		}
		seen[ip.String()] = true
		out = append(out, LANAddr{IP: ip, Iface: a.Iface})
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].IP.IsPrivate() && !out[j].IP.IsPrivate()
	})
	return out
}

// bind describes a listen address as the pages need it.
type bind struct {
	host     string // as configured; "" for a wildcard
	port     string
	wildcard bool // 0.0.0.0, :: or no host: every interface
	loopback bool // only this machine can connect
	ok       bool // the address parsed
}

func parseBind(addr string) bind {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" {
		return bind{}
	}
	b := bind{host: host, port: port, ok: true}
	ip := net.ParseIP(host)
	switch {
	case host == "" || (ip != nil && ip.IsUnspecified()):
		b.host, b.wildcard = "", true
	case strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback()):
		b.loopback = true
	}
	return b
}

// onLAN reports whether other devices can connect to the address.
func (b bind) onLAN() bool { return b.ok && !b.loopback }

// portOr is the bound port, or def when the address didn't parse.
func (b bind) portOr(def string) string {
	if b.port != "" {
		return b.port
	}
	return def
}

// caFingerprint is the SHA-256 of the CA certificate's DER bytes, as
// `openssl x509 -fingerprint -sha256` prints it: upper-case hex pairs
// joined by colons.
func caFingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(parts, ":")
}

// qrMatrix is the QR code for payload, quiet zone included: true is a dark
// module, rows top to bottom.
func qrMatrix(payload string) ([][]bool, error) {
	q, err := qrcode.New(payload, qrcode.Medium)
	if err != nil {
		return nil, err
	}
	return q.Bitmap(), nil
}

// qrSVG renders payload's QR code as inline SVG, one unit per module. The
// markup is built from numbers only (the payload goes in through
// html/template escaping), so it is safe as template.HTML.
func qrSVG(payload string) (template.HTML, error) {
	m, err := qrMatrix(payload)
	if err != nil {
		return "", err
	}
	n := len(m)
	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="qr" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges" role="img" aria-label="QR code">`, n, n)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="#fff"/><path fill="#000" d="`, n, n)
	for y, row := range m {
		for x, dark := range row {
			if dark {
				fmt.Fprintf(&b, "M%d,%dh1v1h-1z", x, y)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return template.HTML(b.String()), nil
}

// pairChoice is one address the phone can use.
type pairChoice struct {
	Host      string // the API's host for this choice (an IP, or the configured name)
	Iface     string
	SetupURL  string // what the QR holds
	Proxy     string // host:port the phone's Wi-Fi proxy setting names
	ProxyHost string
	Href      string // /pair?ip=… selects it
	Selected  bool
}

type pairData struct {
	L                    pageLang
	APIOnLAN, ProxyOnLAN bool
	APIAddr, ProxyAddr   string // as configured
	APIPort, ProxyPort   string
	Choices              []pairChoice
	Selected             *pairChoice
	QR                   template.HTML
	Fingerprint          string
	CAPath               string
	ListErr              string
}

// pairChoices lists the addresses a phone can use, given where the API and
// the proxy listen. A wildcard API answers on every interface, so it offers
// each LAN address (or only the proxy's, when the proxy is bound to one);
// an API bound to one address offers that one.
func (s *Server) pairChoices(api, prx bind) ([]pairChoice, error) {
	type hostChoice struct{ host, iface string }
	var hosts []hostChoice
	switch {
	case !api.wildcard:
		hosts = []hostChoice{{host: api.host}}
	case !prx.wildcard:
		hosts = []hostChoice{{host: prx.host}}
	default:
		list := s.lanAddrs
		if list == nil {
			list = interfaceAddrs
		}
		addrs, err := list()
		if err != nil {
			return nil, err
		}
		for _, a := range lanCandidates(addrs) {
			hosts = append(hosts, hostChoice{a.IP.String(), a.Iface})
		}
	}
	out := make([]pairChoice, 0, len(hosts))
	for _, h := range hosts {
		proxyHost := prx.host
		if prx.wildcard {
			proxyHost = h.host
		}
		out = append(out, pairChoice{
			Host:      h.host,
			Iface:     h.iface,
			SetupURL:  "http://" + net.JoinHostPort(h.host, api.port) + "/setup",
			Proxy:     net.JoinHostPort(proxyHost, prx.port),
			ProxyHost: proxyHost,
			Href:      "/pair?" + url.Values{"ip": {h.host}}.Encode(),
		})
	}
	return out, nil
}

func (s *Server) pairPage(w http.ResponseWriter, r *http.Request) {
	api, prx := parseBind(s.Addr), parseBind(s.ProxyAddr)
	d := pairData{
		L:           s.pageLang(r, "/pair", "pair.title"),
		APIOnLAN:    api.onLAN(),
		ProxyOnLAN:  prx.onLAN(),
		APIAddr:     s.Addr,
		ProxyAddr:   s.ProxyAddr,
		APIPort:     api.portOr("9090"),
		ProxyPort:   prx.portOr("8080"),
		Fingerprint: caFingerprint(s.CA.Cert.Raw),
		CAPath:      s.CA.CertPath(),
	}
	if d.APIOnLAN && d.ProxyOnLAN {
		choices, err := s.pairChoices(api, prx)
		if err != nil {
			d.ListErr = err.Error()
		}
		want := r.URL.Query().Get("ip")
		sel := 0
		for i, c := range choices {
			if c.Host == want {
				sel = i
			}
			choices[i].Href = "/pair?" + d.L.withLang(url.Values{"ip": {c.Host}}).Encode()
		}
		if len(choices) > 0 {
			choices[sel].Selected = true
			d.Choices = choices
			d.Selected = &d.Choices[sel]
			qr, err := qrSVG(d.Selected.SetupURL)
			if err != nil {
				http.Error(w, "qr: "+err.Error(), http.StatusInternalServerError)
				return
			}
			d.QR = qr
		}
	}
	renderPage(w, pairTmpl, d)
}

type setupData struct {
	L           pageLang
	ProxyOnLAN  bool
	ProxyHost   string
	ProxyPort   string
	Fingerprint string
}

// setupPage is the phone-facing page. The proxy address is the host the
// phone reached the API on (a wildcard proxy listens there too) or the
// proxy's own bound address.
func (s *Server) setupPage(w http.ResponseWriter, r *http.Request) {
	prx := parseBind(s.ProxyAddr)
	d := setupData{
		L:           s.pageLang(r, "/setup", "setup.title"),
		ProxyOnLAN:  prx.onLAN(),
		ProxyHost:   prx.host,
		ProxyPort:   prx.portOr("8080"),
		Fingerprint: caFingerprint(s.CA.Cert.Raw),
	}
	if prx.wildcard {
		d.ProxyHost = normalizeHost(r.Host)
	}
	renderPage(w, setupTmpl, d)
}

// renderPage writes a pairing page with headers that keep it out of caches
// and frames: it is rendered per request from live settings and the
// browser's language.
func renderPage(w http.ResponseWriter, t *template.Template, data any) {
	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		http.Error(w, "render: "+err.Error(), http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Add("Vary", "Accept-Language")
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(buf.Bytes())
}
