package proxy

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bowen/peeling-machine/internal/breakpoint"
	"github.com/bowen/peeling-machine/internal/capture"
)

// holdRig is a proxy with breakpoints, for a plain or a TLS origin.
type holdRig struct {
	srv   *Server
	store *capture.Store
	bp    *breakpoint.Manager
	pu    *url.URL
	pool  *x509.CertPool
}

func newHoldRig(t *testing.T, origin *httptest.Server, timeout time.Duration) *holdRig {
	t.Helper()
	_, store, rootCA, _ := newTestProxy(t)
	pool := x509.NewCertPool()
	pool.AddCert(rootCA.Cert)
	up := &http.Transport{ForceAttemptHTTP2: true}
	if origin.TLS != nil {
		pool.AddCert(origin.Certificate())
		up.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	srv := New("", rootCA, store, up, 1<<20, nil)
	srv.Breakpoints = breakpoint.NewManager(timeout)
	ts := httptest.NewServer(http.HandlerFunc(srv.serve))
	t.Cleanup(ts.Close)
	pu, _ := url.Parse(ts.URL)
	return &holdRig{srv: srv, store: store, bp: srv.Breakpoints, pu: pu, pool: pool}
}

// client returns a fresh client (its own connections) through the proxy.
func (r *holdRig) client() *http.Client {
	return &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			Proxy:             http.ProxyURL(r.pu),
			TLSClientConfig:   &tls.Config{RootCAs: r.pool, MinVersion: tls.VersionTLS12},
			DisableKeepAlives: true,
		},
	}
}

func (r *holdRig) rule(t *testing.T, rule breakpoint.Rule) breakpoint.Rule {
	t.Helper()
	rule.Enabled = true
	out, err := r.bp.AddRule(rule)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// waitHeld waits until n items are held and returns them, oldest first.
func (r *holdRig) waitHeld(t *testing.T, n int) []breakpoint.Item {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if items := r.bp.List(); len(items) >= n {
			return items
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("want %d held, got %d", n, len(r.bp.List()))
	return nil
}

type got struct {
	status int
	header http.Header
	body   string
	err    error
}

func (r *holdRig) get(c *http.Client, method, u, body string) <-chan got {
	ch := make(chan got, 1)
	go func() {
		var rd io.Reader
		if body != "" {
			rd = strings.NewReader(body)
		}
		req, _ := http.NewRequest(method, u, rd)
		resp, err := c.Do(req)
		if err != nil {
			ch <- got{err: err}
			return
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		ch <- got{status: resp.StatusCode, header: resp.Header, body: string(b), err: err}
	}()
	return ch
}

func recv(t *testing.T, ch <-chan got) got {
	t.Helper()
	select {
	case g := <-ch:
		return g
	case <-time.After(10 * time.Second):
		t.Fatal("no response")
	}
	return got{}
}

func notYet(t *testing.T, ch <-chan got) {
	t.Helper()
	select {
	case g := <-ch:
		t.Fatalf("got a response while held: %+v", g)
	case <-time.After(100 * time.Millisecond):
	}
}

// recordingOrigin answers with the request path and records arrival order.
type recordingOrigin struct {
	*httptest.Server
	mu   sync.Mutex
	seen []string
	last *http.Request
	body string
}

func newRecordingOrigin(t *testing.T, tlsOrigin bool) *recordingOrigin {
	o := &recordingOrigin{}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		o.mu.Lock()
		o.seen = append(o.seen, r.URL.Path)
		o.last = r
		o.body = string(b)
		o.mu.Unlock()
		w.Header().Set("X-Origin", "yes")
		_, _ = io.WriteString(w, "origin:"+r.URL.Path)
	})
	if tlsOrigin {
		o.Server = httptest.NewTLSServer(h)
	} else {
		o.Server = httptest.NewServer(h)
	}
	t.Cleanup(o.Close)
	return o
}

func (o *recordingOrigin) order() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]string(nil), o.seen...)
}

