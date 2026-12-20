package capture

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// The shared suite: every test here runs against both Store
// implementations, so clients can't tell which one is on.

// newStoreFunc makes a store keeping at most maxRows finished exchanges.
type newStoreFunc func(t *testing.T, maxRows int) Store

func forEachStore(t *testing.T, fn func(t *testing.T, newStore newStoreFunc)) {
	t.Run("ring", func(t *testing.T) {
		fn(t, func(t *testing.T, maxRows int) Store {
			if maxRows == 0 {
				maxRows = 1000
			}
			return NewRingStore(maxRows)
		})
	})
	t.Run("sqlite", func(t *testing.T) {
		fn(t, func(t *testing.T, maxRows int) Store {
			return openTestSQLite(t, filepath.Join(t.TempDir(), "captures.db"), SQLiteOptions{MaxRows: maxRows})
		})
	})
}

func openTestSQLite(t *testing.T, path string, o SQLiteOptions) *SQLiteStore {
	t.Helper()
	s, err := OpenSQLite(path, o)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// settle waits for background writes, so reads come from where the
// exchanges finally rest (the database, for SQLiteStore).
func settle(s Store) {
	if f, ok := s.(interface{ Flush() }); ok {
		f.Flush()
	}
}

func ids(exs []*Exchange) []uint64 {
	out := make([]uint64, len(exs))
	for i, ex := range exs {
		out[i] = ex.ID
	}
	return out
}

func TestSuiteLifecycle(t *testing.T) {
	forEachStore(t, func(t *testing.T, newStore newStoreFunc) {
		s := newStore(t, 0)
		events, cancel := s.SubscribeEvents()
		defer cancel()

		ex := s.Begin("https", fakeReq("POST", "https://api.example.com/v1/items?x=1"))
		s.SetReqBody(ex, []byte("request body"), 1<<20)
		if got := recvEvent(t, events); got.Kind != EventStarted || got.Exchange.State != StatePending {
			t.Fatalf("started event = %v %q", got.Kind, got.Exchange.State)
		}
		if l := s.List(0); len(l) != 1 || l[0].State != StatePending {
			t.Fatalf("in-flight exchange not listed: %+v", l)
		}

		s.SetHeld(ex, HoldInfo{ID: 9, Phase: "response", RuleID: 2}, &http.Response{StatusCode: 201, Header: http.Header{"Content-Type": {"application/json"}}})
		if got, ok := s.Get(ex.ID); !ok || got.State != StateHeld || got.Hold == nil || got.Hold.ID != 9 {
			t.Fatalf("held exchange: %+v %v", got, ok)
		}
		if p, _ := s.Search(Query{Filter: Filter{Host: "api.example.com"}}); p.Total != 1 || p.Exchanges[0].State != StateHeld {
			t.Fatalf("held exchange not searchable: %+v", p)
		}
		s.EndHold(ex, "released")
		s.SetRewrites(ex, []RewriteHit{{RuleID: "rule-1", Actions: []string{"set-header"}}})
		s.SetResponseHead(ex, 201, http.Header{"Content-Type": {"application/json"}})
		s.SetResponse(ex, &http.Response{StatusCode: 201, Header: http.Header{"Content-Type": {"application/json"}}}, []byte(`{"ok":true}`), 1<<20)
		s.Finish(ex)

		check := func(where string) {
			got, ok := s.Get(ex.ID)
			if !ok {
				t.Fatalf("%s: Get(%d) missing", where, ex.ID)
			}
			if got.State != StateDone || got.Status != 201 || got.Method != "POST" || got.Host != "api.example.com" ||
				got.Path != "/v1/items?x=1" || got.Scheme != "https" || string(got.ReqBody) != "request body" ||
				string(got.RespBody) != `{"ok":true}` || got.RespHeaders.Get("content-type") != "application/json" ||
				len(got.Holds) != 1 || got.Holds[0].Outcome != "released" || got.Hold != nil ||
				len(got.Rewrites) != 1 || got.Rewrites[0].RuleID != "rule-1" || got.Rev != ex.Rev ||
				!got.StartedAt.Equal(ex.StartedAt) {
				t.Fatalf("%s: got %+v", where, got)
			}
		}
		check("before settle")
		settle(s)
		check("after settle")

		var kinds []EventKind
		for len(kinds) == 0 || kinds[len(kinds)-1] != EventFinished {
			kinds = append(kinds, recvEvent(t, events).Kind)
		}
		if kinds[0] != EventUpdated {
			t.Fatalf("events after start: %v", kinds)
		}
	})
}

func TestSuiteRetention(t *testing.T) {
	forEachStore(t, func(t *testing.T, newStore newStoreFunc) {
		s := newStore(t, 3)
		var all []*Exchange
		for i := range 5 {
			all = append(all, finish(s, "GET", fmt.Sprintf("http://h%d/", i)))
		}
		settle(s)
		got := s.List(0)
		want := []uint64{all[4].ID, all[3].ID, all[2].ID}
		if !slices.Equal(ids(got), want) {
			t.Fatalf("kept %v, want newest three %v", ids(got), want)
		}
		if _, ok := s.Get(all[0].ID); ok {
			t.Fatal("oldest exchange still readable")
		}
		if p, _ := s.Search(Query{}); p.Total != 3 {
			t.Fatalf("total %d, want 3", p.Total)
		}
	})
}

func TestSuiteSubscribe(t *testing.T) {
	forEachStore(t, func(t *testing.T, newStore newStoreFunc) {
		s := newStore(t, 0)
		ch, cancel := s.Subscribe()
		ex := finish(s, "GET", "http://a/")
		select {
		case got := <-ch:
			if got.ID != ex.ID || got.State != StateDone {
				t.Fatalf("got %+v", got)
			}
		case <-time.After(time.Second):
			t.Fatal("no finished exchange delivered")
		}
		cancel()
		cancel() // idempotent

		// Nobody reads these: recording must not block.
		_, c1 := s.Subscribe()
		_, c2 := s.SubscribeEvents()
		defer c1()
		defer c2()
		done := make(chan struct{})
		go func() {
			for range 2000 {
				finish(s, "GET", "http://b/")
			}
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("recording blocked on subscribers that never read")
		}
	})
}

func TestSuiteClear(t *testing.T) {
	forEachStore(t, func(t *testing.T, newStore newStoreFunc) {
		s := newStore(t, 0)
		done := finish(s, "GET", "http://a/")
		settle(s)
		finish(s, "GET", "http://queued/") // may still be in memory
		live := s.Begin("http", fakeReq("GET", "http://live/"))
		s.SetReqBody(live, nil, 0)
		if err := s.Clear(); err != nil {
			t.Fatal(err)
		}
		if l := s.List(0); len(l) != 0 {
			t.Fatalf("after clear: %v", ids(l))
		}
		// A cleared in-flight exchange is not recorded when it finishes.
		s.Finish(live)
		settle(s)
		if l := s.List(0); len(l) != 0 {
			t.Fatalf("cleared in-flight exchange came back: %v", ids(l))
		}
		if _, ok := s.Get(done.ID); ok {
			t.Fatal("cleared exchange still readable")
		}
		if next := finish(s, "GET", "http://b/"); next.ID <= live.ID {
			t.Fatalf("id %d reused after clear (had %d)", next.ID, live.ID)
		}
	})
}

// searchFixture records a varied set of exchanges. Half are finished first
// and (for SQLiteStore) written, the rest stay in memory, and one is still
// in flight, so both halves of a SQLite search are exercised.
func searchFixture(t *testing.T, s Store, base time.Time) map[string]uint64 {
	t.Helper()
	type spec struct {
		name, method, url string
		status            int
		ctype, err        string
		age               time.Duration
	}
	specs := []spec{
		{"root", "GET", "http://example.com/", 200, "text/html", "", 50 * time.Minute},
		{"api-users", "GET", "https://api.example.com/v1/Users?page=2", 200, "application/json; charset=utf-8", "", 40 * time.Minute},
		{"api-post", "POST", "https://api.example.com/v1/users", 201, "application/json", "", 30 * time.Minute},
		{"other-404", "get", "https://other.dev:8443/missing", 404, "text/plain", "", 20 * time.Minute},
		{"err", "GET", "http://down.example.com/x", 0, "", "dial tcp: connection refused", 10 * time.Minute},
		{"sse", "GET", "http://localhost:3000/events", 503, "text/event-stream", "", 5 * time.Minute},
		{"put", "PUT", "https://api.example.com/v1/users/7", 500, "application/problem+json", "", 1 * time.Minute},
	}
	out := map[string]uint64{}
	for i, sp := range specs {
		ex := s.Begin("http", fakeReq(sp.method, sp.url))
		ex.StartedAt = base.Add(-sp.age)
		s.SetReqBody(ex, []byte("req-"+sp.name), 1<<20)
		if sp.status != 0 {
			body := []byte("resp-" + sp.name)
			if sp.name == "api-post" {
				body = nil // a 201 without a body, for has_body
			}
			s.SetResponse(ex, &http.Response{StatusCode: sp.status, Header: http.Header{"Content-Type": {sp.ctype}}}, body, 1<<20)
		}
		if sp.err != "" {
			s.SetError(ex, errors.New(sp.err))
		}
		s.Finish(ex)
		out[sp.name] = ex.ID
		if i == 3 {
			settle(s)
		}
	}
	live := s.Begin("http", fakeReq("DELETE", "https://api.example.com/v1/users/9"))
	live.StartedAt = base.Add(-30 * time.Second)
	s.SetReqBody(live, nil, 0)
	out["live"] = live.ID
	return out
}

func TestSuiteSearch(t *testing.T) {
	forEachStore(t, func(t *testing.T, newStore newStoreFunc) {
		s := newStore(t, 0)
		now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
		x := searchFixture(t, s, now)
		cases := []struct {
			name string
			f    Filter
			want []string // newest first
		}{
			{"all", Filter{}, []string{"live", "put", "sse", "err", "other-404", "api-post", "api-users", "root"}},
			{"host exact", Filter{Host: "api.example.com"}, []string{"live", "put", "api-post", "api-users"}},
			{"host subdomain glob", Filter{Host: "*.example.com"}, []string{"live", "put", "err", "api-post", "api-users"}},
			{"host both", Filter{Host: "*example.com"}, []string{"live", "put", "err", "api-post", "api-users", "root"}},
			{"host with port", Filter{Host: "localhost:3000"}, []string{"sse"}},
			{"host list case", Filter{Host: "OTHER.dev, localhost"}, []string{"sse", "other-404"}},
			{"method list", Filter{Method: "post,put"}, []string{"put", "api-post"}},
			{"method lower recorded", Filter{Method: "GET"}, []string{"sse", "err", "other-404", "api-users", "root"}},
			{"status exact", Filter{Status: "404"}, []string{"other-404"}},
			{"status class", Filter{Status: "5xx"}, []string{"put", "sse"}},
			{"status list", Filter{Status: "404, 5XX"}, []string{"put", "sse", "other-404"}},
			{"status ranges", Filter{Status: "200-200,400-403,404-404"}, []string{"other-404", "api-users", "root"}},
			{"status list and max", Filter{Status: "2xx,5xx", StatusMax: 501}, []string{"put", "api-post", "api-users", "root"}},
			{"status zero is unset", Filter{Status: "0"}, []string{"live", "put", "sse", "err", "other-404", "api-post", "api-users", "root"}},
			{"state done", Filter{State: "done"}, []string{"put", "sse", "err", "other-404", "api-post", "api-users", "root"}},
			{"state live", Filter{State: "live"}, []string{"live"}},
			{"state pending", Filter{State: "Pending"}, []string{"live"}},
			{"state held or receiving", Filter{State: "held,receiving"}, nil},
			{"state list", Filter{State: "pending,done", Host: "api.example.com"}, []string{"live", "put", "api-post", "api-users"}},
			{"has body", Filter{HasBody: true}, []string{"put", "sse", "other-404", "api-users", "root"}},
			{"has body scanned", Filter{HasBody: true, Host: "api.example.com"}, []string{"put", "api-users"}},
			{"state scanned", Filter{State: "live", PathContains: "users"}, []string{"live"}},
			{"query", Filter{Query: "users status:5xx"}, []string{"put"}},
			{"query status and time", Filter{Query: "status:404,2xx last:45m"}, []string{"other-404", "api-post", "api-users"}},
			{"query state sql only", Filter{Query: "is:live"}, []string{"live"}},
			{"query has body", Filter{Query: "has:body type:json type:charset"}, []string{"api-users"}},
			{"query and fields", Filter{Query: "host:api.example.com", Method: "PUT"}, []string{"put"}},
			{"status range", Filter{StatusMin: 500, StatusMax: 599}, []string{"put", "sse"}},
			{"status min only", Filter{StatusMin: 201}, []string{"put", "sse", "other-404", "api-post"}},
			{"path folded", Filter{PathContains: "/users"}, []string{"live", "put", "api-post", "api-users"}},
			{"path query", Filter{PathContains: "PAGE=2"}, []string{"api-users"}},
			{"content type", Filter{ContentType: "JSON"}, []string{"put", "api-post", "api-users"}},
			{"errored", Filter{ErroredOnly: true}, []string{"err"}},
			{"since", Filter{Since: now.Add(-25 * time.Minute).Format(time.RFC3339)}, []string{"live", "put", "sse", "err", "other-404"}},
			{"until exclusive", Filter{Until: now.Add(-30 * time.Minute).Format(time.RFC3339)}, []string{"api-users", "root"}},
			{"last seconds", Filter{LastSeconds: 120}, []string{"live", "put"}},
			{"combined", Filter{Host: "api.example.com", Method: "GET,POST", StatusMax: 299, ContentType: "json"}, []string{"api-post", "api-users"}},
			{"nothing", Filter{Host: "nope.invalid"}, nil},
		}
		for _, settled := range []bool{false, true} {
			if settled {
				settle(s)
			}
			for _, c := range cases {
				var want []uint64
				for _, n := range c.want {
					want = append(want, x[n])
				}
				p, err := s.Search(Query{Filter: c.f, Now: now})
				if err != nil {
					t.Fatalf("%s: %v", c.name, err)
				}
				if !slices.Equal(ids(p.Exchanges), want) || p.Total != len(want) {
					t.Errorf("settled=%v %s: got %v (total %d), want %v", settled, c.name, ids(p.Exchanges), p.Total, want)
				}
			}
		}

		// Paging: limit, before_id, after_id; total ignores the limit.
		p, _ := s.Search(Query{Limit: 3})
		if !slices.Equal(ids(p.Exchanges), []uint64{x["live"], x["put"], x["sse"]}) || p.Total != 8 {
			t.Fatalf("page 1: %v total %d", ids(p.Exchanges), p.Total)
		}
		p, _ = s.Search(Query{Limit: 3, BeforeID: x["sse"]})
		if !slices.Equal(ids(p.Exchanges), []uint64{x["err"], x["other-404"], x["api-post"]}) || p.Total != 5 {
			t.Fatalf("page 2: %v total %d", ids(p.Exchanges), p.Total)
		}
		p, _ = s.Search(Query{AfterID: x["err"], Filter: Filter{Method: "GET"}})
		if !slices.Equal(ids(p.Exchanges), []uint64{x["sse"]}) {
			t.Fatalf("after_id: %v", ids(p.Exchanges))
		}
		p, _ = s.Search(Query{Filter: Filter{Host: "api.example.com"}, Limit: 2, BeforeID: x["put"]})
		if !slices.Equal(ids(p.Exchanges), []uint64{x["api-post"], x["api-users"]}) || p.Total != 2 {
			t.Fatalf("filtered page: %v total %d", ids(p.Exchanges), p.Total)
		}

		// NoBodies drops bodies but keeps headers.
		p, _ = s.Search(Query{NoBodies: true, Filter: Filter{Status: "404"}})
		if len(p.Exchanges) != 1 || p.Exchanges[0].RespBody != nil || p.Exchanges[0].ReqBody != nil ||
			p.Exchanges[0].RespHeaders.Get("Content-Type") != "text/plain" {
			t.Fatalf("no bodies: %+v", p.Exchanges)
		}
		// ... and says so, with the captured sizes.
		if e := p.Exchanges[0]; !e.BodiesOmitted || e.ReqSize != len("req-other-404") || e.RespSize != len("resp-other-404") {
			t.Fatalf("no bodies: omitted=%v sizes %d/%d", e.BodiesOmitted, e.ReqSize, e.RespSize)
		}
		p, _ = s.Search(Query{NoBodies: true, Filter: Filter{HasBody: true, Host: "api.example.com"}})
		if !slices.Equal(ids(p.Exchanges), []uint64{x["put"], x["api-users"]}) {
			t.Fatalf("no bodies + has_body: %v", ids(p.Exchanges))
		}
		if p, _ = s.Search(Query{}); p.Exchanges[0].BodiesOmitted {
			t.Fatal("bodies_omitted set on a full snapshot")
		}
		if got, _ := s.Get(x["other-404"]); string(got.RespBody) != "resp-other-404" {
			t.Fatalf("NoBodies leaked into the stored exchange: %q", got.RespBody)
		}

		// Bad filters are errors, not empty results.
		for _, f := range []Filter{{Host: "["}, {Since: "yesterday"}, {StatusMin: 500, StatusMax: 400}, {LastSeconds: -1},
			{Status: "4x"}, {Status: "500-400"}, {Status: "abc"}, {Status: "-1"}, {Status: "0-5"}, {State: "running"}, {Query: "hots:x"}, {Query: "status:4x"},
			{Kind: "smtp"}, {Query: "kind:smtp"}} {
			if _, err := s.Search(Query{Filter: f}); err == nil {
				t.Errorf("filter %+v: want error", f)
			}
		}
	})
}

// Readers JSON-encode snapshots outside the store lock while the proxy keeps
// writing the same exchange: a write must never touch memory a published
// snapshot shares (RespTiming's last mark is replaced when two reads land in
// the same millisecond).
func TestSuiteSnapshotsDontShareTiming(t *testing.T) {
	forEachStore(t, func(t *testing.T, newStore newStoreFunc) {
		s := newStore(t, 0)
		switch c := s.(type) {
		case *RingStore:
			c.UpdateInterval = 0
		case *SQLiteStore:
			c.UpdateInterval = 0
		}
		events, cancel := s.SubscribeEvents()
		defer cancel()

		ex := s.Begin("http", fakeReq("GET", "http://example.com/events"))
		s.SetReqBody(ex, nil, 1<<20)
		s.SetResponseHead(ex, 200, sseHeader())

		done := make(chan struct{})
		readers := make(chan struct{})
		go func() {
			defer close(readers)
			for {
				select {
				case ev := <-events:
					json.Marshal(ev.Exchange)
				case <-done:
					return
				}
				if got, ok := s.Get(ex.ID); ok {
					json.Marshal(got)
				}
			}
		}()
		body := make([]byte, 0, 2000)
		for i := 0; i < 2000; i++ {
			body = append(body, 'x')
			s.UpdateRespBody(ex, body, 1<<20)
		}
		close(done)
		<-readers
		s.Finish(ex)
	})
}
