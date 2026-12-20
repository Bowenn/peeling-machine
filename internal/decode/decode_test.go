package decode

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/bowen/peeling-machine/internal/capture"
)

type chunk struct {
	from string
	data []byte
}

func c(data string) chunk { return chunk{capture.FromClient, []byte(data)} }
func s(data string) chunk { return chunk{capture.FromServer, []byte(data)} }

// tcpEx builds a finished tcp exchange to host from chunks, one message per
// chunk, timed by index.
func tcpEx(host string, chunks ...chunk) *capture.Exchange {
	ex := &capture.Exchange{Kind: capture.KindTCP, Host: host, State: capture.StateDone}
	for i, ch := range chunks {
		ex.Messages = append(ex.Messages, capture.Message{From: ch.from, TUS: int64(i), Size: len(ch.data), Data: ch.data})
		if ch.from == capture.FromClient {
			ex.Stream.ClientBytes += int64(len(ch.data))
			ex.Stream.ClientMessages++
		} else {
			ex.Stream.ServerBytes += int64(len(ch.data))
			ex.Stream.ServerMessages++
		}
	}
	return ex
}

// split cuts b into chunks from one direction: "1" one byte each, "all"
// one chunk, or every n bytes.
func split(from string, b []byte, n int) []chunk {
	var out []chunk
	for len(b) > 0 {
		k := min(n, len(b))
		out = append(out, chunk{from, b[:k]})
		b = b[k:]
	}
	return out
}

func mustParse(t testing.TB, file string) []Protocol {
	t.Helper()
	ps, err := ParseFile([]byte(file))
	if err != nil {
		t.Fatal(err)
	}
	return ps
}

// show renders frames compactly: "c@0:3[op=1 body=aGk=]" plus "!err" and "~" (incomplete).
func show(r *Result) string {
	if r == nil {
		return "<nil>"
	}
	var parts []string
	for _, f := range r.Frames {
		var b strings.Builder
		fmt.Fprintf(&b, "%c@%d:%d", f.From[0], f.Offset, f.Size)
		if len(f.Fields) > 0 {
			var fs []string
			for _, fv := range f.Fields {
				v, _ := json.Marshal(fv.Value)
				fs = append(fs, fv.Name+"="+strings.Trim(string(v), `"`))
			}
			b.WriteString("[" + strings.Join(fs, " ") + "]")
		}
		if f.Incomplete {
			b.WriteString("~")
		}
		if f.Error != "" {
			b.WriteString("!" + f.Error)
		}
		parts = append(parts, b.String())
	}
	out := strings.Join(parts, " ")
	if r.Truncated {
		out += " +truncated"
	}
	return out
}

const lpFile = `{"protocols":[{"name":"lp","match":{"host":"*:7000"},
	"framing":{"type":"length-prefixed","size":2},
	"fields":[{"name":"len","type":"uint16"},{"name":"op","type":"uint8"},{"name":"body","type":"string"}]}]}`

func lpFrame(op byte, body string) []byte {
	b := binary.BigEndian.AppendUint16(nil, uint16(1+len(body)))
	return append(append(b, op), body...)
}

