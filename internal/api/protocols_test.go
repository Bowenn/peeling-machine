package api

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bowen/peeling-machine/internal/capture"
	"github.com/bowen/peeling-machine/internal/decode"
)

const apiProtocols = `{"protocols":[{"name":"kv","match":{"host":"kv.internal:7000"},
	"framing":{"type":"length-prefixed","size":2},
	"fields":[{"name":"len","type":"uint16"},{"name":"op","type":"uint8"},{"name":"key","type":"string"}]}]}`

func kvFrame(op byte, key string) []byte {
	b := binary.BigEndian.AppendUint16(nil, uint16(1+len(key)))
	return append(append(b, op), key...)
}

// recordKV adds a finished tcp exchange to kv.internal:7000 whose frames
// arrive split across reads, with a server reply.
func recordKV(store capture.Store, lim capture.MessageLimit) uint64 {
	ex := store.BeginStream(capture.KindTCP, "tcp", "kv.internal:7000", capture.StreamInfo{})
	store.OpenStream(ex, capture.KindTCP)
	stream := append(kvFrame(1, "alpha"), kvFrame(2, "beta")...)
	for _, part := range [][]byte{stream[:3], stream[3:9], stream[9:]} {
		store.AddStreamData(ex, capture.FromClient, len(part), []capture.Message{{Size: len(part), Data: part}}, lim)
	}
	reply := kvFrame(9, "ok")
	store.AddStreamData(ex, capture.FromServer, len(reply), []capture.Message{{Size: len(reply), Data: reply}}, lim)
	store.Finish(ex)
	return ex.ID
}

type detailWithFrames struct {
	capture.Exchange
	Decoded *decode.Result `json:"decoded"`
}

func getDetail(t *testing.T, ts string, id uint64, query string) detailWithFrames {
	t.Helper()
	resp, err := http.Get(fmt.Sprintf("%s/api/exchanges/%d%s", ts, id, query))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d: %s", resp.StatusCode, b)
	}
	var d detailWithFrames
	if err := json.NewDecoder(resp.Body).Decode(&d); err != nil {
		t.Fatal(err)
	}
	return d
}

func fieldsOf(f decode.Frame) string {
	var parts []string
	for _, fv := range f.Fields {
		parts = append(parts, fmt.Sprintf("%s=%v", fv.Name, fv.Value))
	}
	return strings.Join(parts, " ")
}

// ?decode=1 adds the decoded frames of a matching tcp exchange, on both
// stores, before and after SQLite has written it; without decode=1, or
// without a match, nothing changes.
func TestDecodedFramesOnBothStores(t *testing.T) {
	for name, mk := range harStores() {
		t.Run(name, func(t *testing.T) {
			store := mk(t)
			s, ts := harServer(t, store)
			s.Protocols = decode.NewManager()
			ps, err := decode.ParseFile([]byte(apiProtocols))
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := s.Protocols.Put(ps, 0); err != nil {
				t.Fatal(err)
			}
			id := recordKV(store, capture.MessageLimit{})
			other := recordTCP(store) // db.internal:5432: no protocol
			ws := recordWS(store)

			check := func() {
				t.Helper()
				d := getDetail(t, ts.URL, id, "?decode=1")
				if d.Decoded == nil || d.Decoded.Client != "kv" || d.Decoded.Server != "kv" {
					t.Fatalf("decoded: %+v", d.Decoded)
				}
				var got []string
				for _, f := range d.Decoded.Frames {
					got = append(got, f.From+":"+fieldsOf(f))
				}
				want := "client:len=6 op=1 key=alpha|client:len=5 op=2 key=beta|server:len=3 op=9 key=ok"
				if strings.Join(got, "|") != want {
					t.Fatalf("frames %s\nwant   %s", strings.Join(got, "|"), want)
				}
				if f := d.Decoded.Frames[0]; f.Message != 1 || f.Offset != 0 || f.Size != 8 {
					t.Fatalf("first frame placement: %+v", f)
				}
				if len(d.Messages) != 4 {
					t.Fatalf("messages still there: %d", len(d.Messages))
				}
				if d := getDetail(t, ts.URL, id, ""); d.Decoded != nil {
					t.Fatal("decoded without decode=1")
				}
				if d := getDetail(t, ts.URL, other, "?decode=1"); d.Decoded != nil {
					t.Fatal("unmatched tcp decoded")
				}
				if d := getDetail(t, ts.URL, ws, "?decode=1"); d.Decoded != nil {
					t.Fatal("ws decoded")
				}
			}
			check()
			if f, ok := store.(interface{ Flush() }); ok {
				f.Flush()
				check()
			}

			// A changed protocol set re-decodes the same capture.
			ps2, _ := decode.ParseFile([]byte(`{"protocols":[{"name":"bytes","match":{"host":"kv.internal"},"framing":{"type":"fixed","length":4}}]}`))
			if _, _, err := s.Protocols.Put(ps2, 0); err != nil {
				t.Fatal(err)
			}
			d := getDetail(t, ts.URL, id, "?decode=1")
			if d.Decoded == nil || d.Decoded.Client != "bytes" || len(d.Decoded.Frames) != 6 || !d.Decoded.Frames[3].Incomplete {
				t.Fatalf("after change: %+v", d.Decoded)
			}
		})
	}
}

