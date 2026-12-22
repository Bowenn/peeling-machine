package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/bowen/peeling-machine/internal/proxyenv"
)

// The test binary doubles as the command record runs: with PM_HELPER set
// it is a small client that reaches its origins through the proxy the way
// a program under test would, from the variables record set.
func TestMain(m *testing.M) {
	if mode := os.Getenv("PM_HELPER"); mode != "" {
		os.Exit(helper(mode))
	}
	os.Exit(m.Run())
}

// helper modes:
//
//	get   GET each of PM_URLS, print "status body" lines, exit PM_EXIT
//	wait  GET PM_URLS, print "ready", wait for SIGTERM / SIGINT, GET
//	      PM_LAST_URL, exit 7
//	env   print the proxy and CA variables as JSON
//	linger  print "ready", ignore SIGTERM / SIGINT, sleep 30 s, exit 0
func helper(mode string) int {
	if mode == "linger" {
		signal.Ignore(syscall.SIGTERM, syscall.SIGINT)
		fmt.Println("ready")
		time.Sleep(30 * time.Second)
		return 0
	}
	if mode == "env" {
		m := map[string]string{}
		for _, n := range proxyenv.Names() {
			if v, ok := os.LookupEnv(n); ok {
				m[n] = v
			}
		}
		json.NewEncoder(os.Stdout).Encode(m)
		return 0
	}
	// Only the variables: the proxy from HTTPS_PROXY (loopback origins are
	// in NO_PROXY, which this client ignores on purpose), the roots from
	// SSL_CERT_FILE, which must hold the proxy's CA.
	proxyURL, err := url.Parse(os.Getenv("HTTPS_PROXY"))
	if err != nil || proxyURL.Host == "" {
		fmt.Fprintln(os.Stderr, "helper: no HTTPS_PROXY")
		return 90
	}
	pem, err := os.ReadFile(os.Getenv("SSL_CERT_FILE"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "helper:", err)
		return 91
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return 92
	}
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
		Proxy:           http.ProxyURL(proxyURL),
		TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12},
	}}
	fetch := func(u string) {
		resp, err := client.Get(u)
		if err != nil {
			fmt.Println("error", err)
			return
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		fmt.Println(resp.StatusCode, string(b))
	}
	for u := range strings.SplitSeq(os.Getenv("PM_URLS"), ",") {
		if u != "" {
			fetch(u)
		}
	}
	switch mode {
	case "get":
		code, _ := strconv.Atoi(os.Getenv("PM_EXIT"))
		return code
	case "wait":
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.SIGTERM, syscall.SIGINT)
		fmt.Println("ready")
		select {
		case <-ch:
		case <-time.After(20 * time.Second):
			return 99
		}
		fetch(os.Getenv("PM_LAST_URL"))
		return 7
	}
	return 98
}

// helperCommand is the test binary run as the helper.
func helperCommand(t *testing.T, mode string, env map[string]string) []string {
	t.Helper()
	t.Setenv("PM_HELPER", mode)
	for k, v := range env {
		t.Setenv(k, v)
	}
	return []string{os.Args[0], "-test.run=^$"}
}

// testUpstream trusts the TLS test origins and opens raw connections, as
// the real upstreams do.
type testUpstream struct {
	*http.Transport
	d net.Dialer
}

func (u *testUpstream) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	return u.d.DialContext(ctx, network, addr)
}

func trusting(origins ...*httptest.Server) *testUpstream {
	pool := x509.NewCertPool()
	for _, o := range origins {
		if o.TLS != nil {
			pool.AddCert(o.Certificate())
		}
	}
	return &testUpstream{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}
}

// syncBuffer is a bytes.Buffer the command's output copier and the test
// can share.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// testIO runs the command with buffers; signals come from sigs.
func testIO(stdout, stderr io.Writer, sigs chan os.Signal) recordIO {
	return recordIO{
		stdin: strings.NewReader(""), stdout: stdout, stderr: stderr,
		notify: func(ch chan<- os.Signal) func() {
			done := make(chan struct{})
			go func() {
				for {
					select {
					case s := <-sigs:
						ch <- s
					case <-done:
						return
					}
				}
			}()
			return func() { close(done) }
		},
	}
}

func recordConfig(t *testing.T) recordOpts {
	return recordOpts{headlessOpts: headlessOpts{harPath: filepath.Join(t.TempDir(), "run.har"), summary: true}}
}

func origins(t *testing.T) (plain, secure *httptest.Server) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s %s", r.Method, r.URL.Path)
	})
	plain, secure = httptest.NewServer(h), httptest.NewTLSServer(h)
	t.Cleanup(plain.Close)
	t.Cleanup(secure.Close)
	return plain, secure
}

