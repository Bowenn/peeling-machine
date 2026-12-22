//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// In a shared /tmp another user can plant a directory with an owner file
// that is a FIFO (opening it would block every startup) or a symlink: the
// sweep skips both at once and removes nothing.
func TestSweepSkipsFIFOAndSymlinkOwner(t *testing.T) {
	tmp := t.TempDir()
	fifoDir := filepath.Join(tmp, "peeling-machine-ca-fifo")
	os.MkdirAll(fifoDir, 0o700)
	if err := unix.Mkfifo(filepath.Join(fifoDir, ownerFile), 0o600); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(tmp, "peeling-machine-ca-link")
	os.MkdirAll(linkDir, 0o700)
	target := filepath.Join(t.TempDir(), "pid")
	os.WriteFile(target, []byte("12345\n"), 0o600)
	os.Symlink(target, filepath.Join(linkDir, ownerFile))

	done := make(chan int, 1)
	go func() { done <- sweepEphemeral(tmp, quietLogger()) }()
	select {
	case n := <-done:
		if n != 0 || !exists(fifoDir) || !exists(linkDir) {
			t.Fatalf("removed %d", n)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the sweep blocked on a FIFO owner file")
	}
}

// Only our own directories and owner files count.
func TestOwnedByMe(t *testing.T) {
	info, err := os.Stat(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !ownedByMe(info) {
		t.Fatal("our own dir not ours")
	}
	if os.Geteuid() != 0 {
		root, _ := os.Stat("/")
		if ownedByMe(root) {
			t.Fatal("/ counted as ours")
		}
	}
}
