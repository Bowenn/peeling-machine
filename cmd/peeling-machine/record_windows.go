//go:build windows

package main

import (
	"os"
	"syscall"
)

// forwardedSignals: Ctrl-C reaches every process of the console, the
// command included, so record only has to outlive it. SIGTERM is a console
// close, logoff or shutdown: caught so the HAR is still written (record
// then waits only briefly for the command, see consoleCloseWait).
var forwardedSignals = []os.Signal{os.Interrupt, syscall.SIGTERM}

// forwardSignal does nothing: Windows cannot send an interrupt to another
// process, and the console already sent it to the command.
func forwardSignal(*os.Process, os.Signal) {}

func exitCode(ps *os.ProcessState) int { return ps.ExitCode() }
