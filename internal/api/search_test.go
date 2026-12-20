package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"testing"

	"github.com/bowen/peeling-machine/internal/ca"
	"github.com/bowen/peeling-machine/internal/capture"
)

// Search through the API behaves the same on both stores.
func TestSearchExchanges(t *testing.T) {
	stores := map[string]func(t *testing.T) capture.Store{
		"ring": func(t *testing.T) capture.Store { return capture.NewRingStore(100) },
		"sqlite": func(t *testing.T) capture.Store {
			s, err := capture.OpenSQLite(filepath.Join(t.TempDir(), "c.db"), capture.SQLiteOptions{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { s.Close() })
			return s
		},
	}
	for name, mk := range stores {
		t.Run(name, func(t *testing.T) {
			c, err := ca.LoadOrCreate(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			store := mk(t)
			ts := httptest.NewServer(New("", store, c).Handler())
			t.Cleanup(ts.Close)

			add := func(method, url string, status int) uint64 {
				ex := store.Begin("http", httptest.NewRequest(method, url, nil))
				store.SetReqBody(ex, []byte("q"), 1<<20)
				store.SetResponse(ex, &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}}, []byte("body"), 1<<20)
				store.Finish(ex)
				return ex.ID
			}
			a := add("GET", "http://api.example.com/users", 200)
			b := add("POST", "http://api.example.com/users", 201)
			c5 := add("GET", "http://api.example.com/boom", 502)
			add("GET", "http://other.test/", 200)
			if f, ok := store.(interface{ Flush() }); ok {
				f.Flush()
			}
			d := add("DELETE", "http://api.example.com/users/1", 500) // still in memory on sqlite

			type result struct {
				Exchanges []capture.Exchange `json:"exchanges"`
				Total     int                `json:"total"`
				Store     string             `json:"store"`
			}
			get := func(query string, wantStatus int) result {
				t.Helper()
				resp, err := http.Get(ts.URL + "/api/exchanges?" + query)
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()
				if resp.StatusCode != wantStatus {
					t.Fatalf("%s: status %d, want %d", query, resp.StatusCode, wantStatus)
				}
				var r result
				if wantStatus == 200 {
					if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
						t.Fatal(err)
					}
				}
				return r
			}
			idsOf := func(r result) []uint64 {
				var out []uint64
				for _, ex := range r.Exchanges {
					out = append(out, ex.ID)
				}
				return out
			}

			r := get("host=api.example.com&path_contains=/users", 200)
			if r.Store != name {
				t.Fatalf("store = %q, want %q", r.Store, name)
			}
			if !slices.Equal(idsOf(r), []uint64{d, b, a}) || r.Total != 3 {
				t.Fatalf("host+path: %v total %d", idsOf(r), r.Total)
			}
			r = get("status_min=500&status_max=599", 200)
			if !slices.Equal(idsOf(r), []uint64{d, c5}) {
				t.Fatalf("5xx: %v", idsOf(r))
			}
			r = get("method=get,post&host=*.example.com&limit=1", 200)
			if !slices.Equal(idsOf(r), []uint64{c5}) || r.Total != 3 {
				t.Fatalf("limit: %v total %d", idsOf(r), r.Total)
			}
			r = get("host=*.example.com&limit=2&before_id="+itoa(c5), 200)
			if !slices.Equal(idsOf(r), []uint64{b, a}) || r.Total != 2 {
				t.Fatalf("before_id: %v total %d", idsOf(r), r.Total)
			}
			r = get("after_id="+itoa(c5), 200)
			if len(r.Exchanges) != 2 || r.Total != 2 {
				t.Fatalf("after_id: %v", idsOf(r))
			}
			r = get("content_type=JSON&status=201&bodies=0", 200)
			if len(r.Exchanges) != 1 || r.Exchanges[0].ID != b || r.Exchanges[0].RespBody != nil || r.Exchanges[0].ReqBody != nil {
				t.Fatalf("bodies=0: %+v", r.Exchanges)
			}
			if e := r.Exchanges[0]; !e.BodiesOmitted || e.ReqSize != 1 || e.RespSize != 4 {
				t.Fatalf("bodies=0 sizes: omitted=%v %d/%d", e.BodiesOmitted, e.ReqSize, e.RespSize)
			}
			// B2b: status lists, state, has_body and the GUI query.
			r = get("status=201,5xx", 200)
			if !slices.Equal(idsOf(r), []uint64{d, c5, b}) {
				t.Fatalf("status list: %v", idsOf(r))
			}
			r = get("status=500-502&state=done&has_body=1", 200)
			if !slices.Equal(idsOf(r), []uint64{d, c5}) {
				t.Fatalf("range+state+has_body: %v", idsOf(r))
			}
			r = get("state=live", 200)
			if len(r.Exchanges) != 0 {
				t.Fatalf("state=live: %v", idsOf(r))
			}
			r = get("query="+url.QueryEscape("host:*.example.com users status:2xx,500"), 200)
			if !slices.Equal(idsOf(r), []uint64{d, b, a}) || r.Total != 3 {
				t.Fatalf("query: %v total %d", idsOf(r), r.Total)
			}
			r = get("host=nothing.invalid", 200)
			if r.Exchanges == nil || len(r.Exchanges) != 0 || r.Total != 0 {
				t.Fatalf("no match: %+v", r)
			}
			for _, bad := range []string{"host=[", "status=abc", "since=yesterday", "before_id=-1", "errored_only=maybe", "bodies=x", "status_min=500&status_max=400",
				"status=4x", "status=500-400", "state=running", "has_body=maybe", "query=hots:x", "limit=abc", "limit=1.5"} {
				get(bad, http.StatusBadRequest)
			}
		})
	}
}
