package capture

import (
	"net/http"
	"testing"
	"time"
)

func TestHeldStateEvents(t *testing.T) {
	s := NewRingStore(10)
	ch, cancel := s.SubscribeEvents()
	defer cancel()

	ex := s.Begin("http", fakeReq("GET", "http://example.com/a"))
	s.SetReqBody(ex, nil, 100)
	started := recvEvent(t, ch).Exchange

	info := HoldInfo{ID: 3, Phase: "request", RuleID: 1, HeldAt: time.Now(), ExpiresAt: time.Now().Add(time.Minute)}
	s.SetHeld(ex, info, nil)
	held := recvEvent(t, ch)
	if held.Kind != EventUpdated || held.Exchange.State != StateHeld || held.Exchange.Hold.ID != 3 {
		t.Fatalf("held: %+v", held.Exchange)
	}
	s.EndHold(ex, "released")
	back := recvEvent(t, ch).Exchange
	if back.State != StatePending || back.Hold != nil || len(back.Holds) != 1 || back.Holds[0].Outcome != "released" {
		t.Fatalf("after hold: %+v", back)
	}
	// Rev orders snapshots even though the state went back to pending.
	if !(started.Rev < held.Exchange.Rev && held.Exchange.Rev < back.Rev) {
		t.Fatalf("revs: %d %d %d", started.Rev, held.Exchange.Rev, back.Rev)
	}
	if len(held.Exchange.Holds) != 0 {
		t.Fatal("snapshot shares the holds slice")
	}

	// A response-phase hold records the head and goes on to receiving.
	resp := &http.Response{StatusCode: 201, Header: http.Header{"X-A": {"1"}}}
	s.SetHeld(ex, HoldInfo{ID: 4, Phase: "response"}, resp)
	if ev := recvEvent(t, ch).Exchange; ev.Status != 201 || ev.State != StateHeld {
		t.Fatalf("response hold: %+v", ev)
	}
	s.EndHold(ex, "timeout")
	if ev := recvEvent(t, ch).Exchange; ev.State != StateReceiving || len(ev.Holds) != 2 {
		t.Fatalf("after response hold: %+v", ev)
	}
}
