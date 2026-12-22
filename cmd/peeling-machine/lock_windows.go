//go:build windows

package main

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// lockFile takes an exclusive LockFileEx lock on f, waiting for it when
// wait is set. Without wait, a lock someone else holds gives false, nil.
// The lock goes with the handle's close, or the process's end. It covers
// one byte at 4 GiB, past the PID, so others can still read the file.
func lockFile(f *os.File, wait bool) (bool, error) {
	flags := uint32(windows.LOCKFILE_EXCLUSIVE_LOCK)
	if !wait {
		flags |= windows.LOCKFILE_FAIL_IMMEDIATELY
	}
	ol := &windows.Overlapped{OffsetHigh: 1}
	err := windows.LockFileEx(windows.Handle(f.Fd()), flags, 0, 1, 0, ol)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, windows.ERROR_LOCK_VIOLATION):
		return false, nil
	default:
		return false, err
	}
}

// openOwner opens an owner file for the sweep, only when it is a regular
// file (%TEMP% is per user on Windows, so ownership isn't checked).
func openOwner(path string) (*os.File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		f.Close()
		return nil, errors.New("not a regular owner file")
	}
	return f, nil
}

// ownedByMe is true: %TEMP% belongs to the user.
func ownedByMe(os.FileInfo) bool { return true }
