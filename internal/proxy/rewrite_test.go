package proxy

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bowen/peeling-machine/internal/breakpoint"
	"github.com/bowen/peeling-machine/internal/rewrite"
)

// newRewriteRig is newHoldRig with rewrite rules (parsed from a rules file
// body) and a body cap, all set before the proxy starts serving.
func newRewriteRig(t *testing.T, origin *httptest.Server, bodyCap int64, rules string) *holdRig {
	t.Helper()
	_, store, rootCA, _ := newTestProxy(t)
	pool := x509.NewCertPool()
	pool.AddCert(rootCA.Cert)
	up := &http.Transport{ForceAttemptHTTP2: true}
	if origin != nil && origin.TLS != nil {
		pool.AddCert(origin.Certificate())
		up.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	srv := New("", rootCA, store, up, bodyCap, nil)
	srv.Breakpoints = breakpoint.NewManager(time.Minute)
	srv.Rewrites = rewrite.NewManager()
	if rules != "" {
		parsed, err := rewrite.ParseFile([]byte(rules))
		if err != nil {
			t.Fatalf("rules: %v", err)
		}
		if _, _, err := srv.Rewrites.Put(parsed, 0); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(http.HandlerFunc(srv.serve))
	t.Cleanup(ts.Close)
	pu, _ := url.Parse(ts.URL)
	return &holdRig{srv: srv, store: store, bp: srv.Breakpoints, pu: pu, pool: pool}
}

// headerOrigin echoes request headers back as X-Seen-* and sets a few of
// its own.
func headerOrigin(tlsOrigin bool) *httptest.Server {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Server", "origin")
		w.Header().Set("X-Origin", "yes")
		w.Header().Set("X-Seen-Debug", r.Header.Get("X-Debug"))
		w.Header().Set("X-Seen-Secret", r.Header.Get("X-Secret"))
		w.Header().Set("X-Seen-Host", r.Host)
		_, _ = io.WriteString(w, "origin:"+r.URL.Path)
	})
	if tlsOrigin {
		return httptest.NewTLSServer(h)
	}
	return httptest.NewServer(h)
}

func TestRewriteHeaders(t *testing.T) {
	forBoth(t, func(t *testing.T, tlsOrigin bool) {
		o := headerOrigin(tlsOrigin)
		defer o.Close()
		r := newRewriteRig(t, o, 1<<20, `{"rules":[{"id":"hdr","name":"inject","match":{"path":"/h/*"},"actions":[
			{"type":"set-header","name":"X-Debug","value":"on"},
			{"type":"remove-header","name":"X-Secret"},
			{"type":"set-header","phase":"response","name":"X-Injected","value":"yes"},
			{"type":"remove-header","phase":"response","name":"Server"}]}]}`)
		c := r.client()
		req, _ := http.NewRequest("GET", o.URL+"/h/1", nil)
		req.Header.Set("X-Secret", "s3cret")
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(body) != "origin:/h/1" {
			t.Fatalf("body %q", body)
		}
		if resp.Header.Get("X-Seen-Debug") != "on" || resp.Header.Get("X-Seen-Secret") != "" {
			t.Fatalf("origin saw X-Debug=%q X-Secret=%q", resp.Header.Get("X-Seen-Debug"), resp.Header.Get("X-Seen-Secret"))
		}
		if resp.Header.Get("X-Injected") != "yes" || resp.Header.Get("Server") != "" || resp.Header.Get("X-Origin") != "yes" {
			t.Fatalf("client headers: %v", resp.Header)
		}
		ex := waitForCapture(t, r.store, 1)[0]
		if len(ex.Rewrites) != 1 || ex.Rewrites[0].RuleID != "hdr" || ex.Rewrites[0].Name != "inject" ||
			strings.Join(ex.Rewrites[0].Actions, ",") != "set-header,remove-header" {
			t.Fatalf("rewrites record: %+v", ex.Rewrites)
		}
		// The capture shows what was forwarded and what the client got.
		var sawDebug, sawSecret, sawServer, sawInjected bool
		for _, kv := range ex.ReqHeaders {
			sawDebug = sawDebug || (kv[0] == "X-Debug" && kv[1] == "on")
			sawSecret = sawSecret || kv[0] == "X-Secret"
		}
		for _, kv := range ex.RespHeaders {
			sawServer = sawServer || kv[0] == "Server"
			sawInjected = sawInjected || kv[0] == "X-Injected"
		}
		if !sawDebug || sawSecret || sawServer || !sawInjected {
			t.Fatalf("capture headers: req %v resp %v", ex.ReqHeaders, ex.RespHeaders)
		}

		// A request the rule doesn't match is left alone and not recorded.
		resp, err = c.Get(o.URL + "/other")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.Header.Get("Server") != "origin" || resp.Header.Get("X-Injected") != "" {
			t.Fatalf("unmatched request rewritten: %v", resp.Header)
		}
		for _, ex := range waitForCapture(t, r.store, 2) {
			if ex.Path == "/other" && len(ex.Rewrites) != 0 {
				t.Fatalf("unmatched exchange has rewrites: %+v", ex.Rewrites)
			}
		}
	})
}