func captured(t *testing.T, store *capture.Store, id uint64) *capture.Exchange {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if ex, ok := store.Get(id); ok && ex.State == capture.StateDone {
			return ex
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("exchange %d not finished", id)
	return nil
}

func forBoth(t *testing.T, f func(t *testing.T, tlsOrigin bool)) {
	t.Run("plain", func(t *testing.T) { f(t, false) })
	t.Run("connect", func(t *testing.T) { f(t, true) })
}

func TestRequestHoldRelease(t *testing.T) {
	forBoth(t, func(t *testing.T, tlsOrigin bool) {
		o := newRecordingOrigin(t, tlsOrigin)
		r := newHoldRig(t, o.Server, time.Minute)
		r.rule(t, breakpoint.Rule{Phase: breakpoint.PhaseRequest, Path: "/held/*"})
		c := r.client()

		ch := r.get(c, "GET", o.URL+"/held/a", "")
		item := r.waitHeld(t, 1)[0]
		notYet(t, ch)
		if len(o.order()) != 0 {
			t.Fatal("origin saw a held request")
		}
		ex, _ := r.store.Get(item.ExchangeID)
		if ex.State != capture.StateHeld || ex.Hold == nil || ex.Hold.Phase != "request" || ex.Hold.ID != item.ID {
			t.Fatalf("capture not held: state=%s hold=%+v", ex.State, ex.Hold)
		}

		// Other traffic is not held up meanwhile.
		if g := recv(t, r.get(r.client(), "GET", o.URL+"/free", "")); g.err != nil || g.body != "origin:/free" {
			t.Fatalf("unheld request: %+v", g)
		}

		res, err := r.bp.Release(item.ID, nil)
		if err != nil || res.Outcome != breakpoint.OutcomeReleased || !res.HandedOff {
			t.Fatalf("release: %+v %v", res, err)
		}
		g := recv(t, ch)
		if g.err != nil || g.body != "origin:/held/a" {
			t.Fatalf("response: %+v", g)
		}
		ex = captured(t, r.store, item.ExchangeID)
		if len(ex.Holds) != 1 || ex.Holds[0].Outcome != "released" || ex.Hold != nil || ex.Status != 200 {
			t.Fatalf("capture after release: %+v", ex)
		}
	})
}

func TestResponseHoldRelease(t *testing.T) {
	forBoth(t, func(t *testing.T, tlsOrigin bool) {
		o := newRecordingOrigin(t, tlsOrigin)
		r := newHoldRig(t, o.Server, time.Minute)
		r.rule(t, breakpoint.Rule{Phase: breakpoint.PhaseResponse, Method: "get"})
		ch := r.get(r.client(), "GET", o.URL+"/r", "")
		item := r.waitHeld(t, 1)[0]
		notYet(t, ch)
		if got := o.order(); len(got) != 1 {
			t.Fatalf("origin should have answered: %v", got)
		}
		if item.Status != 200 || item.Phase != breakpoint.PhaseResponse {
			t.Fatalf("held item: %+v", item)
		}
		// The body is read ahead while held, for display.
		deadline := time.Now().Add(2 * time.Second)
		for {
			full, _ := r.bp.Get(item.ID)
			if full.BodyComplete && string(full.Body) == "origin:/r" {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("held body: %+v", full)
			}
			time.Sleep(5 * time.Millisecond)
		}
		ex, _ := r.store.Get(item.ExchangeID)
		if ex.State != capture.StateHeld || ex.Status != 200 {
			t.Fatalf("capture: %s %d", ex.State, ex.Status)
		}
		if _, err := r.bp.Release(item.ID, nil); err != nil {
			t.Fatal(err)
		}
		g := recv(t, ch)
		if g.err != nil || g.body != "origin:/r" || g.header.Get("X-Origin") != "yes" {
			t.Fatalf("response: %+v", g)
		}
		ex = captured(t, r.store, item.ExchangeID)
		if string(ex.RespBody) != "origin:/r" || len(ex.Holds) != 1 || ex.Holds[0].Phase != "response" {
			t.Fatalf("capture: %+v", ex)
		}
	})
}

// The point of A2: two concurrent clients, both held, released B before A;
// the origin must see B first. Repeated so an accidental pass is unlikely.
func TestOrderedReleaseReachesOriginInOrder(t *testing.T) {
	forBoth(t, func(t *testing.T, tlsOrigin bool) {
		o := newRecordingOrigin(t, tlsOrigin)
		r := newHoldRig(t, o.Server, time.Minute)
		r.rule(t, breakpoint.Rule{Phase: breakpoint.PhaseRequest, Path: "/race/*"})
		for i := 0; i < 5; i++ {
			o.mu.Lock()
			o.seen = nil
			o.mu.Unlock()
			chA := r.get(r.client(), "GET", o.URL+"/race/A", "")
			items := r.waitHeld(t, 1)
			chB := r.get(r.client(), "GET", o.URL+"/race/B", "")
			items = r.waitHeld(t, 2)
			if !strings.HasSuffix(items[0].URL, "/race/A") || !strings.HasSuffix(items[1].URL, "/race/B") {
				t.Fatalf("queue order: %s, %s", items[0].URL, items[1].URL)
			}
			res, err := r.bp.ReleaseInOrder([]uint64{items[1].ID, items[0].ID})
			if err != nil {
				t.Fatal(err)
			}
			if res[0].ID != items[1].ID || !res[0].HandedOff || !res[1].HandedOff {
				t.Fatalf("results: %+v", res)
			}
			recv(t, chA)
			recv(t, chB)
			if got := o.order(); len(got) != 2 || got[0] != "/race/B" || got[1] != "/race/A" {
				t.Fatalf("round %d: origin order %v, want [/race/B /race/A]", i, got)
			}
		}
	})
}

// Response-phase holds released in order reach the clients in that order:
// B's response is written out before A's is let go.
func TestOrderedResponseRelease(t *testing.T) {
	forBoth(t, func(t *testing.T, tlsOrigin bool) {
		o := newRecordingOrigin(t, tlsOrigin)
		r := newHoldRig(t, o.Server, time.Minute)
		r.rule(t, breakpoint.Rule{Phase: breakpoint.PhaseResponse})
		chA := r.get(r.client(), "GET", o.URL+"/A", "")
		r.waitHeld(t, 1)
		chB := r.get(r.client(), "GET", o.URL+"/B", "")
		items := r.waitHeld(t, 2)
		if _, err := r.bp.ReleaseInOrder([]uint64{items[1].ID, items[0].ID}); err != nil {
			t.Fatal(err)
		}
		recv(t, chA)
		recv(t, chB)
		a := captured(t, r.store, items[0].ExchangeID)
		b := captured(t, r.store, items[1].ExchangeID)
		if !b.Holds[0].ReleasedAt.Before(a.Holds[0].ReleasedAt) {
			t.Fatalf("B released at %v, A at %v", b.Holds[0].ReleasedAt, a.Holds[0].ReleasedAt)
		}
	})
}

func TestHoldTimeoutAutoReleases(t *testing.T) {
	forBoth(t, func(t *testing.T, tlsOrigin bool) {
		o := newRecordingOrigin(t, tlsOrigin)
		r := newHoldRig(t, o.Server, time.Minute)
		// The per-rule timeout wins over the manager's default.
		r.rule(t, breakpoint.Rule{Phase: breakpoint.PhaseRequest, TimeoutMS: 150})
		start := time.Now()
		g := recv(t, r.get(r.client(), "GET", o.URL+"/slow", ""))
		if g.err != nil || g.body != "origin:/slow" {
			t.Fatalf("response: %+v", g)
		}
		if el := time.Since(start); el < 150*time.Millisecond {
			t.Fatalf("released after %v, before the timeout", el)
		}
		exs := waitForCapture(t, r.store, 1)
		if len(exs[0].Holds) != 1 || exs[0].Holds[0].Outcome != "timeout" {
			t.Fatalf("holds: %+v", exs[0].Holds)
		}
		if len(r.bp.List()) != 0 {
			t.Fatal("timed-out hold still queued")
		}
	})
}

func TestHoldAbort(t *testing.T) {
	for _, phase := range []breakpoint.Phase{breakpoint.PhaseRequest, breakpoint.PhaseResponse} {
		t.Run(string(phase), func(t *testing.T) {
			forBoth(t, func(t *testing.T, tlsOrigin bool) {
				o := newRecordingOrigin(t, tlsOrigin)
				r := newHoldRig(t, o.Server, time.Minute)
				r.rule(t, breakpoint.Rule{Phase: phase})
				ch := r.get(r.client(), "GET", o.URL+"/x", "")
				item := r.waitHeld(t, 1)[0]
				res, err := r.bp.Abort(item.ID)
				if err != nil || res.Outcome != breakpoint.OutcomeAborted {
					t.Fatalf("abort: %+v %v", res, err)
				}
				if g := recv(t, ch); g.err == nil {
					t.Fatalf("client got a response after abort: %+v", g)
				}
				ex := captured(t, r.store, item.ExchangeID)
				if !strings.Contains(ex.Error, "aborted at "+string(phase)+" breakpoint") || ex.Holds[0].Outcome != "aborted" {
					t.Fatalf("capture: error=%q holds=%+v", ex.Error, ex.Holds)
				}
				if phase == breakpoint.PhaseRequest && len(o.order()) != 0 {
					t.Fatal("aborted request reached the origin")
				}
				// The proxy keeps serving.
				r.bp.ClearRules()
				if g := recv(t, r.get(r.client(), "GET", o.URL+"/after", "")); g.err != nil {
					t.Fatalf("after abort: %v", g.err)
				}
			})
		})
	}
}

func TestRequestHoldEdit(t *testing.T) {
	forBoth(t, func(t *testing.T, tlsOrigin bool) {
		o := newRecordingOrigin(t, tlsOrigin)
		r := newHoldRig(t, o.Server, time.Minute)
		r.rule(t, breakpoint.Rule{Phase: breakpoint.PhaseRequest, Path: "/orig"})
		ch := r.get(r.client(), "POST", o.URL+"/orig?q=1", "original body")
		item := r.waitHeld(t, 1)[0]
		full, _ := r.bp.Get(item.ID)
		if string(full.Body) != "original body" || full.Method != "POST" {
			t.Fatalf("held request: %+v", full)
		}
		hdr := capture.Header{{"X-Edited", "1"}, {"Content-Type", "text/plain"}}
		body := []byte("edited body")
		res, err := r.bp.Release(item.ID, &breakpoint.Edit{
			Method: "PUT", URL: o.URL + "/edited?q=2", Headers: &hdr, Body: &body,
		})
		if err != nil || res.Outcome != breakpoint.OutcomeEdited {
			t.Fatalf("release: %+v %v", res, err)
		}
		g := recv(t, ch)
		if g.err != nil || g.body != "origin:/edited" {
			t.Fatalf("response: %+v", g)
		}
		o.mu.Lock()
		last, gotBody := o.last, o.body
		o.mu.Unlock()
		if last.Method != "PUT" || last.URL.RawQuery != "q=2" || last.Header.Get("X-Edited") != "1" || gotBody != "edited body" {
			t.Fatalf("origin saw %s %s %v %q", last.Method, last.URL, last.Header, gotBody)
		}
		ex := captured(t, r.store, item.ExchangeID)
		if ex.Method != "PUT" || ex.Path != "/edited?q=2" || string(ex.ReqBody) != "edited body" || ex.Holds[0].Outcome != "edited" {
			t.Fatalf("capture: %s %s %q %+v", ex.Method, ex.Path, ex.ReqBody, ex.Holds)
		}
	})
}

func TestResponseHoldEdit(t *testing.T) {
	forBoth(t, func(t *testing.T, tlsOrigin bool) {
		o := newRecordingOrigin(t, tlsOrigin)
		r := newHoldRig(t, o.Server, time.Minute)
		r.rule(t, breakpoint.Rule{Phase: breakpoint.PhaseResponse})
		ch := r.get(r.client(), "GET", o.URL+"/r", "")
		item := r.waitHeld(t, 1)[0]
		hdr := capture.Header{{"X-Edited", "yes"}, {"Content-Length", "999"}}
		body := []byte(`{"edited":true}`)
		if _, err := r.bp.Release(item.ID, &breakpoint.Edit{Status: 418, Headers: &hdr, Body: &body}); err != nil {
			t.Fatal(err)
		}
		g := recv(t, ch)
		if g.err != nil || g.status != 418 || g.body != `{"edited":true}` || g.header.Get("X-Edited") != "yes" || g.header.Get("X-Origin") != "" {
			t.Fatalf("response: %+v", g)
		}
		ex := captured(t, r.store, item.ExchangeID)
		if ex.Status != 418 || string(ex.RespBody) != `{"edited":true}` {
			t.Fatalf("capture: %d %q", ex.Status, ex.RespBody)
		}

		// Headers only: the original body still streams through.
		ch = r.get(r.client(), "GET", o.URL+"/r2", "")
		item = r.waitHeld(t, 1)[0]
		hdr = capture.Header{{"X-Only", "1"}}
		if _, err := r.bp.Release(item.ID, &breakpoint.Edit{Headers: &hdr}); err != nil {
			t.Fatal(err)
		}
		g = recv(t, ch)
		if g.err != nil || g.status != 200 || g.body != "origin:/r2" || g.header.Get("X-Only") != "1" {
			t.Fatalf("response: %+v", g)
		}
	})
}

func TestEditValidation(t *testing.T) {
	o := newRecordingOrigin(t, false)
	r := newHoldRig(t, o.Server, time.Minute)
	r.rule(t, breakpoint.Rule{Phase: breakpoint.PhaseRequest})
	ch := r.get(r.client(), "GET", o.URL+"/v", "")
	item := r.waitHeld(t, 1)[0]
	bad := capture.Header{{"Bad Name", "x"}}
	for _, e := range []*breakpoint.Edit{
		{Status: 500},
		{URL: "ftp://x/"},
		{Method: "CONNECT"},
		{Headers: &bad},
	} {
		if _, err := r.bp.Release(item.ID, e); err == nil {
			t.Fatalf("edit %+v accepted", e)
		}
	}
	// Still held after rejected edits.
	if _, err := r.bp.Release(item.ID, nil); err != nil {
		t.Fatal(err)
	}
	recv(t, ch)
	if _, err := r.bp.Release(item.ID, nil); err == nil {
		t.Fatal("released twice")
	}
}

// A released stream must keep streaming: the first event reaches the client
// while the origin is still holding the rest back.
func TestReleasedResponseKeepsStreaming(t *testing.T) {
	forBoth(t, func(t *testing.T, tlsOrigin bool) {
		more := make(chan struct{})
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: one\n\n")
			w.(http.Flusher).Flush()
			<-more
			_, _ = io.WriteString(w, "data: two\n\n")
		})
		var origin *httptest.Server
		if tlsOrigin {
			origin = httptest.NewTLSServer(h)
		} else {
			origin = httptest.NewServer(h)
		}
		defer origin.Close()
		defer close(more)
		r := newHoldRig(t, origin, time.Minute)
		r.rule(t, breakpoint.Rule{Phase: breakpoint.PhaseResponse})

		type line struct {
			s   string
			err error
		}
		lines := make(chan line, 4)
		go func() {
			resp, err := r.client().Get(origin.URL + "/sse")
			if err != nil {
				lines <- line{err: err}
				return
			}
			defer resp.Body.Close()
			br := bufio.NewReader(resp.Body)
			for {
				s, err := br.ReadString('\n')
				lines <- line{s, err}
				if err != nil {
					return
				}
			}
		}()
		item := r.waitHeld(t, 1)[0]
		// The read-ahead has the first event while the client has nothing.
		deadline := time.Now().Add(2 * time.Second)
		for {
			full, _ := r.bp.Get(item.ID)
			if strings.Contains(string(full.Body), "data: one") && !full.BodyComplete {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("read-ahead: %+v", full)
			}
			time.Sleep(5 * time.Millisecond)
		}
		res, err := r.bp.Release(item.ID, nil)
		if err != nil || !res.HandedOff {
			t.Fatalf("release: %+v %v", res, err)
		}
		select {
		case l := <-lines:
			if l.err != nil || l.s != "data: one\n" {
				t.Fatalf("first line: %+v", l)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("first event not delivered while the origin is still streaming")
		}
	})
}

