package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bowen/peeling-machine/internal/config"
	"github.com/bowen/peeling-machine/internal/har"
	"github.com/bowen/peeling-machine/internal/proxy"
	"github.com/bowen/peeling-machine/internal/proxyenv"
)

func quietLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// freeConfig listens on free loopback ports with its CA in a temp dir.
func freeConfig(t *testing.T) config.Config {
	t.Helper()
	cfg, err := config.Default()
	if err != nil {
		t.Fatal(err)
	}
	cfg.ProxyAddr, cfg.APIAddr, cfg.CADir = "127.0.0.1:0", "127.0.0.1:0", t.TempDir()
	return cfg
}

func readHAR(t *testing.T, path string) har.File {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := har.Validate(b); err != nil {
		t.Fatalf("HAR does not validate: %v", err)
	}
	var f har.File
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// Port 0 picks free ports; the address file names them once they listen,
// and the CA paths in it are real. An ephemeral CA, the address file and
// the HAR's temporary file are gone after stop; the HAR stays, 0600.
func TestInstanceFreePortsAddrFileEphemeralCA(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "hello")
	}))
	defer origin.Close()

	dir := t.TempDir()
	cfg := freeConfig(t)
	opts := headlessOpts{
		ephemeralCA: true,
		addrFile:    filepath.Join(dir, "addrs.json"),
		harPath:     filepath.Join(dir, "out", "capture.har"),
	}
	in, err := startInstance(cfg, opts, quietLogger())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := in.serve(io.Discard); err != nil {
		t.Fatal(err)
	}
	a, err := proxyenv.ReadAddrFile(opts.addrFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, addr := range []string{a.Proxy, a.API} {
		if _, port, _ := net.SplitHostPort(addr); port == "" || port == "0" {
			t.Fatalf("not a bound port: %q", addr)
		}
	}
	if a.CADir == cfg.CADir || !strings.Contains(a.CADir, "peeling-machine-ca-") {
		t.Fatalf("not an ephemeral CA dir: %q", a.CADir)
	}
	for _, p := range []string{a.CACert, a.CABundle, a.TokenFile} {
		if _, err := os.Stat(p); err != nil {
			t.Fatal(err)
		}
	}
	if info, _ := os.Stat(a.CADir); info.Mode().Perm() != 0o700 {
		t.Fatalf("ephemeral CA dir mode %v", info.Mode())
	}
	// The owner file marks the directory as ours, alive, to other instances.
	if b, err := os.ReadFile(filepath.Join(a.CADir, ownerFile)); err != nil || strings.TrimSpace(string(b)) != strconv.Itoa(os.Getpid()) {
		t.Fatalf("owner file %q %v", b, err)
	}
	if n := sweepEphemeral(filepath.Dir(a.CADir), quietLogger()); n != 0 || !exists(a.CADir) {
		t.Fatal("a running instance's directory was swept")
	}
	// The API answers on its free port; the proxy forwards on its own.
	resp, err := http.Get(a.APIURL + "/api/health")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("health: %v %v", resp, err)
	}
	resp.Body.Close()
	proxyURL, _ := url.Parse(a.ProxyURL)
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}}
	resp, err = client.Get(origin.URL + "/x")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "hello" {
		t.Fatalf("through the proxy: %q", body)
	}
	client.CloseIdleConnections()

	if err := in.stop(); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{a.CADir, opts.addrFile} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Errorf("%s still there: %v", gone, err)
		}
	}
	f := readHAR(t, opts.harPath)
	if len(f.Log.Entries) != 1 || f.Log.Entries[0].Request.URL != origin.URL+"/x" {
		t.Fatalf("HAR entries: %+v", f.Log.Entries)
	}
	if info, _ := os.Stat(opts.harPath); info.Mode().Perm() != 0o600 {
		t.Fatalf("HAR mode %v", info.Mode())
	}
	if info, _ := os.Stat(filepath.Dir(opts.harPath)); info.Mode().Perm() != 0o700 {
		t.Fatalf("HAR dir mode %v", info.Mode())
	}
	left, _ := os.ReadDir(filepath.Dir(opts.harPath))
	if len(left) != 1 {
		t.Fatalf("left behind: %v", left)
	}
}