func TestRewriteHostOverride(t *testing.T) {
	forBoth(t, func(t *testing.T, tlsOrigin bool) {
		o := headerOrigin(tlsOrigin)
		defer o.Close()
		r := newRewriteRig(t, o, 1<<20, `{"rules":[{"actions":[{"type":"set-header","name":"Host","value":"virtual.test"}]}]}`)
		resp, err := r.client().Get(o.URL + "/")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if got := resp.Header.Get("X-Seen-Host"); got != "virtual.test" {
			t.Fatalf("origin saw Host %q", got)
		}
		if ex := waitForCapture(t, r.store, 1)[0]; ex.Host != "virtual.test" {
			t.Fatalf("captured host %q", ex.Host)
		}
	})
}

func TestRewriteMockAnswersLocally(t *testing.T) {
	forBoth(t, func(t *testing.T, tlsOrigin bool) {
		o := newRecordingOrigin(t, tlsOrigin)
		r := newRewriteRig(t, o.Server, 1<<20, `{"rules":[
			{"id":"down","match":{"method":"GET","path":"/api/*"},"actions":[
				{"type":"return-status","status":503},
				{"type":"mock-body","body":"{\"error\":\"maintenance\"}","content_type":"application/json"},
				{"type":"set-header","phase":"response","name":"Retry-After","value":"30"}]},
			{"id":"empty","match":{"path":"/gone"},"actions":[{"type":"return-status","status":204}]}]}`)
		c := r.client()
		g := recv(t, r.get(c, "GET", o.URL+"/api/users", ""))
		if g.err != nil || g.status != 503 || g.body != `{"error":"maintenance"}` ||
			g.header.Get("Content-Type") != "application/json" || g.header.Get("Retry-After") != "30" {
			t.Fatalf("mock: %+v", g)
		}
		g = recv(t, r.get(c, "GET", o.URL+"/gone", ""))
		if g.err != nil || g.status != 204 || g.body != "" {
			t.Fatalf("204 mock: %+v", g)
		}
		// POST isn't matched by the first rule: it reaches the origin.
		g = recv(t, r.get(c, "POST", o.URL+"/api/users", "x"))
		if g.err != nil || g.status != 200 || g.body != "origin:/api/users" {
			t.Fatalf("unmatched: %+v", g)
		}
		if got := o.order(); len(got) != 1 {
			t.Fatalf("origin saw %v, want only the POST", got)
		}
		for _, ex := range waitForCapture(t, r.store, 3) {
			if ex.Path == "/api/users" && ex.Method == "GET" {
				if ex.Status != 503 || string(ex.RespBody) != `{"error":"maintenance"}` || len(ex.Rewrites) != 1 ||
					strings.Join(ex.Rewrites[0].Actions, ",") != "return-status,mock-body,set-header" {
					t.Fatalf("mock capture: status=%d body=%q rewrites=%+v", ex.Status, ex.RespBody, ex.Rewrites)
				}
			}
		}
	})
}