// A capped capture decodes the whole frames it kept and shows the cut one
// raw.
func TestDecodedFramesCappedCapture(t *testing.T) {
	for name, mk := range harStores() {
		t.Run(name, func(t *testing.T) {
			store := mk(t)
			s, ts := harServer(t, store)
			s.Protocols = decode.NewManager()
			ps, _ := decode.ParseFile([]byte(apiProtocols))
			s.Protocols.Put(ps, 0)
			id := recordKV(store, capture.MessageLimit{Bytes: 12})
			if f, ok := store.(interface{ Flush() }); ok {
				f.Flush()
			}
			d := getDetail(t, ts.URL, id, "?decode=1")
			fr := d.Decoded.Frames
			if len(fr) != 2 || fieldsOf(fr[0]) != "len=6 op=1 key=alpha" || !fr[1].Incomplete ||
				!strings.Contains(fr[1].Error, "capture cut") || fr[1].Size != 4 {
				t.Fatalf("frames: %+v", fr)
			}
		})
	}
}

func TestProtocolsEndpoints(t *testing.T) {
	s, ts := newAPI(t)
	s.Protocols = decode.NewManager()

	code, body := doJSON(t, "GET", ts.URL+"/api/protocols", "")
	var got protocolsBody
	json.Unmarshal(body, &got)
	if code != 200 || len(got.Protocols) != 0 || got.Version == 0 || got.Path != "" {
		t.Fatalf("GET: %d %s", code, body)
	}
	v1 := got.Version

	code, body = doJSON(t, "PUT", ts.URL+"/api/protocols", fmt.Sprintf(`{"version":%d,"protocols":%s}`, v1,
		strings.TrimSuffix(strings.TrimPrefix(apiProtocols, `{"protocols":`), "}")))
	json.Unmarshal(body, &got)
	if code != 200 || len(got.Protocols) != 1 || got.Protocols[0].Name != "kv" || got.Version == v1 {
		t.Fatalf("PUT: %d %s", code, body)
	}
	// What GET returns can be sent back as is.
	_, body = doJSON(t, "GET", ts.URL+"/api/protocols", "")
	if code, b := doJSON(t, "PUT", ts.URL+"/api/protocols", string(body)); code != 200 {
		t.Fatalf("round trip PUT: %d %s", code, b)
	}

	for _, c := range []struct {
		name, body string
		code       int
		want       string
	}{
		{"stale version", fmt.Sprintf(`{"version":%d,"protocols":[]}`, v1), 409, "changed since"},
		{"missing protocols", `{}`, 400, `"protocols" is required`},
		{"unknown field", `{"protocols":[],"x":1}`, 400, "unknown field"},
		{"invalid protocol", `{"protocols":[{"name":"a","match":{"host":"*"},"framing":{"type":"fixed","length":4},"fields":[{"name":"x","type":"uint64"}]}]}`, 400, `protocol 1 ("a"): field 1 ("x"): ends at byte 8, past the 4-byte frame`},
		{"not json", `{`, 400, "invalid JSON"},
	} {
		t.Run(c.name, func(t *testing.T) {
			code, body := doJSON(t, "PUT", ts.URL+"/api/protocols", c.body)
			var e struct{ Error string }
			json.Unmarshal(body, &e)
			if code != c.code || !strings.Contains(e.Error, c.want) {
				t.Fatalf("%d %s, want %d containing %q", code, body, c.code, c.want)
			}
		})
	}
	if code, body := doJSON(t, "PUT", ts.URL+"/api/protocols", `{"protocols":[]}`); code != 200 {
		t.Fatalf("clear: %d %s", code, body)
	}
}

func TestProtocolsFileBacked(t *testing.T) {
	s, ts := newAPI(t)
	path := filepath.Join(t.TempDir(), "protocols.json")
	m, err := decode.FromFile(path, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	s.Protocols = m
	code, body := doJSON(t, "PUT", ts.URL+"/api/protocols", `{"protocols":[{"name":"lines","match":{"host":"*"},"framing":{"type":"delimiter","delimiter":"\n"}}]}`)
	if code != 200 || !strings.Contains(string(body), `"path":"`+path) {
		t.Fatalf("PUT: %d %s", code, body)
	}
	raw, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(raw), `"lines"`) {
		t.Fatalf("file: %s %v", raw, err)
	}
}

func TestProtocolsUnavailable(t *testing.T) {
	_, ts := newAPI(t)
	for _, m := range []string{"GET", "PUT"} {
		if code, _ := doJSON(t, m, ts.URL+"/api/protocols", `{"protocols":[]}`); code != 503 {
			t.Fatalf("%s without a manager: %d", m, code)
		}
	}
}

func TestProtocolsNeedToken(t *testing.T) {
	s, ts := newTokenAPI(t)
	s.Protocols = decode.NewManager()
	for _, m := range []string{"GET", "PUT"} {
		if code, _ := doJSON(t, m, ts.URL+"/api/protocols", `{"protocols":[]}`); code != 401 {
			t.Fatalf("%s without the token: %d", m, code)
		}
	}
}

// doJSON sends body (empty: none) and returns the status and response body.
func doJSON(t *testing.T, method, url, body string) (int, []byte) {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, url, rd)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}
