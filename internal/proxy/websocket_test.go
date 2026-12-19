package proxy

import (
	"bufio"
	"bytes"
	"compress/flate"
	"crypto/tls"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/bowen/peeling-machine/internal/capture"
)

// wsFrame encodes one frame; mask picks a fixed masking key.
func wsFrame(op byte, fin, rsv1, mask bool, payload []byte) []byte {
	b0 := op
	if fin {
		b0 |= 0x80
	}
	if rsv1 {
		b0 |= 0x40
	}
	out := []byte{b0}
	var mbit byte
	if mask {
		mbit = 0x80
	}
	switch n := len(payload); {
	case n < 126:
		out = append(out, mbit|byte(n))
	case n <= 0xFFFF:
		out = append(out, mbit|126)
		out = binary.BigEndian.AppendUint16(out, uint16(n))
	default:
		out = append(out, mbit|127)
		out = binary.BigEndian.AppendUint64(out, uint64(n))
	}
	if !mask {
		return append(out, payload...)
	}
	key := []byte{0x12, 0x34, 0x56, 0x78}
	out = append(out, key...)
	for i, c := range payload {
		out = append(out, c^key[i&3])
	}
	return out
}

// deflater compresses messages the permessage-deflate way: sync flush,
// trailing 00 00 ff ff removed. One deflater keeps its context.
type deflater struct {
	buf bytes.Buffer
	w   *flate.Writer
}

func newDeflater() *deflater {
	d := &deflater{}
	d.w, _ = flate.NewWriter(&d.buf, flate.BestCompression)
	return d
}

func (d *deflater) compress(msg []byte) []byte {
	d.buf.Reset()
	d.w.Write(msg)
	d.w.Flush()
	return bytes.TrimSuffix(append([]byte(nil), d.buf.Bytes()...), []byte{0, 0, 0xff, 0xff})
}

func testParser(from string, deflate, noTakeover bool, lim capture.MessageLimit) *wsParser {
	return newWSParser(from, deflate, noTakeover, &wsBudget{lim: lim})
}

// feedAll feeds in, at once and byte by byte, and checks both agree.
func feedAll(t *testing.T, mk func() *wsParser, in []byte) []capture.Message {
	t.Helper()
	whole := mk().feed(in)
	p := mk()
	var bytewise []capture.Message
	for i := range in {
		bytewise = append(bytewise, p.feed(in[i:i+1])...)
	}
	if len(whole) != len(bytewise) {
		t.Fatalf("whole: %d messages, byte by byte: %d", len(whole), len(bytewise))
	}
	for i := range whole {
		a, b := whole[i], bytewise[i]
		if a.Type != b.Type || a.Size != b.Size || !bytes.Equal(a.Data, b.Data) || a.Error != b.Error {
			t.Fatalf("message %d: whole %+v, byte by byte %+v", i, a, b)
		}
	}
	return whole
}

func TestWSParserFrames(t *testing.T) {
	big := bytes.Repeat([]byte("x"), 70000)
	mid := bytes.Repeat([]byte("y"), 300)
	var in []byte
	in = append(in, wsFrame(wsOpText, true, false, true, []byte("hello"))...)
	in = append(in, wsFrame(wsOpText, false, false, true, []byte("frag"))...)
	in = append(in, wsFrame(wsOpPing, true, false, true, []byte("p"))...) // between fragments
	in = append(in, wsFrame(wsOpContinuation, false, false, true, []byte("men"))...)
	in = append(in, wsFrame(wsOpContinuation, true, false, true, []byte("ted"))...)
	in = append(in, wsFrame(wsOpBinary, true, false, true, mid)...)
	in = append(in, wsFrame(wsOpBinary, true, false, true, big)...)
	in = append(in, wsFrame(wsOpBinary, true, false, true, nil)...)
	in = append(in, wsFrame(wsOpClose, true, false, true, []byte{3, 232, 'b', 'y', 'e'})...)
	msgs := feedAll(t, func() *wsParser {
		return testParser(capture.FromClient, false, false, capture.MessageLimit{Bytes: 1000})
	}, in)
	want := []struct {
		typ  string
		size int
		data string
	}{
		{"text", 5, "hello"}, {"ping", 1, "p"}, {"text", 10, "fragmented"},
		{"binary", 300, string(mid)}, {"binary", 70000, strings.Repeat("x", 1000)},
		{"binary", 0, ""}, {"close", 5, "\x03\xe8bye"},
	}
	if len(msgs) != len(want) {
		t.Fatalf("%d messages, want %d: %+v", len(msgs), len(want), msgs)
	}
	for i, w := range want {
		if msgs[i].Type != w.typ || msgs[i].Size != w.size || string(msgs[i].Data) != w.data {
			t.Errorf("message %d: %s size %d %q, want %s size %d", i, msgs[i].Type, msgs[i].Size, trim(msgs[i].Data), w.typ, w.size)
		}
	}

	// Unmasked (server) frames parse the same.
	srv := testParser(capture.FromServer, false, false, capture.MessageLimit{}).feed(wsFrame(wsOpText, true, false, false, []byte("hi")))
	if len(srv) != 1 || string(srv[0].Data) != "hi" {
		t.Fatalf("server frame: %+v", srv)
	}
}

