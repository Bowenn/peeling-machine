//go:build windows

package main

import "os"

// forwardedSignals: Ctrl-C reaches every process of the console, the
// command included, so record only has to outlive it.
var forwardedSignals = []os.Signal{os.Interrupt}

// forwardSignal does nothing: Windows cannot send an interrupt to another
// process, and the console already sent it to the command.
func forwardSignal(*os.Process, os.Signal) {}

func exitCode(ps *os.ProcessState) int { return ps.ExitCode() }
