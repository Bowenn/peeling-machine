package transport

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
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

// GuardSelf wraps rt so the proxy refuses two kinds of request (and raw
// connection: the result is a Dialer too, see DialContext):
//
//  1. Any request addressed to its own listeners on this machine: the given
//     listen addresses ("host:port", e.g. the API and proxy addresses).
//  2. A request from a client on another machine (see WithClientAddr) to any
//     loopback destination here. Loopback-only services (the Vite dev
//     server, which adds the API token; databases; other dev servers) must
//     not become reachable from the LAN just because the proxy is.
//
// This matters for the API: it hands the GUI session cookie to loopback
// peers, and a request forwarded by the proxy arrives from loopback. Without
// the guard, any client allowed to use the proxy (a phone after the LAN
// opt-in) could fetch http://127.0.0.1:9090/ through it and collect a
// session. It also stops the proxy from looping into itself.
//
// For rule 1 a destination is "this machine" when its host is loopback (see
// isLoopbackHost), the host part of one of addrs, or, on one of our ports, a
// name the guard's own lookup resolves to a loopback or unspecified address:
// the system resolver turns numeric shorthands like 127.1, 2130706433 or
// 0x7f000001 into 127.0.0.1, and a request through our own proxy port would
// loop. A lookup failure lets a local client through (a direct dial uses the
// same resolver; remote clients are covered by rule 2). Local clients may
// still reach other loopback ports, so debugging a local dev server through
// the proxy keeps working.
//
// For rule 2 the guard also resolves the destination name itself (with the
// request's context, capped at resolveTimeout) and refuses it if any
// address is loopback or unspecified. HTTP and SOCKS5 upstreams resolve
// names on the upstream, so a check at dial time (Direct's) would never see
// them; an upstream on this machine (ssh -D, a local corporate or VPN
// proxy) would otherwise carry 127.0.0.1.nip.io back into our loopback.
// A name our resolver reports as not found passes, since an upstream may
// know names this machine doesn't; any other lookup failure refuses. A name
// that changes its answer between our lookup and the upstream's (DNS
// rebinding with a short TTL) is not covered for chained upstreams; Direct
// re-checks the dialled address.
func GuardSelf(rt RoundTripper, addrs ...string) RoundTripper {
	return guardSelf(rt, net.DefaultResolver.LookupIPAddr, addrs...)
}

// resolveTimeout bounds the guard's own DNS lookup for remote clients.
const resolveTimeout = 5 * time.Second

type lookupFunc func(ctx context.Context, host string) ([]net.IPAddr, error)

func guardSelf(rt RoundTripper, lookup lookupFunc, addrs ...string) RoundTripper {
	g := &selfGuard{rt: rt, lookup: lookup, ports: map[string]bool{}, names: map[string]bool{}}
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
	lookup lookupFunc
	ports  map[string]bool
	names  map[string]bool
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
		if err := g.check(r.Context(), normHost(r.URL.Hostname()), port, true); err != nil {
			return nil, err
		}
	}
	return g.rt.RoundTrip(r)
}

// check applies both rules to a destination: rule 1 (our own listeners,
// which are TCP: skipped for UDP) and rule 2 (a remote client to loopback).
func (g *selfGuard) check(ctx context.Context, host, port string, tcp bool) error {
	loopback := isLoopbackHost(host)
	ownPort := tcp && g.ports[port]
	if ownPort && (loopback || g.names[host]) {
		return ErrSelfRequest
	}
	if clientIsRemote(ctx) {
		if loopback {
			return ErrLoopbackFromRemote
		}
		return g.refuseLoopbackName(ctx, host, ErrLoopbackFromRemote, false)
	}
	if ownPort {
		return g.refuseLoopbackName(ctx, host, ErrSelfRequest, true)
	}
	return nil
}

// refuseLoopbackName resolves host and fails with refusal if any of its
// addresses is loopback or unspecified. IP literals were already judged by
// isLoopbackHost. A name our resolver reports as not found passes; any
// other lookup failure refuses, unless passOnFailure.
func (g *selfGuard) refuseLoopbackName(ctx context.Context, host string, refusal error, passOnFailure bool) error {
	if host == "" || net.ParseIP(host) != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, resolveTimeout)
	defer cancel()
	ips, err := g.lookup(ctx, host)
	if err != nil {
		var dnsErr *net.DNSError
		if passOnFailure || errors.As(err, &dnsErr) && dnsErr.IsNotFound {
			return nil
		}
		return fmt.Errorf("refusing to proxy a request from another machine: cannot resolve %s to check for loopback: %w", host, err)
	}
	for _, ip := range ips {
		if ip.IP.IsLoopback() || ip.IP.IsUnspecified() {
			return fmt.Errorf("%w (%s resolves to %s)", refusal, host, ip.IP)
		}
	}
	return nil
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
