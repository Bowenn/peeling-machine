//go:build !windows

package main

import (
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// forwardedSignals are the signals record passes on to its command.
var forwardedSignals = []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT}

// forwardSignal passes sig on to the command. A Ctrl-C or Ctrl-\ typed in
// the terminal already reached the command (it shares record's process
// group, the terminal's foreground group): passing it on again would make
// it a second interrupt, which many tools take as "quit now".
func forwardSignal(p *os.Process, sig os.Signal) {
	if (sig == syscall.SIGINT || sig == syscall.SIGQUIT) && terminalSignalsUs() {
		return
	}
	_ = p.Signal(sig)
}

// terminalSignalsUs reports whether record's process group is the
// foreground group of its controlling terminal, whose keyboard signals
// go to the whole group.
func terminalSignalsUs() bool {
	fd, err := unix.Open("/dev/tty", unix.O_RDONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		return false // no controlling terminal (CI, a service)
	}
	defer unix.Close(fd)
	fg, err := unix.IoctlGetInt(fd, unix.TIOCGPGRP)
	return err == nil && fg == unix.Getpgrp()
}

// exitCode is the command's exit code; a command killed by a signal gives
// 128 + its number, as shells report it.
func exitCode(ps *os.ProcessState) int {
	if ws, ok := ps.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal())
	}
	return ps.ExitCode()
}
