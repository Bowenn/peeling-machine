package mcp

import (
	"strings"
	"testing"

	"github.com/bowen/peeling-machine/internal/capture"
)

func TestRedactorMasksValuesKeepsShape(t *testing.T) {
	r := NewRedactor([]string{" x-session ", ""})
	in := capture.Header{
		{"authorization", "Basic dXNlcjpwYXNz"},
		{"Proxy-Authorization", "opaque"},
		{"Cookie", "a=1; b"},
		{"Set-Cookie", "id=2"},
		{"Set-Cookie", "garbage"},
		{"X-Api-Key", "k"},
		{"X-Session", "s"},
		{"Accept", "*/*"},
		{"Cookie", ""},
	}
	out, any := r.Header(in)
	if !any {
		t.Fatal("nothing redacted")
	}
	want := capture.Header{
		{"authorization", "Basic [redacted]"},
		{"Proxy-Authorization", "[redacted]"},
		{"Cookie", "a=[redacted]; [redacted]"},
		{"Set-Cookie", "id=[redacted]"},
		{"Set-Cookie", "[redacted]"},
		{"X-Api-Key", "[redacted]"},
		{"X-Session", "[redacted]"},
		{"Accept", "*/*"},
		{"Cookie", ""},
	}
	for i := range want {
		if out[i] != want[i] {
			t.Errorf("%d: got %q, want %q", i, out[i], want[i])
		}
	}
	if in[0][1] != "Basic dXNlcjpwYXNz" {
		t.Error("input header was modified")
	}

	var none *Redactor
	if got, any := none.Header(in); any || got[0][1] != in[0][1] {
		t.Error("nil redactor must show everything")
	}
	if _, any := r.Header(capture.Header{{"Accept", "x"}}); any {
		t.Error("reported redaction with no sensitive header")
	}
}

func TestMatchHost(t *testing.T) {
	cases := []struct {
		pat, host string
		want      bool
	}{
		{"example.com", "example.com", true},
		{"example.com", "example.com:443", true},
		{"example.com", "api.example.com", false},
		{"*.example.com", "api.example.com", true},
		{"*.example.com", "a.b.example.com", true},
		{"*.example.com", "example.com", false},
		{"*example.com", "example.com", true},
		{"localhost:3000", "localhost:3000", true},
		{"localhost:3000", "localhost:4000", false},
		{"localhost:3000", "localhost", false},
		{"*:8443", "x.test:8443", true},
		{"[::1]:3000", "[::1]:3000", true},
		{"::1", "[::1]:3000", true},
		{"*", "anything.test:1", true},
	}
	for _, c := range cases {
		if got := matchHost([]string{strings.ToLower(c.pat)}, c.host); got != c.want {
			t.Errorf("matchHost(%q, %q) = %v, want %v", c.pat, c.host, got, c.want)
		}
	}
}

func TestRenderBody(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		if got := renderBody(nil, false, nil, "", 100); got != "(empty)\n" {
			t.Errorf("got %q", got)
		}
	})
	t.Run("invalid json stays text", func(t *testing.T) {
		got := renderBody([]byte(`{"a":`), true, nil, "application/json", 100)
		if strings.Contains(got, "pretty") || !strings.Contains(got, `{"a":`) || !strings.Contains(got, "capture is incomplete") {
			t.Errorf("got %q", got)
		}
	})
	t.Run("ndjson not pretty printed", func(t *testing.T) {
		got := renderBody([]byte("{\"a\":1}\n{\"a\":2}\n"), false, nil, "application/x-ndjson", 100)
		if strings.Contains(got, "pretty") || !strings.Contains(got, "{\"a\":1}\n{\"a\":2}") {
			t.Errorf("got %q", got)
		}
	})
	t.Run("cut keeps runes whole", func(t *testing.T) {
		got := renderBody([]byte(strings.Repeat("é", 10)), false, nil, "text/plain", 5)
		if !strings.Contains(got, "éé\n[truncated: showing the first 4 of 20 bytes") {
			t.Errorf("got %q", got)
		}
	})
	t.Run("rune cut by capture is still text", func(t *testing.T) {
		b := []byte("hello é")
		got := renderBody(b[:len(b)-1], true, nil, "", 100)
		if strings.Contains(got, "binary") {
			t.Errorf("got %q", got)
		}
	})
	t.Run("decode failure falls back to raw", func(t *testing.T) {
		dec := &capture.DecodedBody{Encoding: "br", Error: "corrupt input"}
		got := renderBody([]byte("raw"), false, dec, "", 100)
		if !strings.Contains(got, `could not undo Content-Encoding "br" (corrupt input)`) || !strings.Contains(got, "raw") {
			t.Errorf("got %q", got)
		}
	})
	t.Run("partial decode is noted", func(t *testing.T) {
		dec := &capture.DecodedBody{Encoding: "gzip", Body: []byte("part"), Error: "unexpected EOF"}
		got := renderBody([]byte{1, 2}, true, dec, "", 100)
		if !strings.Contains(got, "decoding stopped early (unexpected EOF)") || !strings.Contains(got, "part") {
			t.Errorf("got %q", got)
		}
	})
	t.Run("binary short body has no cut note", func(t *testing.T) {
		got := renderBody([]byte{0, 1, 2}, false, nil, "application/octet-stream", 100)
		if !strings.Contains(got, "binary") || strings.Contains(got, "hex dump of the first") {
			t.Errorf("got %q", got)
		}
	})
}

func TestRenderDetailShowsRewrites(t *testing.T) {
	d := &Detail{}
	d.ID, d.Method, d.Scheme, d.Host, d.Path, d.Status = 1, "GET", "https", "api.example.com", "/x", 503
	d.Rewrites = []capture.RewriteHit{{RuleID: "down", Name: "maintenance", Actions: []string{"return-status", "mock-body"}}}
	out := renderDetail(d, renderOptions{part: "none", redactor: NewRedactor(nil)})
	if !strings.Contains(out, `Changed by rewrite rules: down "maintenance" (return-status, mock-body)`) {
		t.Fatalf("no rewrite line:\n%s", out)
	}
}
