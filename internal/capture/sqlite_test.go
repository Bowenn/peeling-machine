package capture

import (
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestSQLiteSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "captures.db")
	s, err := OpenSQLite(path, SQLiteOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var want []uint64
	for i := range 3 {
		ex := s.Begin("https", fakeReq("POST", fmt.Sprintf("https://example.com/%d", i)))
		s.SetReqBody(ex, []byte("in"), 1<<20)
		s.SetResponseHead(ex, 200, sseHeader())
		s.UpdateRespBody(ex, []byte("data: 1\n\n"), 1<<20)
		s.SetResponse(ex, &http.Response{StatusCode: 200, Header: sseHeader()}, []byte("data: 1\n\n"), 1<<20)
		s.Finish(ex)
		want = append([]uint64{ex.ID}, want...)
	}
	// Close saves what is still queued: no Flush first.
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s2 := openTestSQLite(t, path, SQLiteOptions{})
	got := s2.List(0)
	if !slices.Equal(ids(got), want) {
		t.Fatalf("after restart: %v, want %v", ids(got), want)
	}
	ex := got[0]
	if ex.State != StateDone || string(ex.ReqBody) != "in" || string(ex.RespBody) != "data: 1\n\n" ||
		len(ex.RespTiming) == 0 || ex.RespHeaders.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("restored exchange: %+v", ex)
	}
	if next := finish(s2, "GET", "http://after/"); next.ID <= want[0] {
		t.Fatalf("id %d after restart reuses an old one (max %d)", next.ID, want[0])
	}

	// An id handed to an exchange that was never saved (in flight at
	// shutdown) is not handed out again by the next run.
	inFlight := s2.Begin("http", fakeReq("GET", "http://in-flight/"))
	s2.SetReqBody(inFlight, nil, 0)
	s2.Close()
	s2 = openTestSQLite(t, path, SQLiteOptions{})
	if next := finish(s2, "GET", "http://after-in-flight/"); next.ID <= inFlight.ID {
		t.Fatalf("id %d reuses the unsaved in-flight id %d", next.ID, inFlight.ID)
	}

	// Ids keep counting after Clear, even across a restart.
	last := finish(s2, "GET", "http://last/")
	s2.Flush()
	if err := s2.Clear(); err != nil {
		t.Fatal(err)
	}
	s2.Close()
	s3 := openTestSQLite(t, path, SQLiteOptions{})
	if l := s3.List(0); len(l) != 0 {
		t.Fatalf("clear did not persist: %v", ids(l))
	}
	if next := finish(s3, "GET", "http://x/"); next.ID <= last.ID {
		t.Fatalf("id %d after clear + restart, want > %d", next.ID, last.ID)
	}
}

func TestSQLiteFileModes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new", "dir")
	path := filepath.Join(dir, "captures.db")
	s := openTestSQLite(t, path, SQLiteOptions{})
	finish(s, "GET", "http://a/")
	s.Flush()
	mode := func(p string) os.FileMode {
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		return st.Mode().Perm()
	}
	if m := mode(dir); m != 0o700 {
		t.Errorf("directory mode %o, want 700", m)
	}
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if m := mode(p); m != 0o600 {
			t.Errorf("%s mode %o, want 600", filepath.Base(p), m)
		}
	}
	s.Close()

	// An existing file that is too open is tightened.
	loose := filepath.Join(t.TempDir(), "loose.db")
	if err := os.WriteFile(loose, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	os.Chmod(loose, 0o644)
	openTestSQLite(t, loose, SQLiteOptions{})
	if m := mode(loose); m != 0o600 {
		t.Errorf("existing file mode %o, want 600", m)
	}
}

func TestSQLiteMaxAge(t *testing.T) {
	s := openTestSQLite(t, filepath.Join(t.TempDir(), "c.db"), SQLiteOptions{MaxAge: time.Hour})
	old := s.Begin("http", fakeReq("GET", "http://old/"))
	old.StartedAt = time.Now().Add(-2 * time.Hour)
	s.Finish(old)
	fresh := finish(s, "GET", "http://fresh/")
	s.Flush()
	if l := s.List(0); !slices.Equal(ids(l), []uint64{fresh.ID}) {
		t.Fatalf("after age retention: %v, want only %d", ids(l), fresh.ID)
	}
}

func TestSQLiteRefusesNewerSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.db")
	s := openTestSQLite(t, path, SQLiteOptions{})
	s.Close()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA user_version = 99`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if s, err := OpenSQLite(path, SQLiteOptions{}); err == nil {
		s.Close()
		t.Fatal("opened a database from a newer schema")
	}
}

// A database that stops answering must not slow the proxy path: recording
// returns at once, everything stays readable from memory, and once the
// queue is full the oldest queued exchanges are dropped instead of waited
// for.
func TestSQLiteSlowDatabaseNeverStallsRecording(t *testing.T) {
	gate := make(chan struct{})
	entered := make(chan struct{}, 1)
	s := openTestSQLite(t, filepath.Join(t.TempDir(), "c.db"), SQLiteOptions{
		MaxPending: 500,
		beforeWrite: func() {
			select {
			case entered <- struct{}{}:
			default:
			}
			<-gate
		},
	})

	first := finish(s, "GET", "http://first/")
	<-entered // the writer is now stuck on the first batch

	const n = 2000
	body := make([]byte, 4096)
	start := time.Now()
	var worst time.Duration
	for i := range n {
		t0 := time.Now()
		ex := s.Begin("http", fakeReq("GET", fmt.Sprintf("http://slow/%d", i)))
		s.SetReqBody(ex, body, 1<<20)
		s.SetResponseHead(ex, 200, http.Header{})
		s.SetResponse(ex, &http.Response{StatusCode: 200, Header: http.Header{}}, body, 1<<20)
		s.Finish(ex)
		worst = max(worst, time.Since(t0))
	}
	total := time.Since(start)
	if worst > 100*time.Millisecond || total > 5*time.Second {
		t.Fatalf("recording waited on the database: worst %v, total %v for %d exchanges", worst, total, n)
	}

	// Reads still work while the writer is stuck: the queue is searchable.
	p, err := s.Search(Query{Filter: Filter{Host: "slow"}, Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if p.Total != 500 {
		t.Fatalf("queued and searchable: %d, want the 500 the queue holds", p.Total)
	}
	if got, ok := s.Get(first.ID); !ok || got.State != StateDone {
		t.Fatalf("the exchange being written is not readable: %v %v", got, ok)
	}
	if d := s.Dropped(); d != n-500 {
		t.Fatalf("dropped %d, want %d", d, n-500)
	}

	close(gate)
	s.Flush()
	p, _ = s.Search(Query{})
	if p.Total != 501 {
		t.Fatalf("written after the database recovered: %d, want 501", p.Total)
	}
	s.mu.RLock()
	left := len(s.mem)
	s.mu.RUnlock()
	if left != 0 {
		t.Fatalf("%d exchanges still held in memory after flush", left)
	}
}

// BenchmarkRecord compares one full exchange lifecycle on each store. With
// SQLite the cost is the in-memory queue, not the disk.
func BenchmarkRecord(b *testing.B) {
	body := make([]byte, 2048)
	run := func(b *testing.B, s Store) {
		req := fakeReq("GET", "http://bench/")
		b.ReportAllocs()
		for b.Loop() {
			ex := s.Begin("http", req)
			s.SetReqBody(ex, body, 1<<20)
			s.SetResponseHead(ex, 200, http.Header{})
			s.SetResponse(ex, &http.Response{StatusCode: 200, Header: http.Header{}}, body, 1<<20)
			s.Finish(ex)
		}
	}
	b.Run("ring", func(b *testing.B) { run(b, NewRingStore(1000)) })
	b.Run("sqlite", func(b *testing.B) {
		s, err := OpenSQLite(filepath.Join(b.TempDir(), "c.db"), SQLiteOptions{})
		if err != nil {
			b.Fatal(err)
		}
		defer s.Close()
		run(b, s)
	})
}

// A database from before A5 (schema v1: no kind, no messages) is migrated
// in place: its rows read as http and new streams are stored next to them.
func TestSQLiteMigratesV1(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.db")
	writeV1(t, path)

	s := openTestSQLite(t, path, SQLiteOptions{})
	old, ok := s.Get(7)
	if !ok || old.Kind != KindHTTP || string(old.RespBody) != "hi" {
		t.Fatalf("v1 row after migration: %+v %v", old, ok)
	}
	ex := s.BeginStream(KindTCP, "tcp", "a:1", StreamInfo{})
	s.OpenStream(ex, KindTCP)
	s.AddStreamData(ex, FromClient, 2, []Message{{Size: 2, Data: []byte("hi")}}, MessageLimit{})
	s.Finish(ex)
	s.Flush()
	if ex.ID <= 7 {
		t.Fatalf("id %d after a v1 database with id 7", ex.ID)
	}
	for _, c := range []struct {
		kind string
		want []uint64
	}{{"http", []uint64{7}}, {"tcp", []uint64{ex.ID}}} {
		p, err := s.Search(Query{Filter: Filter{Kind: c.kind}})
		if err != nil || !slices.Equal(ids(p.Exchanges), c.want) {
			t.Fatalf("kind %s after migration: %v %v", c.kind, ids(p.Exchanges), err)
		}
	}
	var v int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil || v != schemaVersion {
		t.Fatalf("user_version %d (%v), want %d", v, err, schemaVersion)
	}
}

// An exchange that finishes while Close runs is either written or
// discarded, never left in the queue after the writer has stopped; and
// Close returns under traffic instead of draining a queue that keeps
// filling.
func TestSQLiteFinishRacingClose(t *testing.T) {
	for i := range 50 {
		s, err := OpenSQLite(filepath.Join(t.TempDir(), fmt.Sprintf("c%d.db", i)), SQLiteOptions{})
		if err != nil {
			t.Fatal(err)
		}
		stop := make(chan struct{})
		finished := make(chan struct{})
		go func() {
			defer close(finished)
			for {
				select {
				case <-stop:
					return
				default:
				}
				ex := s.Begin("http", fakeReq("GET", "http://example.com/"))
				s.SetReqBody(ex, nil, 0)
				s.Finish(ex)
				if i%2 == 1 {
					time.Sleep(50 * time.Microsecond) // let the writer catch up: the queue empties while Close runs
				}
			}
		}()
		time.Sleep(time.Millisecond)
		closed := make(chan struct{})
		go func() { s.Close(); close(closed) }()
		select {
		case <-closed:
		case <-time.After(10 * time.Second):
			t.Fatalf("round %d: Close still draining under traffic", i)
		}
		close(stop)
		<-finished
		s.mu.RLock()
		left := len(s.pending)
		s.mu.RUnlock()
		if left != 0 {
			t.Fatalf("round %d: %d finished exchanges queued after Close, never to be written", i, left)
		}
	}
}

// writeV1 creates a schema v1 database (before A5) at path with one row, id 7.
func writeV1(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	v1 := `CREATE TABLE exchanges (id INTEGER PRIMARY KEY, started_ns INTEGER NOT NULL, method TEXT NOT NULL,
		host TEXT NOT NULL, path TEXT NOT NULL, status INTEGER NOT NULL, error TEXT NOT NULL, resp_ctype TEXT NOT NULL,
		doc BLOB NOT NULL, req_body BLOB, resp_body BLOB);
	CREATE INDEX exchanges_started ON exchanges(started_ns);
	CREATE TABLE meta (key TEXT PRIMARY KEY, value INTEGER NOT NULL);
	PRAGMA user_version = 1;
	PRAGMA journal_mode = WAL; -- as v1 binaries opened it`
	if _, err := db.Exec(v1); err != nil {
		t.Fatal(err)
	}
	doc := `{"id":7,"started_at":"2026-12-01T10:00:00Z","scheme":"http","method":"GET","host":"old.example","path":"/","req_headers":[],"status":200,"state":"done","rev":3}`
	if _, err := db.Exec(`INSERT INTO exchanges VALUES (7, ?, 'GET', 'old.example', '/', 200, '', 'text/plain', ?, NULL, 'hi')`,
		time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC).UnixNano(), doc); err != nil {
		t.Fatal(err)
	}
	db.Close()

}

// Two processes starting on one old database at once: the migration runs
// once, and both open.
func TestSQLiteConcurrentMigration(t *testing.T) {
	for i := range 10 {
		path := filepath.Join(t.TempDir(), fmt.Sprintf("c%d.db", i))
		writeV1(t, path)
		errs := make(chan error, 2)
		for range 2 {
			go func() {
				s, err := OpenSQLite(path, SQLiteOptions{})
				if err == nil {
					s.Close()
				}
				errs <- err
			}()
		}
		for range 2 {
			if err := <-errs; err != nil {
				t.Fatalf("round %d: %v", i, err)
			}
		}
	}
}