func TestRewriteURL(t *testing.T) {
	forBoth(t, func(t *testing.T, tlsOrigin bool) {
		target := newRecordingOrigin(t, false) // always plain: a local dev server
		o := newRecordingOrigin(t, tlsOrigin)
		r := newRewriteRig(t, o.Server, 1<<20, `{"rules":[
			{"match":{"path":"/v1/*"},"actions":[{"type":"rewrite-url","url":"`+target.URL+`"}]},
			{"match":{"path":"/old/*"},"actions":[{"type":"rewrite-url","from":"/old/(.*)$","to":"/new/$1"}]}]}`)
		c := r.client()
		g := recv(t, r.get(c, "GET", o.URL+"/v1/users?id=7", ""))
		if g.err != nil || g.body != "origin:/v1/users" {
			t.Fatalf("rewritten: %+v", g)
		}
		if got := target.order(); len(got) != 1 || got[0] != "/v1/users" || len(o.order()) != 0 {
			t.Fatalf("target saw %v, origin saw %v", got, o.order())
		}
		target.mu.Lock()
		q := target.last.URL.RawQuery
		target.mu.Unlock()
		if q != "id=7" {
			t.Fatalf("query %q", q)
		}
		g = recv(t, r.get(c, "GET", o.URL+"/old/a/b", ""))
		if g.err != nil || g.body != "origin:/new/a/b" {
			t.Fatalf("regexp rewrite: %+v", g)
		}
		for _, ex := range waitForCapture(t, r.store, 2) {
			if !strings.HasPrefix(ex.Path, "/v1/") && !strings.HasPrefix(ex.Path, "/new/") {
				t.Fatalf("capture shows the original path %q, want the rewritten one", ex.Path)
			}
		}
	})
}

func TestRewriteDelays(t *testing.T) {
	forBoth(t, func(t *testing.T, tlsOrigin bool) {
		o := newRecordingOrigin(t, tlsOrigin)
		r := newRewriteRig(t, o.Server, 1<<20, `{"rules":[{"match":{"path":"/slow"},"actions":[
			{"type":"delay","ms":200},{"type":"delay","phase":"response","ms":150}]}]}`)
		c := r.client()
		// Warm up so the TLS handshake isn't counted.
		recv(t, r.get(c, "GET", o.URL+"/fast", ""))
		start := time.Now()
		g := recv(t, r.get(c, "GET", o.URL+"/slow", ""))
		if el := time.Since(start); g.err != nil || el < 350*time.Millisecond || el > 2*time.Second {
			t.Fatalf("delayed request took %v (%+v), want ≥350ms", el, g.err)
		}
		start = time.Now()
		recv(t, r.get(c, "GET", o.URL+"/fast", ""))
		if el := time.Since(start); el > 300*time.Millisecond {
			t.Fatalf("unmatched request took %v", el)
		}
	})
}

func TestRewriteThrottleTiming(t *testing.T) {
	const size = 20000
	payload := bytes.Repeat([]byte("z"), size)
	forBoth(t, func(t *testing.T, tlsOrigin bool) {
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				n, _ := io.Copy(io.Discard, r.Body)
				_, _ = fmt.Fprint(w, n)
				return
			}
			_, _ = w.Write(payload)
		})
		var o *httptest.Server
		if tlsOrigin {
			o = httptest.NewTLSServer(h)
		} else {
			o = httptest.NewServer(h)
		}
		defer o.Close()
		// 160 kbps = 20000 bytes/s: ~0.95 s for 20000 bytes (the first
		// 50 ms burst is free).
		r := newRewriteRig(t, o, 1<<20, `{"rules":[
			{"match":{"path":"/down"},"actions":[{"type":"bandwidth","kbps":160}]},
			{"match":{"path":"/up"},"actions":[{"type":"bandwidth","phase":"request","kbps":160}]}]}`)
		c := r.client()
		check := func(what string, el time.Duration) {
			t.Helper()
			if el < 750*time.Millisecond || el > 1800*time.Millisecond {
				t.Fatalf("%s: %d bytes at 20000 B/s took %v, want ~950ms", what, size, el)
			}
		}
		start := time.Now()
		g := recv(t, r.get(c, "GET", o.URL+"/down", ""))
		if g.err != nil || g.body != string(payload) {
			t.Fatalf("download: %d bytes, %v", len(g.body), g.err)
		}
		check("download", time.Since(start))

		start = time.Now()
		g = recv(t, r.get(c, "POST", o.URL+"/up", string(payload)))
		if g.err != nil || g.body != strconv.Itoa(size) {
			t.Fatalf("upload: %+v", g)
		}
		check("upload", time.Since(start))

		start = time.Now()
		recv(t, r.get(c, "GET", o.URL+"/free", ""))
		if el := time.Since(start); el > 400*time.Millisecond {
			t.Fatalf("unthrottled download took %v", el)
		}
	})
}

// --- streaming invariants with a throttle on ---

