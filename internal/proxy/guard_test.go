package proxy

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bowen/peeling-machine/internal/ca"
	"github.com/bowen/peeling-machine/internal/capture"
	"github.com/bowen/peeling-machine/internal/transport"
)

// TestRemoteClientCannotReachLoopback drives serve() as a client on the LAN
// would: a request for a loopback origin is refused (502) and never reaches
// it, while a loopback client gets through. This proves serve() records the
// client address that transport.GuardSelf checks.
func TestRemoteClientCannotReachLoopback(t *testing.T) {
	hits := 0
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++ }))
	defer origin.Close()

	c, err := ca.LoadOrCreate(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store := capture.NewRingStore(10)
	srv := New("127.0.0.1:0", c, store, transport.GuardSelf(transport.Direct(), "127.0.0.1:9090"), 1<<20, nil)

	send := func(remote string) int {
		req := httptest.NewRequest(http.MethodGet, origin.URL+"/", nil)
		req.RemoteAddr = remote
		rec := httptest.NewRecorder()
		srv.serve(rec, req)
		return rec.Code
	}

	if code := send("192.168.1.20:51000"); code != http.StatusBadGateway || hits != 0 {
		t.Fatalf("LAN client: status %d, origin hits %d; want 502 and 0", code, hits)
	}
	if code := send("127.0.0.1:51000"); code != http.StatusOK || hits != 1 {
		t.Fatalf("loopback client: status %d, origin hits %d; want 200 and 1", code, hits)
	}
}
