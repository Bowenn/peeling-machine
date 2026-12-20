package har

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bowen/peeling-machine/internal/capture"
)

func gz(t *testing.T, s string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	w.Write([]byte(s))
	w.Close()
	return b.Bytes()
}

var t0 = time.Date(2026, 12, 13, 10, 0, 0, 123_000_000, time.UTC)

func fixtures(t *testing.T) []*capture.Exchange {
	return []*capture.Exchange{
		{
			ID: 1, StartedAt: t0, DurationMS: 12, Scheme: "https", Method: "POST", Host: "api.example.com",
			Path:       "/v1/items?a=1&a=2&q=hello%20world",
			ReqHeaders: capture.Header{{"Content-Type", "application/json"}, {"Cookie", "sid=abc; theme=dark"}},
			ReqBody:    []byte(`{"name":"x \"quoted\"\nline"}`),
			Status:     201, RespHeaders: capture.Header{{"Content-Type", "application/json"}, {"Set-Cookie", "sid=new; Path=/; HttpOnly; Secure"}},
			RespBody: []byte(`{"ok":true}`), State: capture.StateDone, Rev: 4,
			Rewrites: []capture.RewriteHit{{RuleID: "rule-1", Actions: []string{"set-header"}}},
		},
		{
			ID: 2, StartedAt: t0.Add(time.Second), DurationMS: 30, Scheme: "http", Method: "GET", Host: "cdn.example:8080",
			Path:        "/app.js",
			RespHeaders: capture.Header{{"Content-Type", "text/javascript"}, {"Content-Encoding", "gzip"}},
			RespBody:    gz(t, "console.log('hi')"), Status: 200, State: capture.StateDone,
		},
		{
			ID: 3, StartedAt: t0.Add(2 * time.Second), Scheme: "https", Method: "PUT", Host: "upload.example",
			Path:       "/blob",
			ReqHeaders: capture.Header{{"Content-Type", "application/octet-stream"}, {"Content-Length", "5000"}},
			ReqBody:    []byte{0, 1, 2, 0xff, 0xfe}, ReqTruncated: true,
			Status: 200, RespHeaders: capture.Header{{"Content-Type", "image/png"}}, RespBody: []byte{0x89, 'P', 'N', 'G', 0}, RespTruncated: true,
			State: capture.StateDone, ReplayOf: 1,
		},
		{
			ID: 4, StartedAt: t0.Add(3 * time.Second), DurationMS: 5, Scheme: "https", Method: "GET", Host: "down.example",
			Path: "/", Error: "dial tcp: connection refused", State: capture.StateDone,
		},
	}
}

func TestRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	w, err := NewWriter(&buf, Creator{Name: "Peeling Machine", Version: "test"}, "")
	if err != nil {
		t.Fatal(err)
	}
	exs := fixtures(t)
	for _, ex := range exs {
		e := FromExchange(ex)
		if err := w.Write(&e); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := Validate(buf.Bytes()); err != nil {
		t.Fatalf("export is not valid HAR: %v\n%s", err, buf.String())
	}
	var f File
	if err := json.Unmarshal(buf.Bytes(), &f); err != nil {
		t.Fatal(err)
	}
	if f.Log.Version != "1.2" || f.Log.Creator.Name != "Peeling Machine" || len(f.Log.Entries) != len(exs) {
		t.Fatalf("log = %+v", f.Log)
	}

	got := make([]*capture.Exchange, len(f.Log.Entries))
	for i := range f.Log.Entries {
		ex, orig, err := ToExchange(&f.Log.Entries[i])
		if err != nil {
			t.Fatalf("entry %d: %v", i, err)
		}
		if orig != exs[i].ID {
			t.Fatalf("entry %d: orig id %d", i, orig)
		}
		got[i] = ex
	}

	// Request side survives as captured.
	for i, want := range exs {
		g := got[i]
		if g.Method != want.Method || g.Scheme != want.Scheme || g.Host != want.Host || g.Path != want.Path ||
			!g.StartedAt.Equal(want.StartedAt) || g.DurationMS != want.DurationMS ||
			!bytes.Equal(g.ReqBody, want.ReqBody) || g.ReqTruncated != want.ReqTruncated ||
			g.Status != want.Status || g.Error != want.Error || g.RespTruncated != want.RespTruncated ||
			g.ReplayOf != want.ReplayOf || !slices.Equal(g.ReqHeaders, want.ReqHeaders) {
			t.Errorf("entry %d:\n got %+v\nwant %+v", i, g, want)
		}
	}
	if !bytes.Equal(got[0].RespBody, exs[0].RespBody) || !slices.Equal(got[0].RespHeaders, exs[0].RespHeaders) {
		t.Errorf("text response changed: %q %v", got[0].RespBody, got[0].RespHeaders)
	}
	if len(got[0].Rewrites) != 1 || got[0].Rewrites[0].RuleID != "rule-1" {
		t.Errorf("rewrites lost: %+v", got[0].Rewrites)
	}
	// The gzip body comes back decoded, without its Content-Encoding.
	if string(got[1].RespBody) != "console.log('hi')" || got[1].RespHeaders.Get("Content-Encoding") != "" {
		t.Errorf("gzip response: %q %v", got[1].RespBody, got[1].RespHeaders)
	}
	if !bytes.Equal(got[2].RespBody, exs[2].RespBody) {
		t.Errorf("binary response: %v", got[2].RespBody)
	}

	// Entry details a HAR reader looks at.
	e0 := f.Log.Entries[0]
	if e0.StartedDateTime != "2026-12-13T10:00:00.123Z" {
		t.Errorf("startedDateTime = %q", e0.StartedDateTime)
	}
	wantQS := []NameValue{{Name: "a", Value: "1"}, {Name: "a", Value: "2"}, {Name: "q", Value: "hello world"}}
	if !slices.Equal(e0.Request.QueryString, wantQS) {
		t.Errorf("queryString = %+v", e0.Request.QueryString)
	}
	if len(e0.Request.Cookies) != 2 || e0.Request.Cookies[1].Name != "theme" {
		t.Errorf("request cookies = %+v", e0.Request.Cookies)
	}
	if c := e0.Response.Cookies; len(c) != 1 || c[0].Name != "sid" || !c[0].HTTPOnly || !c[0].Secure || c[0].Path != "/" {
		t.Errorf("response cookies = %+v", c)
	}
	if e0.Response.StatusText != "Created" || e0.Request.PostData.MimeType != "application/json" || e0.Request.PostData.Encoding != "" {
		t.Errorf("entry 0: %+v", e0)
	}
	e1 := f.Log.Entries[1]
	if e1.Response.Content.Text != "console.log('hi')" || e1.Response.Content.Size != 17 || e1.Response.BodySize != int64(len(exs[1].RespBody)) {
		t.Errorf("gzip content = %+v bodySize %d", e1.Response.Content, e1.Response.BodySize)
	}
	e2 := f.Log.Entries[2]
	if e2.Request.PostData.Encoding != "base64" || !e2.Request.PostData.Truncated || e2.Request.BodySize != 5000 {
		t.Errorf("binary truncated request = %+v size %d", e2.Request.PostData, e2.Request.BodySize)
	}
	if e2.Response.Content.Encoding != "base64" || !e2.Response.Content.Truncated || e2.Response.BodySize != -1 ||
		!strings.Contains(e2.Response.Content.Comment, "first 5 bytes") {
		t.Errorf("binary truncated response = %+v", e2.Response)
	}
	if e3 := f.Log.Entries[3]; e3.Response.Status != 0 || e3.Response.Error == "" {
		t.Errorf("errored entry = %+v", e3.Response)
	}
}

func TestBrokenGzipKeptEncoded(t *testing.T) {
	ex := &capture.Exchange{
		StartedAt: t0, Scheme: "https", Method: "GET", Host: "h", Path: "/", Status: 200, State: capture.StateDone,
		RespHeaders: capture.Header{{"Content-Encoding", "gzip"}}, RespBody: []byte("not gzip at all"),
	}
	e := FromExchange(ex)
	if !e.Response.Content.ContentEncoded || e.Response.Content.Text != "not gzip at all" {
		t.Fatalf("content = %+v", e.Response.Content)
	}
	back, _, err := ToExchange(&e)
	if err != nil {
		t.Fatal(err)
	}
	if back.RespHeaders.Get("Content-Encoding") != "gzip" || string(back.RespBody) != "not gzip at all" {
		t.Fatalf("back = %+v", back)
	}
}

func TestInFlightExportNoted(t *testing.T) {
	e := FromExchange(&capture.Exchange{StartedAt: t0, Scheme: "http", Method: "GET", Host: "h", Path: "/", State: capture.StatePending})
	if !strings.Contains(e.Comment, "pending") || e.PM.State != capture.StatePending {
		t.Fatalf("entry = %+v", e)
	}
}

