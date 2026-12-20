package mcp

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/bowen/peeling-machine/internal/api"
	"github.com/bowen/peeling-machine/internal/ca"
	"github.com/bowen/peeling-machine/internal/capture"
)

const testToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// testAPI is a real api.Server with the token required, over a store the
// test fills directly.
type testAPI struct {
	store capture.Store
	ts    *httptest.Server
}

func newTestAPI(t *testing.T) *testAPI {
	t.Helper()
	c, err := ca.LoadOrCreate(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store := capture.NewRingStore(100)
	s := api.New("127.0.0.1:9090", store, c)
	s.Token = testToken
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return &testAPI{store: store, ts: ts}
}

type exSpec struct {
	scheme   string
	method   string
	url      string
	reqH     http.Header
	reqBody  []byte
	status   int
	respH    http.Header
	respBody []byte
	err      string
	cap      int64
	started  time.Time
	inFlight bool // leave it pending (no response, not finished)
}

func (a *testAPI) add(s exSpec) uint64 {
	if s.method == "" {
		s.method = "GET"
	}
	if s.scheme == "" {
		s.scheme = "https"
	}
	if s.cap == 0 {
		s.cap = 1 << 20
	}
	r := httptest.NewRequest(s.method, s.url, nil)
	r.Header = s.reqH
	if r.Header == nil {
		r.Header = http.Header{}
	}
	ex := a.store.Begin(s.scheme, r)
	if !s.started.IsZero() {
		ex.StartedAt = s.started // before SetReqBody publishes it
	}
	a.store.SetReqBody(ex, s.reqBody, s.cap)
	if s.inFlight {
		return ex.ID
	}
	if s.err != "" {
		a.store.SetError(ex, errString(s.err))
	} else {
		h := s.respH
		if h == nil {
			h = http.Header{}
		}
		a.store.SetResponse(ex, &http.Response{StatusCode: s.status, Header: h}, s.respBody, s.cap)
	}
	a.store.Finish(ex)
	return ex.ID
}

type errString string

func (e errString) Error() string { return string(e) }

// session connects an in-process MCP client to a server for the API.
func session(t *testing.T, apiURL, token string, red *Redactor) *mcp.ClientSession {
	t.Helper()
	c, err := NewClient(apiURL, StaticToken(token))
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(Options{Client: c, Redactor: red})
	st, ct := mcp.NewInMemoryTransports()
	ctx := context.Background()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: protocol error: %v", name, err)
	}
	return res
}

func text(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

func structured[T any](t *testing.T, res *mcp.CallToolResult) T {
	t.Helper()
	if res.IsError {
		t.Fatalf("tool error: %s", text(res))
	}
	var out T
	b, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("decode %s: %v", b, err)
	}
	return out
}

func ids(l ListOutput) []uint64 {
	var out []uint64
	for _, s := range l.Exchanges {
		out = append(out, s.ID)
	}
	return out
}

func eq(a, b []uint64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestToolsListedReadOnlyWithSchemas(t *testing.T) {
	a := newTestAPI(t)
	cs := session(t, a.ts.URL, testToken, NewRedactor(nil))
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	for _, n := range readTools {
		want[n] = true
	}
	for _, tool := range res.Tools {
		if !want[tool.Name] {
			t.Errorf("unexpected tool %q", tool.Name)
			continue
		}
		delete(want, tool.Name)
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s: not marked read-only", tool.Name)
		}
		if len(tool.Description) < 80 {
			t.Errorf("%s: description too short: %q", tool.Name, tool.Description)
		}
		schema, _ := json.Marshal(tool.InputSchema)
		if tool.Name == "get_exchange" && !strings.Contains(string(schema), `"enum":["both","request","response","none"]`) {
			t.Errorf("get_exchange schema lacks body enum: %s", schema)
		}
		if tool.Name == "list_exchanges" && !strings.Contains(string(schema), `"host"`) {
			t.Errorf("list_exchanges schema lacks the embedded filter fields: %s", schema)
		}
	}
	for n := range want {
		t.Errorf("tool %q missing", n)
	}
}

