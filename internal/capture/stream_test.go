package capture

import (
	"bytes"
	"net/http"
	"slices"
	"testing"
	"time"
)

// TestSuiteStreams records the stream kinds (tcp, udp, a WebSocket that
// starts as an HTTP exchange) through both stores: messages and their caps,
// counts, events, the kind filter, body-less snapshots, and the round trip
// through the database.
func TestSuiteStreams(t *testing.T) {
	forEachStore(t, func(t *testing.T, newStore newStoreFunc) {
		s := newStore(t, 0)
		events, cancel := s.SubscribeEvents()
		defer cancel()

		// A TCP stream: published on BeginStream, open once connected.
		tcp := s.BeginStream(KindTCP, "tcp", "db.internal:5432", StreamInfo{})
		if ev := recvEvent(t, events); ev.Kind != EventStarted || ev.Exchange.Kind != KindTCP || ev.Exchange.State != StatePending {
			t.Fatalf("started: %v %+v", ev.Kind, ev.Exchange)
		}
		s.OpenStream(tcp, KindTCP)
		if ev := recvEvent(t, events); ev.Kind != EventUpdated || ev.Exchange.State != StateReceiving {
			t.Fatalf("opened: %v %q", ev.Kind, ev.Exchange.State)
		}
		buf := []byte("hello")
		s.AddStreamData(tcp, FromClient, 5, []Message{{Size: 5, Data: buf}}, MessageLimit{Bytes: 12, Count: 4})
		copy(buf, "XXXXX") // the store keeps its own copy
		s.AddStreamData(tcp, FromServer, 10, []Message{{Size: 10, Data: []byte("0123456789")}}, MessageLimit{Bytes: 12, Count: 4})
		// Past the byte cap: listed without data.
		s.AddStreamData(tcp, FromClient, 3, []Message{{Size: 3, Data: []byte("abc")}}, MessageLimit{Bytes: 12, Count: 4})
		// Past the count cap: only counted.
		s.AddStreamData(tcp, FromServer, 4, []Message{{Size: 2, Data: []byte("de")}, {Size: 2, Data: []byte("fg")}}, MessageLimit{Bytes: 12, Count: 4})
		s.AddStreamData(tcp, FromClient, 7, nil, MessageLimit{Bytes: 12, Count: 4}) // bytes, no message
		s.Finish(tcp)

		// A UDP flow.
		udp := s.BeginStream(KindUDP, "udp", "8.8.8.8:53", StreamInfo{})
		s.OpenStream(udp, KindUDP)
		s.AddStreamData(udp, FromClient, 30, []Message{{Size: 30, Data: bytes.Repeat([]byte{1}, 30)}}, MessageLimit{Bytes: 1 << 20})
		s.Finish(udp)

		// A WebSocket: an HTTP exchange whose 101 opens the stream.
		ws := s.Begin("https", fakeReq("GET", "https://chat.example.com/socket"))
		s.SetReqBody(ws, nil, 0)
		s.SetResponse(ws, &http.Response{StatusCode: 101, Header: http.Header{"Upgrade": {"websocket"}}}, nil, 1<<20)
		s.OpenStream(ws, KindWS)
		s.AddStreamData(ws, FromClient, 11, []Message{{Type: "text", Size: 5, Data: []byte("hi ws")}}, MessageLimit{Bytes: 1 << 20})
		s.AddStreamData(ws, FromServer, 4, []Message{{Type: "close", Size: 2, Data: []byte{3, 232}}}, MessageLimit{Bytes: 1 << 20})
		s.Finish(ws)

		// A passthrough: counts only.
		pass := s.BeginStream(KindTCP, "tcp", "pinned.example.com:443", StreamInfo{SNI: "pinned.example.com", Passthrough: true})
		s.OpenStream(pass, KindTCP)
		s.AddStreamData(pass, FromClient, 517, nil, MessageLimit{})
		s.AddStreamData(pass, FromServer, 4096, nil, MessageLimit{})
		s.Finish(pass)

		plain := finish(s, "GET", "http://example.com/")

		check := func(where string) {
			got, ok := s.Get(tcp.ID)
			if !ok {
				t.Fatalf("%s: tcp missing", where)
			}
			if got.Kind != KindTCP || got.Host != "db.internal:5432" || got.State != StateDone || !got.MessagesTruncated {
				t.Fatalf("%s: tcp %+v", where, got)
			}
			if want := (StreamInfo{ClientBytes: 15, ServerBytes: 14, ClientMessages: 2, ServerMessages: 3}); got.Stream != want {
				t.Fatalf("%s: stream %+v, want %+v", where, got.Stream, want)
			}
			if len(got.Messages) != 4 {
				t.Fatalf("%s: %d messages, want 4 (count cap)", where, len(got.Messages))
			}
			m := got.Messages
			if m[0].From != FromClient || string(m[0].Data) != "hello" || m[0].Truncated ||
				m[1].From != FromServer || string(m[1].Data) != "0123456" || !m[1].Truncated || m[1].Size != 10 ||
				m[2].Data != nil || !m[2].Truncated || m[2].Size != 3 ||
				m[3].Data != nil || m[3].Size != 2 {
				t.Fatalf("%s: messages %+v", where, m)
			}
			if !slices.IsSortedFunc(m, func(a, b Message) int { return int(a.TUS - b.TUS) }) {
				t.Fatalf("%s: messages out of time order: %+v", where, m)
			}

			w, _ := s.Get(ws.ID)
			if w.Kind != KindWS || w.Status != 101 || len(w.Messages) != 2 || w.Messages[0].Type != "text" ||
				string(w.Messages[0].Data) != "hi ws" || w.Messages[1].Type != "close" || w.MessagesTruncated ||
				w.Stream.ClientBytes != 11 || w.Stream.ServerMessages != 1 {
				t.Fatalf("%s: ws %+v", where, w)
			}
			pt, _ := s.Get(pass.ID)
			if !pt.Stream.Passthrough || pt.Stream.SNI != "pinned.example.com" || pt.Stream.ServerBytes != 4096 || len(pt.Messages) != 0 {
				t.Fatalf("%s: passthrough %+v", where, pt)
			}
			if p, _ := s.Get(plain.ID); p.Kind != KindHTTP {
				t.Fatalf("%s: plain kind %q", where, p.Kind)
			}

			for _, c := range []struct {
				f    Filter
				want []uint64
			}{
				{Filter{Kind: "tcp"}, []uint64{pass.ID, tcp.ID}},
				{Filter{Kind: "ws,udp"}, []uint64{ws.ID, udp.ID}},
				{Filter{Kind: "http"}, []uint64{plain.ID}},
				{Filter{Kind: "tcp", Host: "*.internal"}, []uint64{tcp.ID}},
				{Filter{Query: "kind:ws host:chat.example.com"}, []uint64{ws.ID}},
				{Filter{Query: "kind:http,udp"}, []uint64{plain.ID, udp.ID}},
			} {
				p, err := s.Search(Query{Filter: c.f})
				if err != nil {
					t.Fatalf("%s: %+v: %v", where, c.f, err)
				}
				if !slices.Equal(ids(p.Exchanges), c.want) || p.Total != len(c.want) {
					t.Errorf("%s: %+v: got %v, want %v", where, c.f, ids(p.Exchanges), c.want)
				}
			}

			// Body-less snapshots leave the messages out and keep the counts.
			p, _ := s.Search(Query{NoBodies: true, Filter: Filter{Kind: "ws"}})
			if len(p.Exchanges) != 1 || p.Exchanges[0].Messages != nil || p.Exchanges[0].Stream.ClientMessages != 1 ||
				p.Exchanges[0].Kind != KindWS || !p.Exchanges[0].BodiesOmitted {
				t.Fatalf("%s: no bodies: %+v", where, p.Exchanges)
			}
		}
		check("before settle")
		settle(s)
		check("after settle")
	})
}

