package proxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bowen/peeling-machine/internal/capture"
)

// An open stream must be visible in the store, with the body so far, before
// the origin ends it, and then finish as one exchange.
func TestStreamingExchangeIsLiveBeforeFinish(t *testing.T) {
	handler := func(release chan struct{}) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: first\n\n")
			w.(http.Flusher).Flush()
			select {
			case <-release:
			case <-r.Context().Done():
			}
			_, _ = io.WriteString(w, "data: last\n\n")
		}
	}
	check := func(t *testing.T, store *capture.Store, client *http.Client, u string, release chan struct{}) {
		t.Helper()
		store.UpdateInterval = 10 * time.Millisecond
		events, cancel := store.SubscribeEvents()
		defer cancel()

		go func() {
			resp, err := client.Get(u)
			if err == nil {
				_, _ = io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
			}
		}()

		var sawStarted, sawLive bool
		deadline := time.After(3 * time.Second)
		for {
			select {
			case ev := <-events:
				switch ev.Kind {
				case capture.EventStarted:
					sawStarted = true
				case capture.EventUpdated:
					ex := ev.Exchange
					if ex.State == capture.StateReceiving && string(ex.RespBody) == "data: first\n\n" && !sawLive {
						sawLive = true
						if len(ex.RespTiming) == 0 {
							t.Error("stream update has no resp_timing")
						}
						if got := store.List(0); len(got) != 1 || got[0].State != capture.StateReceiving {
							t.Fatalf("store should list the open stream: %+v", got)
						}
						close(release) // let the origin finish
					}
				case capture.EventFinished:
					if !sawStarted || !sawLive {
						t.Fatalf("finished before live events: started=%v live=%v", sawStarted, sawLive)
					}
					if body := string(ev.Exchange.RespBody); !strings.HasSuffix(body, "data: last\n\n") {
						t.Fatalf("final body: %q", body)
					}
					return
				}
			case <-deadline:
				t.Fatalf("timed out: started=%v live=%v", sawStarted, sawLive)
			}
		}
	}

	t.Run("https", func(t *testing.T) {
		release := make(chan struct{})
		origin := httptest.NewTLSServer(handler(release))
		defer origin.Close()
		rig := newTLSRig(t, origin, 1<<20)
		check(t, rig.store, rig.client, origin.URL+"/events", release)
	})
	t.Run("http", func(t *testing.T) {
		release := make(chan struct{})
		origin := httptest.NewServer(handler(release))
		defer origin.Close()
		store, client := newPlainClient(t, 1<<20)
		check(t, store, client, origin.URL+"/events", release)
	})
}