func trim(b []byte) string {
	if len(b) > 20 {
		return string(b[:20]) + "…"
	}
	return string(b)
}

// Several messages completed by one read keep their own data (the store
// copies them only after feed returns).
func TestWSParserMessagesDoNotShareBuffers(t *testing.T) {
	p := testParser(capture.FromServer, false, false, capture.MessageLimit{})
	in := append(wsFrame(wsOpText, true, false, false, []byte("one")), wsFrame(wsOpText, true, false, false, []byte("two"))...)
	in = append(in, wsFrame(wsOpPing, true, false, false, []byte("a"))...)
	in = append(in, wsFrame(wsOpPong, true, false, false, []byte("b"))...)
	msgs := p.feed(in)
	if len(msgs) != 4 || string(msgs[0].Data) != "one" || string(msgs[1].Data) != "two" ||
		string(msgs[2].Data) != "a" || string(msgs[3].Data) != "b" {
		t.Fatalf("messages %+v", msgs)
	}
}

func TestWSParserDeflate(t *testing.T) {
	msgs := []string{strings.Repeat("hello deflate ", 50), strings.Repeat("hello deflate ", 60) + "!", "short"}
	for _, noTakeover := range []bool{false, true} {
		d := newDeflater()
		var in []byte
		for _, m := range msgs {
			if noTakeover {
				d = newDeflater()
			}
			in = append(in, wsFrame(wsOpText, true, true, false, d.compress([]byte(m)))...)
		}
		got := feedAll(t, func() *wsParser {
			return testParser(capture.FromServer, true, noTakeover, capture.MessageLimit{})
		}, in)
		if len(got) != len(msgs) {
			t.Fatalf("noTakeover=%v: %d messages", noTakeover, len(got))
		}
		for i, m := range msgs {
			if string(got[i].Data) != m || got[i].Size != len(m) || !got[i].Compressed || got[i].Error != "" {
				t.Errorf("noTakeover=%v message %d: %+v", noTakeover, i, got[i])
			}
		}
	}

	// A compressed message cut by the cap is shown as sent, and with
	// context takeover the ones after it cannot be inflated either.
	d := newDeflater()
	huge := make([]byte, 4000)
	for i := range huge {
		huge[i] = byte(i * 7919 % 251) // poorly compressible
	}
	in := wsFrame(wsOpBinary, true, true, false, d.compress(huge))
	in = append(in, wsFrame(wsOpText, true, true, false, d.compress([]byte("after")))...)
	cut := testParser(capture.FromServer, true, false, capture.MessageLimit{})
	cut.limit = 100 // per-message cap, with budget to spare
	got := cut.feed(in)
	if len(got) != 2 || got[0].Error == "" || len(got[0].Data) != 100 || got[1].Error == "" || string(got[1].Data) == "after" {
		t.Fatalf("over the cap: %+v", got)
	}
	// An uncompressed message (RSV1 clear) passes through as is.
	plain := testParser(capture.FromServer, true, false, capture.MessageLimit{}).feed(wsFrame(wsOpText, true, false, false, []byte("raw")))
	if len(plain) != 1 || string(plain[0].Data) != "raw" || plain[0].Compressed {
		t.Fatalf("uncompressed with deflate on: %+v", plain)
	}
}

