package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"time"

	"github.com/bowen/peeling-machine/internal/config"
	"github.com/bowen/peeling-machine/internal/proxyenv"
)

// Exit codes of record's own failures, as docker run uses them; any other
// code is the command's.
const (
	exitRecordFailed = 125 // record itself failed (flags, ports, the HAR)
	exitCannotRun    = 126 // the command was found but could not be run
	exitNotFound     = 127 // the command was not found
)

// recordIO is what record runs with: the command's stdio and where
// signals come from (tests feed their own).
type recordIO struct {
	stdin          io.Reader
	stdout, stderr io.Writer
	notify         func(chan<- os.Signal) (stop func())
	// consoleClosing reports a signal after which Windows ends record
	// shortly (a console close); nil: none does.
	consoleClosing func(os.Signal) bool
}

func osRecordIO() recordIO {
	return recordIO{
		stdin: os.Stdin, stdout: os.Stdout, stderr: os.Stderr,
		notify: func(ch chan<- os.Signal) func() {
			signal.Notify(ch, forwardedSignals...)
			return func() { signal.Stop(ch) }
		},
		consoleClosing: func(sig os.Signal) bool { return consoleClosing(runtime.GOOS, sig) },
	}
}

// recordOpts are record's own options.
type recordOpts struct {
	headlessOpts
	proxyLoopback bool
	withToken     bool
}

// runRecord is `peeling-machine record [flags] [--] command [args...]`
// (docs/ci.md): it starts the proxy (and the API) on free loopback ports,
// runs the command with the proxy and CA variables set, forwards signals
// to it, writes the HAR when it exits and returns its exit code.
func runRecord(args []string, rio recordIO) int {
	cfg, err := config.Default()
	if err != nil {
		fmt.Fprintln(rio.stderr, "error:", err)
		return exitRecordFailed
	}
	cfg.ProxyAddr, cfg.APIAddr = "127.0.0.1:0", "127.0.0.1:0"
	opts := recordOpts{headlessOpts: headlessOpts{summary: true}}
	fs := flag.NewFlagSet("peeling-machine record", flag.ContinueOnError)
	fs.SetOutput(rio.stderr)
	fs.Usage = func() {
		fmt.Fprintln(rio.stderr, "usage: peeling-machine record [flags] [--] command [args...]")
		fs.PrintDefaults()
	}
	proxyFlags(fs, &cfg)
	headlessFlags(fs, &opts.headlessOpts)
	fs.BoolVar(&opts.noAPI, "no-api", false, "do not serve the API (and GUI) while the command runs")
	fs.BoolVar(&opts.proxyLoopback, "proxy-loopback", false, "send the command's loopback traffic through the proxy too (by default localhost, 127.0.0.1 and ::1 go in NO_PROXY)")
	fs.BoolVar(&opts.withToken, "with-token", false, "pass the API token to the command as PEELING_MACHINE_API_TOKEN")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return exitRecordFailed
	}
	if fs.NArg() == 0 {
		fs.Usage()
		return exitRecordFailed
	}
	if opts.addrFile == "-" {
		fmt.Fprintln(rio.stderr, "error: --addr-file -: stdout belongs to the command; give a file")
		return exitRecordFailed
	}
	if err := checkEphemeral(fs, opts.headlessOpts); err != nil {
		fmt.Fprintln(rio.stderr, "error:", err)
		return exitRecordFailed
	}
	return record(cfg, opts, fs.Args(), rio)
}

// record runs command through a new instance; see runRecord.
func record(cfg config.Config, opts recordOpts, command []string, rio recordIO) int {
	logger := slog.New(slog.NewTextHandler(rio.stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if opts.harPath == "" && cfg.Store != "sqlite" {
		logger.Info("no --har and no --store=sqlite: the captures are not kept after the command exits")
	}
	opts.stderr = rio.stderr
	in, err := startInstance(cfg, opts.headlessOpts, logger)
	if err != nil {
		fmt.Fprintln(rio.stderr, "error:", err)
		return exitRecordFailed
	}
	// Signals are caught from here on: one arriving before the command
	// starts still stops it (it is forwarded once it runs).
	sigCh := make(chan os.Signal, 8)
	stopSignals := rio.notify(sigCh)
	defer stopSignals()

	errCh, err := in.serve(rio.stdout)
	if err != nil {
		fmt.Fprintln(rio.stderr, "error:", err)
		in.stop()
		return exitRecordFailed
	}

	vopts := proxyenv.Options{ProxyLoopback: opts.proxyLoopback}
	if opts.withToken && in.api != nil {
		vopts.Token = in.token
	}
	environ := os.Environ()
	cmd := exec.Command(command[0], command[1:]...)
	cmd.Env = proxyenv.Merge(environ, proxyenv.Vars(in.addrs, environ, vopts))
	cmd.Stdin, cmd.Stdout, cmd.Stderr = rio.stdin, rio.stdout, rio.stderr
	if err := cmd.Start(); err != nil {
		code := exitCannotRun
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
			code = exitNotFound
		}
		fmt.Fprintln(rio.stderr, "error:", err)
		in.stop()
		return code
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var serverErr error
	budget := defaultShutdownBudget
	var killer *time.Timer
wait:
	for {
		select {
		case <-done:
			break wait
		case sig := <-sigCh:
			forwardSignal(cmd.Process, sig)
			if rio.consoleClosing != nil && rio.consoleClosing(sig) && killer == nil {
				// Windows ends record about 5 s from now: the command got
				// the same event, and gets a moment to exit on its own.
				logger.Info("the console is closing: stopping", "command_grace", consoleCloseWait)
				budget = consoleCloseBudget
				p := cmd.Process
				killer = time.AfterFunc(consoleCloseWait, func() { _ = p.Kill() })
			}
		case serverErr = <-errCh:
			// The command keeps running (its requests now fail); its exit
			// still decides when record ends.
			logger.Error("serving stopped while the command runs", "err", serverErr)
			errCh = nil
		}
	}
	if killer != nil {
		killer.Stop()
	}
	code := exitCode(cmd.ProcessState)
	harErr := in.stopWithin(budget)
	if code == 0 && (harErr != nil || serverErr != nil) {
		return exitRecordFailed
	}
	return code
}