// A HAR as browsers write it: HTTP/2 pseudo-headers, form params instead of
// text, base64 content, entries that are not HTTP.
func TestImportBrowserHAR(t *testing.T) {
	const doc = `{"log":{"version":"1.2","creator":{"name":"WebInspector","version":"537.36"},"pages":[],"entries":[
	{"startedDateTime":"2026-12-13T09:00:00.5+01:00","time":12.6,
	 "request":{"method":"post","url":"https://shop.example/login?next=%2F","httpVersion":"http/2.0",
	   "headers":[{"name":":authority","value":"shop.example"},{"name":"content-type","value":"application/x-www-form-urlencoded"},{"name":"bad header","value":"x"},{"name":"X-Evil","value":"a\r\nInjected: 1"}],
	   "queryString":[],"cookies":[],"headersSize":-1,"bodySize":20,
	   "postData":{"mimeType":"application/x-www-form-urlencoded","params":[{"name":"user","value":"a b"},{"name":"pw","value":"x&y"}]}},
	 "response":{"status":302,"statusText":"","httpVersion":"http/2.0","headers":[{"name":"content-encoding","value":"br"},{"name":"location","value":"/"}],"cookies":[],
	   "content":{"size":3,"mimeType":"text/plain","text":"aGk=","encoding":"base64"},"redirectURL":"/","headersSize":-1,"bodySize":3},
	 "cache":{},"timings":{"send":1,"wait":10,"receive":1.6}},
	{"startedDateTime":"2026-12-13T09:00:01Z","time":0,"request":{"method":"GET","url":"data:image/png;base64,AAAA","httpVersion":"","headers":[],"queryString":[],"cookies":[],"headersSize":-1,"bodySize":0},
	 "response":{"status":200,"statusText":"","httpVersion":"","headers":[],"cookies":[],"content":{"size":0,"mimeType":""},"redirectURL":"","headersSize":-1,"bodySize":0},"cache":{},"timings":{"send":0,"wait":0,"receive":0}},
	{"startedDateTime":"2026-12-13T09:00:02Z","time":0,"request":{"method":"GET","url":"wss://chat.example/socket","httpVersion":"","headers":[],"queryString":[],"cookies":[],"headersSize":-1,"bodySize":0},
	 "response":{"status":101,"statusText":"","httpVersion":"","headers":[],"cookies":[],"content":{"size":0,"mimeType":""},"redirectURL":"","headersSize":-1,"bodySize":0},"cache":{},"timings":{"send":0,"wait":0,"receive":0}}
	]}}`
	if err := Validate([]byte(doc)); err != nil {
		t.Fatalf("fixture should be valid: %v", err)
	}
	var f File
	if err := json.Unmarshal([]byte(doc), &f); err != nil {
		t.Fatal(err)
	}
	ex, orig, err := ToExchange(&f.Log.Entries[0])
	if err != nil {
		t.Fatal(err)
	}
	if orig != 0 || ex.Method != "POST" || ex.Host != "shop.example" || ex.Path != "/login?next=%2F" || ex.DurationMS != 13 {
		t.Fatalf("exchange = %+v", ex)
	}
	if !ex.StartedAt.Equal(time.Date(2026, 12, 13, 8, 0, 0, 500_000_000, time.UTC)) {
		t.Errorf("started = %v", ex.StartedAt)
	}
	if len(ex.ReqHeaders) != 1 || ex.ReqHeaders[0][0] != "content-type" {
		t.Errorf("request headers (pseudo, invalid name, CRLF value must go) = %v", ex.ReqHeaders)
	}
	if string(ex.ReqBody) != "pw=x%26y&user=a+b" {
		t.Errorf("params body = %q", ex.ReqBody)
	}
	if string(ex.RespBody) != "hi" || ex.RespHeaders.Get("content-encoding") != "" || ex.RespHeaders.Get("location") != "/" {
		t.Errorf("response = %q %v", ex.RespBody, ex.RespHeaders)
	}
	for _, i := range []int{1, 2} {
		if _, _, err := ToExchange(&f.Log.Entries[i]); !errors.Is(err, ErrSkip) {
			t.Errorf("entry %d: err = %v, want ErrSkip", i, err)
		}
	}
}

