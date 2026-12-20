package filewatch

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type logBuf struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *logBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuf) count(s string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Count(l.b.String(), s)
}

// rig is a watcher whose load keeps the file's content when it starts with
// "ok", and fails otherwise.
type rig struct {
	path string
	cur  atomic.Value // string
	w    *Watcher
	log  *logBuf
}

func newRig(t *testing.T, content string, interval time.Duration) *rig {
	t.Helper()
	r := &rig{path: filepath.Join(t.TempDir(), "f.json"), log: &logBuf{}}
	if content != "" {
		r.write(t, content, 0)
	}
	r.cur.Store("")
	r.w = New(r.path, "test file", interval, slog.New(slog.NewTextHandler(r.log, nil)), func() error {
		b, err := os.ReadFile(r.path)
		if errors.Is(err, os.ErrNotExist) {
			r.cur.Store("")
			return nil
		}
		if err != nil {
			return err
		}
		if !strings.HasPrefix(string(b), "ok") {
			return errors.New("broken")
		}
		r.cur.Store(string(b))
		return nil
	})
	t.Cleanup(r.w.Stop)
	return r
}

// write sets the content and an mtime offset from now, so coarse mtime
// granularity can't hide a change.
func (r *rig) write(t *testing.T, content string, bump time.Duration) {
	t.Helper()
	if err := os.WriteFile(r.path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := time.Now().Add(bump)
	if err := os.Chtimes(r.path, ts, ts); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) get() string { return r.cur.Load().(string) }

func TestCheckReloadsOnChangeOnly(t *testing.T) {
	r := newRig(t, "ok1", time.Hour)
	if err := r.w.Reload(); err != nil || r.get() != "ok1" {
		t.Fatalf("initial: %v %q", err, r.get())
	}
	r.w.Check()
	if n := r.log.count("reloaded"); n != 0 {
		t.Fatalf("reloaded %d times without a change", n)
	}
	r.write(t, "ok2", 2*time.Second)
	r.w.Check()
	if r.get() != "ok2" || r.log.count("reloaded") != 1 {
		t.Fatalf("after change: %q, %d reloads", r.get(), r.log.count("reloaded"))
	}
}

func TestBrokenEditKeepsPreviousAndWarnsOnce(t *testing.T) {
	r := newRig(t, "ok1", time.Hour)
	if err := r.w.Reload(); err != nil {
		t.Fatal(err)
	}
	r.write(t, "garbage", 2*time.Second)
	for range 3 {
		r.w.Check()
	}
	if r.get() != "ok1" {
		t.Fatalf("broken edit replaced state: %q", r.get())
	}
	if n := r.log.count("reload failed"); n != 1 {
		t.Fatalf("reload-failed warnings = %d, want 1", n)
	}
	r.write(t, "ok3", 4*time.Second)
	r.w.Check()
	if r.get() != "ok3" {
		t.Fatalf("fixed edit not picked up: %q", r.get())
	}
	// A second broken version is warned about again.
	r.write(t, "garbage2", 6*time.Second)
	r.w.Check()
	if n := r.log.count("reload failed"); n != 2 {
		t.Fatalf("reload-failed warnings = %d, want 2", n)
	}
}

func TestMissingFile(t *testing.T) {
	r := newRig(t, "", time.Hour)
	// Missing from the start: load decides (here: empty), no warning.
	if err := r.w.Reload(); err != nil {
		t.Fatal(err)
	}
	r.w.Check()
	r.w.Check()
	if n := r.log.count("stat failed"); n != 0 {
		t.Fatalf("warned about a file that never existed: %d", n)
	}
	r.write(t, "ok1", 2*time.Second)
	r.w.Check()
	if r.get() != "ok1" {
		t.Fatalf("created file not picked up: %q", r.get())
	}
	// Removed later: warned once, state kept.
	if err := os.Remove(r.path); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		r.w.Check()
	}
	if n := r.log.count("stat failed"); n != 1 {
		t.Fatalf("stat-failed warnings = %d, want 1", n)
	}
	if r.get() != "ok1" {
		t.Fatalf("removal dropped state: %q", r.get())
	}
}

func TestPollLoop(t *testing.T) {
	r := newRig(t, "ok1", 20*time.Millisecond)
	if err := r.w.Reload(); err != nil {
		t.Fatal(err)
	}
	r.w.Start()
	r.write(t, "ok2", 2*time.Second)
	deadline := time.Now().Add(2 * time.Second)
	for r.get() != "ok2" {
		if time.Now().After(deadline) {
			t.Fatal("poll loop did not reload")
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.w.Stop()
	r.w.Stop() // idempotent
}

func TestWriteFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sub")
	p := filepath.Join(dir, "f.json")
	if err := WriteFile(p, []byte("one")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("new file mode %v, want 0600", info.Mode().Perm())
	}
	if d, _ := os.Stat(dir); d.Mode().Perm() != 0o700 {
		t.Fatalf("new dir mode %v, want 0700", d.Mode().Perm())
	}
	if err := os.Chmod(p, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(p, []byte("two")); err != nil {
		t.Fatal(err)
	}
	info, _ = os.Stat(p)
	b, _ := os.ReadFile(p)
	if string(b) != "two" || info.Mode().Perm() != 0o644 {
		t.Fatalf("got %q mode %v, want \"two\" 0644", b, info.Mode().Perm())
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".*.tmp")); len(left) != 0 {
		t.Fatalf("temp files left: %v", left)
	}
}
