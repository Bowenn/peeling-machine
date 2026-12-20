package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/bowen/peeling-machine/internal/capture"
	"github.com/bowen/peeling-machine/internal/proxy"
	"github.com/bowen/peeling-machine/internal/transport"
)

// seenRequest is what the echo origin observed.
type seenRequest struct {
	Method        string
	Path          string
	Host          string
	Header        http.Header
	Body          string
	ContentLength int64
}

// echoOrigin records every request it gets and answers "<METHOD> <body>".
type echoOrigin struct {
	*httptest.Server
	mu   sync.Mutex
	seen []seenRequest
}

func newEchoOrigin(t *testing.T) *echoOrigin {
	o := &echoOrigin{}
	o.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		o.mu.Lock()
		o.seen = append(o.seen, seenRequest{r.Method, r.URL.RequestURI(), r.Host, r.Header.Clone(), string(b), r.ContentLength})
		o.mu.Unlock()
		w.Header().Set("X-Origin", "echo")
		_, _ = w.Write([]byte(r.Method + " " + string(b)))
	}))
	t.Cleanup(o.Close)
	return o
}

func (o *echoOrigin) last(t *testing.T) seenRequest {
	t.Helper()
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.seen) == 0 {
		t.Fatal("origin saw no request")
	}
	return o.seen[len(o.seen)-1]
}

// newReplayAPI is an API server whose replays go through a real proxy.Server
// (direct upstream) sharing the same store.
func newReplayAPI(t *testing.T, bodyCap int64) (*Server, *httptest.Server) {
	t.Helper()
	s, _ := newAPI(t)
	s.Replayer = proxy.New("", s.CA, s.Store, &http.Transport{}, bodyCap, nil)
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return s, ts
}

// recordSource puts a finished "captured" exchange for target into the store.
func recordSource(s *Server, method, target, body string, hdr http.Header, truncated bool) *capture.Exchange {
	r := httptest.NewRequest(method, target, nil)
	for k, vs := range hdr {
		r.Header[k] = vs
	}
	ex := s.Store.Begin("http", r)
	ex.ReqBody = []byte(body)
	ex.ReqTruncated = truncated
	s.Store.Finish(ex)
	return ex
}

func post(t *testing.T, u string, body any) (*http.Response, []byte) {
	t.Helper()
	var rd io.Reader = http.NoBody
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	resp, err := http.Post(u, "application/json", rd)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, b
}

func decodeExchange(t *testing.T, b []byte) capture.Exchange {
	t.Helper()
	var ex capture.Exchange
	if err := json.Unmarshal(b, &ex); err != nil {
		t.Fatalf("decode exchange: %v (%s)", err, b)
	}
	return ex
}

func TestReplayExchange(t *testing.T) {
	origin := newEchoOrigin(t)
	s, ts := newReplayAPI(t, 1<<20)
	src := recordSource(s, "POST", origin.URL+"/submit?x=1", "payload", http.Header{
		"Content-Type":        {"text/plain"},
		"X-Trace":             {"a", "b"},
		"Proxy-Authorization": {"Basic Zm9vOmJhcg=="},
		"Proxy-Connection":    {"keep-alive"},
	}, false)

	resp, b := post(t, ts.URL+"/api/exchanges/"+strconv.FormatUint(src.ID, 10)+"/replay", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("status %d: %s", resp.StatusCode, b)
	}
	ex := decodeExchange(t, b)
	if ex.ReplayOf != src.ID || ex.ID == src.ID {
		t.Fatalf("replay_of=%d id=%d src=%d", ex.ReplayOf, ex.ID, src.ID)
	}
	if ex.Status != 200 || string(ex.RespBody) != "POST payload" || string(ex.ReqBody) != "payload" {
		t.Fatalf("status=%d resp=%q req=%q err=%q", ex.Status, ex.RespBody, ex.ReqBody, ex.Error)
	}
	if !strings.Contains(string(b), `"replay_of":`+strconv.FormatUint(src.ID, 10)) {
		t.Fatalf("replay_of missing from JSON: %s", b)
	}

	seen := origin.last(t)
	if seen.Method != "POST" || seen.Path != "/submit?x=1" || seen.Body != "payload" {
		t.Fatalf("origin saw %+v", seen)
	}
	if got := seen.Header.Values("X-Trace"); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("X-Trace: %v", got)
	}
	if seen.Header.Get("Proxy-Authorization") != "" || seen.Header.Get("Proxy-Connection") != "" {
		t.Fatalf("hop-by-hop headers forwarded: %v", seen.Header)
	}
	if _, ok := s.Store.Get(ex.ID); !ok {
		t.Fatal("replay not in store")
	}
}

