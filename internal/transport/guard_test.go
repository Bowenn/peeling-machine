package transport

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
		g := GuardSelf(inner, "127.0.0.1:9090", "127.0.0.1:8080", "mybox.local:9090")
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

func TestGuardSelfRemoteClientToLoopback(t *testing.T) {
	g := GuardSelf(&recordRT{}, "127.0.0.1:9090")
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
	for _, u := range []string{"http://example.com/", "http://192.168.1.5:3000/"} {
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

// TestGuardSelfResolvesNamesForRemote: with an upstream proxy (not Direct),
// only GuardSelf stands between a LAN client and a name that resolves to
// this machine's loopback.
func TestGuardSelfResolvesNamesForRemote(t *testing.T) {
	inner := &recordRT{}
	g := GuardSelf(inner, "127.0.0.1:9090").(*selfGuard)
	g.lookup = func(_ context.Context, host string) ([]net.IPAddr, error) {
		switch host {
		case "rebind.example":
			return []net.IPAddr{{IP: net.ParseIP("93.184.215.14")}, {IP: net.ParseIP("127.0.0.1")}}, nil
		case "public.example":
			return []net.IPAddr{{IP: net.ParseIP("93.184.215.14")}}, nil
		}
		return nil, errors.New("no such host")
	}
	try := func(client, url string) error {
		req, _ := http.NewRequest(http.MethodGet, url, nil)
		req = req.WithContext(WithClientAddr(req.Context(), client))
		_, err := g.RoundTrip(req)
		return err
	}
	if err := try("192.168.1.20:51000", "http://rebind.example:5173/"); !errors.Is(err, ErrLoopbackFromRemote) {
		t.Fatalf("remote -> loopback-resolving name: %v", err)
	}
	for _, u := range []string{"http://public.example/", "http://only-behind-upstream.corp/"} {
		if err := try("192.168.1.20:51000", u); err != nil {
			t.Fatalf("remote -> %s: %v", u, err)
		}
	}
	// Local clients aren't resolved or restricted.
	if err := try("127.0.0.1:50000", "http://rebind.example:5173/"); err != nil {
		t.Fatalf("local -> loopback-resolving name: %v", err)
	}
}