// record runs a command whose HTTP and HTTPS requests go through the proxy
// (trusting the CA from the variables), leaves a HAR that validates and
// holds them, and prints the summary.
func TestRecordHTTPAndHTTPS(t *testing.T) {
	plain, secure := origins(t)
	cmd := helperCommand(t, "get", map[string]string{"PM_URLS": plain.URL + "/plain," + secure.URL + "/secure"})
	opts := recordConfig(t)
	opts.upstream = trusting(secure)
	var stdout, stderr syncBuffer
	code := record(freeConfig(t), opts, cmd, testIO(&stdout, &stderr, nil))
	if code != 0 {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", code, stdout.String(), stderr.String())
	}
	if out := stdout.String(); !strings.Contains(out, "200 GET /plain") || !strings.Contains(out, "200 GET /secure") {
		t.Fatalf("command output: %s", out)
	}
	f := readHAR(t, opts.harPath)
	var urls []string
	for _, e := range f.Log.Entries {
		urls = append(urls, e.Request.URL)
	}
	if strings.Join(urls, " ") != plain.URL+"/plain "+secure.URL+"/secure" {
		t.Fatalf("HAR urls: %v", urls)
	}
	if !strings.Contains(stderr.String(), "peeling-machine: 2 exchanges (2 2xx); HAR "+opts.harPath+" (2 entries)") {
		t.Fatalf("summary: %s", stderr.String())
	}
}

// The command's exit code is record's; record's own failures are 125 and
// a command it cannot find 127. The HAR is written whatever the command
// did.
func TestRecordExitCodes(t *testing.T) {
	plain, _ := origins(t)
	cmd := helperCommand(t, "get", map[string]string{"PM_URLS": plain.URL + "/x", "PM_EXIT": "3"})
	opts := recordConfig(t)
	if code := record(freeConfig(t), opts, cmd, testIO(io.Discard, io.Discard, nil)); code != 3 {
		t.Fatalf("exit %d, want 3", code)
	}
	if f := readHAR(t, opts.harPath); len(f.Log.Entries) != 1 {
		t.Fatalf("HAR after a failing command: %d entries", len(f.Log.Entries))
	}

	opts = recordConfig(t)
	if code := record(freeConfig(t), opts, []string{filepath.Join(t.TempDir(), "no-such-command")}, testIO(io.Discard, io.Discard, nil)); code != exitNotFound {
		t.Fatalf("missing command: exit %d", code)
	}
	if f := readHAR(t, opts.harPath); len(f.Log.Entries) != 0 {
		t.Fatal("entries without a command")
	}

	var stderr bytes.Buffer
	for name, args := range map[string][]string{
		"no command":        {"--har", "x.har"},
		"addr file stdout":  {"--addr-file", "-", "true"},
		"ephemeral+ca-dir":  {"--ephemeral-ca", "--ca-dir", t.TempDir(), "true"},
		"unknown flag":      {"--nope", "true"},
		"negative body cap": {"--body-cap=-1", "--ca-dir", t.TempDir(), "true"},
	} {
		if code := runRecord(args, testIO(io.Discard, &stderr, nil)); code != exitRecordFailed {
			t.Errorf("%s: exit %d", name, code)
		}
	}
	if code := runRecord([]string{"--help"}, testIO(io.Discard, &stderr, nil)); code != 0 || !strings.Contains(stderr.String(), "usage: peeling-machine record") {
		t.Errorf("--help: %d", code)
	}
}

// A signal to record goes to the command; record waits for it to exit,
// keeps serving meanwhile (the command's last request is captured) and
// still writes the HAR.
func TestRecordForwardsSignals(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no signals to forward on Windows")
	}
	for _, sig := range []os.Signal{syscall.SIGTERM, syscall.SIGINT} {
		t.Run(sig.String(), func(t *testing.T) {
			plain, _ := origins(t)
			cmd := helperCommand(t, "wait", map[string]string{"PM_URLS": plain.URL + "/first", "PM_LAST_URL": plain.URL + "/last"})
			opts := recordConfig(t)
			stdoutR, stdoutW := io.Pipe()
			sigs := make(chan os.Signal, 1)
			codeCh := make(chan int, 1)
			go func() {
				codeCh <- record(freeConfig(t), opts, cmd, testIO(stdoutW, io.Discard, sigs))
				stdoutW.Close()
			}()
			sc := bufio.NewScanner(stdoutR)
			var lines []string
			for sc.Scan() {
				lines = append(lines, sc.Text())
				if sc.Text() == "ready" {
					sigs <- sig
				}
			}
			if code := <-codeCh; code != 7 {
				t.Fatalf("exit %d, output %q", code, lines)
			}
			if strings.Join(lines, "|") != "200 GET /first|ready|200 GET /last" {
				t.Fatalf("command output %q", lines)
			}
			if f := readHAR(t, opts.harPath); len(f.Log.Entries) != 2 {
				t.Fatalf("HAR: %d entries", len(f.Log.Entries))
			}
		})
	}
}

