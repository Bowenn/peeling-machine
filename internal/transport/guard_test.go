package transport

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type recordRT struct{ calls int }

func (r *recordRT) RoundTrip(*http.Request) (*http.Response, error) {
	r.calls++
	return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
}

func TestGuardSelf(t *testing.T) {
	cases := []struct {
		url     string
		blocked bool
	}{
		{"http://127.0.0.1:9090/", true},
		{"http://127.0.0.1:9090/api/exchanges", true},
		{"http://localhost:9090/", true},
		{"http://LOCALHOST.:9090/", true},
		{"http://gui.localhost:9090/", true},
		{"http://[::1]:9090/", true},
		{"http://0.0.0.0:9090/", true},
		{"http://127.0.0.2:9090/", true},
		{"ws://127.0.0.1:9090/api/stream", true},
		{"http://127.0.0.1:8080/", true}, // the proxy itself: would loop
		{"http://mybox.local:9090/", true},
		{"http://127.0.0.1:3000/", false}, // a local dev server is fair game
		{"http://localhost/", false},
		{"https://localhost/", false},
		{"http://example.com:9090/", false},
		{"http://192.168.1.5:9090/", false}, // arrives from a LAN address: API asks for the token
	}
	for _, c := range cases {
		inner := &recordRT{}
		g := guardSelf(inner, newFakeDNS().lookup, "127.0.0.1:9090", "127.0.0.1:8080", "mybox.local:9090")
		req, _ := http.NewRequest(http.MethodGet, c.url, nil)
		resp, err := g.RoundTrip(req)
		if c.blocked {
			if !errors.Is(err, ErrSelfRequest) || inner.calls != 0 {
				t.Errorf("%s: want ErrSelfRequest and no upstream call, got err=%v calls=%d", c.url, err, inner.calls)
			}
			continue
		}
		if err != nil || inner.calls != 1 {
			t.Errorf("%s: want pass-through, got err=%v calls=%d", c.url, err, inner.calls)
		}
		if resp != nil {
			resp.Body.Close()
		}
	}
}

func TestGuardSelfWildcardBind(t *testing.T) {
	// --api-addr :9090 or 0.0.0.0:9090 still guards loopback on that port.
	for _, addr := range []string{":9090", "0.0.0.0:9090", "[::]:9090"} {
		g := GuardSelf(&recordRT{}, addr)
		req, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:9090/", nil)
		if _, err := g.RoundTrip(req); !errors.Is(err, ErrSelfRequest) {
			t.Errorf("addr %s: loopback request not blocked: %v", addr, err)
		}
	}
}

// fakeDNS is a lookupFunc with a fixed table; unknown names are NXDOMAIN.
type fakeDNS struct {
	mu      sync.Mutex
	table   map[string][]string
	lookups []string
}

func (f *fakeDNS) lookup(_ context.Context, host string) ([]net.IPAddr, error) {
	f.mu.Lock()
	f.lookups = append(f.lookups, host)
	f.mu.Unlock()
	addrs, ok := f.table[host]
	if !ok {
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	var out []net.IPAddr
	for _, a := range addrs {
		out = append(out, net.IPAddr{IP: net.ParseIP(a)})
	}
	return out, nil
}

func (f *fakeDNS) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.lookups)
}

func newFakeDNS() *fakeDNS {
	return &fakeDNS{table: map[string][]string{
		"127.0.0.1.nip.io": {"127.0.0.1"},
		"zero.test":        {"0.0.0.0"},
		"v6loop.test":      {"::1"},
		"mapped.test":      {"::ffff:127.0.0.1"},
		"mixed.test":       {"192.0.2.10", "127.0.0.1"},
		"public.test":      {"192.0.2.10", "2001:db8::10"},
		"lan.test":         {"192.168.1.5"},
		// What the system resolver makes of inet_aton shorthands.
		"127.1":      {"127.0.0.1"},
		"2130706433": {"127.0.0.1"},
		"0x7f000001": {"127.0.0.1"},
		"0":          {"0.0.0.0"},
	}}
}

const lanClient = "192.168.1.20:51000"

