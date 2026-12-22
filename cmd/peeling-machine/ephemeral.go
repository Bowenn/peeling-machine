package main

import (
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// An --ephemeral-ca directory is os.TempDir()/peeling-machine-ca-<random>.
// It holds a CA key and the API token, and is removed when the instance
// stops. A process killed outright (SIGKILL; on Windows TerminateProcess,
// Stop-Process, Task Manager, VS Code's kill) can't remove it, so every
// instance sweeps the temporary directory for ones whose owner is gone.
//
// The owner keeps ownerFile open with an exclusive lock (flock, LockFileEx)
// for its whole life, and the system drops the lock when the process ends,
// however it ends. A sweeper that can take the lock knows the owner is
// gone, so a reused PID can't fool it. The file holds the owner's PID,
// written once the lock is held, for the logs and for people.
const (
	ephemeralPattern = "peeling-machine-ca-*"
	ownerFile        = "owner.lock"
)

// makeEphemeralDir creates an ephemeral CA directory in tmp ("" is
// os.TempDir()) holding a locked ownerFile. release unlocks it; the caller
// removes the directory after release.
func makeEphemeralDir(tmp string) (dir string, release func(), err error) {
	dir, err = os.MkdirTemp(tmp, ephemeralPattern) // 0700
	if err != nil {
		return "", nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, ownerFile), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err == nil {
		// Waits while a sweeper holds the lock for a moment: it sees no PID
		// yet and lets go without removing anything.
		if _, err = lockFile(f, true); err == nil {
			_, err = io.WriteString(f, strconv.Itoa(os.Getpid())+"\n")
		}
		if err != nil {
			f.Close()
		}
	}
	if err != nil {
		os.RemoveAll(dir)
		return "", nil, err
	}
	return dir, func() { f.Close() }, nil
}

// sweepEphemeral removes the ephemeral CA directories in tmp whose owner is
// gone and returns how many. It only considers this user's real
// directories (not symlinks) named like ephemeralPattern right in tmp, and
// keeps one whose owner file is missing (logged: an older version's), can't
// be opened as a regular file of ours (another user's, a FIFO, a symlink),
// is locked (its owner runs) or holds no PID yet (its owner is starting).
func sweepEphemeral(tmp string, logger *slog.Logger) (removed int) {
	matches, err := filepath.Glob(filepath.Join(tmp, ephemeralPattern))
	if err != nil {
		return 0
	}
	for _, dir := range matches {
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || !ownedByMe(info) { // a symlink's mode isn't a dir
			continue
		}
		pid, ok := staleOwner(dir, logger)
		if !ok {
			continue
		}
		if err := os.RemoveAll(dir); err != nil {
			logger.Warn("removing a stale ephemeral CA directory", "dir", dir, "err", err)
			continue
		}
		removed++
		logger.Info("removed a stale ephemeral CA directory (its instance was killed)", "dir", dir, "pid", pid)
	}
	return removed
}

// staleOwner reports whether dir's owner is gone, with the PID it wrote.
func staleOwner(dir string, logger *slog.Logger) (pid int, stale bool) {
	f, err := openOwner(filepath.Join(dir, ownerFile))
	if errors.Is(err, fs.ErrNotExist) {
		if _, serr := os.Stat(dir); serr == nil { // not merely unreadable
			logger.Info("an ephemeral CA directory without an owner file is left alone; delete it if no instance uses it", "dir", dir)
		}
		return 0, false
	}
	if err != nil {
		return 0, false
	}
	defer f.Close() // before RemoveAll: Windows can't delete an open file
	if ok, err := lockFile(f, false); err != nil || !ok {
		return 0, false
	}
	b, err := io.ReadAll(io.LimitReader(f, 64))
	if err != nil {
		return 0, false
	}
	pid, err = strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 {
		return 0, false
	}
	return pid, true
}
