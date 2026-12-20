package decode

import (
	"os"
	"strings"
	"testing"
)

// wrap puts one protocol's JSON into a file.
func wrap(p string) string { return `{"protocols":[` + p + `]}` }

const lpOK = `{"name":"lp","match":{"host":"*:7000"},"framing":{"type":"length-prefixed","size":2},"fields":[{"name":"len","type":"uint16"},{"name":"body","type":"bytes"}]}`

func TestParseFileAccepts(t *testing.T) {
	ps, err := ParseFile([]byte(`{"protocols":[
		{"name":"lp","match":{"host":"Game.Example.com:7000","from":"client"},
		 "framing":{"type":"length-prefixed","offset":1,"size":4,"endian":"little","includes_header":true,"adjust":-2},
		 "endian":"little","max_frame":4096,
		 "fields":[{"name":"op","type":"uint8"},{"name":"len","type":"uint32"},{"name":"id","type":"uint64","endian":"big"},
		           {"name":"n","type":"uint8"},{"name":"tag","type":"string","size_field":"n"},
		           {"name":"blob","type":"bytes","size":3},{"name":"rest","type":"json"}]},
		{"name":"fixed","enabled":false,"match":{"host":"*"},"framing":{"type":"fixed","length":8},
		 "fields":[{"name":"a","type":"uint32"},{"name":"b","type":"bytes","offset":4}]},
		{"name":"lines","match":{"host":"chat.example"},"framing":{"type":"delimiter","delimiter":"\r\n"},
		 "fields":[{"name":"line","type":"json"}]},
		{"name":"hex","match":{"host":"x"},"framing":{"type":"delimiter","delimiter_hex":"00ff"}}
	]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 4 {
		t.Fatalf("got %d protocols", len(ps))
	}
	lp := ps[0]
	if lp.Match.Host != "game.example.com:7000" || !lp.Enabled || lp.Framing.Endian != "little" {
		t.Fatalf("normalization: %+v", lp)
	}
	if lp.Fields[0].Endian != "" || lp.Fields[1].Endian != "little" || lp.Fields[2].Endian != "big" {
		t.Fatalf("field endian defaults: %+v", lp.Fields)
	}
	if ps[1].Enabled || ps[1].MaxFrame != DefaultMaxFrame || ps[1].Endian != BigEndian {
		t.Fatalf("defaults: %+v", ps[1])
	}
	if string(ps[2].Framing.delim) != "\r\n" || string(ps[3].Framing.delim) != "\x00\xff" {
		t.Fatalf("delimiters: %q %q", ps[2].Framing.delim, ps[3].Framing.delim)
	}
	// An empty file and an empty list are fine.
	if ps, err := ParseFile([]byte(`{"protocols":[]}`)); err != nil || len(ps) != 0 {
		t.Fatalf("empty: %v %v", ps, err)
	}
}

// One case per refusal, each naming the bad entry.
func TestParseFileRefuses(t *testing.T) {
	cases := []struct{ name, file, want string }{
		{"not json", `{`, "parse protocols"},
		{"trailing data", `{"protocols":[]} {}`, "trailing data"},
		{"unknown top-level field", `{"protocols":[],"x":1}`, `unknown field "x"`},
		{"unknown protocol field", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"fixed","length":1},"colour":1}`), `unknown field "colour"`},
		{"unknown match field", wrap(`{"name":"a","match":{"host":"*","port":1},"framing":{"type":"fixed","length":1}}`), `unknown field "port"`},
		{"unknown framing field", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"fixed","length":1,"len":2}}`), `unknown field "len"`},
		{"unknown field field", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"fixed","length":1},"fields":[{"name":"x","type":"uint8","signed":true}]}`), `unknown field "signed"`},
		{"missing name", wrap(`{"match":{"host":"*"},"framing":{"type":"fixed","length":1}}`), "protocol 1: name is required"},
		{"long name", wrap(`{"name":"` + strings.Repeat("n", 65) + `","match":{"host":"*"},"framing":{"type":"fixed","length":1}}`), "name longer"},
		{"duplicate name", `{"protocols":[` + lpOK + `,` + lpOK + `]}`, `protocol 2: duplicate name "lp"`},
		{"missing host", wrap(`{"name":"a","match":{},"framing":{"type":"fixed","length":1}}`), `protocol 1 ("a"): match: host is required`},
		{"bad host glob", wrap(`{"name":"a","match":{"host":"[x"},"framing":{"type":"fixed","length":1}}`), "invalid host glob"},
		{"bad from", wrap(`{"name":"a","match":{"host":"*","from":"both"},"framing":{"type":"fixed","length":1}}`), `from must be "client" or "server"`},
		{"bad endian", wrap(`{"name":"a","match":{"host":"*"},"endian":"middle","framing":{"type":"fixed","length":1}}`), `endian must be "big" or "little"`},
		{"negative max_frame", wrap(`{"name":"a","match":{"host":"*"},"max_frame":-1,"framing":{"type":"fixed","length":1}}`), "max_frame must not be negative"},
		{"huge max_frame", wrap(`{"name":"a","match":{"host":"*"},"max_frame":1000000000,"framing":{"type":"fixed","length":1}}`), "max_frame 1000000000 is over the limit"},
		{"missing framing type", wrap(`{"name":"a","match":{"host":"*"},"framing":{}}`), "framing: type is required"},
		{"unknown framing type", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"varint"}}`), `framing: unknown type "varint"`},
		{"foreign framing field", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"fixed","length":4,"offset":0}}`), `framing: "offset" does not apply to fixed framing`},
		{"foreign framing field (delimiter)", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"delimiter","delimiter":"\n","size":2}}`), `"size" does not apply to delimiter framing`},
		{"fixed zero length", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"fixed","length":0}}`), "length must be at least 1"},
		{"fixed over max_frame", wrap(`{"name":"a","match":{"host":"*"},"max_frame":4,"framing":{"type":"fixed","length":5}}`), "length 5 is over max_frame (4)"},
		{"length size missing", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"length-prefixed"}}`), "size is required"},
		{"length size 3", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"length-prefixed","size":3}}`), "size must be 1, 2, 4 or 8, not 3"},
		{"length negative offset", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"length-prefixed","size":2,"offset":-1}}`), "offset must not be negative"},
		{"length field past max_frame", wrap(`{"name":"a","match":{"host":"*"},"max_frame":8,"framing":{"type":"length-prefixed","size":4,"offset":6}}`), "ends past max_frame (8)"},
		{"length adjust", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"length-prefixed","size":4,"adjust":9999999}}`), "adjust must be within"},
		{"length bad endian", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"length-prefixed","size":4,"endian":"BIG"}}`), `endian must be "big" or "little", not "BIG"`},
		{"delimiter missing", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"delimiter"}}`), "delimiter (or delimiter_hex) is required"},
		{"delimiter both", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"delimiter","delimiter":"\n","delimiter_hex":"0a"}}`), "not both"},
		{"delimiter bad hex", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"delimiter","delimiter_hex":"zz"}}`), "delimiter_hex"},
		{"delimiter too long", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"delimiter","delimiter":"` + strings.Repeat("x", 65) + `"}}`), "delimiter longer than 64"},
		{"too many fields", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"fixed","length":1},"fields":[` + strings.TrimSuffix(strings.Repeat(`{"name":"x","type":"uint8","offset":0},`, 65), ",") + `]}`), "too many fields"},
		{"field missing name", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"fixed","length":1},"fields":[{"type":"uint8"}]}`), "field 1: name is required"},
		{"field duplicate name", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"fixed","length":2},"fields":[{"name":"x","type":"uint8"},{"name":"x","type":"uint8"}]}`), `field 2 ("x"): duplicate name "x"`},
		{"field missing type", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"fixed","length":1},"fields":[{"name":"x"}]}`), `field 1 ("x"): type is required`},
		{"field unknown type", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"fixed","length":1},"fields":[{"name":"x","type":"int8"}]}`), `unknown type "int8"`},
		{"field negative offset", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"fixed","length":1},"fields":[{"name":"x","type":"uint8","offset":-1}]}`), "offset must not be negative"},
		{"uint with size", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"fixed","length":4},"fields":[{"name":"x","type":"uint16","size":2}]}`), "uint16 has a fixed size"},
		{"uint with size_field", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"fixed","length":4},"fields":[{"name":"n","type":"uint8"},{"name":"x","type":"uint16","size_field":"n"}]}`), "uint16 has a fixed size"},
		{"uint bad endian", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"fixed","length":4},"fields":[{"name":"x","type":"uint16","endian":"x"}]}`), `endian must be`},
		{"endian on bytes", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"fixed","length":4},"fields":[{"name":"x","type":"bytes","endian":"big"}]}`), "endian does not apply to bytes"},
		{"size and size_field", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"fixed","length":4},"fields":[{"name":"n","type":"uint8"},{"name":"x","type":"bytes","size":1,"size_field":"n"}]}`), "not both"},
		{"size zero", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"fixed","length":4},"fields":[{"name":"x","type":"bytes","size":0}]}`), "size must be at least 1"},
		{"size_field empty", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"fixed","length":4},"fields":[{"name":"x","type":"bytes","size_field":""}]}`), "size_field must name an earlier uint field"},
		{"size_field unknown", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"fixed","length":4},"fields":[{"name":"x","type":"bytes","size_field":"n"}]}`), `size_field "n" is not an earlier field`},
		{"size_field later", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"fixed","length":4},"fields":[{"name":"x","type":"bytes","size_field":"n"},{"name":"n","type":"uint8"}]}`), `size_field "n" is not an earlier field`},
		{"size_field not uint", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"fixed","length":4},"fields":[{"name":"n","type":"bytes","size":1},{"name":"x","type":"bytes","size_field":"n"}]}`), `size_field "n" is a bytes, not a uint field`},
		{"past fixed frame", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"fixed","length":4},"fields":[{"name":"a","type":"uint16"},{"name":"b","type":"uint32"}]}`), `field 2 ("b"): ends at byte 6, past the 4-byte frame`},
		{"offset past fixed frame", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"fixed","length":4},"fields":[{"name":"a","type":"bytes","offset":4}]}`), `starts at byte 4, past the 4-byte frame`},
		{"past max_frame", wrap(`{"name":"a","match":{"host":"*"},"max_frame":16,"framing":{"type":"length-prefixed","size":1},"fields":[{"name":"a","type":"bytes","offset":10,"size":8}]}`), "ends at byte 18, past max_frame (16)"},
		{"after rest field", wrap(`{"name":"a","match":{"host":"*"},"framing":{"type":"length-prefixed","size":1},"fields":[{"name":"len","type":"uint8"},{"name":"body","type":"bytes"},{"name":"crc","type":"uint8"}]}`), `field 3 ("crc"): starts after field "body", which runs to the end of the frame`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ParseFile([]byte(c.file))
			if err == nil {
				t.Fatalf("accepted %s", c.file)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error %q, want it to contain %q", err, c.want)
			}
		})
	}
}

func TestValidateDoesNotModifyInput(t *testing.T) {
	o := 2
	in := []Protocol{{Name: " a ", Match: Match{Host: "X"}, Framing: Framing{Type: FramingFixed, Length: 4},
		Fields: []Field{{Name: "v", Type: TypeUint16, Offset: &o}}}}
	out, err := Validate(in)
	if err != nil {
		t.Fatal(err)
	}
	if in[0].Name != " a " || in[0].Match.Host != "X" || in[0].Fields[0].Endian != "" {
		t.Fatalf("input modified: %+v", in[0])
	}
	*out[0].Fields[0].Offset = 3
	if o != 2 {
		t.Fatal("offset pointer shared with the input")
	}
	if out[0].Name != "a" || out[0].Match.Host != "x" || out[0].Fields[0].Endian != BigEndian {
		t.Fatalf("output not normalized: %+v", out[0])
	}
}

func TestMatchHost(t *testing.T) {
	cases := []struct {
		glob, host string
		want       bool
	}{
		{"*", "a.example:7000", true},
		{"a.example", "a.example:7000", true},
		{"a.example", "A.Example.:7000", true},
		{"a.example:7000", "a.example:7000", true},
		{"a.example:7000", "a.example:7001", false},
		{"*:7000", "10.0.0.1:7000", true},
		{"*:7000", "10.0.0.1:80", false},
		{"*.example", "a.example:1", true},
		{"*.example", "example:1", false},
		{"[::1]:7000", "[::1]:7000", true},
		{"b.example", "a.example:7000", false},
	}
	for _, c := range cases {
		if got := matchHost(c.glob, c.host); got != c.want {
			t.Errorf("matchHost(%q, %q) = %v, want %v", c.glob, c.host, got, c.want)
		}
	}
}

// Every JSON example in docs/protocols.md is a valid protocols file.
func TestDocsExamplesParse(t *testing.T) {
	raw, err := os.ReadFile("../../docs/protocols.md")
	if err != nil {
		t.Fatal(err)
	}
	blocks := strings.Split(string(raw), "```json\n")[1:]
	if len(blocks) < 3 {
		t.Fatalf("found %d json examples", len(blocks))
	}
	for i, b := range blocks {
		b, _, _ = strings.Cut(b, "```")
		if _, err := ParseFile([]byte(b)); err != nil {
			t.Errorf("example %d: %v\n%s", i+1, err, b)
		}
	}
}
