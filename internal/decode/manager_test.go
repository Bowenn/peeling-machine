package decode

import (
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type lockedWriter struct {
	mu sync.Mutex
	w  strings.Builder
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func (l *lockedWriter) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.String()
}

// writeBumped writes content and moves its mtime by bump, so a poll sees a
// change even on filesystems with coarse mtimes.
func writeBumped(t *testing.T, p, content string, bump time.Duration) {
	t.Helper()
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := time.Now().Add(bump)
	if err := os.Chtimes(p, ts, ts); err != nil {
		t.Fatal(err)
	}
}

func names(ps []Protocol) string {
	var n []string
	for _, p := range ps {
		n = append(n, p.Name)
	}
	return strings.Join(n, ",")
}

func TestManagerPutAndConflict(t *testing.T) {
	m := NewManager()
	ps, v1 := m.Protocols()
	if len(ps) != 0 || v1 == 0 || m.Path() != "" {
		t.Fatalf("fresh: %v %d", ps, v1)
	}
	p := Protocol{Name: "a", Enabled: true, Match: Match{Host: "*"}, Framing: Framing{Type: FramingFixed, Length: 1}}
	out, v2, err := m.Put([]Protocol{p}, v1)
	if err != nil || v2 <= v1 || out[0].MaxFrame != DefaultMaxFrame {
		t.Fatalf("put: %+v %d %v", out, v2, err)
	}
	if _, _, err := m.Put(nil, v1); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale version: %v, want ErrConflict", err)
	}
	var ve *ValidationError
	if _, _, err := m.Put([]Protocol{{Name: "x"}}, 0); !errors.As(err, &ve) {
		t.Fatalf("invalid protocols: %v, want ValidationError", err)
	}
	if got, v := m.Protocols(); names(got) != "a" || v != v2 {
		t.Fatalf("failed puts changed state: %v %d", got, v)
	}
	if m.Decode(tcpEx("h:1", c("z"))) == nil {
		t.Fatal("Decode does not use the put protocols")
	}
	// Protocols returns copies.
	got, _ := m.Protocols()
	got[0].Name = "changed"
	if again, _ := m.Protocols(); again[0].Name != "a" {
		t.Fatal("Protocols leaked the live slice")
	}
	var nilM *Manager
	if nilM.Decode(tcpEx("h:1", c("z"))) != nil || nilM.Path() != "" {
		t.Fatal("nil manager")
	}
}

func TestManagerFileHotReloadAndWriteBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "protocols.json")
	logs := &lockedWriter{}
	log := slog.New(slog.NewTextHandler(logs, nil))

	// Missing file: no protocols; the first Put creates it.
	m, err := FromFile(path, time.Hour, log)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	if ps, _ := m.Protocols(); len(ps) != 0 || m.Path() != path {
		t.Fatalf("missing file: %v %q", ps, m.Path())
	}
	ps := mustParse(t, lpFile)
	if _, _, err := m.Put(ps, 0); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	disk := mustParse(t, string(raw))
	if names(disk) != "lp" || len(disk[0].Fields) != 3 {
		t.Fatalf("written file: %+v", disk)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatalf("new file mode %v, want 0600", info.Mode().Perm())
	}
	// Our own write is not reloaded by the next poll.
	_, v := m.Protocols()
	m.Check()
	if _, v2 := m.Protocols(); v2 != v {
		t.Fatal("poll reloaded our own write")
	}

	// An external edit is picked up, and decodes old captures differently.
	ex := tcpEx("h:7000", c("ab\n"))
	if r := m.Decode(ex); r == nil || r.Client != "lp" {
		t.Fatalf("before edit: %+v", r)
	}
	writeBumped(t, path, `{"protocols":[{"name":"lines","match":{"host":"h"},"framing":{"type":"delimiter","delimiter":"\n"}}]}`, 2*time.Second)
	m.Check()
	if r := m.Decode(ex); r == nil || r.Client != "lines" || show(r) != "c@0:2" {
		t.Fatalf("after edit: %s", show(r))
	}
	// A broken edit keeps the previous set and warns once.
	writeBumped(t, path, `{"protocols":[{"name":"lines","match":{"host":"h"},"framing":{"type":"fixed"}}]}`, 4*time.Second)
	m.Check()
	m.Check()
	if ps, _ := m.Protocols(); names(ps) != "lines" {
		t.Fatalf("broken edit replaced protocols: %v", names(ps))
	}
	if n := strings.Count(logs.String(), "protocols reload failed"); n != 1 {
		t.Fatalf("warnings = %d, want 1:\n%s", n, logs.String())
	}
	// A removed file keeps the set and warns once.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	m.Check()
	m.Check()
	if ps, _ := m.Protocols(); names(ps) != "lines" {
		t.Fatalf("removed file replaced protocols: %v", names(ps))
	}
	if n := strings.Count(logs.String(), "protocols stat failed"); n != 1 {
		t.Fatalf("missing-file warnings = %d, want 1:\n%s", n, logs.String())
	}

	// A broken file at startup is an error.
	writeBumped(t, path, `{"protocols":[{}]}`, 6*time.Second)
	if _, err := FromFile(path, time.Hour, log); err == nil {
		t.Fatal("broken file loaded at startup")
	}
}

func TestManagerPollLoop(t *testing.T) {
	path := filepath.Join(t.TempDir(), "protocols.json")
	writeBumped(t, path, `{"protocols":[]}`, 0)
	m, err := FromFile(path, 20*time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	writeBumped(t, path, lpFile, 2*time.Second)
	deadline := time.Now().Add(2 * time.Second)
	for m.Decode(tcpEx("h:7000")) == nil {
		if time.Now().After(deadline) {
			t.Fatal("poll loop never loaded the edit")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