func TestWSParserBrokenAndBudget(t *testing.T) {
	// RSV2 set: not WebSocket framing; recorded once, then nothing.
	p := testParser(capture.FromClient, false, false, capture.MessageLimit{})
	got := p.feed([]byte{0xA1, 0x00, 0x81, 0x01, 'x'})
	if len(got) != 1 || got[0].Error == "" || len(p.feed(wsFrame(wsOpText, true, false, false, []byte("x")))) != 0 {
		t.Fatalf("broken: %+v", got)
	}
	// RSV1 without permessage-deflate is broken too.
	if got := testParser(capture.FromClient, false, false, capture.MessageLimit{}).feed(wsFrame(wsOpText, true, true, false, []byte("x"))); len(got) != 1 || got[0].Error == "" {
		t.Fatalf("rsv1 without deflate: %+v", got)
	}

	// Once the budget is spent, messages are counted with no data.
	b := &wsBudget{lim: capture.MessageLimit{Count: 2}}
	cp := newWSParser(capture.FromClient, false, false, b)
	sp := newWSParser(capture.FromServer, false, false, b)
	cp.feed(wsFrame(wsOpText, true, false, true, []byte("a")))
	sp.feed(wsFrame(wsOpText, true, false, false, []byte("b")))
	got = cp.feed(wsFrame(wsOpText, true, false, true, []byte("c")))
	if len(got) != 1 || got[0].Data != nil || got[0].Size != 1 {
		t.Fatalf("over budget: %+v", got)
	}
}

// wsEchoOrigin completes a WebSocket handshake and echoes each message
// with the same opcode (compressed when the client offered
// permessage-deflate), answering a close with a close.
func wsEchoOrigin(w http.ResponseWriter, r *http.Request) {
	deflate := strings.Contains(r.Header.Get("Sec-WebSocket-Extensions"), "permessage-deflate")
	conn, brw, err := w.(http.Hijacker).Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	ext := ""
	if deflate {
		ext = "Sec-WebSocket-Extensions: permessage-deflate\r\n"
	}
	io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n"+ext+"\r\n")
	d := newDeflater()
	for {
		op, payload, err := readWSFrame(brw.Reader)
		if err != nil {
			return
		}
		if deflate && op < 0x8 {
			conn.Write(wsFrame(op, true, true, false, d.compress(payload)))
		} else {
			conn.Write(wsFrame(op, true, false, false, payload))
		}
		if op == wsOpClose {
			return
		}
	}
}

// readWSFrame reads one unfragmented frame, unmasking it.
func readWSFrame(r *bufio.Reader) (byte, []byte, error) {
	var h [2]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return 0, nil, err
	}
	n := uint64(h[1] & 0x7F)
	switch n {
	case 126:
		var b [2]byte
		io.ReadFull(r, b[:])
		n = uint64(binary.BigEndian.Uint16(b[:]))
	case 127:
		var b [8]byte
		io.ReadFull(r, b[:])
		n = binary.BigEndian.Uint64(b[:])
	}
	var key [4]byte
	if h[1]&0x80 != 0 {
		io.ReadFull(r, key[:])
	}
	payload := make([]byte, n)
	if _, err := io.ReadFull(r, payload); err != nil {
		return 0, nil, err
	}
	if h[1]&0x80 != 0 {
		for i := range payload {
			payload[i] ^= key[i&3]
		}
	}
	return h[0] & 0x0F, payload, nil
}