// A console close on Windows (SIGTERM there) leaves about 5 s: record waits
// only briefly for its command, which got the same event, then kills it
// and still writes the HAR.
func TestRecordConsoleCloseKillsLingeringCommand(t *testing.T) {
	cmd := helperCommand(t, "linger", nil)
	opts := recordConfig(t)
	opts.ephemeralCA = true
	stdoutR, stdoutW := io.Pipe()
	sigs := make(chan os.Signal, 1)
	rio := testIO(stdoutW, io.Discard, sigs)
	rio.consoleClosing = func(s os.Signal) bool { return s == syscall.SIGTERM }
	codeCh := make(chan int, 1)
	start := time.Now()
	go func() {
		codeCh <- record(freeConfig(t), opts, cmd, rio)
		stdoutW.Close()
	}()
	sc := bufio.NewScanner(stdoutR)
	for sc.Scan() {
		if sc.Text() == "ready" {
			sigs <- syscall.SIGTERM
		}
	}
	code := <-codeCh
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("record took %v", d)
	}
	if code == 0 {
		t.Fatal("a killed command exited 0")
	}
	readHAR(t, opts.harPath)
}

// The command sees the proxy, the CA (an ephemeral one here, removed
// after) and the inherited NO_PROXY; the token only when asked for.
func TestRecordEnvironment(t *testing.T) {
	t.Setenv("NO_PROXY", "corp.internal")
	t.Setenv("no_proxy", "")
	t.Setenv("HTTP_PROXY", "http://old.proxy:3128") // replaced, not kept
	for _, withToken := range []bool{false, true} {
		cmd := helperCommand(t, "env", nil)
		opts := recordConfig(t)
		opts.ephemeralCA = true
		opts.withToken = withToken
		addrFile := filepath.Join(t.TempDir(), "addrs.json")
		opts.addrFile = addrFile
		var stdout syncBuffer
		if code := record(freeConfig(t), opts, cmd, testIO(&stdout, io.Discard, nil)); code != 0 {
			t.Fatalf("exit %d", code)
		}
		var m map[string]string
		if err := json.Unmarshal([]byte(stdout.String()), &m); err != nil {
			t.Fatal(err)
		}
		proxy, err := url.Parse(m["HTTP_PROXY"])
		if err != nil || proxy.Hostname() != "127.0.0.1" || proxy.Port() == "0" || m["https_proxy"] != m["HTTP_PROXY"] {
			t.Fatalf("proxy variables: %v", m)
		}
		if m["NO_PROXY"] != "corp.internal,localhost,127.0.0.1,::1" {
			t.Fatalf("NO_PROXY %q", m["NO_PROXY"])
		}
		dir := m["PEELING_MACHINE_CA_DIR"]
		if !strings.HasPrefix(m["NODE_EXTRA_CA_CERTS"], dir) || !strings.HasPrefix(m["SSL_CERT_FILE"], dir) || m["PEELING_MACHINE_API_URL"] == "" {
			t.Fatalf("CA variables: %v", m)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("ephemeral CA %s still there: %v", dir, err)
		}
		if _, err := os.Stat(addrFile); !os.IsNotExist(err) {
			t.Fatal("address file left behind")
		}
		if _, ok := m["PEELING_MACHINE_API_TOKEN"]; ok != withToken {
			t.Fatalf("token passed: %v, asked: %v", ok, withToken)
		}
	}
}

// The real binary with a real signal: SIGTERM to record reaches the
// command, and record exits with its code after writing the HAR.
func TestRecordBinarySIGTERM(t *testing.T) {
	if testing.Short() || runtime.GOOS == "windows" {
		t.Skip("builds the binary")
	}
	bin := filepath.Join(t.TempDir(), "peeling-machine")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	plain, _ := origins(t)
	harPath := filepath.Join(t.TempDir(), "out.har")
	helperCommand(t, "wait", map[string]string{"PM_URLS": plain.URL + "/first", "PM_LAST_URL": plain.URL + "/last"})
	cmd := exec.Command(bin, "record", "--ephemeral-ca", "--har", harPath, "--", os.Args[0], "-test.run=^$")
	stdout, _ := cmd.StdoutPipe()
	var stderr syncBuffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		if sc.Text() == "ready" {
			cmd.Process.Signal(syscall.SIGTERM)
		}
	}
	err := cmd.Wait()
	if cmd.ProcessState.ExitCode() != 7 {
		t.Fatalf("exit %v\n%s", err, stderr.String())
	}
	if f := readHAR(t, harPath); len(f.Log.Entries) != 2 {
		t.Fatalf("HAR: %d entries\n%s", len(f.Log.Entries), stderr.String())
	}
}
