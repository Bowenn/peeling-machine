package mcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bowen/peeling-machine/internal/api"
	"github.com/bowen/peeling-machine/internal/ca"
	"github.com/bowen/peeling-machine/internal/capture"
)

// queryLog records the query strings of GET /api/exchanges.
type queryLog struct {
	mu sync.Mutex
	qs []string
}

func (l *queryLog) wrap(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/exchanges" {
			l.mu.Lock()
			l.qs = append(l.qs, r.URL.RawQuery)
			l.mu.Unlock()
		}
		h.ServeHTTP(w, r)
	})
}

func (l *queryLog) take() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	q := l.qs
	l.qs = nil
	return q
}

// Against an instance with server-side search (here over a SQLite store,
// part written, part still in memory), the tools send the filter and fetch
// only the page.
func TestToolsUseServerSearch(t *testing.T) {
	c, err := ca.LoadOrCreate(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store, err := capture.OpenSQLite(filepath.Join(t.TempDir(), "c.db"), capture.SQLiteOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	s := api.New("127.0.0.1:9090", store, c)
	s.Token = testToken
	var log queryLog
	ts := httptest.NewServer(log.wrap(s.Handler()))
	t.Cleanup(ts.Close)
	a := &testAPI{store: store, ts: ts}

	var api []uint64
	for range 30 {
		api = append(api, a.add(exSpec{url: "https://api.example.com/items", status: 200}))
		a.add(exSpec{url: "https://noise.test/", status: 200})
	}
	store.Flush()
	last := a.add(exSpec{url: "https://api.example.com/items", status: 500})
	api = append(api, last)

	cs := session(t, ts.URL, testToken, nil)
	log.take() // the session's ping, if any
	out := structured[ListOutput](t, call(t, cs, "list_exchanges", map[string]any{"host": "api.example.com", "limit": 5, "before_id": last}))
	if out.Total != 30 || out.Returned != 5 || out.Exchanges[0].ID != api[29] {
		t.Fatalf("list = total %d returned %d first %d", out.Total, out.Returned, out.Exchanges[0].ID)
	}
	qs := log.take()
	if len(qs) != 1 {
		t.Fatalf("requests %v, want one search", qs)
	}
	got, _ := http.NewRequest("GET", "/?"+qs[0], nil)
	if q := got.URL.Query(); q.Get("host") != "api.example.com" || q.Get("limit") != "5" || q.Get("before_id") != itoa(last) {
		t.Fatalf("search query %q", qs[0])
	}

	// last_seconds goes out as since on the MCP server's clock.
	call(t, cs, "list_exchanges", map[string]any{"last_seconds": 60})
	if qs := log.take(); len(qs) != 1 || !strings.Contains(qs[0], "since=") || strings.Contains(qs[0], "last_seconds") {
		t.Fatalf("last_seconds query %v", qs)
	}

	st := structured[Stats](t, call(t, cs, "get_stats", map[string]any{"host": "api.example.com"}))
	if st.Total != 31 || st.ByStatusClass["5xx"] != 1 || st.Matched != 0 {
		t.Fatalf("stats %+v", st)
	}
	if qs := log.take(); len(qs) != 1 || !strings.Contains(qs[0], "bodies=0") {
		t.Fatalf("stats query %v", qs)
	}

	w := structured[WaitOutput](t, call(t, cs, "wait_for_exchange", map[string]any{"after_id": api[28], "host": "api.example.com", "timeout_seconds": 1}))
	if !w.Matched || w.Exchange.ID != api[29] {
		t.Fatalf("wait backfill: %+v", w)
	}
	if qs := log.take(); len(qs) != 1 || !strings.Contains(qs[0], "after_id="+itoa(api[28])) || !strings.Contains(qs[0], "bodies=0") {
		t.Fatalf("wait backfill query %v", qs)
	}
}

// An instance from before server-side search ignores the filter and
// answers without "total": the tools filter locally instead.
func TestToolsFallBackToClientSearch(t *testing.T) {
	now := time.Now().UTC()
	all := []capture.Exchange{
		{ID: 3, Method: "GET", Host: "b.test", Path: "/", Status: 500, State: "done", StartedAt: now},
		{ID: 2, Method: "GET", Host: "a.test", Path: "/", Status: 200, State: "done", StartedAt: now},
		{ID: 1, Method: "GET", Host: "a.test", Path: "/x", Status: 404, State: "done", StartedAt: now},
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"exchanges": all})
	}))
	t.Cleanup(ts.Close)
	cs := session(t, ts.URL, testToken, nil)
	out := structured[ListOutput](t, call(t, cs, "list_exchanges", map[string]any{"host": "a.test", "limit": 1}))
	if out.Total != 2 || out.Returned != 1 || out.Exchanges[0].ID != 2 {
		t.Fatalf("fallback list: %+v", out)
	}
}
