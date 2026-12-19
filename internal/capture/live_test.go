package capture

import (
	"net/http"
	"testing"
	"time"
)

func recvEvent(t *testing.T, ch <-chan Event) Event {
	t.Helper()
	select {
	case ev := <-ch:
		return ev
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for event")
		return Event{}
	}
}

func noEvent(t *testing.T, ch <-chan Event, d time.Duration) {
	t.Helper()
	select {
	case ev := <-ch:
		t.Fatalf("unexpected %s event", ev.Kind)
	case <-time.After(d):
	}
}

func sseHeader() http.Header {
	h := http.Header{}
	h.Set("Content-Type", "text/event-stream")
	return h
}

func TestLiveLifecycle(t *testing.T) {
	s := NewRingStore(10)
	s.UpdateInterval = time.Hour // only immediate events in this test
	ch, cancel := s.SubscribeEvents()
	defer cancel()

	ex := s.Begin("http", fakeReq("GET", "http://example.com/events"))
	if len(s.List(0)) != 0 {
		t.Fatal("Begin alone must not publish")
	}

	s.SetReqBody(ex, nil, 100)
	ev := recvEvent(t, ch)
	if ev.Kind != EventStarted || ev.Exchange.State != StatePending || ev.Exchange.ID != ex.ID {
		t.Fatalf("started: %+v", ev)
	}
	if got := s.List(0); len(got) != 1 || got[0].State != StatePending {
		t.Fatalf("started exchange should be listed as pending: %+v", got)
	}

	s.SetResponseHead(ex, 200, sseHeader())
	ev = recvEvent(t, ch)
	if ev.Kind != EventUpdated || ev.Exchange.State != StateReceiving || ev.Exchange.Status != 200 {
		t.Fatalf("head update: %+v", ev)
	}

	s.UpdateRespBody(ex, []byte("data: 1\n\n"), 100)
	noEvent(t, ch, 50*time.Millisecond) // throttled: an update just went out
	got, _ := s.Get(ex.ID)
	if string(got.RespBody) != "data: 1\n\n" || len(got.RespTiming) != 1 || got.RespTiming[0][0] != 9 {
		t.Fatalf("Get should see the body so far: %q timing=%v", got.RespBody, got.RespTiming)
	}

	s.SetResponse(ex, &http.Response{StatusCode: 200, Header: sseHeader()}, []byte("data: 1\n\n"), 100)
	s.Finish(ex)
	ev = recvEvent(t, ch)
	if ev.Kind != EventFinished || ev.Exchange.State != StateDone {
		t.Fatalf("finished: %+v", ev)
	}
	if len(ev.Exchange.RespTiming) != 1 {
		t.Fatal("finish must keep resp_timing")
	}
	if n := len(s.List(0)); n != 1 {
		t.Fatalf("finish must not insert a started exchange twice: %d", n)
	}
	noEvent(t, ch, 50*time.Millisecond) // the pending trailing update was cancelled
}

func TestLiveSnapshotsAreIsolated(t *testing.T) {
	s := NewRingStore(10)
	ex := s.Begin("http", fakeReq("GET", "http://example.com/"))
	s.SetReqBody(ex, nil, 100)
	before, _ := s.Get(ex.ID)
	s.SetResponseHead(ex, 201, http.Header{})
	if before.Status != 0 || before.State != StatePending {
		t.Fatalf("snapshot changed after a later write: %+v", before)
	}
}

func TestLiveUpdatesThrottledWithTrailingEdge(t *testing.T) {
	s := NewRingStore(10)
	s.UpdateInterval = 100 * time.Millisecond
	ch, cancel := s.SubscribeEvents()
	defer cancel()

	ex := s.Begin("http", fakeReq("GET", "http://example.com/"))
	s.SetReqBody(ex, nil, 1<<20)
	recvEvent(t, ch) // started
	s.SetResponseHead(ex, 200, sseHeader())
	recvEvent(t, ch) // head

	// A burst of writes inside one interval yields one trailing update that
	// carries the last write.
	var body []byte
	for i := 0; i < 500; i++ {
		body = append(body, 'x')
		s.UpdateRespBody(ex, body, 1<<20)
	}
	ev := recvEvent(t, ch)
	if ev.Kind != EventUpdated || len(ev.Exchange.RespBody) != 500 {
		t.Fatalf("trailing update: kind=%s len=%d", ev.Kind, len(ev.Exchange.RespBody))
	}
	noEvent(t, ch, 250*time.Millisecond)
	s.Finish(ex)
	if ev := recvEvent(t, ch); ev.Kind != EventFinished {
		t.Fatalf("want finished, got %s", ev.Kind)
	}
}

func TestLiveFanoutNeverBlocks(t *testing.T) {
	s := NewRingStore(10)
	s.UpdateInterval = 0 // every write is an event
	_, cancelEvents := s.SubscribeEvents()
	defer cancelEvents()
	_, cancelLegacy := s.Subscribe()
	defer cancelLegacy()

	// Nobody reads either channel. Far more events than the buffers hold
	// must still not block the writer.
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 200; i++ {
			ex := s.Begin("http", fakeReq("GET", "http://example.com/"))
			s.SetReqBody(ex, nil, 100)
			s.SetResponseHead(ex, 200, http.Header{})
			for j := 1; j <= 5; j++ {
				s.UpdateRespBody(ex, make([]byte, j), 100)
			}
			s.Finish(ex)
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("store blocked on a subscriber that never reads")
	}
}

func TestLegacySubscribeOnlyFinished(t *testing.T) {
	s := NewRingStore(10)
	ch, cancel := s.Subscribe()
	defer cancel()
	ex := s.Begin("http", fakeReq("GET", "http://example.com/"))
	s.SetReqBody(ex, nil, 100)
	s.SetResponseHead(ex, 200, http.Header{})
	select {
	case got := <-ch:
		t.Fatalf("Subscribe got an unfinished exchange: %+v", got)
	case <-time.After(30 * time.Millisecond):
	}
	s.Finish(ex)
	select {
	case got := <-ch:
		if got.State != StateDone {
			t.Fatalf("state %q", got.State)
		}
	case <-time.After(time.Second):
		t.Fatal("no finished exchange")
	}
}

func TestLiveEvictedInFlightNotReinserted(t *testing.T) {
	s := NewRingStore(1)
	a := s.Begin("http", fakeReq("GET", "http://a/"))
	s.SetReqBody(a, nil, 100)
	b := s.Begin("http", fakeReq("GET", "http://b/"))
	s.SetReqBody(b, nil, 100) // evicts a while it is in flight
	s.Finish(a)
	if got := s.List(0); len(got) != 1 || got[0].ID != b.ID {
		t.Fatalf("evicted exchange came back: %+v", got)
	}
}

func TestTimingOnlyForStreamTypes(t *testing.T) {
	s := NewRingStore(10)
	ex := s.Begin("http", fakeReq("GET", "http://example.com/"))
	s.SetReqBody(ex, nil, 100)
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	s.SetResponseHead(ex, 200, h)
	s.UpdateRespBody(ex, []byte("{}"), 100)
	if got, _ := s.Get(ex.ID); got.RespTiming != nil {
		t.Fatalf("json body got timing: %v", got.RespTiming)
	}
	for ct, want := range map[string]bool{
		"text/event-stream; charset=utf-8": true,
		"application/x-ndjson":             true,
		"text/plain":                       false,
		"":                                 false,
	} {
		if got := isStreamType(ct); got != want {
			t.Errorf("%q: got %v", ct, got)
		}
	}
}
