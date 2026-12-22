package rewrite

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func mustParse(t *testing.T, raw string) []Rule {
	t.Helper()
	rules, err := ParseFile([]byte(raw))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return rules
}

func newReq(t *testing.T, method, rawURL string, hdr ...string) *http.Request {
	t.Helper()
	req, err := http.NewRequest(method, rawURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Add(hdr[i], hdr[i+1])
	}
	return req
}

func TestParseDefaults(t *testing.T) {
	rules := mustParse(t, `{"rules":[
		{"match":{"method":"get","host":" API.Example.com "},"actions":[{"type":"set-header","name":"X-A","value":"1"}]},
		{"id":"rule-1","enabled":false,"match":{},"actions":[{"type":"bandwidth","kbps":64},{"type":"delay","ms":5}]},
		{"match":{},"actions":[{"type":"remove-header","phase":"response","name":"Server"}]}
	]}`)
	if rules[0].ID != "rule-2" || rules[1].ID != "rule-1" || rules[2].ID != "rule-3" {
		t.Fatalf("ids = %q %q %q (assigned ids must skip explicit ones)", rules[0].ID, rules[1].ID, rules[2].ID)
	}
	if !rules[0].Enabled || rules[1].Enabled {
		t.Fatalf("enabled defaults wrong: %v %v", rules[0].Enabled, rules[1].Enabled)
	}
	if rules[0].Match.Method != "GET" || rules[0].Match.Host != "api.example.com" {
		t.Fatalf("match not normalized: %+v", rules[0].Match)
	}
	if rules[0].Actions[0].Phase != PhaseRequest || rules[1].Actions[0].Phase != PhaseResponse || rules[1].Actions[1].Phase != PhaseRequest {
		t.Fatalf("phase defaults wrong: %+v %+v", rules[0].Actions, rules[1].Actions)
	}
}

