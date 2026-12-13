package transport

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
)

// ErrSelfRequest is returned for a request aimed at one of Peeling Machine's
// own listeners.
var ErrSelfRequest = errors.New("refusing to proxy a request to peeling-machine's own listener")

// ErrLoopbackFromRemote is returned when a client on another machine asks
// the proxy for a loopback destination on this one.
var ErrLoopbackFromRemote = errors.New("refusing to proxy a request from another machine to this machine's loopback")

type clientAddrKey struct{}

// WithClientAddr records the network address of the client a request is
// being forwarded for (the proxy's peer). GuardSelf reads it.
func WithClientAddr(ctx context.Context, addr string) context.Context {
	return context.WithValue(ctx, clientAddrKey{}, addr)
}

// clientIsRemote reports whether ctx records a client that is not on
// loopback. Requests with no recorded client (made in-process, e.g. by the
// API) count as local.
func clientIsRemote(ctx context.Context) bool {
	addr, _ := ctx.Value(clientAddrKey{}).(string)
	if addr == "" {
		return false
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	ip := net.ParseIP(host)
	return ip == nil || !ip.IsLoopback()
}

// GuardSelf wraps rt so the proxy refuses two kinds of request:
//
//  1. Any request addressed to its own listeners on this machine: the given
//     listen addresses ("host:port", e.g. the API and proxy addresses).
//  2. A request from a client on another machine (see WithClientAddr) to any
//     loopback destination here. Loopback-only services (the Vite dev
//     server, which adds the API token; databases; other dev servers) must
//     not become reachable from the LAN just because the proxy is.
//
// This matters for the API: it hands the GUI token cookie to loopback peers,
// and a request forwarded by the proxy arrives from loopback. Without the
// guard, any client allowed to use the proxy (a phone after the LAN opt-in)
// could fetch http://127.0.0.1:9090/ through it and collect the token. It
// also stops the proxy from looping into itself.
//
// For rule 1 a destination is "this machine" when its host is loopback (see
// isLoopbackHost) or the host part of one of addrs. Other names that happen
// to resolve to loopback are left to the API's Host allowlist, which rejects
// them. Local clients may still reach other loopback ports, so debugging a
// local dev server through the proxy keeps working.
//
// For rule 2, hostnames from remote clients are also resolved here, so a
// name pointing at loopback (127.0.0.1.nip.io) is refused whichever upstream
// is in use. That matters for a loopback upstream proxy (ssh -D, a local
// corporate proxy), which would otherwise connect back into this machine.
// A name that doesn't resolve here passes: it may only exist behind the
// upstream. The upstream resolves again later, so a DNS server that answers
// differently the second time can still win against a loopback upstream;
// Direct() closes that gap for direct connections by checking at dial time.
func GuardSelf(rt RoundTripper, addrs ...string) RoundTripper {
	g := &selfGuard{rt: rt, ports: map[string]bool{}, names: map[string]bool{}, lookup: net.DefaultResolver.LookupIPAddr}
	for _, a := range addrs {
		host, port, err := net.SplitHostPort(a)
		if err != nil || port == "" {
			continue
		}
		g.ports[port] = true
		if h := normHost(host); h != "" {
			g.names[h] = true
		}
	}
	return g
}

type selfGuard struct {
	rt     RoundTripper
	ports  map[string]bool
	names  map[string]bool
	lookup func(ctx context.Context, host string) ([]net.IPAddr, error)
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
		host := normHost(r.URL.Hostname())
		loopback := isLoopbackHost(host)
		if g.ports[port] && (loopback || g.names[host]) {
			return nil, ErrSelfRequest
		}
		if clientIsRemote(r.Context()) {
			if loopback || g.resolvesToLoopback(r.Context(), host) {
				return nil, ErrLoopbackFromRemote
			}
		}
	}
	return g.rt.RoundTrip(r)
}

func (g *selfGuard) resolvesToLoopback(ctx context.Context, host string) bool {
	if host == "" || net.ParseIP(host) != nil {
		return false // IP literals were already judged by isLoopbackHost
	}
	addrs, err := g.lookup(ctx, host)
	if err != nil {
		return false
	}
	for _, a := range addrs {
		if a.IP.IsLoopback() || a.IP.IsUnspecified() {
			return true
		}
	}
	return false
}

func normHost(h string) string { return strings.ToLower(strings.TrimSuffix(h, ".")) }

// isLoopbackHost: localhost, *.localhost, or a loopback or unspecified IP
// literal (connecting to 0.0.0.0 / :: reaches this machine).
func isLoopbackHost(h string) bool {
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && (ip.IsLoopback() || ip.IsUnspecified())
}
