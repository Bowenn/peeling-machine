package api

import (
	"bufio"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bowen/peeling-machine/internal/capture"
)

type sseFrame struct{ event, data string }

// readFrames parses SSE frames off body until it ends.
func readFrames(body *bufio.Reader, out chan<- sseFrame) {
	var f sseFrame
	for {
		line, err := body.ReadString('\n')
		if err != nil {
			close(out)
			return
		}
		switch {
		case strings.HasPrefix(line, "event:"):
			f.event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			f.data += strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		case line == "\n" && f.data != "":
			out <- f
			f = sseFrame{}
		}
	}
}

func openStream(t *testing.T, url string) <-chan sseFrame {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content-type: %s", ct)
	}
	frames := make(chan sseFrame, 16)
	go readFrames(bufio.NewReader(resp.Body), frames)
	return frames
}

func nextFrame(t *testing.T, frames <-chan sseFrame) sseFrame {
	t.Helper()
	select {
	case f, ok := <-frames:
		if !ok {
			t.Fatal("stream closed")
		}
		return f
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for SSE frame")
		return sseFrame{}
	}
}

func TestStreamLiveEvents(t *testing.T) {
	s, ts := newAPI(t)
	s.Store.(*capture.RingStore).UpdateInterval = time.Millisecond
	live := openStream(t, ts.URL+"/api/stream?live=1")
	plain := openStream(t, ts.URL+"/api/stream")

	// Give the subscriber goroutines a moment to register before we push.
	time.Sleep(50 * time.Millisecond)

	ex := s.Store.Begin("http", httptest.NewRequest("GET", "http://example.com/events", nil))
	s.Store.SetReqBody(ex, nil, 100)
	h := http.Header{}
	h.Set("Content-Type", "text/event-stream")
	s.Store.SetResponseHead(ex, 200, h)
	time.Sleep(5 * time.Millisecond) // past the throttle, so the body write is its own event
	s.Store.UpdateRespBody(ex, []byte("data: 1\n\n"), 100)
	time.Sleep(20 * time.Millisecond)
	s.Store.Finish(ex)

	want := []struct{ event, contains string }{
		{"exchange_started", `"state":"pending"`},
		{"exchange_updated", `"state":"receiving"`},
		{"exchange_updated", `"resp_timing":[[9,`},
		{"exchange", `"state":"done"`},
	}
	for _, w := range want {
		f := nextFrame(t, live)
		if f.event != w.event || !strings.Contains(f.data, w.contains) {
			t.Fatalf("want %s containing %s, got %s: %s", w.event, w.contains, f.event, f.data)
		}
	}

	// The plain stream is unchanged: only the finished exchange.
	if f := nextFrame(t, plain); f.event != "exchange" || !strings.Contains(f.data, `"state":"done"`) {
		t.Fatalf("plain stream got %s: %s", f.event, f.data)
	}
	select {
	case f := <-plain:
		t.Fatalf("plain stream got an extra frame: %s", f.event)
	case <-time.After(50 * time.Millisecond):
	}
}
