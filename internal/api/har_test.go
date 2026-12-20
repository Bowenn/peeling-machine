package api

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bowen/peeling-machine/internal/ca"
	"github.com/bowen/peeling-machine/internal/capture"
	"github.com/bowen/peeling-machine/internal/har"
)

func harStores() map[string]func(t *testing.T) capture.Store {
	return map[string]func(t *testing.T) capture.Store{
		"ring": func(t *testing.T) capture.Store { return capture.NewRingStore(1000) },
		"sqlite": func(t *testing.T) capture.Store {
			s, err := capture.OpenSQLite(filepath.Join(t.TempDir(), "c.db"), capture.SQLiteOptions{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { s.Close() })
			return s
		},
	}
}

func harServer(t *testing.T, store capture.Store) (*Server, *httptest.Server) {
	t.Helper()
	c, err := ca.LoadOrCreate(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := New("", store, c)
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return s, ts
}

func gzipped(s string) []byte {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	w.Write([]byte(s))
	w.Close()
	return b.Bytes()
}

// record adds a finished exchange the way the proxy does.
func record(store capture.Store, method, url string, reqBody []byte, status int, respH http.Header, respBody []byte) uint64 {
	r := httptest.NewRequest(method, url, nil)
	r.Header.Set("Accept", "*/*")
	ex := store.Begin(map[bool]string{true: "https", false: "http"}[strings.HasPrefix(url, "https")], r)
	store.SetReqBody(ex, reqBody, 1<<20)
	store.SetResponse(ex, &http.Response{StatusCode: status, Header: respH}, respBody, 1<<20)
	store.Finish(ex)
	return ex.ID
}

func exportHAR(t *testing.T, ts *httptest.Server, query string) (*http.Response, []byte) {
	t.Helper()
	resp, err := http.Get(ts.URL + "/api/export.har?" + query)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, b
}

func importHAR(t *testing.T, ts *httptest.Server, body []byte) (int, ImportResult, string) {
	t.Helper()
	resp, err := http.Post(ts.URL+"/api/import.har", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var res ImportResult
	json.Unmarshal(raw, &res)
	return resp.StatusCode, res, string(raw)
}

func TestHARExportImportRoundTrip(t *testing.T) {
	// Small pages and chunks, so the two-pass export is exercised.
	defer func(p, c int) { harIDPage, harChunk = p, c }(harIDPage, harChunk)
	harIDPage, harChunk = 3, 2

	for name, mk := range harStores() {
		t.Run(name, func(t *testing.T) {
			src := mk(t)
			_, ts := harServer(t, src)
			jsonH := http.Header{"Content-Type": {"application/json"}}
			want := []uint64{
				record(src, "GET", "https://api.example.com/users?page=2", nil, 200, jsonH, []byte(`{"users":[]}`)),
				record(src, "POST", "https://api.example.com/users", []byte(`{"name":"a"}`), 201, jsonH, []byte(`{"id":7}`)),
			}
			record(src, "GET", "http://other.test/", nil, 200, nil, []byte("other"))
			want = append(want,
				record(src, "GET", "https://api.example.com/app.js", nil, 200,
					http.Header{"Content-Type": {"text/javascript"}, "Content-Encoding": {"gzip"}}, gzipped("let x = 1")),
				record(src, "PUT", "https://api.example.com/bin", []byte{0, 1, 2, 255}, 500, nil, []byte{0xde, 0xad, 0}),
			)
			if f, ok := src.(interface{ Flush() }); ok {
				f.Flush()
			}
			want = append(want, record(src, "DELETE", "https://api.example.com/users/7", nil, 204, nil, nil)) // in memory on sqlite

			resp, body := exportHAR(t, ts, "host=api.example.com")
			if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Content-Disposition"), ".har") {
				t.Fatalf("export: %d %v", resp.StatusCode, resp.Header)
			}
			if err := har.Validate(body); err != nil {
				t.Fatalf("invalid HAR: %v\n%s", err, body)
			}
			var f har.File
			if err := json.Unmarshal(body, &f); err != nil {
				t.Fatal(err)
			}
			var got []uint64
			for _, e := range f.Log.Entries {
				got = append(got, e.PM.ID)
			}
			if !slices.Equal(got, want) {
				t.Fatalf("exported ids = %v, want %v (oldest first, filter applied)", got, want)
			}
			if f.Log.Entries[2].Response.Content.Text != "let x = 1" {
				t.Errorf("gzip body not decoded: %+v", f.Log.Entries[2].Response.Content)
			}

			// limit keeps the newest.
			_, body2 := exportHAR(t, ts, "host=api.example.com&limit=2")
			var f2 har.File
			json.Unmarshal(body2, &f2)
			if len(f2.Log.Entries) != 2 || f2.Log.Entries[0].PM.ID != want[3] {
				t.Errorf("limit=2 exported %d entries", len(f2.Log.Entries))
			}

			// Import into a fresh instance (same store kind).
			dst := mk(t)
			_, ts2 := harServer(t, dst)
			dst.Insert(&capture.Exchange{Scheme: "http", Host: "pre", Path: "/", Method: "GET"}) // ids continue after this
			events, cancel := dst.SubscribeEvents()
			defer cancel()
			code, res, raw := importHAR(t, ts2, body)
			if code != 200 || res.Imported != len(want) || res.Skipped != 0 || res.FirstID != 2 || res.LastID != uint64(1+len(want)) {
				t.Fatalf("import: %d %s", code, raw)
			}
			for range want {
				select {
				case ev := <-events:
					if ev.Kind != capture.EventFinished || !ev.Exchange.Imported {
						t.Fatalf("event %v %+v", ev.Kind, ev.Exchange)
					}
				case <-time.After(time.Second):
					t.Fatal("import not published to live subscribers")
				}
			}
			if f, ok := dst.(interface{ Flush() }); ok {
				f.Flush()
			}
			page, err := dst.Search(capture.Query{Filter: capture.Filter{Host: "api.example.com"}})
			if err != nil || page.Total != len(want) {
				t.Fatalf("imported search: %v %v", page.Total, err)
			}
			byPath := map[string]*capture.Exchange{}
			for _, ex := range page.Exchanges {
				if !ex.Imported || ex.State != capture.StateDone {
					t.Errorf("imported exchange not marked: %+v", ex)
				}
				byPath[ex.Method+" "+ex.Path] = ex
			}
			if ex := byPath["POST /users"]; ex == nil || string(ex.ReqBody) != `{"name":"a"}` || ex.Status != 201 || string(ex.RespBody) != `{"id":7}` {
				t.Errorf("POST: %+v", ex)
			}
			if ex := byPath["GET /users?page=2"]; ex == nil || ex.ReqHeaders.Get("Accept") != "*/*" {
				t.Errorf("GET with query: %+v", ex)
			}
			if ex := byPath["PUT /bin"]; ex == nil || !bytes.Equal(ex.ReqBody, []byte{0, 1, 2, 255}) || !bytes.Equal(ex.RespBody, []byte{0xde, 0xad, 0}) {
				t.Errorf("binary bodies: %+v", ex)
			}
			if ex := byPath["GET /app.js"]; ex == nil || string(ex.RespBody) != "let x = 1" || ex.RespHeaders.Get("Content-Encoding") != "" {
				t.Errorf("decoded body: %+v", ex)
			}

			// Exporting the import gives the same requests again.
			_, body3 := exportHAR(t, ts2, "host=api.example.com")
			if err := har.Validate(body3); err != nil {
				t.Fatal(err)
			}
			var f3 har.File
			json.Unmarshal(body3, &f3)
			for i := range f3.Log.Entries {
				a, b := f.Log.Entries[i].Request, f3.Log.Entries[i].Request
				if a.Method != b.Method || a.URL != b.URL || fmt.Sprint(a.PostData) != fmt.Sprint(b.PostData) || !f3.Log.Entries[i].PM.Imported {
					t.Errorf("entry %d: %+v vs %+v", i, a, b)
				}
			}
		})
	}
}

func TestHARExportEmptyAndBadFilter(t *testing.T) {
	_, ts := harServer(t, capture.NewRingStore(10))
	resp, body := exportHAR(t, ts, "")
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if err := har.Validate(body); err != nil {
		t.Fatalf("empty export: %v: %s", err, body)
	}
	if resp, _ := exportHAR(t, ts, "status_min=500&status_max=400"); resp.StatusCode != 400 {
		t.Fatalf("bad filter: %d", resp.StatusCode)
	}
	if resp, _ := exportHAR(t, ts, "limit=abc"); resp.StatusCode != 400 {
		t.Fatalf("bad limit: %d", resp.StatusCode)
	}
}

func TestHARImportReplayLinkAndCap(t *testing.T) {
	store := capture.NewRingStore(10)
	s, ts := harServer(t, store)
	s.BodyCap = 4
	src := capture.NewRingStore(10)
	orig := record(src, "POST", "http://a.test/x", []byte("0123456789"), 200, nil, []byte("abcdefgh"))
	ex, _ := src.Get(orig)
	re := *ex
	re.ID, re.ReplayOf, re.StartedAt = 99, orig, ex.StartedAt.Add(time.Second)
	var buf bytes.Buffer
	w, _ := har.NewWriter(&buf, Creator, "")
	for _, x := range []*capture.Exchange{&re, ex} { // the replay first in the file
		e := har.FromExchange(x)
		w.Write(&e)
	}
	w.Close()

	code, res, raw := importHAR(t, ts, buf.Bytes())
	if code != 200 || res.Imported != 2 {
		t.Fatalf("%d %s", code, raw)
	}
	a, _ := store.Get(res.FirstID)
	b, _ := store.Get(res.LastID)
	if a.ReplayOf != 0 || b.ReplayOf != a.ID {
		t.Errorf("replay link: original %d (replay_of %d), replay replay_of %d", a.ID, a.ReplayOf, b.ReplayOf)
	}
	if string(a.ReqBody) != "0123" || !a.ReqTruncated || string(a.RespBody) != "abcd" || !a.RespTruncated {
		t.Errorf("cap not applied: %+v", a)
	}
}

func TestHARImportRefusals(t *testing.T) {
	_, ts := harServer(t, capture.NewRingStore(10))
	for name, body := range map[string]string{
		"not json":     "hello",
		"no entries":   `{"log":{"version":"1.2"}}`,
		"wrong type":   `{"log":{"entries":{}}}`,
		"null entries": `{"log":{"entries":null}}`,
		"bad entry":    `{"log":{"entries":[{},1]}}`,
		"log not obj":  `{"log":[]}`,
		"cut off":      `{"log":{"entries":[{}`,
	} {
		if code, _, raw := importHAR(t, ts, []byte(body)); code != 400 {
			t.Errorf("%s: %d %s", name, code, raw)
		}
	}

	// Entries that are not http(s) are skipped and reported.
	doc := `{"log":{"version":"1.2","creator":{"name":"x","version":"1"},"entries":[
	 {"startedDateTime":"2026-01-01T00:00:00Z","time":1,"request":{"method":"GET","url":"ws://a/b","httpVersion":"","headers":[],"queryString":[],"cookies":[],"headersSize":-1,"bodySize":0},"response":{"status":101,"statusText":"","httpVersion":"","headers":[],"cookies":[],"content":{"size":0,"mimeType":""},"redirectURL":"","headersSize":-1,"bodySize":0},"cache":{},"timings":{"send":0,"wait":0,"receive":0}},
	 {"startedDateTime":"2026-01-01T00:00:01Z","time":1,"request":{"method":"GET","url":"https://a/b","httpVersion":"","headers":[],"queryString":[],"cookies":[],"headersSize":-1,"bodySize":0},"response":{"status":200,"statusText":"","httpVersion":"","headers":[],"cookies":[],"content":{"size":0,"mimeType":""},"redirectURL":"","headersSize":-1,"bodySize":0},"cache":{},"timings":{"send":0,"wait":0,"receive":0}}
	]}}`
	code, res, raw := importHAR(t, ts, []byte(doc))
	if code != 200 || res.Imported != 1 || res.Skipped != 1 || len(res.Errors) != 1 || res.Errors[0].Index != 0 {
		t.Fatalf("%d %s", code, raw)
	}

	defer func(b int64, n int) { maxImportBytes, maxImportEntries = b, n }(maxImportBytes, maxImportEntries)
	maxImportEntries = 1
	if code, _, raw := importHAR(t, ts, []byte(doc)); code != http.StatusRequestEntityTooLarge {
		t.Errorf("too many entries: %d %s", code, raw)
	}
	maxImportBytes = 100
	if code, _, raw := importHAR(t, ts, []byte(doc)); code != http.StatusRequestEntityTooLarge {
		t.Errorf("too large: %d %s", code, raw)
	}
}

func TestHARRoutesNeedToken(t *testing.T) {
	_, ts := newTokenAPI(t)
	for _, r := range []struct{ method, path string }{{"GET", "/api/export.har"}, {"POST", "/api/import.har"}} {
		req, _ := http.NewRequest(r.method, ts.URL+r.path, strings.NewReader("{}"))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s without token: %d", r.method, r.path, resp.StatusCode)
		}
	}
}

// An over-limit file of tiny entries is refused as soon as the count passes
// the limit, without decoding the whole entries array first.
func TestHARImportStopsAtEntryLimit(t *testing.T) {
	s, _ := harServer(t, capture.NewRingStore(10))
	defer func(n int) { maxImportEntries = n }(maxImportEntries)
	maxImportEntries = 10

	body := []byte(`{"log":{"entries":[{}` + strings.Repeat(`,{}`, 99_999) + `]}}`)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	req := httptest.NewRequest("POST", "http://127.0.0.1/api/import.har", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	runtime.ReadMemStats(&after)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if grew := after.TotalAlloc - before.TotalAlloc; grew > 16<<20 {
		t.Errorf("refusing %d tiny entries allocated %d MiB", 100_000, grew>>20)
	}
	if store := s.Store; len(store.List(0)) != 0 {
		t.Error("nothing should be imported")
	}
}

// WriteHAR is the export endpoint's body without a request: the record
// command and a HAR written on shutdown use it.
func TestWriteHAR(t *testing.T) {
	for name, open := range harStores() {
		t.Run(name, func(t *testing.T) {
			store := open(t)
			record(store, "GET", "http://a.test/one", nil, 200, http.Header{"Content-Type": {"text/plain"}}, []byte("one"))
			tcp := store.BeginStream(capture.KindTCP, "tcp", "db.internal:5432", capture.StreamInfo{})
			store.Finish(tcp)
			record(store, "POST", "https://b.test/two", []byte("x=1"), 201, http.Header{}, nil)

			var buf bytes.Buffer
			st, err := WriteHAR(&buf, store, capture.Query{})
			if err != nil {
				t.Fatal(err)
			}
			if st.Entries != 2 || st.Skipped != 1 {
				t.Fatalf("stats %+v", st)
			}
			if err := har.Validate(buf.Bytes()); err != nil {
				t.Fatal(err)
			}
			var f har.File
			if err := json.Unmarshal(buf.Bytes(), &f); err != nil {
				t.Fatal(err)
			}
			if len(f.Log.Entries) != 2 || f.Log.Entries[0].Request.URL != "http://a.test/one" || !strings.Contains(f.Log.Comment, "1 raw TCP") {
				t.Fatalf("log %+v", f.Log)
			}

			st, err = WriteHAR(io.Discard, store, capture.Query{Filter: capture.Filter{Host: "b.test"}})
			if err != nil || st.Entries != 1 {
				t.Fatalf("filtered: %+v %v", st, err)
			}
		})
	}
}