func TestParseErrors(t *testing.T) {
	cases := map[string]string{
		"unknown top field":        `{"rule":[]}`,
		"unknown rule field":       `{"rules":[{"match":{},"actions":[{"type":"delay","ms":1}],"bogus":1}]}`,
		"unknown action field":     `{"rules":[{"match":{},"actions":[{"type":"delay","ms":1,"x":1}]}]}`,
		"no actions":               `{"rules":[{"match":{}}]}`,
		"unknown type":             `{"rules":[{"actions":[{"type":"explode"}]}]}`,
		"missing type":             `{"rules":[{"actions":[{"ms":1}]}]}`,
		"foreign field":            `{"rules":[{"actions":[{"type":"delay","ms":1,"status":500}]}]}`,
		"bad host glob":            `{"rules":[{"match":{"host":"["},"actions":[{"type":"delay","ms":1}]}]}`,
		"bad path glob":            `{"rules":[{"match":{"path":"[a-"},"actions":[{"type":"delay","ms":1}]}]}`,
		"bad method":               `{"rules":[{"match":{"method":"G T"},"actions":[{"type":"delay","ms":1}]}]}`,
		"bad header match":         `{"rules":[{"match":{"headers":[{"name":"a b"}]},"actions":[{"type":"delay","ms":1}]}]}`,
		"hop-by-hop header":        `{"rules":[{"actions":[{"type":"set-header","name":"Connection","value":"x"}]}]}`,
		"content-length":           `{"rules":[{"actions":[{"type":"remove-header","phase":"response","name":"Content-Length"}]}]}`,
		"remove request host":      `{"rules":[{"actions":[{"type":"remove-header","name":"Host"}]}]}`,
		"header injection":         `{"rules":[{"actions":[{"type":"set-header","name":"X","value":"a\r\nB: c"}]}]}`,
		"bad phase":                `{"rules":[{"actions":[{"type":"delay","ms":1,"phase":"later"}]}]}`,
		"rewrite-url on response":  `{"rules":[{"actions":[{"type":"rewrite-url","url":"http://x","phase":"response"}]}]}`,
		"rewrite-url relative":     `{"rules":[{"actions":[{"type":"rewrite-url","url":"/x"}]}]}`,
		"rewrite-url ftp":          `{"rules":[{"actions":[{"type":"rewrite-url","url":"ftp://x"}]}]}`,
		"rewrite-url creds":        `{"rules":[{"actions":[{"type":"rewrite-url","url":"http://u:p@x"}]}]}`,
		"rewrite-url both":         `{"rules":[{"actions":[{"type":"rewrite-url","url":"http://x","from":"a","to":"b"}]}]}`,
		"rewrite-url bad regexp":   `{"rules":[{"actions":[{"type":"rewrite-url","from":"(","to":"b"}]}]}`,
		"rewrite-url from only":    `{"rules":[{"actions":[{"type":"rewrite-url","from":"a"}]}]}`,
		"delay zero":               `{"rules":[{"actions":[{"type":"delay"}]}]}`,
		"delay too long":           `{"rules":[{"actions":[{"type":"delay","ms":300001}]}]}`,
		"bandwidth zero":           `{"rules":[{"actions":[{"type":"bandwidth"}]}]}`,
		"status 101":               `{"rules":[{"actions":[{"type":"return-status","status":101}]}]}`,
		"status 600":               `{"rules":[{"actions":[{"type":"return-status","status":600}]}]}`,
		"mock on response":         `{"rules":[{"actions":[{"type":"mock-body","body":"x","phase":"response"}]}]}`,
		"duplicate id":             `{"rules":[{"id":"a","actions":[{"type":"delay","ms":1}]},{"id":"a","actions":[{"type":"delay","ms":1}]}]}`,
		"bad id":                   `{"rules":[{"id":"a b","actions":[{"type":"delay","ms":1}]}]}`,
		"trailing data":            `{"rules":[]} {}`,
		"trailing brace":           `{"rules":[]}}`,
		"not json":                 `rules: []`,
		"enabled not bool":         `{"rules":[{"enabled":"yes","actions":[{"type":"delay","ms":1}]}]}`,
		"content type injection":   `{"rules":[{"actions":[{"type":"mock-body","body":"x","content_type":"a\nb"}]}]}`,
		"set-header without name":  `{"rules":[{"actions":[{"type":"set-header","value":"x"}]}]}`,
		"remove-header with value": `{"rules":[{"actions":[{"type":"remove-header","name":"X","value":"x"}]}]}`,
	}
	for name, raw := range cases {
		if _, err := ParseFile([]byte(raw)); err == nil {
			t.Errorf("%s: parsed without error", name)
		}
	}
}

func TestValidateDoesNotModifyInput(t *testing.T) {
	in := []Rule{{Match: Match{Host: " A.COM "}, Actions: []Action{{Type: "delay", MS: 1}}}}
	if _, err := Validate(in); err != nil {
		t.Fatal(err)
	}
	if in[0].Match.Host != " A.COM " || in[0].Actions[0].Phase != "" || in[0].ID != "" {
		t.Fatalf("input modified: %+v", in[0])
	}
}

func TestMatching(t *testing.T) {
	rules := mustParse(t, `{"rules":[
		{"id":"method","match":{"method":"POST"},"actions":[{"type":"delay","ms":1}]},
		{"id":"host","match":{"host":"*.example.com"},"actions":[{"type":"delay","ms":1}]},
		{"id":"path","match":{"path":"/api/*"},"actions":[{"type":"delay","ms":1}]},
		{"id":"hdr","match":{"headers":[{"name":"accept","value":"*JSON*"}]},"actions":[{"type":"delay","ms":1}]},
		{"id":"hdr-present","match":{"headers":[{"name":"X-Debug"}]},"actions":[{"type":"delay","ms":1}]},
		{"id":"all","match":{"method":"GET","host":"api.example.com","path":"/api/users/*"},"actions":[{"type":"delay","ms":1}]},
		{"id":"off","enabled":false,"match":{},"actions":[{"type":"delay","ms":1}]}
	]}`)
	cases := []struct {
		req  *http.Request
		want []string
	}{
		{newReq(t, "GET", "http://example.com/"), nil},
		{newReq(t, "post", "http://example.com/"), []string{"method"}},
		{newReq(t, "GET", "https://API.example.com:443/x"), []string{"host"}},
		{newReq(t, "GET", "http://example.com/api/a/b?q=/x"), []string{"path"}},
		{newReq(t, "GET", "http://example.com/apix"), nil},
		{newReq(t, "GET", "http://example.com/", "Accept", "text/html", "Accept", "application/json"), []string{"hdr"}},
		{newReq(t, "GET", "http://example.com/", "x-debug", ""), []string{"hdr-present"}},
		{newReq(t, "GET", "http://api.example.com/api/users/7"), []string{"host", "path", "all"}},
	}
	m := NewManager()
	if _, _, err := m.Put(rules, 0); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		got := m.Match(c.req).Rules()
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s %s %v: matched %v, want %v", c.req.Method, c.req.URL, c.req.Header, got, c.want)
		}
	}
	var nilM *Manager
	if nilM.Match(newReq(t, "GET", "http://x/")) != nil {
		t.Fatal("nil manager matched")
	}
}