func TestReplayBodylessRequestSendsNoBody(t *testing.T) {
	origin := newEchoOrigin(t)
	s, ts := newReplayAPI(t, 1<<20)
	src := recordSource(s, "GET", origin.URL+"/", "", nil, false)

	resp, b := post(t, ts.URL+"/api/exchanges/"+strconv.FormatUint(src.ID, 10)+"/replay", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("status %d: %s", resp.StatusCode, b)
	}
	if seen := origin.last(t); seen.ContentLength != 0 || seen.Header.Get("Transfer-Encoding") != "" {
		t.Fatalf("body-less replay arrived with a body: %+v", seen)
	}
}

func TestReplayTruncatedNeedsOverride(t *testing.T) {
	origin := newEchoOrigin(t)
	s, ts := newReplayAPI(t, 1<<20)
	src := recordSource(s, "POST", origin.URL+"/up", "partial", nil, true)
	base := ts.URL + "/api/exchanges/" + strconv.FormatUint(src.ID, 10) + "/replay"

	resp, b := post(t, base, nil)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "allow_truncated") {
		t.Fatalf("want 409 mentioning allow_truncated, got %d %s", resp.StatusCode, b)
	}
	if len(origin.seen) != 0 {
		t.Fatal("refused replay still reached the origin")
	}

	resp, b = post(t, base+"?allow_truncated=true", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("override: %d %s", resp.StatusCode, b)
	}
	if ex := decodeExchange(t, b); ex.ReplayOf != src.ID || origin.last(t).Body != "partial" {
		t.Fatalf("override replay: %+v", ex)
	}
}

func TestReplayErrors(t *testing.T) {
	_, ts := newReplayAPI(t, 1<<20)
	for _, tc := range []struct {
		name, path string
		body       any
		status     int
	}{
		{"unknown id", "/api/exchanges/999/replay", nil, 404},
		{"bad id", "/api/exchanges/abc/replay", nil, 400},
		{"relative url", "/api/replay", map[string]any{"url": "/x"}, 400},
		{"ftp url", "/api/replay", map[string]any{"url": "ftp://h/x"}, 400},
		{"bad method", "/api/replay", map[string]any{"method": "GE T", "url": "http://h/"}, 400},
		{"connect", "/api/replay", map[string]any{"method": "CONNECT", "url": "http://h/"}, 400},
		{"bad header", "/api/replay", map[string]any{"url": "http://h/", "headers": [][2]string{{"X\r\nY", "v"}}}, 400},
		{"header injection", "/api/replay", map[string]any{"url": "http://h/", "headers": [][2]string{{"X", "a\r\nY: b"}}}, 400},
		{"unknown field", "/api/replay", map[string]any{"url": "http://h/", "bogus": 1}, 400},
		{"body not base64", "/api/replay", map[string]any{"url": "http://h/", "body": "%%%"}, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, b := post(t, ts.URL+tc.path, tc.body)
			if resp.StatusCode != tc.status {
				t.Fatalf("want %d, got %d %s", tc.status, resp.StatusCode, b)
			}
			var e struct{ Error string }
			if json.Unmarshal(b, &e) != nil || e.Error == "" {
				t.Fatalf("want JSON error body, got %s", b)
			}
		})
	}
}

func TestReplayAdHoc(t *testing.T) {
	origin := newEchoOrigin(t)
	_, ts := newReplayAPI(t, 1<<20)

	resp, b := post(t, ts.URL+"/api/replay", map[string]any{
		"method": "PATCH",
		"url":    origin.URL + "/items/1",
		"headers": [][2]string{
			{"Content-Type", "application/json"},
			{"Content-Length", "999"}, // stale; the body decides
			{"Host", "api.example.test"},
		},
		"body":      base64.StdEncoding.EncodeToString([]byte(`{"n":2}`)),
		"replay_of": 41,
	})
	if resp.StatusCode != 200 {
		t.Fatalf("status %d: %s", resp.StatusCode, b)
	}
	ex := decodeExchange(t, b)
	if ex.ReplayOf != 41 || ex.Method != "PATCH" || ex.Host != "api.example.test" || string(ex.RespBody) != `PATCH {"n":2}` {
		t.Fatalf("exchange: %+v", ex)
	}
	seen := origin.last(t)
	if seen.Host != "api.example.test" || seen.Body != `{"n":2}` || seen.ContentLength != 7 {
		t.Fatalf("origin saw %+v", seen)
	}

	// Method defaults to GET; no replay_of means a fresh request.
	resp, b = post(t, ts.URL+"/api/replay", map[string]any{"url": origin.URL + "/"})
	if ex := decodeExchange(t, b); resp.StatusCode != 200 || ex.Method != "GET" || ex.ReplayOf != 0 {
		t.Fatalf("default method: %d %+v", resp.StatusCode, ex)
	}
	if bytes.Contains(b, []byte(`"replay_of"`)) {
		t.Fatalf("replay_of should be omitted when 0: %s", b)
	}
}

