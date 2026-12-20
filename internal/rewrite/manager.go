package rewrite

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bowen/peeling-machine/internal/filewatch"
)

// ErrConflict is returned by Put when the rules changed since the version
// the caller read.
var ErrConflict = errors.New("rewrite rules changed since they were read")

// ValidationError is a rule set Put refused; nothing was changed.
type ValidationError struct{ Err error }

func (e *ValidationError) Error() string { return e.Err.Error() }
func (e *ValidationError) Unwrap() error { return e.Err }

// Manager holds the active rewrite rules. Rules come from a file
// (FromFile: hot-reloaded on change, written back by Put) or live in memory
// (NewManager). Reads are lock-free; every change swaps in a new immutable
// rule set and bumps Version. A nil *Manager has no rules.
type Manager struct {
	cur  atomic.Pointer[ruleState]
	seq  atomic.Uint64
	mu   sync.Mutex // serializes Put for an in-memory manager
	fw   *filewatch.Watcher
	path string
}

type ruleState struct {
	rules   []Rule
	version uint64
}

// NewManager returns a manager with no rules and no file: Put changes the
// rules in memory only.
func NewManager() *Manager {
	m := newManager("")
	m.set(nil)
	return m
}

// FromFile loads rules from path and reloads them when the file changes
// (every interval; 0 means filewatch.DefaultInterval). A file that does not
// exist yet means no rules; Put creates it. A broken file fails here, and a
// broken edit later keeps the previous rules (warned about once).
func FromFile(path string, interval time.Duration, log *slog.Logger) (*Manager, error) {
	m := newManager(path)
	m.fw = filewatch.New(path, "rewrites", interval, log, func() error {
		raw, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			m.set(nil)
			return nil
		}
		if err != nil {
			return err
		}
		rules, err := ParseFile(raw)
		if err != nil {
			return err
		}
		m.set(rules)
		return nil
	})
	if err := m.fw.Reload(); err != nil {
		return nil, err
	}
	m.fw.Start()
	return m, nil
}

// newManager starts the version counter at a random point, so versions
// from before a restart don't match this process's by chance (a client
// holding one gets ErrConflict instead of overwriting). Below 2^52, so
// versions stay exact as JSON numbers in JavaScript.
func newManager(path string) *Manager {
	m := &Manager{path: path}
	m.seq.Store(rand.Uint64N(1 << 52))
	return m
}

func (m *Manager) set(rules []Rule) {
	m.cur.Store(&ruleState{rules: rules, version: m.seq.Add(1)})
}

// Stop ends the file watcher, if any. The rules stay in effect.
func (m *Manager) Stop() {
	if m != nil && m.fw != nil {
		m.fw.Stop()
	}
}

// Path is the rules file, or "" when the rules live in memory.
func (m *Manager) Path() string {
	if m == nil {
		return ""
	}
	return m.path
}

// Rules returns a copy of the active rules and their version.
func (m *Manager) Rules() ([]Rule, uint64) {
	if m == nil {
		return []Rule{}, 0
	}
	st := m.cur.Load()
	out := make([]Rule, len(st.rules))
	for i := range st.rules {
		out[i] = st.rules[i].clone()
	}
	return out, st.version
}

// Match returns the plan for req (nil when no enabled rule matches). Call
// it once per exchange, before anything rewrites req.
func (m *Manager) Match(req *http.Request) *Plan {
	if m == nil {
		return nil
	}
	st := m.cur.Load()
	if len(st.rules) == 0 {
		return nil
	}
	return match(st.rules, TargetOf(req))
}

// Put validates rules and makes them the active set, writing them to the
// rules file first when there is one (so the file stays the source of
// truth). ifVersion, when non-zero, must be the current version, or Put
// returns ErrConflict. A *ValidationError means nothing changed.
func (m *Manager) Put(rules []Rule, ifVersion uint64) ([]Rule, uint64, error) {
	valid, err := Validate(rules)
	if err != nil {
		return nil, 0, &ValidationError{Err: err}
	}
	apply := func() error {
		if ifVersion != 0 && ifVersion != m.cur.Load().version {
			return ErrConflict
		}
		if m.fw != nil {
			if err := writeFile(m.path, valid); err != nil {
				return err
			}
		}
		m.set(valid)
		return nil
	}
	if m.fw != nil {
		err = m.fw.Update(apply)
	} else {
		m.mu.Lock()
		err = apply()
		m.mu.Unlock()
	}
	if err != nil {
		return nil, 0, err
	}
	out, v := m.Rules()
	return out, v, nil
}

// writeFile replaces path atomically (temp file + rename), so the watcher
// never reads a half-written file.
func writeFile(path string, rules []Rule) error {
	if rules == nil {
		rules = []Rule{}
	}
	b, err := json.MarshalIndent(File{Rules: rules}, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	mode := os.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".rewrites-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	// Flushed before the rename: after a crash the rename may survive
	// while unsynced data doesn't, leaving an empty rules file (a startup
	// error) in place of the old one.
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