func TestWrongTokenAndUnreachableAreClearToolErrors(t *testing.T) {
	a := newTestAPI(t)
	res := call(t, session(t, a.ts.URL, "wrong", nil), "list_exchanges", map[string]any{})
	if !res.IsError || !strings.Contains(text(res), "rejected the API token") {
		t.Fatalf("wrong token: got %v %q", res.IsError, text(res))
	}

	dead := httptest.NewServer(http.NotFoundHandler())
	url := dead.URL
	dead.Close()
	res = call(t, session(t, url, testToken, nil), "get_stats", map[string]any{})
	if !res.IsError || !strings.Contains(text(res), "cannot reach Peeling Machine") || !strings.Contains(text(res), "is it running") {
		t.Fatalf("unreachable: got %v %q", res.IsError, text(res))
	}
}

// The token must go straight to the API, never through HTTP_PROXY (which
// may be Peeling Machine itself, recording it).
func TestClientIgnoresProxyEnvironment(t *testing.T) {
	c, err := NewClient("http://192.0.2.10:9090", StaticToken(testToken))
	if err != nil {
		t.Fatal(err)
	}
	tr, ok := c.HTTP.Transport.(*http.Transport)
	if !ok || tr.Proxy != nil {
		t.Fatalf("transport %T with a proxy function: requests may follow HTTP_PROXY", c.HTTP.Transport)
	}
}