const throttleAll = `{"rules":[{"actions":[
	{"type":"bandwidth","kbps":64},
	{"type":"bandwidth","phase":"request","kbps":64},
	{"type":"set-header","name":"X-Rewritten","value":"1"},
	{"type":"set-header","phase":"response","name":"X-Rewritten","value":"1"}]}]}`

func TestThrottledSSEFirstEventEarly(t *testing.T) {
	forBoth(t, func(t *testing.T, tlsOrigin bool) {
		release := make(chan struct{})
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: first\n\n")
			w.(http.Flusher).Flush()
			select {
			case <-release:
			case <-r.Context().Done():
			}
			_, _ = io.WriteString(w, "data: last\n\n")
		})
		var o *httptest.Server
		if tlsOrigin {
			o = httptest.NewTLSServer(h)
		} else {
			o = httptest.NewServer(h)
		}
		defer o.Close()
		defer close(release) // before o.Close: the handler waits on it
		r := newRewriteRig(t, o, 1<<20, throttleAll)
		got := make(chan string, 1)
		go func() {
			resp, err := r.client().Get(o.URL + "/events")
			if err != nil {
				got <- "error: " + err.Error()
				return
			}
			defer resp.Body.Close()
			line, _ := bufio.NewReader(resp.Body).ReadString('\n')
			got <- line
		}()
		select {
		case line := <-got:
			if line != "data: first\n" {
				t.Fatalf("first line: %q", line)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("first event not delivered while the origin is still streaming")
		}
	})
}

func TestThrottledLargeBodyIntact(t *testing.T) {
	payload := bytes.Repeat([]byte("0123456789abcdef"), bigBody/16)
	o := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer o.Close()
	// 800 Mbit/s: fast enough for a test, still through the throttle.
	r := newRewriteRig(t, o, 1024, `{"rules":[{"actions":[{"type":"bandwidth","kbps":800000}]}]}`)
	g := recv(t, r.get(r.client(), "GET", o.URL+"/big.bin", ""))
	if g.err != nil || g.body != string(payload) {
		t.Fatalf("client got %d bytes (%v), want %d", len(g.body), g.err, len(payload))
	}
	ex := waitForCapture(t, r.store, 1)[0]
	if len(ex.RespBody) != 1024 || !ex.RespTruncated || len(ex.Rewrites) != 1 {
		t.Fatalf("capture: len=%d truncated=%v rewrites=%v", len(ex.RespBody), ex.RespTruncated, ex.Rewrites)
	}
}

func TestThrottledUpstreamFailureAbortsClient(t *testing.T) {
	forBoth(t, func(t *testing.T, tlsOrigin bool) {
		var o *httptest.Server
		if tlsOrigin {
			o = httptest.NewTLSServer(http.HandlerFunc(truncatingOrigin))
		} else {
			o = httptest.NewServer(http.HandlerFunc(truncatingOrigin))
		}
		defer o.Close()
		r := newRewriteRig(t, o, 1<<20, throttleAll)
		assertBodyReadFails(t, r.client(), o.URL+"/x")
	})
}

