package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bowen/peeling-machine/internal/capture"
	"github.com/bowen/peeling-machine/internal/har"
)

// recordWS adds a finished WebSocket exchange with three frames.
func recordWS(store capture.Store) uint64 {
	ex := store.Begin("https", httptest.NewRequest("GET", "https://chat.example/socket?room=1", nil))
	store.SetReqBody(ex, nil, 0)
	store.SetResponse(ex, &http.Response{StatusCode: 101, Header: http.Header{"Upgrade": {"websocket"}}}, nil, 1<<20)
	store.OpenStream(ex, capture.KindWS)
	store.AddStreamData(ex, capture.FromClient, 11, []capture.Message{{Type: "text", Size: 5, Data: []byte("hello")}}, capture.MessageLimit{})
	store.AddStreamData(ex, capture.FromServer, 6, []capture.Message{{Type: "binary", Size: 4, Data: []byte{0, 1, 2, 0xff}}}, capture.MessageLimit{})
	store.AddStreamData(ex, capture.FromServer, 4, []capture.Message{{Type: "close", Size: 2, Data: []byte{3, 232}}}, capture.MessageLimit{})
	store.Finish(ex)
	return ex.ID
}

func recordTCP(store capture.Store) uint64 {
	ex := store.BeginStream(capture.KindTCP, "tcp", "db.internal:5432", capture.StreamInfo{})
	store.OpenStream(ex, capture.KindTCP)
	store.AddStreamData(ex, capture.FromClient, 3, []capture.Message{{Size: 3, Data: []byte("abc")}}, capture.MessageLimit{})
	store.Finish(ex)
	return ex.ID
}

// A WebSocket survives export → import with its frames; tcp / udp are
// left out of the file and counted.
func TestHARWebSocketsAndStreams(t *testing.T) {
	for name, mk := range harStores() {
		t.Run(name, func(t *testing.T) {
			store := mk(t)
			_, ts := harServer(t, store)
			record(store, "GET", "http://a.example/x", nil, 200, http.Header{}, []byte("x"))
			recordWS(store)
			recordTCP(store)

			resp, body := exportHAR(t, ts, "")
			if resp.StatusCode != 200 || resp.Header.Get("X-Total-Count") != "2" || resp.Header.Get("X-Skipped-Count") != "1" {
				t.Fatalf("export: %d total=%s skipped=%s", resp.StatusCode, resp.Header.Get("X-Total-Count"), resp.Header.Get("X-Skipped-Count"))
			}
			if err := har.Validate(body); err != nil {
				t.Fatalf("export is not valid HAR: %v", err)
			}
			var f har.File
			if err := json.Unmarshal(body, &f); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(f.Log.Comment, "1 raw TCP / UDP") {
				t.Fatalf("log comment %q", f.Log.Comment)
			}
			e := f.Log.Entries[1]
			if e.Request.URL != "wss://chat.example/socket?room=1" || e.ResourceType != "websocket" ||
				e.WebSocketMessages == nil || len(*e.WebSocketMessages) != 3 {
				t.Fatalf("ws entry: url %s type %q msgs %v", e.Request.URL, e.ResourceType, e.WebSocketMessages)
			}
			m := *e.WebSocketMessages
			if m[0].Type != "send" || m[0].Opcode != 1 || m[0].Data != "hello" ||
				m[1].Type != "receive" || m[1].Opcode != 2 || m[1].Data != "AAEC/w==" || m[2].Opcode != 8 {
				t.Fatalf("ws messages %+v", m)
			}

			store2 := mk(t)
			_, ts2 := harServer(t, store2)
			if code, res, raw := importHAR(t, ts2, body); code != 200 || res.Imported != 2 {
				t.Fatalf("import: %d %s", code, raw)
			}
			p, _ := store2.Search(capture.Query{Filter: capture.Filter{Kind: "ws"}})
			if len(p.Exchanges) != 1 {
				t.Fatalf("imported ws: %d", len(p.Exchanges))
			}
			ws := p.Exchanges[0]
			if ws.Scheme != "https" || ws.Host != "chat.example" || ws.Status != 101 || len(ws.Messages) != 3 ||
				string(ws.Messages[0].Data) != "hello" || ws.Messages[0].From != capture.FromClient ||
				string(ws.Messages[1].Data) != "\x00\x01\x02\xff" || ws.Messages[2].Type != "close" ||
				ws.Stream.ServerMessages != 2 {
				t.Fatalf("imported ws exchange %+v", ws)
			}
		})
	}
}

