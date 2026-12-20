package api

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/bowen/peeling-machine/internal/capture"
)

// sseEventName maps store events to SSE event names. Finished keeps the
// original "exchange" name, so a live subscriber handles it exactly like a
// plain /api/stream subscriber does.
var sseEventName = map[capture.EventKind]string{
	capture.EventStarted:  "exchange_started",
	capture.EventUpdated:  "exchange_updated",
	capture.EventFinished: "exchange",
}

// wantLive reports whether a /api/stream client opted in to lifecycle events
// with ?live=1. Without it the stream carries finished exchanges only, as it
// always has.
func wantLive(r *http.Request) bool {
	switch r.URL.Query().Get("live") {
	case "1", "true", "yes":
		return true
	}
	return false
}

// streamLive is /api/stream?live=1: every exchange is sent when it starts,
// again (throttled by the store) as its response streams, and when it ends.
func (s *Server) streamLive(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	// Subscribe before the headers go out: once the client sees them it may
	// expect anything published from then on, so nothing may fall in between.
	ch, cancel := s.Store.SubscribeEvents()
	defer cancel()
	stop := s.stopChan()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-stop:
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			b, err := json.Marshal(ev.Exchange)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", sseEventName[ev.Kind], b)
			flusher.Flush()
		}
	}
}