func planFor(t *testing.T, raw string, req *http.Request) *Plan {
	t.Helper()
	m := NewManager()
	if _, _, err := m.Put(mustParse(t, raw), 0); err != nil {
		t.Fatal(err)
	}
	return m.Match(req)
}

func TestApplyRequestHeadersAndHits(t *testing.T) {
	req := newReq(t, "GET", "http://example.com/x", "X-Old", "1", "Cookie", "a=b")
	p := planFor(t, `{"rules":[
		{"id":"a","name":"inject","actions":[
			{"type":"set-header","name":"X-Debug","value":"on"},
			{"type":"remove-header","name":"X-Old"},
			{"type":"remove-header","name":"X-Absent"},
			{"type":"set-header","name":"Host","value":"virtual.test"},
			{"type":"set-header","phase":"response","name":"X-Resp","value":"r"}]},
		{"id":"b","actions":[{"type":"set-header","name":"x-debug","value":"twice"}]}
	]}`, req)
	fx := p.ApplyRequest(req)
	if !fx.Changed || fx.Local != nil || fx.Delay != 0 {
		t.Fatalf("effects: %+v", fx)
	}
	if req.Header.Get("X-Debug") != "twice" || req.Header.Get("X-Old") != "" || req.Header.Get("Cookie") != "a=b" {
		t.Fatalf("headers: %v", req.Header)
	}
	if req.Host != "virtual.test" || req.URL.Host != "example.com" {
		t.Fatalf("Host override: host=%q url=%q", req.Host, req.URL.Host)
	}
	want := []Hit{
		{RuleID: "a", Name: "inject", Actions: []string{"set-header", "remove-header"}},
		{RuleID: "b", Actions: []string{"set-header"}},
	}
	if got := p.Hits(); !reflect.DeepEqual(got, want) {
		t.Fatalf("hits = %+v, want %+v", got, want)
	}
	if !p.TakeChanged() || p.TakeChanged() {
		t.Fatal("TakeChanged should report once")
	}

	// Hits list action types per rule: the response-phase set-header of
	// rule a is already listed.
	h := http.Header{"Server": {"x"}}
	rfx := p.ApplyResponse(h, true)
	if !rfx.Changed || h.Get("X-Resp") != "r" || h.Get("Server") != "x" {
		t.Fatalf("response: %+v %v", rfx, h)
	}
	if p.TakeChanged() {
		t.Fatal("no new action type, yet reported as changed")
	}
}