func TestHARImportCapsWebSocketMessages(t *testing.T) {
	store := capture.NewRingStore(10)
	s, ts := harServer(t, store)
	s.BodyCap, s.MessageCap = 4, 2
	doc := `{"log":{"version":"1.2","creator":{"name":"x","version":"1"},"entries":[
	 {"startedDateTime":"2026-01-01T00:00:00Z","time":1,"_resourceType":"websocket","_webSocketMessages":[
	   {"type":"send","time":1767225600.5,"opcode":1,"data":"abc"},
	   {"type":"receive","time":1767225601,"opcode":1,"data":"defgh"},
	   {"type":"receive","time":1767225602,"opcode":1,"data":"ijk"}],
	  "request":{"method":"GET","url":"ws://a/b","httpVersion":"","headers":[],"queryString":[],"cookies":[],"headersSize":-1,"bodySize":0},"response":{"status":101,"statusText":"","httpVersion":"","headers":[],"cookies":[],"content":{"size":0,"mimeType":""},"redirectURL":"","headersSize":-1,"bodySize":0},"cache":{},"timings":{"send":0,"wait":0,"receive":0}}
	]}}`
	if code, res, raw := importHAR(t, ts, []byte(doc)); code != 200 || res.Imported != 1 {
		t.Fatalf("import: %d %s", code, raw)
	}
	ex := store.List(0)[0]
	if ex.Kind != capture.KindWS || ex.Scheme != "http" || len(ex.Messages) != 2 || !ex.MessagesTruncated ||
		string(ex.Messages[0].Data) != "abc" || string(ex.Messages[1].Data) != "d" || !ex.Messages[1].Truncated ||
		ex.Messages[0].TUS != 500000 {
		t.Fatalf("capped import %+v", ex)
	}
}

func TestReplayRefusesStreams(t *testing.T) {
	s, ts := newReplayAPI(t, 1<<20)
	id := recordTCP(s.Store)
	resp, b := post(t, fmt.Sprintf("%s/api/exchanges/%d/replay", ts.URL, id), nil)
	if resp.StatusCode != 400 || !strings.Contains(string(b), "tcp stream") {
		t.Fatalf("replay of a tcp exchange: %d %s", resp.StatusCode, b)
	}
}

// The list and detail endpoints carry kinds, messages and counts; bodies=0
// leaves the messages out.
func TestExchangeStreamsOverAPI(t *testing.T) {
	s, ts := newAPI(t)
	wsID := recordWS(s.Store)
	tcpID := recordTCP(s.Store)
	get := func(path string) []byte {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var raw json.RawMessage
		json.NewDecoder(resp.Body).Decode(&raw)
		if resp.StatusCode != 200 {
			t.Fatalf("%s: %d %s", path, resp.StatusCode, raw)
		}
		return raw
	}
	type page struct {
		Exchanges []capture.Exchange `json:"exchanges"`
		Total     int                `json:"total"`
	}
	var list page
	json.Unmarshal(get("/api/exchanges?kind=tcp,udp"), &list)
	if list.Total != 1 || list.Exchanges[0].ID != tcpID || list.Exchanges[0].Kind != "tcp" {
		t.Fatalf("kind filter: %+v", list)
	}
	list = page{}
	json.Unmarshal(get("/api/exchanges?query=kind:ws&bodies=0"), &list)
	if list.Total != 1 || list.Exchanges[0].Messages != nil || list.Exchanges[0].Stream.ClientMessages != 1 {
		t.Fatalf("bodies=0: %+v", list)
	}
	var ex capture.Exchange
	json.Unmarshal(get(fmt.Sprintf("/api/exchanges/%d", wsID)), &ex)
	if ex.Kind != "ws" || len(ex.Messages) != 3 || string(ex.Messages[0].Data) != "hello" {
		t.Fatalf("detail: %+v", ex)
	}
	if resp, err := http.Get(ts.URL + "/api/exchanges?kind=smtp"); err != nil || resp.StatusCode != 400 {
		t.Fatalf("bad kind: %v %v", resp.StatusCode, err)
	}
}

// Capping an imported exchange copies what it keeps, so the store doesn't
// hold on to the whole decoded body behind a short slice.
func TestImportCapsDropBackingArrays(t *testing.T) {
	s := &Server{BodyCap: 4, MessageCap: 2}
	big := func() []byte { return bytes.Repeat([]byte("x"), 1000) }
	ex := &capture.Exchange{ReqBody: big(), RespBody: big(), Messages: make([]capture.Message, 0, 1000)}
	for range 3 {
		ex.Messages = append(ex.Messages, capture.Message{Data: big()})
	}
	s.capBodies(ex)
	if cap(ex.ReqBody) > 16 || cap(ex.RespBody) > 16 || cap(ex.Messages) > 2 || cap(ex.Messages[0].Data) > 16 { // copies round up a little
		t.Fatalf("caps: req %d resp %d messages %d data %d", cap(ex.ReqBody), cap(ex.RespBody), cap(ex.Messages), cap(ex.Messages[0].Data))
	}
	if !ex.ReqTruncated || !ex.RespTruncated || !ex.MessagesTruncated || ex.Messages[1].Data != nil {
		t.Fatalf("flags: %+v", ex)
	}
}