func TestValidateRejects(t *testing.T) {
	ok := func() map[string]any {
		var m map[string]any
		var buf bytes.Buffer
		w, _ := NewWriter(&buf, Creator{Name: "x", Version: "1"}, "")
		e := FromExchange(fixtures(t)[0])
		w.Write(&e)
		w.Close()
		json.Unmarshal(buf.Bytes(), &m)
		return m
	}
	entry := func(m map[string]any) map[string]any {
		return m["log"].(map[string]any)["entries"].([]any)[0].(map[string]any)
	}
	cases := map[string]func(m map[string]any){
		"no log":            func(m map[string]any) { delete(m, "log") },
		"no creator":        func(m map[string]any) { delete(m["log"].(map[string]any), "creator") },
		"entries not array": func(m map[string]any) { m["log"].(map[string]any)["entries"] = map[string]any{} },
		"bad date":          func(m map[string]any) { entry(m)["startedDateTime"] = "yesterday" },
		"no timings":        func(m map[string]any) { delete(entry(m), "timings") },
		"status string":     func(m map[string]any) { entry(m)["response"].(map[string]any)["status"] = "200" },
		"header no value": func(m map[string]any) {
			entry(m)["request"].(map[string]any)["headers"] = []any{map[string]any{"name": "a"}}
		},
		"no content": func(m map[string]any) { delete(entry(m)["response"].(map[string]any), "content") },
	}
	for name, mutate := range cases {
		m := ok()
		mutate(m)
		b, _ := json.Marshal(m)
		if err := Validate(b); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	b, _ := json.Marshal(ok())
	if err := Validate(b); err != nil {
		t.Fatalf("unmodified: %v", err)
	}
}

// A text frame cut by the capture cap in the middle of a UTF-8 sequence
// stays a text frame through export and import.
func TestCutTextFrameRoundTrip(t *testing.T) {
	ex := &capture.Exchange{
		ID: 7, Kind: capture.KindWS, StartedAt: t0, Scheme: "https", Method: "GET", Host: "ws.example", Path: "/s",
		Status: 101, State: capture.StateDone,
		Messages: []capture.Message{
			{From: capture.FromServer, Type: "text", Data: []byte("h\xc3"), Size: 6, Truncated: true}, // "héllo" cut
			{From: capture.FromClient, Type: "binary", Data: []byte{0xff, 0, 0xc3}, Size: 3},
			{From: capture.FromClient, Type: "text", Data: []byte("héllo"), Size: 6},
		},
	}
	e := FromExchange(ex)
	back, _, err := ToExchange(&e)
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Messages) != 3 {
		t.Fatalf("messages: %+v", back.Messages)
	}
	if m := back.Messages[0]; string(m.Data) != "h" || m.Type != "text" || !m.Truncated || m.Size != 6 {
		t.Errorf("cut text frame came back as %+v (exported %+v)", m, (*e.WebSocketMessages)[0])
	}
	if m := back.Messages[1]; !bytes.Equal(m.Data, []byte{0xff, 0, 0xc3}) || m.Type != "binary" {
		t.Errorf("binary frame: %+v", m)
	}
	if m := back.Messages[2]; string(m.Data) != "héllo" || m.Truncated {
		t.Errorf("text frame: %+v", m)
	}
}

// Content-Encoding given on several header lines is undone as a whole, as
// the detail endpoint's ?decode=1 does.
func TestExportJoinsContentEncodingLines(t *testing.T) {
	ex := &capture.Exchange{
		ID: 8, StartedAt: t0, Scheme: "https", Method: "GET", Host: "a.example", Path: "/", Status: 200, State: capture.StateDone,
		RespHeaders: capture.Header{{"Content-Type", "text/plain"}, {"Content-Encoding", "gzip"}, {"Content-Encoding", "gzip"}},
		RespBody:    gz(t, string(gz(t, "hello"))),
	}
	c := FromExchange(ex).Response.Content
	if c.Text != "hello" || c.Encoding != "" || c.ContentEncoded {
		t.Fatalf("content: %+v", c)
	}
}

// Dates outside what Unix nanoseconds hold (years 1678 to 2262) would give
// the SQLite store garbage start times: such entries are skipped as bad
// dates.
func TestImportOutOfRangeDateSkipped(t *testing.T) {
	for date, ok := range map[string]bool{
		"0001-01-01T00:00:00Z":     false,
		"1600-01-01T00:00:00Z":     false,
		"9999-12-31T23:59:59Z":     false,
		"1700-01-01T00:00:00Z":     true,
		"2026-01-01T00:00:00.123Z": true,
	} {
		e := FromExchange(fixtures(t)[0])
		e.StartedDateTime = date
		ex, _, err := ToExchange(&e)
		if ok != (err == nil) {
			t.Errorf("%s: %v", date, err)
			continue
		}
		if !ok && !errors.Is(err, ErrSkip) {
			t.Errorf("%s: not a skip: %v", date, err)
		}
		if ok && time.Unix(0, ex.StartedAt.UnixNano()).UTC() != ex.StartedAt {
			t.Errorf("%s: started_at %v does not survive UnixNano", date, ex.StartedAt)
		}
	}
}