// Every framing decodes the same whatever the chunking: one byte at a
// time, frames split over many chunks, many frames in one chunk.
func TestFramingAcrossChunkBoundaries(t *testing.T) {
	cases := []struct {
		name, file string
		stream     []byte
		want       string
	}{
		{"length-prefixed", lpFile,
			bytes.Join([][]byte{lpFrame(1, "hi"), lpFrame(2, ""), lpFrame(3, "a longer body")}, nil),
			"c@0:5[len=3 op=1 body=hi] c@5:3[len=1 op=2 body=] c@8:16[len=14 op=3 body=a longer body]"},
		{"fixed", `{"protocols":[{"name":"f","match":{"host":"*"},"framing":{"type":"fixed","length":4},
			"fields":[{"name":"id","type":"uint16"},{"name":"v","type":"uint16","endian":"little"}]}]}`,
			[]byte{0, 1, 2, 0, 0, 2, 0xff, 0xff, 0, 3, 1, 1},
			"c@0:4[id=1 v=2] c@4:4[id=2 v=65535] c@8:4[id=3 v=257]"},
		{"delimiter", `{"protocols":[{"name":"nd","match":{"host":"*"},"framing":{"type":"delimiter","delimiter":"\r\n"},
			"fields":[{"name":"msg","type":"json"}]}]}`,
			[]byte("{\"a\":1}\r\n[2]\r\n\"three\"\r\n"),
			`c@0:7[msg={"a":1}] c@9:3[msg=[2]] c@14:7[msg=three]`},
		{"delimiter_hex, no fields", `{"protocols":[{"name":"z","match":{"host":"*"},"framing":{"type":"delimiter","delimiter_hex":"00"}}]}`,
			[]byte("ab\x00\x00cde\x00"),
			"c@0:2 c@3:0 c@4:3"},
	}
	for _, tc := range cases {
		ps := mustParse(t, tc.file)
		for _, n := range []int{1, 2, 3, 5, 7, len(tc.stream)} {
			t.Run(fmt.Sprintf("%s/chunks of %d", tc.name, n), func(t *testing.T) {
				got := show(Decode(ps, tcpEx("h:7000", split(capture.FromClient, tc.stream, n)...)))
				if got != tc.want {
					t.Fatalf("got  %s\nwant %s", got, tc.want)
				}
			})
		}
	}
}

// A frame's message and time are those of the chunk holding its last byte
// (or the delimiter's).
func TestFrameDatesFromLastChunk(t *testing.T) {
	ps := mustParse(t, `{"protocols":[{"name":"nd","match":{"host":"*"},"framing":{"type":"delimiter","delimiter":"\n"}}]}`)
	r := Decode(ps, tcpEx("h:1", c("ab"), c("c"), c("\nd"), c("e\n")))
	if len(r.Frames) != 2 {
		t.Fatalf("frames: %s", show(r))
	}
	if f := r.Frames[0]; f.Message != 2 || f.TUS != 2 || string(f.Data) != "abc" {
		t.Fatalf("first frame: %+v", f)
	}
	if f := r.Frames[1]; f.Message != 3 || string(f.Data) != "de" {
		t.Fatalf("second frame: %+v", f)
	}
}

func TestEndianness(t *testing.T) {
	file := `{"protocols":[{"name":"e","match":{"host":"*"},"endian":"little",
		"framing":{"type":"length-prefixed","size":4},
		"fields":[{"name":"len","type":"uint32"},{"name":"le16","type":"uint16"},{"name":"be16","type":"uint16","endian":"big"},
		          {"name":"le64","type":"uint64"},{"name":"be64","type":"uint64","endian":"big"},{"name":"u8","type":"uint8"}]}]}`
	ps := mustParse(t, file)
	payload := []byte{0x01, 0x02, 0x01, 0x02}
	payload = binary.LittleEndian.AppendUint64(payload, 1<<63+5) // past 2^53: a string
	payload = binary.BigEndian.AppendUint64(payload, 7)
	payload = append(payload, 9)
	frame := binary.LittleEndian.AppendUint32(nil, uint32(len(payload)))
	frame = append(frame, payload...)
	got := show(Decode(ps, tcpEx("h:1", c(string(frame)))))
	want := "c@0:25[len=21 le16=513 be16=258 le64=9223372036854775813 be64=7 u8=9]"
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	// The framing's endian overrides the protocol's.
	ps = mustParse(t, `{"protocols":[{"name":"e","match":{"host":"*"},"endian":"little",
		"framing":{"type":"length-prefixed","size":2,"endian":"big"}}]}`)
	if got := show(Decode(ps, tcpEx("h:1", c("\x00\x01x")))); got != "c@0:3" {
		t.Fatalf("big-endian length: %s", got)
	}
}

