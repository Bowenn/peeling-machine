package decode

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"math/rand/v2"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bowen/peeling-machine/internal/capture"
	"github.com/bowen/peeling-machine/internal/filewatch"
)

// ErrConflict is returned by Put when the protocols changed since the
// version the caller read.
var ErrConflict = errors.New("protocols changed since they were read")

// ValidationError is a protocol set Put refused; nothing was changed.
type ValidationError struct{ Err error }

func (e *ValidationError) Error() string { return e.Err.Error() }
func (e *ValidationError) Unwrap() error { return e.Err }

// Manager holds the active protocols. They come from a file (FromFile:
// hot-reloaded on change, written back by Put) or live in memory
// (NewManager). Reads are lock-free; every change swaps in a new immutable
// set and bumps Version. A nil *Manager has no protocols.
type Manager struct {
	cur  atomic.Pointer[state]
	seq  atomic.Uint64
	mu   sync.Mutex // serializes Put for an in-memory manager
	fw   *filewatch.Watcher
	path string
}

type state struct {
	protocols []Protocol
	version   uint64
}

// NewManager returns a manager with no protocols and no file: Put changes
// them in memory only.
func NewManager() *Manager {
	m := newManager("")
	m.set(nil)
	return m
}

// FromFile loads protocols from path and reloads them when the file changes
// (every interval; 0 means filewatch.DefaultInterval). A file that does not
// exist yet means no protocols; Put creates it. A broken file fails here,
// and a broken edit later keeps the previous set (warned about once).
func FromFile(path string, interval time.Duration, log *slog.Logger) (*Manager, error) {
	m := newManager(path)
	m.fw = filewatch.New(path, "protocols", interval, log, func() error {
		raw, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			m.set(nil)
			return nil
		}
		if err != nil {
			return err
		}
		ps, err := ParseFile(raw)
		if err != nil {
			return err
		}
		m.set(ps)
		return nil
	})
	if err := m.fw.Reload(); err != nil {
		return nil, err
	}
	m.fw.Start()
	return m, nil
}

// newManager starts the version counter at a random point below 2^52, as
// rewrite.Manager does, so a version from before a restart doesn't match
// by chance and versions stay exact as JavaScript numbers.
func newManager(path string) *Manager {
	m := &Manager{path: path}
	m.seq.Store(rand.Uint64N(1 << 52))
	return m
}

func (m *Manager) set(ps []Protocol) {
	m.cur.Store(&state{protocols: ps, version: m.seq.Add(1)})
}

// Stop ends the file watcher, if any. The protocols stay in effect.
func (m *Manager) Stop() {
	if m != nil && m.fw != nil {
		m.fw.Stop()
	}
}

// Check reloads the file now if it changed (one poll tick), for tests.
func (m *Manager) Check() {
	if m != nil && m.fw != nil {
		m.fw.Check()
	}
}

// Path is the protocols file, or "" when they live in memory.
func (m *Manager) Path() string {
	if m == nil {
		return ""
	}
	return m.path
}

// Protocols returns a copy of the active protocols and their version.
func (m *Manager) Protocols() ([]Protocol, uint64) {
	if m == nil {
		return []Protocol{}, 0
	}
	st := m.cur.Load()
	out := make([]Protocol, len(st.protocols))
	for i := range st.protocols {
		out[i] = st.protocols[i].clone()
	}
	return out, st.version
}

// Decode decodes ex with the active protocols (see the package function).
func (m *Manager) Decode(ex *capture.Exchange) *Result {
	if m == nil {
		return nil
	}
	return Decode(m.cur.Load().protocols, ex)
}

// Put validates protocols and makes them the active set, writing them to
// the file first when there is one (so the file stays the source of
// truth). ifVersion, when non-zero, must be the current version, or Put
// returns ErrConflict. A *ValidationError means nothing changed.
func (m *Manager) Put(ps []Protocol, ifVersion uint64) ([]Protocol, uint64, error) {
	valid, err := Validate(ps)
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
	out, v := m.Protocols()
	return out, v, nil
}

func writeFile(path string, ps []Protocol) error {
	if ps == nil {
		ps = []Protocol{}
	}
	b, err := json.MarshalIndent(File{Protocols: ps}, "", "  ")
	if err != nil {
		return err
	}
	return filewatch.WriteFile(path, append(b, '\n'))
}