// TestGuardSelfOwnPortByName: rule 1 resolves a name on one of our ports,
// so numeric shorthands (127.1, 2130706433, 0x7f000001) and names that
// resolve to this machine can't reach our listeners. Other ports, and
// names that don't resolve to loopback, are not looked up or pass.
func TestGuardSelfOwnPortByName(t *testing.T) {
	dns := newFakeDNS()
	inner := &recordRT{}
	g := guardSelf(inner, dns.lookup, "127.0.0.1:9090", "127.0.0.1:8080")
	try := func(url string) error {
		req, _ := http.NewRequest(http.MethodGet, url, nil)
		req = req.WithContext(WithClientAddr(req.Context(), "127.0.0.1:50000"))
		resp, err := g.RoundTrip(req)
		if resp != nil {
			resp.Body.Close()
		}
		return err
	}
	for _, u := range []string{
		"http://127.1:9090/",
		"http://2130706433:9090/",
		"http://0x7f000001:8080/",
		"http://0:8080/",
		"http://127.0.0.1.nip.io:9090/",
		"http://mixed.test:8080/",
	} {
		if err := try(u); !errors.Is(err, ErrSelfRequest) {
			t.Errorf("%s: err=%v, want ErrSelfRequest", u, err)
		}
	}
	for _, addr := range []string{"127.1:9090", "0x7f000001:8080"} {
		if _, err := Dial(context.Background(), g, "tcp", addr); !errors.Is(err, ErrSelfRequest) {
			t.Errorf("dial %s: err=%v, want ErrSelfRequest", addr, err)
		}
	}
	if inner.calls != 0 {
		t.Fatalf("refused requests reached the upstream %d times", inner.calls)
	}
	before := dns.count()
	for _, u := range []string{"http://127.1:3000/", "http://127.0.0.1.nip.io:5173/"} {
		if err := try(u); err != nil {
			t.Errorf("%s: %v", u, err)
		}
	}
	if got := dns.count(); got != before {
		t.Errorf("lookup ran %d times for other ports", got-before)
	}
	for _, u := range []string{"http://public.test:8080/", "http://unknown.test:9090/"} {
		if err := try(u); err != nil {
			t.Errorf("%s: %v", u, err)
		}
	}
	// A lookup that fails (not "not found") lets a local client through:
	// our resolver is the one a direct dial would use, so it can't reach
	// us by that name either.
	broken := guardSelf(&recordRT{}, func(context.Context, string) ([]net.IPAddr, error) {
		return nil, &net.DNSError{Err: "server misbehaving", Name: "x"}
	}, "127.0.0.1:9090")
	req, _ := http.NewRequest(http.MethodGet, "http://intranet.corp:9090/", nil)
	if _, err := broken.RoundTrip(req); err != nil {
		t.Errorf("failed lookup for a local client: %v", err)
	}
}

func TestGuardSelfRemoteClientToLoopback(t *testing.T) {
	g := guardSelf(&recordRT{}, newFakeDNS().lookup, "127.0.0.1:9090")
	try := func(client, url string) error {
		req, _ := http.NewRequest(http.MethodGet, url, nil)
		if client != "" {
			req = req.WithContext(WithClientAddr(req.Context(), client))
		}
		_, err := g.RoundTrip(req)
		return err
	}
	// A phone on the LAN must not reach loopback-only services, e.g. the
	// Vite dev server that injects the API token.
	for _, u := range []string{"http://127.0.0.1:5173/api/exchanges", "http://localhost:3000/", "http://[::1]:5432/", "http://0.0.0.0:5173/"} {
		if err := try("192.168.1.20:51000", u); !errors.Is(err, ErrLoopbackFromRemote) {
			t.Errorf("remote client -> %s: err=%v, want ErrLoopbackFromRemote", u, err)
		}
	}
	// The same client may still browse the internet and the LAN.
	for _, u := range []string{"http://public.test/", "http://192.168.1.5:3000/"} {
		if err := try("192.168.1.20:51000", u); err != nil {
			t.Errorf("remote client -> %s: %v", u, err)
		}
	}
	// Local clients (and in-process callers with no client recorded) may
	// reach other loopback ports.
	for _, c := range []string{"127.0.0.1:50000", "[::1]:50000", ""} {
		if err := try(c, "http://127.0.0.1:5173/"); err != nil {
			t.Errorf("client %q -> loopback dev server: %v", c, err)
		}
	}
	if clientIsRemote(context.Background()) {
		t.Error("no recorded client must count as local")
	}
}

// TestGuardSelfResolvesNamesForRemote: a name that resolves to loopback or
// unspecified is refused for a remote client, whatever its spelling, and
// even if only one of its addresses is loopback.
func TestGuardSelfResolvesNamesForRemote(t *testing.T) {
	dns := newFakeDNS()
	inner := &recordRT{}
	g := guardSelf(inner, dns.lookup, "127.0.0.1:9090")
	try := func(client, url string) error {
		req, _ := http.NewRequest(http.MethodGet, url, nil)
		req = req.WithContext(WithClientAddr(req.Context(), client))
		_, err := g.RoundTrip(req)
		return err
	}

	for _, u := range []string{
		"http://127.0.0.1.nip.io:5173/",
		"https://127.0.0.1.nip.io/",
		"http://127.0.0.1.NIP.io./",
		"http://zero.test:3000/",
		"http://v6loop.test/",
		"http://mapped.test/",
		"http://mixed.test/",
		"ws://127.0.0.1.nip.io:9090/api/stream",
	} {
		if err := try(lanClient, u); !errors.Is(err, ErrLoopbackFromRemote) {
			t.Errorf("remote client -> %s: err=%v, want ErrLoopbackFromRemote", u, err)
		}
	}
	if inner.calls != 0 {
		t.Fatalf("refused requests reached the upstream %d times", inner.calls)
	}

	// Public and LAN names pass; so does a name our resolver doesn't know,
	// which the upstream may still resolve.
	for _, u := range []string{"http://public.test/", "http://lan.test:3000/", "http://only-upstream-knows.corp/"} {
		if err := try(lanClient, u); err != nil {
			t.Errorf("remote client -> %s: %v", u, err)
		}
	}

	// Local clients and IP literals skip the lookup.
	before := dns.count()
	if err := try("127.0.0.1:50000", "http://127.0.0.1.nip.io:5173/"); err != nil {
		t.Errorf("local client -> loopback name: %v", err)
	}
	if err := try(lanClient, "http://192.0.2.10/"); err != nil {
		t.Errorf("remote client -> public IP: %v", err)
	}
	if got := dns.count(); got != before {
		t.Errorf("lookup ran %d times for local clients / IP literals", got-before)
	}
}