func TestThrottledBodylessGetReachesH2OriginWithoutBody(t *testing.T) {
	o := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 2 || r.ContentLength != 0 || r.Header.Get("X-Rewritten") != "1" {
			http.Error(w, fmt.Sprintf("proto=%s cl=%d rewritten=%q", r.Proto, r.ContentLength, r.Header.Get("X-Rewritten")), 400)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	o.EnableHTTP2 = true
	o.StartTLS()
	defer o.Close()
	r := newRewriteRig(t, o, 1<<20, throttleAll)
	g := recv(t, r.get(r.client(), "GET", o.URL+"/asset.js", ""))
	if g.err != nil || g.status != 200 || g.body != "ok" {
		t.Fatalf("%+v", g)
	}
}

func TestThrottledUpgradeIsTunneled(t *testing.T) {
	forBoth(t, func(t *testing.T, tlsOrigin bool) {
		var o *httptest.Server
		if tlsOrigin {
			o = httptest.NewTLSServer(http.HandlerFunc(echoUpgradeOrigin))
		} else {
			o = httptest.NewServer(http.HandlerFunc(echoUpgradeOrigin))
		}
		defer o.Close()
		r := newRewriteRig(t, o, 1<<20, throttleAll)
		ou, _ := url.Parse(o.URL)
		raw, err := net.Dial("tcp", r.pu.Host)
		if err != nil {
			t.Fatal(err)
		}
		defer raw.Close()
		_ = raw.SetDeadline(time.Now().Add(3 * time.Second))
		var conn net.Conn = raw
		target := o.URL + "/ws"
		if tlsOrigin {
			_, _ = io.WriteString(raw, "CONNECT "+ou.Host+" HTTP/1.1\r\nHost: "+ou.Host+"\r\n\r\n")
			br := bufio.NewReader(raw)
			if cresp, err := http.ReadResponse(br, nil); err != nil || cresp.StatusCode != 200 {
				t.Fatalf("CONNECT: %v %v", cresp, err)
			}
			conn = tls.Client(raw, &tls.Config{RootCAs: r.pool, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12})
			target = "/ws"
		}
		_, _ = io.WriteString(conn, upgradeRequest(target, ou.Host))
		assertUpgradedEcho(t, conn, bufio.NewReader(conn))
		conn.Close() // a WebSocket exchange finishes when the socket closes
		ex := waitForCapture(t, r.store, 1)[0]
		if ex.Status != http.StatusSwitchingProtocols {
			t.Fatalf("captured status %d", ex.Status)
		}
		// Only the request-phase header applied to the handshake.
		if len(ex.Rewrites) != 1 || strings.Join(ex.Rewrites[0].Actions, ",") != "set-header" {
			t.Fatalf("rewrites on an upgrade: %+v", ex.Rewrites)
		}
	})
}

// --- order with breakpoints ---

func TestRewriteBeforeBreakpoints(t *testing.T) {
	forBoth(t, func(t *testing.T, tlsOrigin bool) {
		o := headerOrigin(tlsOrigin)
		defer o.Close()
		r := newRewriteRig(t, o, 1<<20, `{"rules":[{"actions":[
			{"type":"set-header","name":"X-Debug","value":"from-rule"},
			{"type":"set-header","phase":"response","name":"X-Injected","value":"from-rule"}]}]}`)
		r.rule(t, breakpoint.Rule{Phase: breakpoint.PhaseRequest})
		r.rule(t, breakpoint.Rule{Phase: breakpoint.PhaseResponse})
		ch := r.get(r.client(), "GET", o.URL+"/x", "")

		// The request breakpoint sees the rewritten request; an edit there
		// has the last word.
		item := r.waitHeld(t, 1)[0]
		if !hasHeader(item.Headers, "X-Debug", "from-rule") {
			t.Fatalf("request hold headers: %v", item.Headers)
		}
		hdrs := append(item.Headers[:0:0], item.Headers...)
		for i := range hdrs {
			if hdrs[i][0] == "X-Debug" {
				hdrs[i][1] = "from-edit"
			}
		}
		if _, err := r.bp.Release(item.ID, &breakpoint.Edit{Headers: &hdrs}); err != nil {
			t.Fatal(err)
		}

		// The response breakpoint sees the rewritten response.
		var resp breakpoint.Item
		deadline := time.Now().Add(5 * time.Second)
		for {
			items := r.bp.List()
			if len(items) == 1 && items[0].Phase == breakpoint.PhaseResponse {
				resp = items[0]
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("no response hold")
			}
			time.Sleep(5 * time.Millisecond)
		}
		if !hasHeader(resp.Headers, "X-Injected", "from-rule") {
			t.Fatalf("response hold headers: %v", resp.Headers)
		}
		if _, err := r.bp.Release(resp.ID, nil); err != nil {
			t.Fatal(err)
		}
		g := recv(t, ch)
		if g.err != nil || g.header.Get("X-Seen-Debug") != "from-edit" || g.header.Get("X-Injected") != "from-rule" {
			t.Fatalf("response: %+v", g)
		}
	})
}

func TestMockedRequestStillHitsBreakpoints(t *testing.T) {
	o := newRecordingOrigin(t, false)
	r := newRewriteRig(t, o.Server, 1<<20, `{"rules":[{"actions":[{"type":"return-status","status":503}]}]}`)
	r.rule(t, breakpoint.Rule{Phase: breakpoint.PhaseRequest})
	r.rule(t, breakpoint.Rule{Phase: breakpoint.PhaseResponse})
	ch := r.get(r.client(), "GET", o.URL+"/x", "")
	item := r.waitHeld(t, 1)[0]
	res, err := r.bp.Release(item.ID, nil)
	if err != nil || !res.HandedOff {
		t.Fatalf("release of a mocked request: %+v %v (the handoff must fire without an upstream write)", res, err)
	}
	var respItem breakpoint.Item
	deadline := time.Now().Add(5 * time.Second)
	for {
		items := r.bp.List()
		if len(items) == 1 && items[0].Phase == breakpoint.PhaseResponse {
			respItem = items[0]
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no response hold for the mock")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if respItem.Status != 503 {
		t.Fatalf("held mock status %d", respItem.Status)
	}
	if _, err := r.bp.Release(respItem.ID, nil); err != nil {
		t.Fatal(err)
	}
	if g := recv(t, ch); g.err != nil || g.status != 503 {
		t.Fatalf("%+v", g)
	}
	if len(o.order()) != 0 {
		t.Fatal("origin contacted for a mocked request")
	}
}

func hasHeader(h [][2]string, name, value string) bool {
	for _, kv := range h {
		if strings.EqualFold(kv[0], name) && kv[1] == value {
			return true
		}
	}
	return false
}

func TestRewriteAppliesToReplayAndReloads(t *testing.T) {
	o := headerOrigin(false)
	defer o.Close()
	r := newRewriteRig(t, o, 1<<20, "")
	req, _ := http.NewRequestWithContext(context.Background(), "GET", o.URL+"/r", nil)
	if ex := r.srv.Replay(req, 0); len(ex.Rewrites) != 0 {
		t.Fatalf("no rules, yet rewrites: %+v", ex.Rewrites)
	}
	// Rules changed at runtime apply to the next exchange.
	rules, err := rewrite.ParseFile([]byte(`{"rules":[{"id":"late","actions":[{"type":"set-header","name":"X-Debug","value":"replay"}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.srv.Rewrites.Put(rules, 0); err != nil {
		t.Fatal(err)
	}
	req, _ = http.NewRequestWithContext(context.Background(), "GET", o.URL+"/r", nil)
	ex := r.srv.Replay(req, 7)
	if ex.Error != "" || len(ex.Rewrites) != 1 || ex.Rewrites[0].RuleID != "late" {
		t.Fatalf("replay: err=%q rewrites=%+v", ex.Error, ex.Rewrites)
	}
	if !hasHeader(ex.RespHeaders, "X-Seen-Debug", "replay") {
		t.Fatalf("origin didn't see the rewritten header: %v", ex.RespHeaders)
	}
}

// A local answer inside a tunnel must not leave the unread rest of a large
// request body on the connection, where it would be parsed as the next
// request. A raw TLS conn sends both requests on one tunnel (Go's client
// would drop a connection whose upload was cut short).
func TestMockedLargeUploadKeepsTunnelInSync(t *testing.T) {
	o := newRecordingOrigin(t, true)
	r := newRewriteRig(t, o.Server, 1024, `{"rules":[{"match":{"path":"/mock"},"actions":[{"type":"return-status","status":202}]}]}`)
	ou, _ := url.Parse(o.URL)
	raw, err := net.Dial("tcp", r.pu.Host)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	_ = raw.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = io.WriteString(raw, "CONNECT "+ou.Host+" HTTP/1.1\r\nHost: "+ou.Host+"\r\n\r\n")
	if cresp, err := http.ReadResponse(bufio.NewReader(raw), nil); err != nil || cresp.StatusCode != 200 {
		t.Fatalf("CONNECT: %v %v", cresp, err)
	}
	conn := tls.Client(raw, &tls.Config{RootCAs: r.pool, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12})
	big := strings.Repeat("u", 256<<10)
	go func() {
		_, _ = fmt.Fprintf(conn, "POST /mock HTTP/1.1\r\nHost: %s\r\nContent-Length: %d\r\n\r\n%s", ou.Host, len(big), big)
		_, _ = fmt.Fprintf(conn, "GET /next HTTP/1.1\r\nHost: %s\r\n\r\n", ou.Host)
	}()
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil || resp.StatusCode != 202 {
		t.Fatalf("mock: %v %v", resp, err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp, err = http.ReadResponse(br, nil)
	if err != nil {
		t.Fatalf("next request on the tunnel: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || string(body) != "origin:/next" {
		t.Fatalf("next request: %d %q", resp.StatusCode, body)
	}
	// Leftover body bytes glued to "GET" would still parse, as a request
	// with a long junk method: check what the origin saw.
	o.mu.Lock()
	method := o.last.Method
	o.mu.Unlock()
	if method != "GET" {
		t.Fatalf("origin saw method %.20q…, want GET: the tunnel desynced", method)
	}
}
