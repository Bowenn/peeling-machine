package transport

import (
	"errors"
	"net/http"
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
