package capture

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite" // pure Go: keeps the single binary CGO-free
)

// SQLiteStore keeps captures in a SQLite database, so history survives a
// restart and can grow past what fits in memory.
//
// The proxy never waits on the database. Exchanges live in memory while in
// flight (they change on every chunk, and holds / streams can last
// minutes), and a finished one goes onto a bounded queue that one writer
// goroutine drains in batches, one transaction per batch. Until its batch
// commits it stays readable from memory, so reads see it the whole time.
// Why persist on Finish rather than write through: an exchange's row is
// written once, final, instead of on every update, and a slow or stuck disk
// costs queue space instead of proxy latency. If the queue overflows
// (MaxPending / MaxPendingBytes) the oldest queued exchanges are dropped and
// counted, never waited for. An exchange still in flight at shutdown is not
// saved.
//
// The database holds decrypted traffic: it is created 0600 in a directory
// created 0700.
type SQLiteStore struct {
	core

	db   *sql.DB
	path string
	opt  SQLiteOptions

	// Guarded by core.mu.
	mem          map[uint64]*Exchange // in flight, or finished and not yet committed
	pending      []*Exchange          // finished, waiting for the writer, oldest first
	pendingBytes int64
	dropped      uint64 // queue overflows since open
	closed       bool

	// writeMu serializes everything that writes the database (the writer's
	// batches and pruning, Clear), so they never contend for SQLite's lock.
	writeMu  sync.Mutex
	rows     int    // approximate row count; under writeMu
	reported uint64 // drops already logged; under writeMu

	// dbMu orders commits against reads: the writer holds it exclusively
	// while it commits a batch and drops it from mem, Search shares it while
	// combining mem with the database, so an exchange is counted once.
	dbMu sync.RWMutex

	wake      chan struct{}
	stop      chan struct{}
	done      chan struct{}
	closeOnce sync.Once
	closeErr  error
}

var _ Store = (*SQLiteStore)(nil)

// SQLiteOptions configures OpenSQLite. Zero values mean the defaults.
type SQLiteOptions struct {
	// MaxRows keeps at most this many exchanges in the database, dropping
	// the oldest. 0: no row limit.
	MaxRows int
	// MaxAge drops exchanges that started longer ago than this. 0: no age
	// limit.
	MaxAge time.Duration
	// MaxPending and MaxPendingBytes bound the finished exchanges waiting to
	// be written (bodies counted in bytes). Past either, the oldest waiting
	// ones are dropped. Defaults: 10000 and 256 MiB.
	MaxPending      int
	MaxPendingBytes int64
	Logger          *slog.Logger

	// beforeWrite, for tests, runs in the writer before each batch.
	beforeWrite func()
}

const (
	defaultMaxPending      = 10000
	defaultMaxPendingBytes = 256 << 20
	writeBatch             = 256
	pruneEvery             = time.Minute
	schemaVersion          = 2
)

const schema = `
CREATE TABLE exchanges (
	id         INTEGER PRIMARY KEY,
	started_ns INTEGER NOT NULL,
	method     TEXT    NOT NULL,
	host       TEXT    NOT NULL,
	path       TEXT    NOT NULL,
	status     INTEGER NOT NULL,
	error      TEXT    NOT NULL,
	resp_ctype TEXT    NOT NULL,
	doc        BLOB    NOT NULL, -- the Exchange as JSON, without its bodies and messages
	req_body   BLOB,
	resp_body  BLOB,
	kind       TEXT    NOT NULL DEFAULT 'http',
	messages   BLOB              -- Exchange.Messages as JSON (stream kinds)
);
CREATE INDEX exchanges_started ON exchanges(started_ns);
CREATE TABLE meta (key TEXT PRIMARY KEY, value INTEGER NOT NULL);
`

// migrations[v] takes a v-1 database to v.
var migrations = map[int]string{
	// A5: exchange kinds (ws, tcp, udp) and their messages.
	2: `ALTER TABLE exchanges ADD COLUMN kind TEXT NOT NULL DEFAULT 'http';
ALTER TABLE exchanges ADD COLUMN messages BLOB;`,
}

