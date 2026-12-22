package main

import (
	"io"
	"os"
	"syscall"
	"time"
)

// How an instance stops. On Windows there is no SIGTERM to send another
// process: Ctrl+C (and Ctrl+Break) arrive as os.Interrupt, and closing the
// console window, logging off or shutting down arrive as syscall.SIGTERM,
// after which Windows ends the process about 5 s later whatever it is
// doing. Stop-Process, taskkill /F and Task Manager can't be caught at all
// (sweepEphemeral cleans up after them), so a parent process stops an
// instance cleanly by closing its stdin (run --exit-on-stdin-close).
const (
	// defaultShutdownBudget is how long the servers may take to finish
	// what is in flight.
	defaultShutdownBudget = 5 * time.Second
	// consoleCloseBudget replaces it on a Windows console close: with the
	// proxy's 2 s cut grace it leaves time for the HAR, the summary, the
	// store and the removals.
	consoleCloseBudget = time.Second
	// consoleCloseWait is how long record waits for its command after a
	// console close (the command got the event too) before killing it.
	consoleCloseWait = 1500 * time.Millisecond
)

// consoleClosing reports whether sig, on goos, means Windows is about to
// end the process: a console close, logoff or shutdown.
func consoleClosing(goos string, sig os.Signal) bool {
	return goos == "windows" && sig == syscall.SIGTERM
}

// shutdownBudget is the servers' shutdown budget after sig.
func shutdownBudget(goos string, sig os.Signal) time.Duration {
	if consoleClosing(goos, sig) {
		return consoleCloseBudget
	}
	return defaultShutdownBudget
}

// stdinClosed returns a channel closed once r reaches end of file or fails
// to read; whatever r delivers before that is discarded.
func stdinClosed(r io.Reader) <-chan struct{} {
	ch := make(chan struct{})
	go func() {
		defer close(ch)
		_, _ = io.Copy(io.Discard, r)
	}()
	return ch
}