func TestWebSocketFramesAreRecorded(t *testing.T) {
	for _, deflate := range []bool{false, true} {
		forBoth(t, func(t *testing.T, tlsOrigin bool) {
			var o *httptest.Server
			if tlsOrigin {
				o = httptest.NewTLSServer(http.HandlerFunc(wsEchoOrigin))
			} else {
				o = httptest.NewServer(http.HandlerFunc(wsEchoOrigin))
			}
			defer o.Close()
			r := newRewriteRig(t, o, 1<<20, "")
			ou, _ := url.Parse(o.URL)
			raw, err := net.Dial("tcp", r.pu.Host)
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			_ = raw.SetDeadline(time.Now().Add(5 * time.Second))
			var conn net.Conn = raw
			target := o.URL + "/chat"
			if tlsOrigin {
				io.WriteString(raw, "CONNECT "+ou.Host+" HTTP/1.1\r\nHost: "+ou.Host+"\r\n\r\n")
				if cresp, err := http.ReadResponse(bufio.NewReader(raw), nil); err != nil || cresp.StatusCode != 200 {
					t.Fatalf("CONNECT: %v %v", cresp, err)
				}
				conn = tls.Client(raw, &tls.Config{RootCAs: r.pool, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12})
				target = "/chat"
			}
			req := upgradeRequest(target, ou.Host)
			if deflate {
				req = strings.Replace(req, "\r\n\r\n", "\r\nSec-WebSocket-Extensions: permessage-deflate\r\n\r\n", 1)
			}
			io.WriteString(conn, req)
			br := bufio.NewReader(conn)
			resp, err := http.ReadResponse(br, nil)
			if err != nil || resp.StatusCode != 101 {
				t.Fatalf("handshake: %v %v", resp, err)
			}
			conn.Write(wsFrame(wsOpText, true, false, true, []byte("hello ws")))
			conn.Write(wsFrame(wsOpBinary, true, false, true, []byte{0, 1, 2, 255}))
			conn.Write(wsFrame(wsOpClose, true, false, true, []byte{3, 232}))
			for range 3 {
				if _, _, err := readWSFrame(br); err != nil {
					t.Fatalf("echo: %v", err)
				}
			}
			conn.Close()

			ex := waitForCapture(t, r.store, 1)[0]
			if ex.Kind != capture.KindWS || ex.Status != 101 || ex.Error != "" {
				t.Fatalf("exchange %+v", ex)
			}
			var got []string
			for _, m := range ex.Messages {
				got = append(got, m.From+":"+m.Type+":"+string(m.Data))
				if m.From == capture.FromServer && m.Type != "close" && m.Compressed != deflate {
					t.Errorf("deflate=%v: compressed=%v on %+v", deflate, m.Compressed, m)
				}
			}
			want := []string{"client:text:hello ws", "server:text:hello ws", "client:binary:\x00\x01\x02\xff",
				"server:binary:\x00\x01\x02\xff", "client:close:\x03\xe8", "server:close:\x03\xe8"}
			// The two directions interleave by arrival; compare per sender.
			for _, from := range []string{"client:", "server:"} {
				if a, b := filterPrefix(got, from), filterPrefix(want, from); strings.Join(a, "|") != strings.Join(b, "|") {
					t.Fatalf("deflate=%v %s messages %q, want %q", deflate, from, a, b)
				}
			}
			if ex.Stream.ClientMessages != 3 || ex.Stream.ServerMessages != 3 || ex.Stream.ClientBytes == 0 {
				t.Fatalf("counts %+v", ex.Stream)
			}
		})
	}
}

func filterPrefix(list []string, prefix string) []string {
	var out []string
	for _, s := range list {
		if strings.HasPrefix(s, prefix) {
			out = append(out, s)
		}
	}
	return out
}

// An open WebSocket is listed live (receiving) with its messages so far.
func TestWebSocketIsLiveWhileOpen(t *testing.T) {
	o := httptest.NewServer(http.HandlerFunc(wsEchoOrigin))
	defer o.Close()
	r := newRewriteRig(t, o, 1<<20, "")
	ou, _ := url.Parse(o.URL)
	conn, err := net.Dial("tcp", r.pu.Host)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	io.WriteString(conn, upgradeRequest(o.URL+"/live", ou.Host))
	br := bufio.NewReader(conn)
	if resp, err := http.ReadResponse(br, nil); err != nil || resp.StatusCode != 101 {
		t.Fatalf("handshake: %v %v", resp, err)
	}
	conn.Write(wsFrame(wsOpText, true, false, true, []byte("still open")))
	readWSFrame(br)
	deadline := time.Now().Add(2 * time.Second)
	for {
		l := r.store.List(0)
		if len(l) == 1 && l[0].State == capture.StateReceiving && len(l[0].Messages) == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("open socket: %+v", l)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A small compressed payload that inflates far past the cap is inflated
// only up to the cap (bounded work on the forwarding path).
func TestWSParserInflateBomb(t *testing.T) {
	d := newDeflater()
	bomb := d.compress(make([]byte, 20<<20)) // 20 MiB of zeros, ~20 KiB compressed
	p := testParser(capture.FromServer, true, false, capture.MessageLimit{})
	p.limit = 128 << 10
	if len(bomb) >= p.limit {
		t.Fatalf("compressed bomb is %d bytes, over the cap", len(bomb))
	}
	start := time.Now()
	got := p.feed(wsFrame(wsOpBinary, true, true, false, bomb))
	if len(got) != 1 || len(got[0].Data) != p.limit || !got[0].Truncated || got[0].Error == "" {
		t.Fatalf("bomb: %d messages, %+v", len(got), got[0].Error)
	}
	if el := time.Since(start); el > 500*time.Millisecond {
		t.Fatalf("inflating took %v: not bounded by the cap", el)
	}
	// The window is gone: the next message is shown as sent.
	next := p.feed(wsFrame(wsOpText, true, true, false, d.compress([]byte("next"))))
	if len(next) != 1 || next[0].Error == "" {
		t.Fatalf("after the bomb: %+v", next)
	}
}
