package main

import (
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/bowen/peeling-machine/internal/proxyenv"
)

// Windows ends a process about 5 s after a console close, logoff or
// shutdown (SIGTERM in Go): the servers get a shorter budget then. Ctrl+C,
// and every signal elsewhere, keep the normal one.
func TestShutdownBudget(t *testing.T) {
	for _, tc := range []struct {
		goos    string
		sig     os.Signal
		closing bool
		budget  time.Duration
	}{
		{"windows", syscall.SIGTERM, true, consoleCloseBudget},
		{"windows", os.Interrupt, false, defaultShutdownBudget},
		{"linux", syscall.SIGTERM, false, defaultShutdownBudget},
		{"darwin", os.Interrupt, false, defaultShutdownBudget},
	} {
		if got := consoleClosing(tc.goos, tc.sig); got != tc.closing {
			t.Errorf("consoleClosing(%s, %v) = %v", tc.goos, tc.sig, got)
		}
		if got := shutdownBudget(tc.goos, tc.sig); got != tc.budget {
			t.Errorf("shutdownBudget(%s, %v) = %v", tc.goos, tc.sig, got)
		}
	}
	if consoleCloseBudget+consoleCloseWait > 3*time.Second {
		t.Error("the console-close budgets leave too little of Windows' 5 s for the HAR")
	}
}

// stdinClosed fires on end of file (or any read error), never on data.
func TestStdinClosed(t *testing.T) {
	r, w := io.Pipe()
	ch := stdinClosed(r)
	w.Write([]byte("anything\n"))
	select {
	case <-ch:
		t.Fatal("closed after data")
	case <-time.After(50 * time.Millisecond):
	}
	w.Close()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal("not closed after EOF")
	}

	select {
	case <-stdinClosed(strings.NewReader("")):
	case <-time.After(2 * time.Second):
		t.Fatal("not closed on a reader already at EOF")
	}
}

// The real binary: run --exit-on-stdin-close stops cleanly when its stdin
// pipe closes (the way a parent stops it on Windows), writing the HAR and
// removing its address file and ephemeral CA.
func TestRunBinaryExitOnStdinClose(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	bin := filepath.Join(t.TempDir(), "peeling-machine")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	dir := t.TempDir()
	addrFile, harPath := filepath.Join(dir, "pm.json"), filepath.Join(dir, "out.har")
	cmd := exec.Command(bin, "run", "--ephemeral-ca", "--proxy-addr", "127.0.0.1:0", "--api-addr", "127.0.0.1:0",
		"--addr-file", addrFile, "--har", harPath, "--exit-on-stdin-close")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr syncBuffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	var a proxyenv.Addrs
	for deadline := time.Now().Add(10 * time.Second); ; {
		if a, err = proxyenv.ReadAddrFile(addrFile); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no address file\n%s", stderr.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	stdin.Write([]byte("not a stop\n"))
	time.Sleep(200 * time.Millisecond)
	resp, err := http.Get(a.APIURL + "/api/health")
	if err != nil {
		t.Fatalf("stopped on data: %v", err)
	}
	resp.Body.Close()
	stdin.Close()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("exit: %v\n%s", err, stderr.String())
		}
	case <-time.After(15 * time.Second):
		t.Fatalf("did not stop\n%s", stderr.String())
	}
	readHAR(t, harPath)
	for _, gone := range []string{addrFile, a.CADir} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Errorf("%s left behind", gone)
		}
	}
	if !strings.Contains(stderr.String(), "standard input closed") {
		t.Fatalf("log: %s", stderr.String())
	}
}