// Updates of an open stream are throttled like body updates, with a
// trailing one carrying the last message.
func TestStreamUpdatesThrottled(t *testing.T) {
	s := NewRingStore(10)
	s.UpdateInterval = 50 * time.Millisecond
	events, cancel := s.SubscribeEvents()
	defer cancel()
	ex := s.BeginStream(KindTCP, "tcp", "a:1", StreamInfo{})
	s.OpenStream(ex, KindTCP)
	recvEvent(t, events)
	recvEvent(t, events)
	for i := range 20 {
		s.AddStreamData(ex, FromClient, 1, []Message{{Size: 1, Data: []byte{byte(i)}}}, MessageLimit{})
	}
	var last *Exchange
	n := 0
	deadline := time.After(time.Second)
	for last == nil || len(last.Messages) < 20 {
		select {
		case ev := <-events:
			n++
			last = ev.Exchange
		case <-deadline:
			t.Fatalf("no trailing update with every message (got %d events)", n)
		}
	}
	if n > 3 {
		t.Fatalf("%d updates for 20 messages in one interval, want throttling", n)
	}
	s.Finish(ex)
	s.AddStreamData(ex, FromClient, 1, []Message{{Size: 1, Data: []byte{1}}}, MessageLimit{})
	if got, _ := s.Get(ex.ID); len(got.Messages) != 20 {
		t.Fatalf("data recorded after Finish: %d messages", len(got.Messages))
	}
}
