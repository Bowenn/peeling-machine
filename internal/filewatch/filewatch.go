// Package filewatch reloads a config file when it changes on disk. It polls
// the file's mtime rather than using OS notifications: editors replace files
// in many different ways (rename, truncate, write-through), and a poll sees
// every one of them the same way.
//
// A reload that fails keeps whatever the caller loaded last, so a broken
// edit can't take effect half-way; it is warned about once per broken
// version, and a file that disappears is warned about once per outage.
package filewatch

import (
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// DefaultInterval is how often Start polls the file.
const DefaultInterval = 2 * time.Second

// Watcher polls one file and calls Load when it changes.
type Watcher struct {
	path     string
	what     string // "proxies config", "rewrites", ... for log lines
	interval time.Duration
	log      *slog.Logger
	load     func() error

	mu          sync.Mutex // serializes loads and guards the fields below
	lastMod     int64      // mtime at the last successful load
	failedMod   int64      // mtime of the last version that failed to load
	statFailing bool       // the file can't be stat'ed (warned once per outage)

	stopOnce sync.Once
	stop     chan struct{}
}

// New returns a watcher for path. load reads the file and swaps in what it
// finds; it must keep the previous state when it returns an error. what
// names the file in log lines. The watcher does nothing until Start; call
// Reload first for the initial load.
func New(path, what string, interval time.Duration, log *slog.Logger, load func() error) *Watcher {
	if log == nil {
		log = slog.Default()
	}
	if interval <= 0 {
		interval = DefaultInterval
	}
	return &Watcher{path: path, what: what, interval: interval, log: log, load: load, stop: make(chan struct{})}
}

// Path is the watched file.
func (w *Watcher) Path() string { return w.path }

// Start runs the poll loop on its own goroutine until Stop.
func (w *Watcher) Start() { go w.run() }

// Stop ends the poll loop. Safe to call more than once.
func (w *Watcher) Stop() { w.stopOnce.Do(func() { close(w.stop) }) }

// Reload loads the file now, outside the poll cycle (the initial load, or
// right after the caller wrote the file itself). The mtime is read before
// the file, so an edit racing the load is picked up by the next poll.
func (w *Watcher) Reload() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	var mod int64
	if info, err := os.Stat(w.path); err == nil {
		mod = info.ModTime().UnixNano()
		w.statFailing = false
	} else {
		// Missing from the start (load decides whether that is an error):
		// don't warn about it on the first poll.
		w.statFailing = true
	}
	if err := w.load(); err != nil {
		return err
	}
	w.lastMod = mod
	w.failedMod = 0
	return nil
}

// Update runs f under the watcher's lock, so no poll reload interleaves
// with it. An edit of the file that the poll hasn't loaded yet is loaded
// first, so f decides on the current state (and a version check in f sees
// it). f writes the file and applies what it wrote; when it succeeds the
// file's new mtime counts as loaded, so the next poll doesn't load the
// caller's own write again.
func (w *Watcher) Update(f func() error) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.checkLocked()
	if err := f(); err != nil {
		return err
	}
	if info, err := os.Stat(w.path); err == nil {
		w.lastMod = info.ModTime().UnixNano()
		w.failedMod = 0
		w.statFailing = false
	}
	return nil
}

// Check is one poll tick: reload if the mtime moved since the last load.
// Exported for tests that drive the watcher without waiting on the ticker.
func (w *Watcher) Check() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.checkLocked()
}

func (w *Watcher) checkLocked() {
	info, err := os.Stat(w.path)
	if err != nil {
		// Moved or removed: keep the current state and warn once per
		// outage. Whatever replaces the file is picked up later.
		if !w.statFailing {
			w.statFailing = true
			w.log.Warn(w.what+" stat failed, keeping current rules", "path", w.path, "err", err)
		}
		return
	}
	w.statFailing = false
	mod := info.ModTime().UnixNano()
	if mod == w.lastMod || mod == w.failedMod {
		return
	}
	if err := w.load(); err != nil {
		// Remember the broken version so it's reported once; the next save
		// changes the mtime and triggers a fresh attempt.
		w.failedMod = mod
		w.log.Warn(w.what+" reload failed, keeping previous rules", "path", w.path, "err", err)
		return
	}
	w.lastMod = mod
	w.failedMod = 0
	w.log.Info(w.what+" reloaded", "path", w.path)
}

func (w *Watcher) run() {
	t := time.NewTicker(w.interval)
	defer t.Stop()
	for {
		select {
		case <-w.stop:
			return
		case <-t.C:
			w.Check()
		}
	}
}

// WriteFile replaces path with data atomically (temp file + rename), so a
// watcher never reads a half-written file. An existing file keeps its mode;
// a new one is created 0600, and a missing directory 0700. Use it inside
// Update for a file the caller saves itself.
func WriteFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	mode := os.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	// Flushed before the rename: after a crash the rename may survive
	// while unsynced data doesn't, leaving an empty file (a startup error)
	// in place of the old one.
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
