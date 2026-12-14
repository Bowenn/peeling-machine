package proxy

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bowen/peeling-machine/internal/capture"
)

// replayServer is a proxy.Server used only through Replay (no listener).
func replayServer(t *testing.T, up http.RoundTripper, bodyCap int64) (*Server, capture.Store) {
	t.Helper()
	_, _, rootCA, _ := newTestProxy(t)
	store := capture.NewRingStore(100)
	return New("", rootCA, store, up, bodyCap, nil), store
}

// A body-less replay must reach an HTTP/2 origin with no body stream, like a
// live body-less GET (CLAUDE.md invariant), and hop-by-hop headers must not
// leak upstream.
func TestReplayBodylessGetReachesH2OriginWithoutBody(t *testing.T) {
	origin := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 2 {
			http.Error(w, "want HTTP/2, got "+r.Proto, http.StatusHTTPVersionNotSupported)
			return
		}
		if r.ContentLength != 0 {
			http.Error(w, "body stream, ContentLength="+strconv.FormatInt(r.ContentLength, 10), http.StatusBadRequest)
			return
		}
		if r.Header.Get("Proxy-Authorization") != "" || r.Header.Get("Keep-Alive") != "" {
			http.Error(w, "hop-by-hop header forwarded", http.StatusBadRequest)
			return
		}
		w.Header().Set("X-Origin", "yes")
		_, _ = w.Write([]byte("ok " + r.Header.Get("X-Custom")))
	}))
	origin.EnableHTTP2 = true
	origin.StartTLS()
	defer origin.Close()

	pool := x509.NewCertPool()
	pool.AddCert(origin.Certificate())
	srv, store := replayServer(t, &http.Transport{
		ForceAttemptHTTP2: true,
		TLSClientConfig:   &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12},
	}, 1<<20)

	req, _ := http.NewRequest("GET", origin.URL+"/a?b=1", nil)
	req.Header.Set("X-Custom", "v")
	req.Header.Set("Proxy-Authorization", "Basic Zm9vOmJhcg==")
	req.Header.Set("Keep-Alive", "timeout=5")
	ex := srv.Replay(req, 7)

	if ex.Error != "" || ex.Status != 200 || string(ex.RespBody) != "ok v" {
		t.Fatalf("status=%d err=%q body=%q", ex.Status, ex.Error, ex.RespBody)
	}
	if ex.ReplayOf != 7 || ex.Scheme != "https" || ex.Method != "GET" || ex.Path != "/a?b=1" {
		t.Fatalf("exchange fields: %+v", ex)
	}
	// Get returns a snapshot copy, so compare contents, not pointers.
	if got, ok := store.Get(ex.ID); !ok || got.ReplayOf != 7 || got.State != capture.StateDone || string(got.RespBody) != "ok v" {
		t.Fatalf("replay was not recorded in the store: ok=%v %+v", ok, got)
	}
}

func TestReplayForwardsRequestBody(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", r.Header.Get("Content-Type"))
		_, _ = w.Write([]byte(r.Method + ":" + string(b)))
	}))
	defer origin.Close()

	srv, _ := replayServer(t, &http.Transport{}, 1<<20)
	req, _ := http.NewRequest("PUT", origin.URL+"/x", strings.NewReader(`{"a":1}`))
	req.Header.Set("Content-Type", "application/json")
	ex := srv.Replay(req, 0)

	if string(ex.ReqBody) != `{"a":1}` || string(ex.RespBody) != `PUT:{"a":1}` {
		t.Fatalf("req=%q resp=%q err=%q", ex.ReqBody, ex.RespBody, ex.Error)
	}
	if ex.ReplayOf != 0 || ex.Scheme != "http" {
		t.Fatalf("exchange fields: %+v", ex)
	}
}

// Nobody consumes a replay's response, so an endless stream must not hang
// it: reading stops at the capture cap and the capture says truncated.
func TestReplayStopsReadingStreamAtCap(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		chunk := []byte(strings.Repeat("x", 256))
		for {
			if _, err := w.Write(chunk); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(time.Millisecond):
			}
		}
	}))
	defer origin.Close()

	srv, _ := replayServer(t, &http.Transport{}, 1024)
	req, _ := http.NewRequest("GET", origin.URL+"/events", nil)

	done := make(chan *capture.Exchange, 1)
	go func() { done <- srv.Replay(req, 1) }()
	select {
	case ex := <-done:
		if !ex.RespTruncated || len(ex.RespBody) != 1024 || ex.Error != "" {
			t.Fatalf("truncated=%v len=%d err=%q", ex.RespTruncated, len(ex.RespBody), ex.Error)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("replay of an endless stream did not return")
	}
}

func TestReplayUpstreamErrorIsRecorded(t *testing.T) {
	origin := httptest.NewServer(http.NotFoundHandler())
	u := origin.URL
	origin.Close() // nothing listens there any more

	srv, store := replayServer(t, &http.Transport{}, 1<<20)
	req, _ := http.NewRequest("GET", u+"/", nil)
	ex := srv.Replay(req, 3)
	if ex.Error == "" || ex.Status != 0 || ex.ReplayOf != 3 {
		t.Fatalf("want recorded upstream error, got %+v", ex)
	}
	if _, ok := store.Get(ex.ID); !ok {
		t.Fatal("failed replay was not recorded")
	}
}