// An edited resend moved to another host keeps the new host even when the
// headers carry the original's Host (as a HAR import's do); a different
// Host is still an explicit override.
func TestReplayAdHocToAnotherHost(t *testing.T) {
	origin := newEchoOrigin(t)
	s, ts := newReplayAPI(t, 1<<20)
	src := recordSource(s, "GET", "http://old.example.test/x", "", nil, false)
	ou := strings.TrimPrefix(origin.URL, "http://")

	for _, c := range []struct{ host, want string }{
		{"old.example.test", ou},
		{"OLD.example.test", ou},
		{"other.example.test", "other.example.test"},
	} {
		resp, b := post(t, ts.URL+"/api/replay", map[string]any{
			"url":       origin.URL + "/x",
			"headers":   [][2]string{{"Host", c.host}},
			"replay_of": src.ID,
		})
		if resp.StatusCode != 200 {
			t.Fatalf("status %d: %s", resp.StatusCode, b)
		}
		if seen := origin.last(t); seen.Host != c.want {
			t.Fatalf("Host %q: origin saw %q, want %q", c.host, seen.Host, c.want)
		}
	}
}

// A replay records the API caller as the client, so transport.GuardSelf
// refuses a remote caller's replay into this machine's loopback, exactly as
// it would refuse the same request sent through the proxy.
func TestReplayFromRemoteCallerCannotReachLoopback(t *testing.T) {
	origin := newEchoOrigin(t) // listens on 127.0.0.1
	s, _ := newAPI(t)
	s.Replayer = proxy.New("", s.CA, s.Store, transport.GuardSelf(&http.Transport{}), 1<<20, nil)
	h := s.Handler()

	send := func(remote string) capture.Exchange {
		b, _ := json.Marshal(map[string]any{"url": origin.URL + "/"})
		req := httptest.NewRequest("POST", "/api/replay", bytes.NewReader(b))
		req.Host = "127.0.0.1:9090"
		req.RemoteAddr = remote
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%s: status %d %s", remote, rec.Code, rec.Body)
		}
		return decodeExchange(t, rec.Body.Bytes())
	}

	if ex := send("192.0.2.7:5555"); !strings.Contains(ex.Error, "loopback") || len(origin.seen) != 0 {
		t.Fatalf("remote caller reached loopback: err=%q", ex.Error)
	}
	if ex := send("127.0.0.1:5555"); ex.Error != "" || ex.Status != 200 {
		t.Fatalf("local caller: err=%q status=%d", ex.Error, ex.Status)
	}
}

// Replay routes sit behind the API guard: no token or a cross-site cookie
// must not make the proxy send anything.
func TestReplayRequiresToken(t *testing.T) {
	origin := newEchoOrigin(t)
	s, ts := newTokenAPI(t)
	s.Replayer = proxy.New("", s.CA, s.Store, &http.Transport{}, 1<<20, nil)
	src := recordSource(s, "GET", origin.URL+"/", "", nil, false)
	_, port, _ := strings.Cut(strings.TrimPrefix(ts.URL, "http://"), ":")
	cookie := &http.Cookie{Name: "pm_session_" + port, Value: s.sessionSecret()}

	for _, path := range []string{"/api/replay", "/api/exchanges/" + strconv.FormatUint(src.ID, 10) + "/replay"} {
		before := len(origin.seen)
		send := func(setup func(*http.Request)) int {
			req, _ := http.NewRequest("POST", ts.URL+path, strings.NewReader(`{"url":"`+origin.URL+`/"}`))
			req.Header.Set("Content-Type", "application/json")
			setup(req)
			resp := do(t, nil, req)
			resp.Body.Close()
			return resp.StatusCode
		}
		if got := send(func(*http.Request) {}); got != http.StatusUnauthorized {
			t.Fatalf("%s without token: %d", path, got)
		}
		if got := send(func(r *http.Request) {
			r.AddCookie(cookie)
			r.Header.Set("Sec-Fetch-Site", "cross-site")
			r.Header.Set("Origin", "https://evil.example")
		}); got != http.StatusUnauthorized {
			t.Fatalf("%s with cross-site cookie: %d", path, got)
		}
		if len(origin.seen) != before {
			t.Fatalf("%s: refused replay reached the origin", path)
		}
		if got := send(func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+testToken) }); got != http.StatusOK {
			t.Fatalf("%s with bearer: %d", path, got)
		}
		if got := send(func(r *http.Request) { r.AddCookie(cookie); r.Header.Set("Sec-Fetch-Site", "same-origin") }); got != http.StatusOK {
			t.Fatalf("%s with same-origin cookie: %d", path, got)
		}
	}
}

func TestReplayUnavailableWithoutReplayer(t *testing.T) {
	_, ts := newAPI(t)
	resp, b := post(t, ts.URL+"/api/replay", map[string]any{"url": "http://h/"})
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("want 503, got %d %s", resp.StatusCode, b)
	}
}
