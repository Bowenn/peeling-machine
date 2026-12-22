package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// A directory whose owner is gone (its lock is free) is removed.
func TestSweepRemovesStale(t *testing.T) {
	tmp := t.TempDir()
	dir, release, err := makeEphemeralDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(filepath.Base(dir), "peeling-machine-ca-") || filepath.Dir(dir) != tmp {
		t.Fatalf("dir %q", dir)
	}
	b, err := os.ReadFile(filepath.Join(dir, ownerFile))
	if err != nil || strings.TrimSpace(string(b)) != strconv.Itoa(os.Getpid()) {
		t.Fatalf("owner file %q %v", b, err)
	}
	os.WriteFile(filepath.Join(dir, "ca.key"), []byte("secret"), 0o600)
	release()
	if n := sweepEphemeral(tmp, quietLogger()); n != 1 {
		t.Fatalf("removed %d", n)
	}
	if exists(dir) {
		t.Fatal("stale dir still there")
	}
}

// A live owner's directory is kept until its owner lets go.
func TestSweepKeepsLiveOwner(t *testing.T) {
	tmp := t.TempDir()
	dir, release, err := makeEphemeralDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if n := sweepEphemeral(tmp, quietLogger()); n != 0 || !exists(dir) {
		t.Fatalf("removed %d, exists %v", n, exists(dir))
	}
	release()
	if n := sweepEphemeral(tmp, quietLogger()); n != 1 || exists(dir) {
		t.Fatalf("after release: removed %d, exists %v", n, exists(dir))
	}
}

// Only directories named like ours, holding an owner file with a PID, are
// candidates: no owner file, another name, a plain file and a symlink are
// left alone (and so is the symlink's target).
func TestSweepLeavesForeign(t *testing.T) {
	tmp := t.TempDir()
	stale := func(dir string) string {
		os.MkdirAll(dir, 0o700)
		os.WriteFile(filepath.Join(dir, ownerFile), []byte("12345\n"), 0o600)
		return dir
	}
	noOwner := filepath.Join(tmp, "peeling-machine-ca-noowner")
	os.MkdirAll(noOwner, 0o700)
	other := stale(filepath.Join(tmp, "other-dir"))
	file := filepath.Join(tmp, "peeling-machine-ca-file")
	os.WriteFile(file, []byte("x"), 0o600)
	keep := []string{noOwner, other, file}
	if runtime.GOOS != "windows" {
		target := stale(filepath.Join(t.TempDir(), "peeling-machine-ca-target"))
		link := filepath.Join(tmp, "peeling-machine-ca-link")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		keep = append(keep, link, target)
	}
	if n := sweepEphemeral(tmp, quietLogger()); n != 0 {
		t.Fatalf("removed %d", n)
	}
	for _, p := range keep {
		if !exists(p) {
			t.Errorf("%s removed", p)
		}
	}
}

// An owner file without a PID belongs to an owner between creating and
// locking it: kept.
func TestSweepSkipsOwnerWithoutPID(t *testing.T) {
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "peeling-machine-ca-new")
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, ownerFile), nil, 0o600)
	if n := sweepEphemeral(tmp, quietLogger()); n != 0 || !exists(dir) {
		t.Fatalf("removed %d", n)
	}
}

// A directory we can't look into (another user's, in a shared /tmp) is
// kept, and the sweep goes on.
func TestSweepUnreadableDirKept(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("permissions don't apply")
	}
	tmp := t.TempDir()
	locked, release, err := makeEphemeralDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	release()
	os.Chmod(locked, 0)
	t.Cleanup(func() { os.Chmod(locked, 0o700) })
	stale, release2, err := makeEphemeralDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	release2()
	if n := sweepEphemeral(tmp, quietLogger()); n != 1 || exists(stale) || !exists(locked) {
		t.Fatalf("removed %d; stale %v, locked %v", n, exists(stale), exists(locked))
	}
}