func TestTokenFileMissingIsExplained(t *testing.T) {
	_, err := TokenFile(filepath.Join(t.TempDir(), "api-token"))()
	if err == nil || !strings.Contains(err.Error(), "start Peeling Machine once") {
		t.Fatalf("got %v", err)
	}
	p := filepath.Join(t.TempDir(), "api-token")
	if err := os.WriteFile(p, []byte(testToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if tok, err := TokenFile(p)(); err != nil || tok != testToken {
		t.Fatalf("got %q %v", tok, err)
	}
}

func TestListExchangesFilters(t *testing.T) {
	a := newTestAPI(t)
	old := time.Now().Add(-2 * time.Hour).UTC()
	id1 := a.add(exSpec{url: "https://api.example.com/v1/users?page=2", status: 200, respH: http.Header{"Content-Type": {"application/json"}}, reqBody: []byte("q"), respBody: []byte("[]"), started: old})
	id2 := a.add(exSpec{method: "POST", url: "https://api.example.com/v1/login", status: 401})
	id3 := a.add(exSpec{url: "https://example.com/", status: 503})
	id4 := a.add(exSpec{scheme: "http", url: "http://localhost:3000/health", status: 200, respH: http.Header{"Content-Type": {"text/plain"}}})
	id5 := a.add(exSpec{url: "https://down.test/", err: "dial tcp: connection refused"})
	id6 := a.add(exSpec{method: "PUT", url: "https://cdn.other.org/x", inFlight: true})

	cs := session(t, a.ts.URL, testToken, nil)
	cases := []struct {
		name string
		args map[string]any
		want []uint64
	}{
		{"all newest first", map[string]any{}, []uint64{id6, id5, id4, id3, id2, id1}},
		{"subdomain glob", map[string]any{"host": "*.example.com"}, []uint64{id2, id1}},
		{"both glob", map[string]any{"host": "*example.com"}, []uint64{id3, id2, id1}},
		{"host list", map[string]any{"host": "example.com, down.test"}, []uint64{id5, id3}},
		{"host with port", map[string]any{"host": "localhost:3000"}, []uint64{id4}},
		{"bare host ignores port", map[string]any{"host": "LOCALHOST"}, []uint64{id4}},
		{"method list", map[string]any{"method": "post,put"}, []uint64{id6, id2}},
		{"exact status", map[string]any{"status": 401}, []uint64{id2}},
		{"status range", map[string]any{"status_min": 400, "status_max": 599}, []uint64{id3, id2}},
		{"status min skips no response", map[string]any{"status_min": 100}, []uint64{id4, id3, id2, id1}},
		{"path contains", map[string]any{"path_contains": "PAGE=2"}, []uint64{id1}},
		{"content type", map[string]any{"content_type": "json"}, []uint64{id1}},
		{"errored only", map[string]any{"errored_only": true}, []uint64{id5}},
		{"last seconds", map[string]any{"last_seconds": 600, "host": "*.example.com"}, []uint64{id2}},
		{"until", map[string]any{"until": old.Add(time.Minute).Format(time.RFC3339)}, []uint64{id1}},
		{"since", map[string]any{"since": old.Add(time.Minute).Format(time.RFC3339), "host": "*.example.com"}, []uint64{id2}},
		{"limit keeps total", map[string]any{"limit": 2}, []uint64{id6, id5}},
		{"before id pages", map[string]any{"before_id": id3, "limit": 1}, []uint64{id2}},
		{"status list", map[string]any{"status": "401,5xx"}, []uint64{id3, id2}},
		{"status range string", map[string]any{"status": "200-299"}, []uint64{id4, id1}},
		{"state live", map[string]any{"state": "live"}, []uint64{id6}},
		{"has body", map[string]any{"has_body": true}, []uint64{id1}},
		{"query", map[string]any{"query": "host:*example.com status:4xx,5xx"}, []uint64{id3, id2}},
		{"query bare word and field", map[string]any{"query": "login", "method": "POST"}, []uint64{id2}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := structured[ListOutput](t, call(t, cs, "list_exchanges", tc.args))
			if got := ids(out); !eq(got, tc.want) {
				t.Fatalf("ids = %v, want %v", got, tc.want)
			}
		})
	}

	out := structured[ListOutput](t, call(t, cs, "list_exchanges", map[string]any{"limit": 2}))
	if out.Total != 6 || out.Returned != 2 {
		t.Fatalf("total/returned = %d/%d, want 6/2", out.Total, out.Returned)
	}
	s := structured[ListOutput](t, call(t, cs, "list_exchanges", map[string]any{"path_contains": "page=2"})).Exchanges[0]
	if s.URL != "https://api.example.com/v1/users?page=2" || s.Status != 200 || s.State != "done" || s.ContentType != "application/json" ||
		s.ReqBytes != 1 || s.RespBytes != 2 {
		t.Fatalf("summary = %+v", s)
	}

	for _, bad := range []map[string]any{
		{"since": "yesterday"},
		{"status_min": 500, "status_max": 400},
		{"host": "[unclosed"},
		{"status": "4x"},
		{"state": "running"},
		{"query": "hots:x"},
	} {
		if res := call(t, cs, "list_exchanges", bad); !res.IsError {
			t.Errorf("%v: want a tool error", bad)
		}
	}
}

func gz(t *testing.T, b []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	w.Write(b)
	w.Close()
	return buf.Bytes()
}

func TestGetExchangeRedactsDecodesAndPrettyPrints(t *testing.T) {
	a := newTestAPI(t)
	id := a.add(exSpec{
		method: "POST",
		url:    "https://api.example.com/v1/items",
		reqH: http.Header{
			"Authorization": {"Bearer sekrit-token"},
			"Cookie":        {"sid=abc123; theme=dark"},
			"X-Custom-Key":  {"custom-secret"},
			"Content-Type":  {"application/json"},
		},
		reqBody: []byte(`{"name":"x"}`),
		status:  201,
		respH: http.Header{
			"Content-Type":     {"application/json"},
			"Content-Encoding": {"gzip"},
			"Set-Cookie":       {"sid=newsecret; Path=/; HttpOnly"},
		},
		respBody: gz(t, []byte(`{"id":7,"tags":["a","b"]}`)),
	})

	out := text(call(t, session(t, a.ts.URL, testToken, NewRedactor([]string{"x-custom-key"})), "get_exchange", map[string]any{"id": id}))
	for _, want := range []string{
		"Exchange " + itoa(id) + ": POST https://api.example.com/v1/items",
		"Status: 201 Created",
		"Authorization: Bearer [redacted]",
		"Cookie: sid=[redacted]; theme=[redacted]",
		"Set-Cookie: sid=[redacted]; Path=/; HttpOnly",
		"X-Custom-Key: [redacted]",
		"Content-Type: application/json",
		`decoded from Content-Encoding "gzip"`,
		"JSON pretty-printed",
		"{\n  \"id\": 7,\n  \"tags\": [\n    \"a\",",
		`"name": "x"`,
		"--mcp-show-secrets",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	for _, secret := range []string{"sekrit-token", "abc123", "newsecret", "custom-secret", "dark"} {
		if strings.Contains(out, secret) {
			t.Errorf("secret %q leaked:\n%s", secret, out)
		}
	}

	shown := text(call(t, session(t, a.ts.URL, testToken, nil), "get_exchange", map[string]any{"id": id, "body": "none"}))
	if !strings.Contains(shown, "Authorization: Bearer sekrit-token") || !strings.Contains(shown, "sid=newsecret") {
		t.Errorf("show-secrets: values hidden:\n%s", shown)
	}
	if strings.Contains(shown, "=== Request body") || strings.Contains(shown, "[redacted]") {
		t.Errorf("body none / show-secrets:\n%s", shown)
	}
}

func itoa(id uint64) string { return strconv.FormatUint(id, 10) }

func TestGetExchangeBodyCapsBinaryAndNotFound(t *testing.T) {
	a := newTestAPI(t)
	big := strings.Repeat("abcdefghij", 1000) // 10000 bytes of text
	idText := a.add(exSpec{url: "https://e.test/big", status: 200, respH: http.Header{"Content-Type": {"text/plain"}}, respBody: []byte(big)})
	png := append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), bytes.Repeat([]byte{0, 1, 2, 3}, 200)...)
	idBin := a.add(exSpec{url: "https://e.test/img.png", status: 200, respH: http.Header{"Content-Type": {"image/png"}}, respBody: png})
	idCut := a.add(exSpec{url: "https://e.test/cut", status: 200, respBody: []byte(big), cap: 100})
	idPending := a.add(exSpec{url: "https://e.test/slow", inFlight: true})

	cs := session(t, a.ts.URL, testToken, NewRedactor(nil))

	out := text(call(t, cs, "get_exchange", map[string]any{"id": idText, "body": "response", "max_body_bytes": 500}))
	if !strings.Contains(out, "[truncated: showing the first 500 of 10000 bytes of the body") || strings.Contains(out, big[:600]) {
		t.Errorf("text cap:\n%s", out)
	}
	if strings.Contains(out, "=== Request body") {
		t.Errorf("body=response still shows the request body")
	}

	out = text(call(t, cs, "get_exchange", map[string]any{"id": idBin}))
	if !strings.Contains(out, "image/png, binary") || !strings.Contains(out, "89 50 4e 47") ||
		!strings.Contains(out, "hex dump of the first 256 of 816 bytes") {
		t.Errorf("binary:\n%s", out)
	}

	out = text(call(t, cs, "get_exchange", map[string]any{"id": idCut}))
	if !strings.Contains(out, "the capture is incomplete: the real body was longer than the 100 bytes") {
		t.Errorf("capture-truncated note missing:\n%s", out)
	}

	out = text(call(t, cs, "get_exchange", map[string]any{"id": idPending}))
	if !strings.Contains(out, "still in flight") || !strings.Contains(out, "state: pending") {
		t.Errorf("pending:\n%s", out)
	}

	res := call(t, cs, "get_exchange", map[string]any{"id": 9999})
	if !res.IsError || !strings.Contains(text(res), "not found") {
		t.Errorf("not found: %v %q", res.IsError, text(res))
	}
	if res := call(t, cs, "get_exchange", map[string]any{"id": idText, "body": "headers"}); !res.IsError {
		t.Errorf("body enum not enforced")
	}
}