// OpenSQLite opens (creating if needed) the capture database at path and
// starts its writer. Ids continue after the highest one ever stored, so they
// stay unique across restarts and Clear.
func OpenSQLite(path string, opt SQLiteOptions) (*SQLiteStore, error) {
	if path == "" {
		return nil, errors.New("empty store path")
	}
	if strings.ContainsRune(path, '?') {
		return nil, fmt.Errorf("store path %q: '?' is not allowed", path)
	}
	if opt.MaxPending <= 0 {
		opt.MaxPending = defaultMaxPending
	}
	if opt.MaxPendingBytes <= 0 {
		opt.MaxPendingBytes = defaultMaxPendingBytes
	}
	if opt.Logger == nil {
		opt.Logger = slog.Default()
	}
	if err := createPrivate(path); err != nil {
		return nil, err
	}
	dsn := path + "?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	db.SetMaxOpenConns(4)
	s := &SQLiteStore{
		db:   db,
		path: path,
		opt:  opt,
		mem:  map[uint64]*Exchange{},
		wake: make(chan struct{}, 1),
		stop: make(chan struct{}),
		done: make(chan struct{}),
	}
	s.core.init(s, opt.Logger)
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var last int64
	if err := db.QueryRow(`SELECT max(coalesce((SELECT max(id) FROM exchanges), 0),
		coalesce((SELECT value FROM meta WHERE key = 'last_id'), 0))`).Scan(&last); err != nil {
		db.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	s.nextID.Store(uint64(last))
	if err := db.QueryRow(`SELECT count(*) FROM exchanges`).Scan(&s.rows); err != nil {
		db.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	s.prune()
	go s.run()
	return s, nil
}

// createPrivate creates path's directory (0700) and the file (0600) before
// SQLite does, and tightens an existing file. SQLite gives its -wal and -shm
// files the database file's mode. An existing directory is left as it is:
// it may be shared, like /tmp.
func createPrivate(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("store directory: %w", err)
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return fmt.Errorf("store file: %w", err)
	}
	f.Close()
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Chmod(p, 0o600); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("store file: %w", err)
		}
	}
	return nil
}

func (s *SQLiteStore) migrate() error {
	var v int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	switch {
	case v == schemaVersion:
		return nil
	case v > schemaVersion:
		return fmt.Errorf("capture database schema v%d is newer than this binary (v%d)", v, schemaVersion)
	}
	// Another process may be opening the same file. BEGIN IMMEDIATE takes
	// the write lock before the version is read again, so only one of them
	// creates or migrates the schema; database/sql's Begin is deferred and
	// would let both read the old version.
	ctx := context.Background()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return err
	}
	done := false
	defer func() {
		if !done {
			conn.ExecContext(ctx, `ROLLBACK`)
		}
	}()
	if err := conn.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	switch {
	case v == schemaVersion:
		return nil // the other process did it
	case v > schemaVersion:
		return fmt.Errorf("capture database schema v%d is newer than this binary (v%d)", v, schemaVersion)
	case v == 0:
		if _, err := conn.ExecContext(ctx, schema); err != nil {
			return fmt.Errorf("create schema: %w", err)
		}
	default:
		for next := v + 1; next <= schemaVersion; next++ {
			if _, err := conn.ExecContext(ctx, migrations[next]); err != nil {
				return fmt.Errorf("migrate schema v%d to v%d: %w", next-1, next, err)
			}
		}
	}
	if _, err := conn.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion)); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return err
	}
	done = true
	return nil
}

// Path is the database file.
func (s *SQLiteStore) Path() string { return s.path }

// Dropped counts finished exchanges that were never saved because the
// write queue overflowed or a write failed.
func (s *SQLiteStore) Dropped() uint64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.dropped
}

func (s *SQLiteStore) publishedLocked(ex *Exchange) {
	if !s.closed {
		s.mem[ex.ID] = ex
	}
}

