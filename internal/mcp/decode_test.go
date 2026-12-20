package mcp

import (
	"encoding/binary"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bowen/peeling-machine/internal/api"
	"github.com/bowen/peeling-machine/internal/ca"
	"github.com/bowen/peeling-machine/internal/capture"
	"github.com/bowen/peeling-machine/internal/decode"
)

// newDecodingAPI is newTestAPI with protocol decoders from file.
func newDecodingAPI(t *testing.T, file string) *testAPI {
	t.Helper()
	c, err := ca.LoadOrCreate(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store := capture.NewRingStore(100)
	s := api.New("127.0.0.1:9090", store, c)
	s.Token = testToken
	s.Protocols = decode.NewManager()
	ps, err := decode.ParseFile([]byte(file))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Protocols.Put(ps, 0); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return &testAPI{store: store, ts: ts}
}

const mcpProtocols = `{"protocols":[
	{"name":"kv-req","match":{"host":"kv.internal:7000","from":"client"},"framing":{"type":"length-prefixed","size":2},
	 "fields":[{"name":"len","type":"uint16"},{"name":"op","type":"uint8"},{"name":"id","type":"uint64"},
	           {"name":"key","type":"string","size":3},{"name":"meta","type":"json"}]},
	{"name":"kv-resp","match":{"host":"kv.internal:7000","from":"server"},"framing":{"type":"length-prefixed","size":2},
	 "fields":[{"name":"len","type":"uint16"},{"name":"blob","type":"bytes"}]}
]}`

func lenPrefixed(payload []byte) []byte {
	return append(binary.BigEndian.AppendUint16(nil, uint16(len(payload))), payload...)
}

// get_exchange shows a decoded tcp stream as frames and fields, a bad
// frame raw with its error, and leaves out the raw messages it covers.
func TestGetExchangeDecodedFrames(t *testing.T) {
	a := newDecodingAPI(t, mcpProtocols)
	ex := a.store.BeginStream(capture.KindTCP, "tcp", "kv.internal:7000", capture.StreamInfo{})
	a.store.OpenStream(ex, capture.KindTCP)
	good := append(binary.BigEndian.AppendUint64([]byte{1}, 1<<60), []byte(`abc{"ttl": 30}`)...)
	bad := append(binary.BigEndian.AppendUint64([]byte{2}, 7), []byte("xyz{nope")...)
	client := append(lenPrefixed(good), lenPrefixed(bad)...)
	for _, part := range [][]byte{client[:5], client[5:20], client[20:]} { // frames split across reads
		a.store.AddStreamData(ex, capture.FromClient, len(part), []capture.Message{{Size: len(part), Data: part}}, capture.MessageLimit{})
	}
	reply := lenPrefixed([]byte{0xde, 0xad})
	a.store.AddStreamData(ex, capture.FromServer, len(reply), []capture.Message{{Size: len(reply), Data: reply}}, capture.MessageLimit{})
	a.store.Finish(ex)

	cs := session(t, a.ts.URL, testToken, nil)
	out := text(call(t, cs, "get_exchange", map[string]any{"id": ex.ID}))
	for _, want := range []string{
		"Exchange 1: TCP stream to kv.internal:7000",
		"=== Decoded frames ===",
		`client → server: protocol "kv-req" | server → client: protocol "kv-resp"`,
		"client → server, 25 bytes at offset 0 (message #3)",
		"  op (uint8) = 1",
		"  id (uint64) = 1152921504606846976", // past 2^53, exact
		`  key (string) = "abc"`,
		`  meta (json) = {"ttl":30}`,
		`  key (string) = "xyz"`,
		`[field "meta": not valid JSON]`,
		"server → client, 4 bytes at offset 0",
		"  blob (bytes) = 0xdead",
		"[raw messages left out: the decoded frames above show their bytes]",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "#1 +") {
		t.Errorf("raw messages listed:\n%s", out)
	}

	// body=response shows the server's frames only.
	resp := text(call(t, cs, "get_exchange", map[string]any{"id": ex.ID, "body": "response"}))
	if !strings.Contains(resp, "blob (bytes)") || strings.Contains(resp, "op (uint8)") {
		t.Fatalf("response only:\n%s", resp)
	}
	// A small budget stops the list with a note.
	small := text(call(t, cs, "get_exchange", map[string]any{"id": ex.ID, "max_body_bytes": 1}))
	if !strings.Contains(small, "more frames not shown") {
		t.Fatalf("budget:\n%s", small)
	}
}

// With only one direction decoded, the other's raw messages are still
// listed.
func TestGetExchangeOneDirectionDecoded(t *testing.T) {
	a := newDecodingAPI(t, `{"protocols":[{"name":"lines","match":{"host":"*","from":"client"},"framing":{"type":"delimiter","delimiter":"\n"}}]}`)
	ex := a.store.BeginStream(capture.KindTCP, "tcp", "x:1", capture.StreamInfo{})
	a.store.OpenStream(ex, capture.KindTCP)
	a.store.AddStreamData(ex, capture.FromClient, 6, []capture.Message{{Size: 6, Data: []byte("hello\n")}}, capture.MessageLimit{})
	a.store.AddStreamData(ex, capture.FromServer, 6, []capture.Message{{Size: 6, Data: []byte("SERVER")}}, capture.MessageLimit{})
	a.store.Finish(ex)
	out := text(call(t, session(t, a.ts.URL, testToken, nil), "get_exchange", map[string]any{"id": ex.ID}))
	for _, want := range []string{
		`client → server: protocol "lines" | server → client: not decoded (no protocol matched)`,
		"hello",
		"[raw client messages left out",
		"#2 +", "SERVER",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "#1 +") {
		t.Errorf("decoded client message listed raw:\n%s", out)
	}
	req := text(call(t, session(t, a.ts.URL, testToken, nil), "get_exchange", map[string]any{"id": ex.ID, "body": "request"}))
	if strings.Contains(req, "SERVER") || !strings.Contains(req, "hello") {
		t.Fatalf("request only:\n%s", req)
	}
}