func TestGetStats(t *testing.T) {
	a := newTestAPI(t)
	a.add(exSpec{url: "https://a.test/1", status: 200})
	a.add(exSpec{url: "https://a.test/2", status: 404})
	a.add(exSpec{method: "POST", url: "https://a.test/3", status: 500})
	a.add(exSpec{url: "https://b.test/", err: "tls: handshake failure"})
	a.add(exSpec{url: "https://c.test/", inFlight: true})

	cs := session(t, a.ts.URL, testToken, nil)
	st := structured[Stats](t, call(t, cs, "get_stats", map[string]any{}))
	if st.Total != 5 || st.InFlight != 1 || st.Errors != 1 {
		t.Fatalf("totals = %+v", st)
	}
	wantClass := map[string]int{"2xx": 1, "4xx": 1, "5xx": 1, "no_response": 2}
	for k, v := range wantClass {
		if st.ByStatusClass[k] != v {
			t.Errorf("by_status_class[%s] = %d, want %d (%v)", k, st.ByStatusClass[k], v, st.ByStatusClass)
		}
	}
	if st.ByMethod["GET"] != 4 || st.ByMethod["POST"] != 1 {
		t.Errorf("by_method = %v", st.ByMethod)
	}
	if len(st.Hosts) != 3 || st.Hosts[0] != (HostStats{Host: "a.test", Count: 3, Status4xx: 1, Status5xx: 1}) {
		t.Errorf("hosts = %+v", st.Hosts)
	}
	if st.Oldest == nil || st.Newest == nil || st.Newest.Before(*st.Oldest) {
		t.Errorf("span = %v..%v", st.Oldest, st.Newest)
	}

	st = structured[Stats](t, call(t, cs, "get_stats", map[string]any{"host": "a.test", "top_hosts": 1}))
	if st.Total != 3 || len(st.Hosts) != 1 || st.OtherHosts != 0 {
		t.Errorf("filtered = %+v", st)
	}
	st = structured[Stats](t, call(t, cs, "get_stats", map[string]any{"top_hosts": 1}))
	if len(st.Hosts) != 1 || st.OtherHosts != 2 {
		t.Errorf("top_hosts = %+v", st)
	}
}