// TestGuardSelfLookupFailureForRemote: a lookup that fails for any reason
// other than "not found" refuses the request, and the lookup runs under the
// request's context with a deadline no later than resolveTimeout.
func TestGuardSelfLookupFailureForRemote(t *testing.T) {
	var gotDeadline time.Duration
	slow := func(ctx context.Context, host string) ([]net.IPAddr, error) {
		dl, ok := ctx.Deadline()
		if !ok {
			t.Error("lookup context has no deadline")
		}
		gotDeadline = time.Until(dl)
		<-ctx.Done()
		return nil, &net.DNSError{Err: "i/o timeout", Name: host, IsTimeout: true}
	}
	inner := &recordRT{}
	g := guardSelf(inner, slow)

	ctx, cancel := context.WithTimeout(WithClientAddr(context.Background(), lanClient), 50*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://slow.test/", nil)
	start := time.Now()
	_, err := g.RoundTrip(req)
	if err == nil || inner.calls != 0 {
		t.Fatalf("failed lookup: err=%v calls=%d, want an error and no upstream call", err, inner.calls)
	}
	if !strings.Contains(err.Error(), "slow.test") {
		t.Errorf("error should name the host: %v", err)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("lookup ignored the request's context: took %v", took)
	}
	if gotDeadline > resolveTimeout {
		t.Errorf("lookup deadline %v exceeds resolveTimeout %v", gotDeadline, resolveTimeout)
	}
}

// TestGuardSelfChainedUpstream: with an HTTP upstream the name is resolved
// on the upstream, so Direct's dial-time check never runs. A remote
// client's request for a loopback-resolving name must stop at the guard,
// before the upstream sees it; a public name still goes through the chain.
func TestGuardSelfChainedUpstream(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.RequestURI)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	chain, err := HTTP(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	g := guardSelf(chain, newFakeDNS().lookup, "127.0.0.1:9090")
	send := func(client, url string) error {
		req, _ := http.NewRequest(http.MethodGet, url, nil)
		req = req.WithContext(WithClientAddr(req.Context(), client))
		resp, err := g.RoundTrip(req)
		if resp != nil {
			resp.Body.Close()
		}
		return err
	}

	if err := send(lanClient, "http://127.0.0.1.nip.io:5173/secret"); !errors.Is(err, ErrLoopbackFromRemote) {
		t.Fatalf("remote client via HTTP upstream to loopback name: err=%v", err)
	}
	if err := send(lanClient, "http://public.test/ok"); err != nil {
		t.Fatalf("remote client via HTTP upstream to public name: %v", err)
	}
	if err := send("127.0.0.1:50000", "http://127.0.0.1.nip.io:5173/local"); err != nil {
		t.Fatalf("local client via HTTP upstream: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{"http://public.test/ok", "http://127.0.0.1.nip.io:5173/local"}
	if strings.Join(seen, " ") != strings.Join(want, " ") {
		t.Fatalf("upstream saw %v, want %v", seen, want)
	}
}

// TestDirectRefusesLoopbackDialForRemote: a name that resolves to loopback
// gets past GuardSelf's by-name check, so Direct() checks the resolved
// address for remote clients. "localhost" stands in for such a name here;
// the dial-time check never sees the name, only 127.0.0.1 / ::1.
func TestDirectRefusesLoopbackDialForRemote(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer origin.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(origin.URL, "http://"))
	url := "http://localhost:" + port + "/"

	rt := Direct()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	resp, err := rt.RoundTrip(req) // local client: pooled conn now exists
	if err != nil {
		t.Fatalf("local client: %v", err)
	}
	resp.Body.Close()

	req, _ = http.NewRequest(http.MethodGet, url, nil)
	req = req.WithContext(WithClientAddr(req.Context(), "192.168.1.20:51000"))
	if _, err := rt.RoundTrip(req); !errors.Is(err, ErrLoopbackFromRemote) {
		t.Fatalf("remote client to a loopback-resolving name: err=%v, want ErrLoopbackFromRemote", err)
	}
}