// finishedLocked queues ex for the writer. It never blocks: past the queue
// bounds the oldest queued exchange is dropped instead.
func (s *SQLiteStore) finishedLocked(ex *Exchange) {
	if _, ok := s.mem[ex.ID]; !ok {
		return // cleared while in flight
	}
	if s.closed {
		delete(s.mem, ex.ID)
		return
	}
	s.pending = append(s.pending, ex)
	s.pendingBytes += exchangeSize(ex)
	for len(s.pending) > 1 && (len(s.pending) > s.opt.MaxPending || s.pendingBytes > s.opt.MaxPendingBytes) {
		old := s.pending[0]
		s.pending[0] = nil
		s.pending = s.pending[1:]
		s.pendingBytes -= exchangeSize(old)
		delete(s.mem, old.ID)
		s.dropped++
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func exchangeSize(ex *Exchange) int64 {
	n := int64(len(ex.ReqBody)+len(ex.RespBody)) + 1024
	for _, m := range ex.Messages {
		n += int64(len(m.Data)) + 64
	}
	return n
}

func (s *SQLiteStore) run() {
	defer close(s.done)
	t := time.NewTicker(pruneEvery)
	defer t.Stop()
	for {
		select {
		case <-s.wake:
			s.drain()
		case <-t.C:
			s.writeMu.Lock()
			s.pruneLocked()
			s.writeMu.Unlock()
		case <-s.stop:
			s.drain()
			return
		}
	}
}

// drain writes queued exchanges until the queue is empty.
func (s *SQLiteStore) drain() {
	for {
		s.writeMu.Lock()
		n, err := s.writeBatch()
		if n > 0 {
			s.pruneLocked()
		}
		s.reportLocked(err)
		s.writeMu.Unlock()
		if n == 0 {
			return
		}
	}
}

// writeBatch takes up to writeBatch queued exchanges and commits them in one
// transaction. Caller holds writeMu.
func (s *SQLiteStore) writeBatch() (int, error) {
	s.mu.Lock()
	n := min(len(s.pending), writeBatch)
	batch := make([]*Exchange, n)
	for i := range n {
		batch[i] = snapshot(s.pending[i])
		s.pendingBytes -= exchangeSize(s.pending[i])
		s.pending[i] = nil
	}
	s.pending = s.pending[n:]
	if len(s.pending) == 0 {
		s.pending = nil // let the backing array go
	}
	s.mu.Unlock()
	if n == 0 {
		return 0, nil
	}
	if s.opt.beforeWrite != nil {
		s.opt.beforeWrite()
	}
	tx, err := s.insert(batch)
	// Commit and the removal from memory happen under dbMu as one step, so
	// a Search sees each exchange exactly once. Whether it committed or not,
	// the batch leaves memory: on failure it is counted as dropped rather
	// than kept forever.
	s.dbMu.Lock()
	if err == nil {
		if err = tx.Commit(); err != nil {
			tx.Rollback()
		}
	}
	s.mu.Lock()
	for _, ex := range batch {
		delete(s.mem, ex.ID)
	}
	if err != nil {
		s.dropped += uint64(n)
	}
	s.mu.Unlock()
	s.dbMu.Unlock()
	if err == nil {
		s.rows += n
	}
	return n, err
}

// insert writes batch in a transaction and returns it uncommitted (rolled
// back on error).
func (s *SQLiteStore) insert(batch []*Exchange) (*sql.Tx, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	if err := insertRows(tx, batch, s.nextID.Load()); err != nil {
		tx.Rollback()
		return nil, err
	}
	return tx, nil
}

// insertRows writes batch and raises meta.last_id to issued, the highest id
// handed out so far (not just written): exchanges in flight or dropped never
// get a row, and their ids must not come back after a restart.
func insertRows(tx *sql.Tx, batch []*Exchange, issued uint64) error {
	stmt, err := tx.Prepare(`INSERT OR REPLACE INTO exchanges
		(id, started_ns, method, host, path, status, error, resp_ctype, doc, req_body, resp_body, kind, messages)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	maxID := issued
	for _, ex := range batch {
		doc := *ex
		doc.ReqBody, doc.RespBody, doc.Messages = nil, nil, nil // own columns; RespTiming stays in the doc
		b, err := json.Marshal(&doc)
		if err != nil {
			return err
		}
		var msgs []byte
		if len(ex.Messages) > 0 {
			if msgs, err = json.Marshal(ex.Messages); err != nil {
				return err
			}
		}
		if _, err := stmt.Exec(int64(ex.ID), ex.StartedAt.UnixNano(), ex.Method, ex.Host, ex.Path, ex.Status,
			ex.Error, ex.RespHeaders.Get("Content-Type"), b, ex.ReqBody, ex.RespBody, KindOf(ex), msgs); err != nil {
			return err
		}
		maxID = max(maxID, ex.ID)
	}
	return saveLastID(tx, maxID)
}

func saveLastID(db interface {
	Exec(string, ...any) (sql.Result, error)
}, id uint64) error {
	_, err := db.Exec(`INSERT INTO meta (key, value) VALUES ('last_id', ?)
		ON CONFLICT (key) DO UPDATE SET value = max(value, excluded.value)`, int64(id))
	return err
}

// reportLocked logs write failures and new queue overflows. It runs in the
// writer, so the proxy path never does I/O for it. Caller holds writeMu.
func (s *SQLiteStore) reportLocked(err error) {
	if err != nil {
		s.log.Error("capture store: write failed; exchanges dropped", "path", s.path, "err", err)
	}
	s.mu.RLock()
	d := s.dropped
	s.mu.RUnlock()
	if d > s.reported {
		if err == nil {
			s.log.Warn("capture store: database too slow, exchanges dropped from the write queue",
				"path", s.path, "dropped", d-s.reported, "dropped_total", d)
		}
		s.reported = d
	}
}

func (s *SQLiteStore) prune() {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.pruneLocked()
}

// pruneLocked applies retention. Caller holds writeMu.
func (s *SQLiteStore) pruneLocked() {
	del := func(q string, args ...any) {
		res, err := s.db.Exec(q, args...)
		if err != nil {
			s.log.Error("capture store: retention failed", "path", s.path, "err", err)
			return
		}
		if n, err := res.RowsAffected(); err == nil {
			s.rows -= int(n)
		}
	}
	if s.opt.MaxAge > 0 {
		del(`DELETE FROM exchanges WHERE started_ns < ?`, time.Now().Add(-s.opt.MaxAge).UnixNano())
	}
	if s.opt.MaxRows > 0 && s.rows > s.opt.MaxRows {
		del(`DELETE FROM exchanges WHERE id <= (SELECT id FROM exchanges ORDER BY id DESC LIMIT 1 OFFSET ?)`, s.opt.MaxRows)
	}
}

// Flush waits until every exchange finished so far is written (or
// dropped). For tests and shutdown; the proxy never calls it.
func (s *SQLiteStore) Flush() {
	s.drain()
}

func (s *SQLiteStore) List(limit int) []*Exchange {
	p, err := s.Search(Query{Limit: limit})
	if err != nil {
		s.log.Error("capture store: list failed", "path", s.path, "err", err)
	}
	return p.Exchanges
}

// Search combines the in-memory exchanges (in flight, or not yet written)
// with the database. The filter's cheap fields (ids, time, method, status,
// state, has_body, error) become SQL; host globs and substrings are checked in Go with the
// same Matcher the ring uses, so both stores agree.
func (s *SQLiteStore) Search(q Query) (Page, error) {
	m, err := q.compile()
	if err != nil {
		return Page{}, err
	}
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()

	s.mu.RLock()
	var hits []*Exchange
	for _, ex := range s.mem {
		if q.inRange(ex.ID) && m.Match(ex) {
			hits = append(hits, ex)
		}
	}
	mp := pageOf(hits, q)
	s.mu.RUnlock()

	dp, err := s.searchDB(q, m)
	if err != nil {
		return Page{}, err
	}
	out := Page{Total: mp.Total + dp.Total, Exchanges: append(mp.Exchanges, dp.Exchanges...)}
	slices.SortFunc(out.Exchanges, func(a, b *Exchange) int {
		switch {
		case a.ID > b.ID:
			return -1
		case a.ID < b.ID:
			return 1
		}
		return 0
	})
	if q.Limit > 0 && len(out.Exchanges) > q.Limit {
		out.Exchanges = out.Exchanges[:q.Limit]
	}
	return out, nil
}

func (s *SQLiteStore) searchDB(q Query, m *Matcher) (Page, error) {
	var where []string
	var args []any
	cond := func(c string, a ...any) {
		where = append(where, c)
		args = append(args, a...)
	}
	if q.BeforeID > 0 {
		cond("id < ?", int64(q.BeforeID))
	}
	if q.AfterID > 0 {
		cond("id > ?", int64(q.AfterID))
	}
	m.sqlConds(cond)
	w := ""
	if len(where) > 0 {
		w = " WHERE " + strings.Join(where, " AND ")
	}
	bodies := "req_body, resp_body, messages"
	if q.NoBodies {
		bodies = "length(req_body), length(resp_body)"
	}
	limit := q.Limit
	if limit <= 0 {
		limit = -1 // SQLite: no limit
	}

	ctx := context.Background()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Page{}, err
	}
	defer tx.Rollback()

	var p Page
	if !m.needsScan() {
		if err := tx.QueryRow("SELECT count(*) FROM exchanges"+w, args...).Scan(&p.Total); err != nil {
			return Page{}, err
		}
		p.Exchanges, err = s.loadRows(tx, q, "SELECT doc, "+bodies+" FROM exchanges"+w+" ORDER BY id DESC LIMIT ?", append(args, limit)...)
		return p, err
	}

	// Scan the narrowed candidates' small columns, match in Go, then load
	// the page's rows.
	rows, err := tx.Query("SELECT id, started_ns, method, host, path, status, error, resp_ctype, coalesce(length(resp_body), 0), kind FROM exchanges"+w+" ORDER BY id DESC", args...)
	if err != nil {
		return Page{}, err
	}
	var ids []int64
	for rows.Next() {
		var ex Exchange
		var id, started int64
		var ctype string
		if err := rows.Scan(&id, &started, &ex.Method, &ex.Host, &ex.Path, &ex.Status, &ex.Error, &ctype, &ex.RespSize, &ex.Kind); err != nil {
			rows.Close()
			return Page{}, err
		}
		ex.State, ex.BodiesOmitted = StateDone, true
		ex.StartedAt = time.Unix(0, started)
		ex.RespHeaders = Header{{"Content-Type", ctype}}
		if !m.Match(&ex) {
			continue
		}
		p.Total++
		if q.Limit <= 0 || len(ids) < q.Limit {
			ids = append(ids, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Page{}, err
	}
	if len(ids) == 0 {
		return p, nil
	}
	list, _ := json.Marshal(ids)
	p.Exchanges, err = s.loadRows(tx, q, "SELECT doc, "+bodies+" FROM exchanges WHERE id IN (SELECT value FROM json_each(?)) ORDER BY id DESC", string(list))
	return p, err
}

// sqlConds adds the conditions SQL can check on the summary columns: kind,
// time, method, status, state, has_body, error, then the same for
// Filter.Query.
// The rest (globs, substrings) is left to Matcher.Match.
func (m *Matcher) sqlConds(cond func(string, ...any)) {
	if len(m.kinds) > 0 {
		a := make([]any, len(m.kinds))
		for i, k := range m.kinds {
			a[i] = k
		}
		cond("kind IN ("+strings.TrimSuffix(strings.Repeat("?,", len(m.kinds)), ",")+")", a...)
	}
	if !m.since.IsZero() {
		cond("started_ns >= ?", m.since.UnixNano())
	}
	if !m.until.IsZero() {
		cond("started_ns < ?", m.until.UnixNano())
	}
	if len(m.methods) > 0 {
		ph := strings.TrimSuffix(strings.Repeat("?,", len(m.methods)), ",")
		a := make([]any, len(m.methods))
		for i, v := range m.methods {
			a[i] = v // HTTP methods are ASCII tokens, so SQL upper() equals strings.ToUpper
		}
		cond("upper(method) IN ("+ph+")", a...)
	}
	if m.hasStatus() {
		cond("status <> 0")
		if len(m.statuses) > 0 {
			ors := make([]string, len(m.statuses))
			a := make([]any, 0, 2*len(m.statuses))
			for i, r := range m.statuses {
				ors[i] = "status BETWEEN ? AND ?"
				a = append(a, r[0], r[1])
			}
			cond("("+strings.Join(ors, " OR ")+")", a...)
		}
		if m.statusMin != 0 {
			cond("status >= ?", m.statusMin)
		}
		if m.statusMax != 0 {
			cond("status <= ?", m.statusMax)
		}
	}
	if m.errored {
		cond("error <> ''")
	}
	if len(m.states) > 0 && !m.matchState(StateDone) {
		cond("0") // rows are written on Finish: every one is done
	}
	if m.hasBody {
		cond("length(resp_body) > 0")
	}
	if m.sub != nil {
		m.sub.sqlConds(cond)
	}
}

func (s *SQLiteStore) loadRows(tx *sql.Tx, q Query, query string, args ...any) ([]*Exchange, error) {
	rows, err := tx.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Exchange
	for rows.Next() {
		var ex *Exchange
		var err error
		if q.NoBodies {
			ex, err = scanSummary(rows)
		} else {
			ex, err = scanExchange(rows)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, ex)
	}
	return out, rows.Err()
}

func scanExchange(row interface{ Scan(...any) error }) (*Exchange, error) {
	var doc, req, resp, msgs []byte
	if err := row.Scan(&doc, &req, &resp, &msgs); err != nil {
		return nil, err
	}
	ex := &Exchange{}
	if err := json.Unmarshal(doc, ex); err != nil {
		return nil, fmt.Errorf("decode stored exchange: %w", err)
	}
	if len(msgs) > 0 {
		if err := json.Unmarshal(msgs, &ex.Messages); err != nil {
			return nil, fmt.Errorf("decode stored messages: %w", err)
		}
	}
	ex.Kind = KindOf(ex)
	ex.ReqBody, ex.RespBody = req, resp
	ex.published = true
	return ex, nil
}

// scanSummary reads a row selected with the body lengths in place of the
// bodies (see BodiesOmitted).
func scanSummary(row interface{ Scan(...any) error }) (*Exchange, error) {
	var doc []byte
	var req, resp sql.NullInt64
	if err := row.Scan(&doc, &req, &resp); err != nil {
		return nil, err
	}
	ex := &Exchange{}
	if err := json.Unmarshal(doc, ex); err != nil {
		return nil, fmt.Errorf("decode stored exchange: %w", err)
	}
	ex.RespTiming = nil
	ex.Kind = KindOf(ex)
	ex.ReqSize, ex.RespSize, ex.BodiesOmitted = int(req.Int64), int(resp.Int64), true
	ex.published = true
	return ex, nil
}

// Get looks in memory first, then in the database. The writer drops an
// exchange from memory only after its row is committed, so it is always in
// one of the two.
func (s *SQLiteStore) Get(id uint64) (*Exchange, bool) {
	s.mu.RLock()
	if ex, ok := s.mem[id]; ok {
		snap := snapshot(ex)
		s.mu.RUnlock()
		return snap, true
	}
	s.mu.RUnlock()
	ex, err := scanExchange(s.db.QueryRow(`SELECT doc, req_body, resp_body, messages FROM exchanges WHERE id = ?`, int64(id)))
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			s.log.Error("capture store: get failed", "path", s.path, "id", id, "err", err)
		}
		return nil, false
	}
	return ex, true
}

// Clear deletes every stored exchange and forgets the in-memory ones. Ids
// keep counting up.
func (s *SQLiteStore) Clear() error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.dbMu.Lock()
	defer s.dbMu.Unlock()
	// The database first: if it fails, nothing is forgotten.
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("clear %s: %w", s.path, err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM exchanges`); err != nil {
		return fmt.Errorf("clear %s: %w", s.path, err)
	}
	if err := saveLastID(tx, s.nextID.Load()); err != nil {
		return fmt.Errorf("clear %s: %w", s.path, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("clear %s: %w", s.path, err)
	}
	s.mu.Lock()
	s.mem = map[uint64]*Exchange{}
	clear(s.pending)
	s.pending = nil
	s.pendingBytes = 0
	s.mu.Unlock()
	s.rows = 0
	return nil
}

// Close writes what is queued, stops the writer and closes the database.
func (s *SQLiteStore) Close() error {
	s.closeOnce.Do(func() {
		// Closed first: from here on Finish discards instead of queueing,
		// so the writer's last drain sees everything that will ever be
		// queued and ends even while traffic goes on.
		s.mu.Lock()
		s.closed = true
		s.mu.Unlock()
		close(s.stop)
		<-s.done
		// Ids handed out to exchanges that are not saved (still in flight,
		// dropped) must not be reused by the next run.
		s.writeMu.Lock()
		if err := saveLastID(s.db, s.nextID.Load()); err != nil {
			s.log.Error("capture store: saving the last id failed", "path", s.path, "err", err)
		}
		s.writeMu.Unlock()
		s.closeErr = s.db.Close()
	})
	return s.closeErr
}