func TestApplyRewriteURL(t *testing.T) {
	cases := []struct {
		name, url, action, want, wantHost string
	}{
		{"host only keeps path and query", "https://api.example.com:443/v1/users?id=7",
			`{"type":"rewrite-url","url":"http://127.0.0.1:3000"}`, "http://127.0.0.1:3000/v1/users?id=7", "127.0.0.1:3000"},
		{"path replaces, query kept", "http://a.test/old?q=1",
			`{"type":"rewrite-url","url":"http://b.test/new"}`, "http://b.test/new?q=1", "b.test"},
		{"query replaces", "http://a.test/p?q=1",
			`{"type":"rewrite-url","url":"http://a.test?z=2"}`, "http://a.test/p?z=2", "a.test"},
		{"regexp sees no default port", "https://api.example.com:443/v1/users",
			`{"type":"rewrite-url","from":"^https://api\\.example\\.com/v1/(.*)$","to":"http://localhost:3000/v2/$1"}`,
			"http://localhost:3000/v2/users", "localhost:3000"},
	}
	for _, c := range cases {
		req := newReq(t, "GET", c.url)
		p := planFor(t, `{"rules":[{"actions":[`+c.action+`]}]}`, req)
		fx := p.ApplyRequest(req)
		if !fx.Changed || req.URL.String() != c.want || req.Host != c.wantHost {
			t.Errorf("%s: url=%s host=%s changed=%v, want %s %s", c.name, req.URL, req.Host, fx.Changed, c.want, c.wantHost)
		}
	}

	// A regexp that doesn't match, or produces garbage, changes nothing.
	for _, action := range []string{
		`{"type":"rewrite-url","from":"^nomatch","to":"http://x"}`,
		`{"type":"rewrite-url","from":"^https?://","to":"ftp://"}`,
	} {
		req := newReq(t, "GET", "http://a.test/p")
		p := planFor(t, `{"rules":[{"actions":[`+action+`]}]}`, req)
		if fx := p.ApplyRequest(req); fx.Changed || req.URL.String() != "http://a.test/p" || p.Hits() != nil {
			t.Errorf("%s: changed the URL to %s", action, req.URL)
		}
	}
}

func TestApplyTimingAndLocalAnswers(t *testing.T) {
	req := newReq(t, "POST", "http://a.test/p")
	req.Body = io.NopCloser(strings.NewReader("up"))
	p := planFor(t, `{"rules":[
		{"id":"slow","actions":[{"type":"delay","ms":100},{"type":"bandwidth","kbps":64},{"type":"bandwidth","kbps":8,"phase":"request"}]},
		{"id":"slower","actions":[{"type":"delay","ms":50},{"type":"bandwidth","kbps":16},{"type":"delay","phase":"response","ms":30}]},
		{"id":"mock","actions":[{"type":"return-status","status":503},{"type":"mock-body","body":"{\"down\":true}","content_type":"application/json"}]},
		{"id":"mock2","actions":[{"type":"return-status","status":418},{"type":"mock-body","body":"ignored"}]}
	]}`, req)
	fx := p.ApplyRequest(req)
	if fx.Delay != 150*time.Millisecond {
		t.Fatalf("delay = %v, want 150ms (delays add up)", fx.Delay)
	}
	if fx.Local == nil || fx.Local.Status != 503 || string(fx.Local.Body) != `{"down":true}` || fx.Local.ContentType != "application/json" {
		t.Fatalf("local answer = %+v (first status and first body win)", fx.Local)
	}
	if fx.UploadBPS != 0 {
		t.Fatalf("upload throttle on a local answer: %d", fx.UploadBPS)
	}
	rfx := p.ApplyResponse(http.Header{}, true)
	if rfx.DownloadBPS != 2000 || rfx.Delay != 30*time.Millisecond {
		t.Fatalf("response effects = %+v, want 2000 B/s (lowest wins) and 30ms", rfx)
	}
	hits := p.Hits()
	if len(hits) != 3 || hits[2].RuleID != "mock" {
		t.Fatalf("hits = %+v (mock2 took no effect)", hits)
	}

	// Upload throttle without a local answer; return-status alone is a 200-less empty answer.
	req = newReq(t, "PUT", "http://a.test/p")
	p = planFor(t, `{"rules":[{"actions":[{"type":"bandwidth","kbps":8,"phase":"request"}]}]}`, req)
	if fx := p.ApplyRequest(req); fx.UploadBPS != 0 || p.Hits() != nil {
		t.Fatalf("upload throttle without a body: %+v %+v", fx, p.Hits())
	}
	req = newReq(t, "PUT", "http://a.test/p")
	req.Body = io.NopCloser(strings.NewReader("up"))
	p = planFor(t, `{"rules":[{"actions":[{"type":"bandwidth","kbps":8,"phase":"request"}]}]}`, req)
	if fx := p.ApplyRequest(req); fx.UploadBPS != 1000 || fx.Local != nil {
		t.Fatalf("upload: %+v", fx)
	}
	req = newReq(t, "GET", "http://a.test/p")
	p = planFor(t, `{"rules":[{"actions":[{"type":"return-status","status":204}]}]}`, req)
	if fx := p.ApplyRequest(req); fx.Local == nil || fx.Local.Status != 204 || len(fx.Local.Body) != 0 || fx.Local.ContentType != "" {
		t.Fatalf("status only: %+v", fx.Local)
	}
	req = newReq(t, "GET", "http://a.test/p")
	p = planFor(t, `{"rules":[{"actions":[{"type":"mock-body","body":"hi"}]}]}`, req)
	if fx := p.ApplyRequest(req); fx.Local == nil || fx.Local.Status != 200 || fx.Local.ContentType != "text/plain; charset=utf-8" {
		t.Fatalf("body only: %+v", fx.Local)
	}
}