func TestLengthPrefixVariants(t *testing.T) {
	cases := []struct{ name, framing, stream, want string }{
		// Length at offset 1 after a type byte, counting the whole frame.
		{"includes header", `"offset":1,"size":1,"includes_header":true`, "A\x03BC\x04xy", "c@0:3 c@3:4"},
		// The length leaves out a 2-byte trailer.
		{"adjust", `"size":1,"adjust":2`, "\x01aCC\x00ZZ", "c@0:4 c@4:3"},
		{"adjust negative", `"size":1,"includes_header":true,"adjust":-1`, "\x03ab", "c@0:2 c@2:1!framing: length 98 makes a 97-byte frame, over max_frame (64)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ps := mustParse(t, `{"protocols":[{"name":"x","match":{"host":"*"},"max_frame":64,"framing":{"type":"length-prefixed",`+tc.framing+`}}]}`)
			if got := show(Decode(ps, tcpEx("h:1", split(capture.FromClient, []byte(tc.stream), 1)...))); got != tc.want {
				t.Fatalf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}

// A framing error ends the direction: the rest is one raw frame with the
// error. A field error only marks its frame.
func TestBadFramesShownRaw(t *testing.T) {
	ps := mustParse(t, lpFile)
	t.Run("length shorter than header", func(t *testing.T) {
		ps := mustParse(t, `{"protocols":[{"name":"x","match":{"host":"*"},"framing":{"type":"length-prefixed","size":2,"includes_header":true}}]}`)
		r := Decode(ps, tcpEx("h:1", c("\x00\x03a\x00\x01zzz")))
		if got := show(r); got != "c@0:3 c@3:5!framing: length 1 makes a 1-byte frame, shorter than its 2-byte header" {
			t.Fatal(got)
		}
		if string(r.Frames[1].Data) != "\x00\x01zzz" {
			t.Fatalf("raw data %q", r.Frames[1].Data)
		}
	})
	t.Run("over max_frame", func(t *testing.T) {
		ps := mustParse(t, `{"protocols":[{"name":"x","match":{"host":"*"},"max_frame":10,"framing":{"type":"length-prefixed","size":8}}]}`)
		got := show(Decode(ps, tcpEx("h:1", c("\xff\xff\xff\xff\xff\xff\xff\xffrest"))))
		if !strings.HasPrefix(got, "c@0:12!framing: length 18446744073709551615") {
			t.Fatal(got)
		}
	})
	t.Run("no delimiter within max_frame", func(t *testing.T) {
		ps := mustParse(t, `{"protocols":[{"name":"x","match":{"host":"*"},"max_frame":4,"framing":{"type":"delimiter","delimiter":"\n"}}]}`)
		got := show(Decode(ps, tcpEx("h:1", c("ab\nabcdefgh\nxy\n"))))
		if got != "c@0:2 c@3:12!framing: no delimiter within max_frame (4 bytes)" {
			t.Fatal(got)
		}
	})
	t.Run("field errors mark one frame", func(t *testing.T) {
		bad := []byte{0, 3, 1, 0xff, 0xfe} // body is not UTF-8
		stream := append(append(lpFrame(1, "ok"), bad...), lpFrame(2, "next")...)
		r := Decode(ps, tcpEx("h:7000", c(string(stream))))
		want := `c@0:5[len=3 op=1 body=ok] c@5:5[len=3 op=1]!field "body": not valid UTF-8 c@10:7[len=5 op=2 body=next]`
		if got := show(r); got != want {
			t.Fatalf("got  %s\nwant %s", got, want)
		}
		if !bytes.Equal(r.Frames[1].Data, bad) {
			t.Fatalf("raw bytes %x", r.Frames[1].Data)
		}
	})
	t.Run("field past the frame", func(t *testing.T) {
		ps := mustParse(t, `{"protocols":[{"name":"x","match":{"host":"*"},"framing":{"type":"delimiter","delimiter":";"},
			"fields":[{"name":"n","type":"uint8"},{"name":"s","type":"string","size_field":"n"},{"name":"t","type":"uint16"},{"name":"j","type":"json","offset":9}]}]}`)
		got := show(Decode(ps, tcpEx("h:1", c("\x09ab;\x01aXY;\x01a;\x00\x00\x00{};"))))
		want := `c@0:3[n=9]!field "s": size 9 (from "n") runs past the end of the frame (2 bytes left)` +
			` c@4:4[n=1 s=a t=22617]!field "j": starts at byte 9, past the end of the 4-byte frame` +
			` c@9:2[n=1 s=a]!field "t": needs 2 bytes at byte 2, the frame has 0` +
			` c@12:5[n=0 s= t=0]!field "j": starts at byte 9, past the end of the 5-byte frame`
		if got != want {
			t.Fatalf("got  %s\nwant %s", got, want)
		}
	})
	t.Run("bad json", func(t *testing.T) {
		ps := mustParse(t, `{"protocols":[{"name":"x","match":{"host":"*"},"framing":{"type":"delimiter","delimiter":"\n"},"fields":[{"name":"j","type":"json"}]}]}`)
		if got := show(Decode(ps, tcpEx("h:1", c("{\n\n")))); got != `c@0:1!field "j": not valid JSON c@2:0!field "j": not valid JSON` {
			t.Fatal(got)
		}
	})
}

// The bytes after the last whole frame: still arriving, cut by the
// capture caps, or cut off by the stream's end.
func TestIncompleteTail(t *testing.T) {
	ps := mustParse(t, lpFile)
	stream := append(lpFrame(1, "hi"), lpFrame(2, "partial")[:4]...)

	ex := tcpEx("h:7000", c(string(stream)))
	r := Decode(ps, ex)
	if got := show(r); got != "c@0:5[len=3 op=1 body=hi] c@5:4~!incomplete frame: the stream ended inside it" {
		t.Fatal(got)
	}

	ex.State = capture.StateReceiving
	if got := show(Decode(ps, ex)); !strings.HasSuffix(got, "~!incomplete frame: the rest has not arrived yet") {
		t.Fatal(got)
	}

	// The byte cap cut the second message: the rest was forwarded, not captured.
	ex = tcpEx("h:7000", c(string(lpFrame(1, "hi"))), c(string(lpFrame(2, "partial")[:4])), c("never seen"))
	ex.Messages[1].Size = 8
	ex.Messages[1].Truncated = true
	ex.Messages[2].Data = nil
	ex.MessagesTruncated = true
	if got := show(Decode(ps, ex)); got != "c@0:5[len=3 op=1 body=hi] c@5:4~!capture cut (--body-cap, --message-cap): the rest of the frame was not captured" {
		t.Fatal(got)
	}

	// The count cap dropped later messages: the stream counts say so.
	ex = tcpEx("h:7000", c(string(stream)))
	ex.Stream.ClientBytes += 100
	if got := show(Decode(ps, ex)); !strings.Contains(got, "~!capture cut") {
		t.Fatal(got)
	}

	// Whole frames before a cut decode normally; nothing after them is left.
	ex = tcpEx("h:7000", c(string(lpFrame(1, "hi"))))
	ex.Stream.ClientBytes += 100
	if got := show(Decode(ps, ex)); got != "c@0:5[len=3 op=1 body=hi]" {
		t.Fatal(got)
	}
}

// Both directions, interleaved by the message that completed each frame;
// a protocol limited to one direction leaves the other undecoded.
func TestDirections(t *testing.T) {
	ps := mustParse(t, `{"protocols":[
		{"name":"req","match":{"host":"svc:1","from":"client"},"framing":{"type":"delimiter","delimiter":"\n"},"fields":[{"name":"cmd","type":"string"}]},
		{"name":"resp","match":{"host":"svc","from":"server"},"framing":{"type":"fixed","length":2},"fields":[{"name":"code","type":"uint16"}]},
		{"name":"other","match":{"host":"*"},"framing":{"type":"fixed","length":1}}
	]}`)
	r := Decode(ps, tcpEx("svc:1", c("GE"), c("T\n"), s("\x00"), s("\xc8\x01"), c("PUT\n"), s("\x91")))
	if r.Client != "req" || r.Server != "resp" {
		t.Fatalf("protocols %q %q", r.Client, r.Server)
	}
	want := "c@0:3[cmd=GET] s@0:2[code=200] c@4:3[cmd=PUT] s@2:2[code=401]"
	if got := show(r); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	// On another port the client side falls to "other".
	r = Decode(ps, tcpEx("svc:2", c("ab"), s("\x00\x01")))
	if r.Client != "other" || r.Server != "resp" {
		t.Fatalf("protocols %q %q", r.Client, r.Server)
	}
	// Only one direction matched.
	ps = mustParse(t, `{"protocols":[{"name":"req","match":{"host":"*","from":"client"},"framing":{"type":"fixed","length":1}}]}`)
	r = Decode(ps, tcpEx("x:1", c("a"), s("zz")))
	if r.Server != "" || show(r) != "c@0:1" {
		t.Fatalf("one direction: %+v %s", r, show(r))
	}
}

func TestDecodeSkips(t *testing.T) {
	ps := mustParse(t, `{"protocols":[{"name":"x","match":{"host":"*"},"framing":{"type":"fixed","length":1}},
		{"name":"off","enabled":false,"match":{"host":"off:1"},"framing":{"type":"fixed","length":1}}]}`)
	if r := Decode(ps, nil); r != nil {
		t.Fatal("nil exchange")
	}
	for _, k := range []string{capture.KindHTTP, capture.KindWS, capture.KindUDP} {
		ex := tcpEx("h:1", c("a"))
		ex.Kind = k
		if r := Decode(ps, ex); r != nil {
			t.Fatalf("%s decoded", k)
		}
	}
	ex := tcpEx("h:443")
	ex.Stream.Passthrough = true
	if Decode(ps, ex) != nil {
		t.Fatal("passthrough decoded")
	}
	if Decode(ps[1:], tcpEx("off:1", c("a"))) != nil {
		t.Fatal("disabled protocol used")
	}
	if Decode(nil, tcpEx("h:1", c("a"))) != nil {
		t.Fatal("no protocols")
	}
	// A matched stream with no bytes yet has no frames, but says what matched.
	if r := Decode(ps, tcpEx("h:1")); r == nil || r.Client != "x" || len(r.Frames) != 0 {
		t.Fatalf("empty stream: %+v", r)
	}
}

func TestMaxFrames(t *testing.T) {
	ps := mustParse(t, `{"protocols":[{"name":"x","match":{"host":"*"},"framing":{"type":"fixed","length":1}}]}`)
	r := Decode(ps, tcpEx("h:1", c(strings.Repeat("a", MaxFrames-10)), s(strings.Repeat("b", 50))))
	if len(r.Frames) != MaxFrames || !r.Truncated {
		t.Fatalf("frames %d truncated %v", len(r.Frames), r.Truncated)
	}
	if r.Frames[len(r.Frames)-1].From != capture.FromServer {
		t.Fatal("server frames missing")
	}
}

// The JSON shape of a result: uint64 as a string, bytes as base64, json
// values inline.
func TestResultJSON(t *testing.T) {
	ps := mustParse(t, `{"protocols":[{"name":"x","match":{"host":"*"},"framing":{"type":"fixed","length":17},
		"fields":[{"name":"a","type":"uint8"},{"name":"b","type":"uint64"},{"name":"c","type":"bytes","size":2},{"name":"d","type":"json","size":2},{"name":"e","type":"string"}]}]}`)
	r := Decode(ps, tcpEx("h:1", c("\x07\x00\x00\x00\x00\x00\x00\x00\x01hi{}ab\x00\x00")))
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"client":"x","server":"x","frames":[{"from":"client","message":0,"t_us":0,"offset":0,"size":17,"data":"BwAAAAAAAAABaGl7fWFiAAA=","fields":[` +
		`{"name":"a","type":"uint8","offset":0,"size":1,"value":7},{"name":"b","type":"uint64","offset":1,"size":8,"value":"1"},` +
		`{"name":"c","type":"bytes","offset":9,"size":2,"value":"aGk="},{"name":"d","type":"json","offset":11,"size":2,"value":{}},` +
		`{"name":"e","type":"string","offset":13,"size":4,"value":"ab"}]}]}`
	if string(b) != want {
		t.Fatalf("got  %s\nwant %s", b, want)
	}
}

// FuzzDecode feeds arbitrary bytes, split at arbitrary points, through
// each framing: no panic, frames cover the captured bytes in order, and
// nothing exceeds max_frame except a raw error tail.
func FuzzDecode(f *testing.F) {
	protos := mustParse(f, `{"protocols":[
		{"name":"lp","match":{"host":"lp"},"max_frame":512,"framing":{"type":"length-prefixed","offset":1,"size":2,"adjust":-1},
		 "fields":[{"name":"t","type":"uint8"},{"name":"len","type":"uint16"},{"name":"n","type":"uint8"},{"name":"s","type":"string","size_field":"n"},{"name":"j","type":"json"}]},
		{"name":"lp8","match":{"host":"lp8"},"max_frame":512,"framing":{"type":"length-prefixed","size":8,"endian":"little","includes_header":true}},
		{"name":"fx","match":{"host":"fx"},"framing":{"type":"fixed","length":3},"fields":[{"name":"a","type":"uint16","endian":"little"},{"name":"b","type":"bytes"}]},
		{"name":"dl","match":{"host":"dl"},"max_frame":64,"framing":{"type":"delimiter","delimiter":"\r\n"},"fields":[{"name":"j","type":"json"}]}
	]}`)
	f.Add([]byte("\x01\x00\x05\x02hi{}"), uint8(1), uint8(0))
	f.Add([]byte("{\"a\":1}\r\n\r\n[]\r"), uint8(3), uint8(3))
	f.Add([]byte("\xff\xff\xff\xff\xff\xff\xff\xff"), uint8(2), uint8(1))
	hosts := []string{"lp:1", "lp8:1", "fx:1", "dl:1"}
	f.Fuzz(func(t *testing.T, data []byte, step uint8, which uint8) {
		host := hosts[int(which)%len(hosts)]
		n := int(step%16) + 1
		chunks := split(capture.FromClient, data, n)
		// Mirror half the chunks to the server side to exercise interleaving.
		for i := range chunks {
			if i%2 == 1 {
				chunks[i].from = capture.FromServer
			}
		}
		ex := tcpEx(host, chunks...)
		r := Decode(protos, ex)
		if r == nil {
			t.Fatal("no result")
		}
		var p *Protocol
		for i := range protos {
			if matchHost(protos[i].Match.Host, host) {
				p = &protos[i]
			}
		}
		next := map[string]int64{}
		for _, fr := range r.Frames {
			if fr.Offset < next[fr.From] {
				t.Fatalf("frame at %d overlaps the previous one (next %d)", fr.Offset, next[fr.From])
			}
			if fr.Size != len(fr.Data) {
				t.Fatalf("size %d, data %d", fr.Size, len(fr.Data))
			}
			if fr.Error == "" && fr.Size > p.MaxFrame {
				t.Fatalf("frame of %d bytes over max_frame", fr.Size)
			}
			if fr.Message < 0 || fr.Message >= len(ex.Messages) || ex.Messages[fr.Message].From != fr.From {
				t.Fatalf("frame dated by message %d", fr.Message)
			}
			next[fr.From] = fr.Offset + int64(fr.Size)
			if _, err := json.Marshal(fr); err != nil {
				t.Fatal(err)
			}
		}
	})
}