func TestReplayIsHeld(t *testing.T) {
	o := newRecordingOrigin(t, false)
	r := newHoldRig(t, o.Server, time.Minute)
	r.rule(t, breakpoint.Rule{Phase: breakpoint.PhaseResponse})
	done := make(chan *capture.Exchange, 1)
	go func() {
		req, _ := http.NewRequest("GET", o.URL+"/replayed", nil)
		done <- r.srv.Replay(req, 7)
	}()
	item := r.waitHeld(t, 1)[0]
	body := []byte("from breakpoint")
	if _, err := r.bp.Release(item.ID, &breakpoint.Edit{Body: &body}); err != nil {
		t.Fatal(err)
	}
	select {
	case ex := <-done:
		if string(ex.RespBody) != "from breakpoint" || ex.ReplayOf != 7 || ex.Holds[0].Outcome != "edited" {
			t.Fatalf("replay: %+v", ex)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("replay never returned")
	}
}

func TestClientGoneWhileHeld(t *testing.T) {
	o := newRecordingOrigin(t, false)
	r := newHoldRig(t, o.Server, time.Minute)
	r.rule(t, breakpoint.Rule{Phase: breakpoint.PhaseRequest})
	c := r.client()
	c.Timeout = 200 * time.Millisecond
	if g := recv(t, r.get(c, "GET", o.URL+"/gone", "")); g.err == nil {
		t.Fatal("expected client timeout")
	}
	exs := waitForCapture(t, r.store, 1)
	if exs[0].Holds[0].Outcome != "client_gone" || len(r.bp.List()) != 0 || len(o.order()) != 0 {
		t.Fatalf("capture: %+v, queue %d", exs[0].Holds, len(r.bp.List()))
	}
}