// --addr-file - prints the addresses as one JSON line on stdout; without
// the API there are no API fields, and never the token.
func TestInstanceAddrsOnStdoutNoAPI(t *testing.T) {
	in, err := startInstance(freeConfig(t), headlessOpts{addrFile: "-", noAPI: true}, quietLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer in.stop()
	var out bytes.Buffer
	if _, err := in.serve(&out); err != nil {
		t.Fatal(err)
	}
	line := out.String()
	if strings.Count(line, "\n") != 1 || !strings.HasSuffix(line, "\n") {
		t.Fatalf("not one line: %q", line)
	}
	var a proxyenv.Addrs
	if err := json.Unmarshal([]byte(line), &a); err != nil {
		t.Fatal(err)
	}
	if a.Proxy == "" || a.API != "" || a.APIURL != "" || a.TokenFile != "" || a.PID != os.Getpid() {
		t.Fatalf("%+v", a)
	}
	if strings.Contains(line, in.token) {
		t.Fatal("the token itself is in the addresses")
	}
}

func TestEphemeralCAChecks(t *testing.T) {
	err := run([]string{"--ephemeral-ca", "--ca-dir", t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "exclude") {
		t.Fatalf("with --ca-dir: %v", err)
	}
	cfg := freeConfig(t)
	cfg.Store = "sqlite"
	if _, err := startInstance(cfg, headlessOpts{ephemeralCA: true}, quietLogger()); err == nil || !strings.Contains(err.Error(), "--store-path") {
		t.Fatalf("sqlite in the ephemeral dir: %v", err)
	}
}

// A failed start (the port is taken) leaves nothing behind.
func TestInstanceStartFailureCleansUp(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	cfg := freeConfig(t)
	cfg.APIAddr = ln.Addr().String()
	before, _ := filepath.Glob(filepath.Join(os.TempDir(), "peeling-machine-ca-*"))
	if _, err := startInstance(cfg, headlessOpts{ephemeralCA: true}, quietLogger()); err == nil {
		t.Fatal("started on a taken port")
	}
	after, _ := filepath.Glob(filepath.Join(os.TempDir(), "peeling-machine-ca-*"))
	if len(after) > len(before) {
		t.Fatalf("ephemeral CA left behind: %v", after)
	}
}

func TestInstanceLocales(t *testing.T) {
	listed := func(t *testing.T, in *instance) []string {
		t.Helper()
		req, _ := http.NewRequest("GET", in.addrs.APIURL+"/api/locales", nil)
		req.Header.Set("Authorization", "Bearer "+in.token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var body struct {
			Locales []struct{ Code string } `json:"locales"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		var codes []string
		for _, l := range body.Locales {
			codes = append(codes, l.Code)
		}
		return codes
	}
	start := func(t *testing.T, cfg config.Config, log *slog.Logger) *instance {
		t.Helper()
		in, err := startInstance(cfg, headlessOpts{}, log)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { in.stop() })
		if _, err := in.serve(nil); err != nil {
			t.Fatal(err)
		}
		return in
	}

	t.Run("flag", func(t *testing.T) {
		dir := t.TempDir()
		writeTemplate(t, dir, "vi.json", "vi", nil)
		cfg := freeConfig(t)
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		proxyFlags(fs, &cfg)
		if err := fs.Parse([]string{"--locales", dir}); err != nil {
			t.Fatal(err)
		}
		in := start(t, cfg, quietLogger())
		if got := listed(t, in); len(got) != 6 || got[5] != "vi" {
			t.Errorf("locales %v", got)
		}
		if in.api.Locales.Dir() != dir {
			t.Errorf("Dir %q", in.api.Locales.Dir())
		}
	})

	t.Run("default folder", func(t *testing.T) {
		cfg := freeConfig(t)
		if err := os.Mkdir(filepath.Join(cfg.CADir, "locales"), 0o700); err != nil {
			t.Fatal(err)
		}
		writeTemplate(t, filepath.Join(cfg.CADir, "locales"), "vi.json", "vi", nil)
		in := start(t, cfg, quietLogger())
		if got := listed(t, in); len(got) != 6 {
			t.Errorf("locales %v", got)
		}
	})

	t.Run("no folder", func(t *testing.T) {
		var logs bytes.Buffer
		in := start(t, freeConfig(t), slog.New(slog.NewTextHandler(&logs, nil)))
		if got := listed(t, in); len(got) != 5 {
			t.Errorf("locales %v", got)
		}
		if strings.Contains(logs.String(), "level=WARN") {
			t.Errorf("warnings: %s", logs.String())
		}
	})

	t.Run("not a folder", func(t *testing.T) {
		cfg := freeConfig(t)
		cfg.Locales = filepath.Join(cfg.CADir, "api-token-file")
		if err := os.WriteFile(cfg.Locales, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if in, err := startInstance(cfg, headlessOpts{}, quietLogger()); err == nil {
			in.stop()
			t.Error("a file as --locales: no error")
		}
	})
}

// The connection flags reach the proxy; their defaults are the proxy's.
func TestInstanceConnectionFlags(t *testing.T) {
	def, err := config.Default()
	if err != nil {
		t.Fatal(err)
	}
	if def.KeepAliveTimeout != proxy.DefaultKeepAliveTimeout || def.StreamIdleTimeout != proxy.DefaultStreamIdleTimeout ||
		def.MaxUDPAssociations != proxy.DefaultMaxUDPAssociations {
		t.Fatalf("defaults %v %v %d", def.KeepAliveTimeout, def.StreamIdleTimeout, def.MaxUDPAssociations)
	}
	cfg := freeConfig(t)
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	proxyFlags(fs, &cfg)
	if err := fs.Parse([]string{"--keepalive-timeout", "7s", "--stream-idle-timeout", "0", "--max-udp-associations", "3"}); err != nil {
		t.Fatal(err)
	}
	in, err := startInstance(cfg, headlessOpts{}, quietLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer in.stop()
	if in.proxy.KeepAliveTimeout != 7*time.Second || in.proxy.StreamIdleTimeout != 0 || in.proxy.MaxUDPAssociations != 3 {
		t.Fatalf("proxy got %v %v %d", in.proxy.KeepAliveTimeout, in.proxy.StreamIdleTimeout, in.proxy.MaxUDPAssociations)
	}
}