func TestWaitForExchange(t *testing.T) {
	a := newTestAPI(t)
	first := a.add(exSpec{url: "https://w.test/old", status: 200})
	cs := session(t, a.ts.URL, testToken, nil)

	// after_id: an exchange already in the buffer is returned at once.
	already := a.add(exSpec{url: "https://w.test/already", status: 204})
	w := structured[WaitOutput](t, call(t, cs, "wait_for_exchange", map[string]any{"after_id": first, "timeout_seconds": 5}))
	if !w.Matched || w.Exchange.ID != already {
		t.Fatalf("backfill: %+v", w)
	}

	// Live: the matching exchange arrives while waiting; others are skipped.
	done := make(chan *mcp.CallToolResult, 1)
	go func() {
		done <- call(t, cs, "wait_for_exchange", map[string]any{"host": "w.test", "path_contains": "/target", "timeout_seconds": 10})
	}()
	time.Sleep(200 * time.Millisecond) // let the stream subscribe
	a.add(exSpec{url: "https://w.test/other", status: 200})
	want := a.add(exSpec{url: "https://w.test/target", status: 201})
	select {
	case res := <-done:
		w := structured[WaitOutput](t, res)
		if !w.Matched || w.Exchange.ID != want || w.Exchange.Status != 201 {
			t.Fatalf("live: %+v", w)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("wait_for_exchange did not return")
	}

	// event=started returns an in-flight exchange.
	go func() {
		done <- call(t, cs, "wait_for_exchange", map[string]any{"path_contains": "/stream", "event": "started", "timeout_seconds": 10})
	}()
	time.Sleep(200 * time.Millisecond)
	streaming := a.add(exSpec{url: "https://w.test/stream", inFlight: true})
	w = structured[WaitOutput](t, <-done)
	if !w.Matched || w.Exchange.ID != streaming || w.Exchange.State != "pending" {
		t.Fatalf("started: %+v", w)
	}

	// Timeout is a normal result, not an error.
	w = structured[WaitOutput](t, call(t, cs, "wait_for_exchange", map[string]any{"host": "never.test", "timeout_seconds": 1}))
	if w.Matched || !strings.Contains(w.Message, "no matching exchange within 1 s") {
		t.Fatalf("timeout: %+v", w)
	}
}

func TestHeldExchangeShownAndCounted(t *testing.T) {
	a := newTestAPI(t)
	r := httptest.NewRequest("POST", "https://h.test/pay", nil)
	ex := a.store.Begin("https", r)
	a.store.SetReqBody(ex, nil, 1<<20)
	now := time.Now()
	a.store.SetHeld(ex, capture.HoldInfo{ID: 3, Phase: "request", RuleID: 9, HeldAt: now, ExpiresAt: now.Add(time.Minute)}, nil)
	a.add(exSpec{url: "https://h.test/ok", status: 200})

	cs := session(t, a.ts.URL, testToken, nil)
	st := structured[Stats](t, call(t, cs, "get_stats", map[string]any{}))
	if st.Held != 1 || st.InFlight != 1 || st.Total != 2 {
		t.Fatalf("stats = %+v", st)
	}
	out := text(call(t, cs, "get_exchange", map[string]any{"id": ex.ID}))
	if !strings.Contains(out, "state: held") || !strings.Contains(out, "Held at a request breakpoint (rule 9, hold 3)") {
		t.Fatalf("detail:\n%s", out)
	}
}