// slowSource hands out data in small reads with no delay of its own.
type slowSource struct{ r io.Reader }

func (s *slowSource) Read(p []byte) (int, error) { return s.r.Read(p) }
func (s *slowSource) Close() error               { return nil }

func TestThrottleRate(t *testing.T) {
	const bps = 20000
	data := bytes.Repeat([]byte("x"), 20000)
	start := time.Now()
	got, err := io.ReadAll(Throttle(&slowSource{bytes.NewReader(data)}, bps))
	elapsed := time.Since(start)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("read %d bytes, err %v", len(got), err)
	}
	// The first burst (bps/20 = 1000 bytes) is free: expect ~0.95 s.
	if elapsed < 800*time.Millisecond || elapsed > 1500*time.Millisecond {
		t.Fatalf("20000 bytes at %d B/s took %v, want ~950ms", bps, elapsed)
	}
}

func TestThrottleIdleBurstAndErrors(t *testing.T) {
	pr, pw := io.Pipe()
	r := Throttle(pr, 1000) // 1000 B/s, burst 64
	go func() {
		_, _ = pw.Write([]byte("first"))
		time.Sleep(200 * time.Millisecond)
		_, _ = pw.Write([]byte("second"))
		pw.CloseWithError(errors.New("upstream broke"))
	}()
	buf := make([]byte, 32)
	start := time.Now()
	n, err := r.Read(buf)
	if err != nil || string(buf[:n]) != "first" || time.Since(start) > 50*time.Millisecond {
		t.Fatalf("first read %q %v after %v", buf[:n], err, time.Since(start))
	}
	// After the idle spell the bucket is full again: no wait for "second".
	n, err = r.Read(buf)
	if err != nil || string(buf[:n]) != "second" || time.Since(start) > 300*time.Millisecond {
		t.Fatalf("second read %q %v after %v", buf[:n], err, time.Since(start))
	}
	if _, err := r.Read(buf); err == nil || err.Error() != "upstream broke" {
		t.Fatalf("upstream error not passed through: %v", err)
	}
	if Throttle(pr, 0) != io.ReadCloser(pr) {
		t.Fatal("bps 0 should not wrap")
	}
}

func TestManagerPutAndConflict(t *testing.T) {
	m := NewManager()
	rules, v1 := m.Rules()
	if len(rules) != 0 || v1 == 0 {
		t.Fatalf("fresh: %v %d", rules, v1)
	}
	out, v2, err := m.Put([]Rule{{Actions: []Action{{Type: "delay", MS: 5}}}}, v1)
	if err != nil || v2 <= v1 || out[0].ID != "rule-1" || !reflect.DeepEqual(out[0].Actions[0].Phase, PhaseRequest) {
		t.Fatalf("put: %+v %d %v", out, v2, err)
	}
	if _, _, err := m.Put(nil, v1); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale version: %v, want ErrConflict", err)
	}
	var ve *ValidationError
	if _, _, err := m.Put([]Rule{{}}, 0); !errors.As(err, &ve) {
		t.Fatalf("invalid rules: %v, want ValidationError", err)
	}
	if got, v := m.Rules(); len(got) != 1 || v != v2 {
		t.Fatalf("failed puts changed state: %v %d", got, v)
	}
	// Rules returns copies.
	got, _ := m.Rules()
	got[0].Actions[0].MS = 999
	if again, _ := m.Rules(); again[0].Actions[0].MS != 5 {
		t.Fatal("Rules leaked the live slice")
	}
}

func TestManagerFileHotReloadAndWriteBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rewrites.json")
	var logs strings.Builder
	log := slog.New(slog.NewTextHandler(&lockedWriter{w: &logs}, nil))

	// Missing file: no rules; the first Put creates it.
	m, err := FromFile(path, time.Hour, log)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	if r, _ := m.Rules(); len(r) != 0 || m.Path() != path {
		t.Fatalf("missing file: %v %q", r, m.Path())
	}
	if _, _, err := m.Put([]Rule{{Name: "n", Enabled: true, Actions: []Action{{Type: "set-header", Name: "X-A", Value: "1"}}}}, 0); err != nil {
		t.Fatal(err)
	}
	disk := mustParse(t, readFile(t, path))
	if len(disk) != 1 || disk[0].ID != "rule-1" || disk[0].Name != "n" || !disk[0].Enabled {
		t.Fatalf("written file: %+v", disk)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatalf("new file mode %v, want 0600", info.Mode().Perm())
	}
	// Our own write is not reloaded by the next poll.
	_, v := m.Rules()
	m.fw.Check()
	if _, v2 := m.Rules(); v2 != v {
		t.Fatal("poll reloaded our own write")
	}

	// An external edit is picked up.
	writeBumped(t, path, `{"rules":[{"id":"ext","actions":[{"type":"delay","ms":7}]}]}`, 2*time.Second)
	m.fw.Check()
	if r, _ := m.Rules(); len(r) != 1 || r[0].ID != "ext" {
		t.Fatalf("external edit not loaded: %+v", r)
	}
	// A broken edit keeps the previous rules and warns once.
	writeBumped(t, path, `{"rules":[{"actions":[]}]}`, 4*time.Second)
	m.fw.Check()
	m.fw.Check()
	if r, _ := m.Rules(); len(r) != 1 || r[0].ID != "ext" {
		t.Fatalf("broken edit replaced rules: %+v", r)
	}
	if n := strings.Count(logs.String(), "rewrites reload failed"); n != 1 {
		t.Fatalf("warnings = %d, want 1:\n%s", n, logs.String())
	}

	// A broken file at startup is an error.
	if _, err := FromFile(path, time.Hour, log); err == nil {
		t.Fatal("broken file loaded at startup")
	}
}

