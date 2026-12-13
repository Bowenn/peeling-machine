package transport

import (
	"errors"
	"net"
	"net/http"
	"strings"
)

// ErrSelfRequest is returned for a request aimed at one of Peeling Machine's
// own listeners.
var ErrSelfRequest = errors.New("refusing to proxy a request to peeling-machine's own listener")

// GuardSelf wraps rt so the proxy refuses requests addressed to its own
// listeners on this machine: the given listen addresses ("host:port", e.g.
// the API and proxy addresses).
//
// This matters for the API: it hands the GUI token cookie to loopback peers,
// and a request forwarded by the proxy arrives from loopback. Without the
// guard, any client allowed to use the proxy (a phone after the LAN opt-in)
// could fetch http://127.0.0.1:9090/ through it and collect the token. It
// also stops the proxy from looping into itself.
//
// A destination counts as "this machine" when its host is localhost (or a
// *.localhost name), a loopback or unspecified IP literal, or the host part
// of one of addrs. Other names that happen to resolve to loopback are left
// to the API's Host allowlist, which rejects them.
func GuardSelf(rt RoundTripper, addrs ...string) RoundTripper {
	g := &selfGuard{rt: rt, ports: map[string]bool{}, names: map[string]bool{}}
	for _, a := range addrs {
		host, port, err := net.SplitHostPort(a)
		if err != nil || port == "" {
			continue
		}
		g.ports[port] = true
		if h := strings.ToLower(strings.TrimSuffix(host, ".")); h != "" {
			g.names[h] = true
		}
	}
	return g
}

type selfGuard struct {
	rt    RoundTripper
	ports map[string]bool
	names map[string]bool
}

func (g *selfGuard) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL != nil {
		port := r.URL.Port()
		if port == "" {
			port = "80"
			if strings.EqualFold(r.URL.Scheme, "https") || strings.EqualFold(r.URL.Scheme, "wss") {
				port = "443"
			}
		}
		if g.ports[port] && g.isThisMachine(r.URL.Hostname()) {
			return nil, ErrSelfRequest
		}
	}
	return g.rt.RoundTrip(r)
}

func (g *selfGuard) isThisMachine(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	if h == "localhost" || strings.HasSuffix(h, ".localhost") || g.names[h] {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && (ip.IsLoopback() || ip.IsUnspecified())
}