func TestManagerPollLoop(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rewrites.json")
	writeBumped(t, path, `{"rules":[]}`, 0)
	m, err := FromFile(path, 20*time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	writeBumped(t, path, `{"rules":[{"id":"late","actions":[{"type":"delay","ms":1}]}]}`, 2*time.Second)
	deadline := time.Now().Add(2 * time.Second)
	for {
		if m.Match(newReq(t, "GET", "http://x/")) != nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("poll loop did not pick up the edit")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func writeBumped(t *testing.T, p, content string, bump time.Duration) {
	t.Helper()
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := time.Now().Add(bump)
	if err := os.Chtimes(p, ts, ts); err != nil {
		t.Fatal(err)
	}
}

type lockedWriter struct {
	mu sync.Mutex
	w  *strings.Builder
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func TestReviewFixes(t *testing.T) {
	// A headers match on Host sees the Host header (Go keeps it out of Header).
	req := newReq(t, "GET", "http://a.test/x")
	req.Host = "virtual.test"
	if planFor(t, `{"rules":[{"match":{"headers":[{"name":"host","value":"virtual.*"}]},"actions":[{"type":"delay","ms":1}]}]}`, req) == nil {
		t.Fatal("Host header match did not match")
	}

	// The total delay of a phase is capped, however many rules add to it.
	var many []string
	for range 3 {
		many = append(many, `{"actions":[{"type":"delay","ms":300000},{"type":"delay","phase":"response","ms":300000}]}`)
	}
	req = newReq(t, "GET", "http://a.test/x")
	p := planFor(t, `{"rules":[`+strings.Join(many, ",")+`]}`, req)
	if fx := p.ApplyRequest(req); fx.Delay != 5*time.Minute {
		t.Fatalf("request delay %v, want capped at 5m", fx.Delay)
	}
	if fx := p.ApplyResponse(http.Header{}, true); fx.Delay != 5*time.Minute {
		t.Fatalf("response delay %v, want capped at 5m", fx.Delay)
	}

	// A download throttle on a body-less response, and an upload throttle on
	// a locally answered request, take no effect and are not hits.
	req = newReq(t, "POST", "http://a.test/x")
	req.Body = io.NopCloser(strings.NewReader("data"))
	p = planFor(t, `{"rules":[{"id":"t","actions":[{"type":"bandwidth","kbps":8},{"type":"bandwidth","phase":"request","kbps":8}]},
		{"id":"m","actions":[{"type":"return-status","status":204}]}]}`, req)
	if fx := p.ApplyRequest(req); fx.UploadBPS != 0 {
		t.Fatalf("upload throttle on a local answer: %+v", fx)
	}
	if fx := p.ApplyResponse(http.Header{}, false); fx.DownloadBPS != 0 {
		t.Fatalf("download throttle without a body: %+v", fx)
	}
	if h := p.Hits(); len(h) != 1 || h[0].RuleID != "m" {
		t.Fatalf("hits = %+v, want only the local answer", h)
	}
}

func TestManagerPutCreatesDirAndSeesPendingEdit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "dir", "rewrites.json")
	m, err := FromFile(path, time.Hour, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	_, v, err := m.Put([]Rule{{Enabled: true, Actions: []Action{{Type: "delay", MS: 1}}}}, 0)
	if err != nil {
		t.Fatalf("first save into a missing directory: %v", err)
	}
	// An edit of the file the poll hasn't picked up yet still makes a PUT
	// based on the older version a conflict, instead of being overwritten.
	writeBumped(t, path, `{"rules":[{"id":"ext","actions":[{"type":"delay","ms":2}]}]}`, 2*time.Second)
	if _, _, err := m.Put(nil, v); !errors.Is(err, ErrConflict) {
		t.Fatalf("PUT over a pending file edit: %v, want ErrConflict", err)
	}
	if r, _ := m.Rules(); len(r) != 1 || r[0].ID != "ext" {
		t.Fatalf("pending edit not loaded: %+v", r)
	}
}

// A new manager (a restart) does not start at the version an old one had,
// so a client holding a version from before a restart gets ErrConflict
// instead of overwriting by chance. Versions stay exact as JS numbers.
func TestManagerVersionDiffersPerProcess(t *testing.T) {
	_, a := NewManager().Rules()
	_, b := NewManager().Rules()
	dir := t.TempDir()
	f, err := FromFile(filepath.Join(dir, "r.json"), time.Hour, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Stop()
	_, c := f.Rules()
	if a == b || a == c || b == c {
		t.Fatalf("fresh managers share a version: %d %d %d", a, b, c)
	}
	for _, v := range []uint64{a, b, c} {
		if v == 0 || v > 1<<53 {
			t.Fatalf("version %d out of range", v)
		}
	}
	m := NewManager()
	_, v1 := m.Rules()
	if _, v2, err := m.Put(nil, v1); err != nil || v2 <= v1 {
		t.Fatalf("put: %d after %d, %v", v2, v1, err)
	}
	if _, _, err := m.Put(nil, a); !errors.Is(err, ErrConflict) {
		t.Fatalf("another manager's version: %v, want ErrConflict", err)
	}
}

// A throttle wait ends when its context does, with the context's cause.
func TestThrottleContextCancelled(t *testing.T) {
	cause := errors.New("client went away")
	ctx, cancel := context.WithCancelCause(context.Background())
	r := ThrottleContext(ctx, &slowSource{bytes.NewReader(bytes.Repeat([]byte("x"), 1000))}, 1)
	buf := make([]byte, 64)
	if n, err := r.Read(buf); n != 64 || err != nil { // the first burst is free
		t.Fatalf("first read %d %v", n, err)
	}
	go func() { time.Sleep(50 * time.Millisecond); cancel(cause) }()
	start := time.Now()
	n, err := r.Read(buf)
	if n != 0 || !errors.Is(err, cause) {
		t.Fatalf("read %d %v, want the cause", n, err)
	}
	if el := time.Since(start); el > 500*time.Millisecond {
		t.Fatalf("cancelled wait took %v", el)
	}
}
