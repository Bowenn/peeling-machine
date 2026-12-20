package main

import (
	"bytes"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bowen/peeling-machine/internal/proxyenv"
)

// envInstance starts an instance with an address file and returns it.
func envInstance(t *testing.T) (proxyenv.Addrs, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "addrs.json")
	in, err := startInstance(freeConfig(t), headlessOpts{addrFile: path}, quietLogger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { in.stop() })
	if _, err := in.serve(nil); err != nil {
		t.Fatal(err)
	}
	a, err := proxyenv.ReadAddrFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return a, path
}

func envOut(t *testing.T, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	if err := runEnv(args, &out); err != nil {
		t.Fatalf("env %v: %v", args, err)
	}
	return out.String()
}

func TestEnvShells(t *testing.T) {
	t.Setenv("NO_PROXY", "corp.internal")
	t.Setenv("no_proxy", "")
	a, path := envInstance(t)
	token, err := os.ReadFile(a.TokenFile)
	if err != nil {
		t.Fatal(err)
	}

	sh := envOut(t, "--addr-file", path, "--shell", "sh")
	for _, want := range []string{
		"export HTTPS_PROXY='" + a.ProxyURL + "'\n",
		"export https_proxy='" + a.ProxyURL + "'\n",
		"export ALL_PROXY='" + a.SOCKS5URL + "'\n",
		"export NO_PROXY='corp.internal,localhost,127.0.0.1,::1'\n",
		"export NODE_EXTRA_CA_CERTS='" + a.CACert + "'\n",
		"export SSL_CERT_FILE='" + a.CABundle + "'\n",
		"export PEELING_MACHINE_API_URL='" + a.APIURL + "'\n",
	} {
		if !strings.Contains(sh, want) {
			t.Errorf("sh output lacks %q:\n%s", want, sh)
		}
	}
	if strings.Contains(sh, string(token)) || strings.Contains(sh, "API_TOKEN") {
		t.Error("the token was printed without --with-token")
	}

	if fish := envOut(t, "--addr-file", path, "--shell", "fish"); !strings.Contains(fish, "set -gx HTTP_PROXY '"+a.ProxyURL+"'\n") {
		t.Errorf("fish:\n%s", fish)
	}
	if ps := envOut(t, "--addr-file", path, "--shell", "powershell"); !strings.Contains(ps, "$env:HTTP_PROXY = '"+a.ProxyURL+"'\n") {
		t.Errorf("powershell:\n%s", ps)
	}
	if de := envOut(t, "--addr-file", path, "--shell", "dotenv", "--proxy-loopback"); !strings.Contains(de, "HTTP_PROXY="+a.ProxyURL+"\n") || !strings.Contains(de, "NO_PROXY=corp.internal\n") {
		t.Errorf("dotenv:\n%s", de)
	}

	var m map[string]string
	js := envOut(t, "--addr-file", path, "--shell", "json", "--with-token")
	if err := json.Unmarshal([]byte(js), &m); err != nil {
		t.Fatal(err)
	}
	if m["HTTP_PROXY"] != a.ProxyURL || m["PEELING_MACHINE_API_TOKEN"] != strings.TrimSpace(string(token)) || m["PEELING_MACHINE_CA_DIR"] != a.CADir {
		t.Errorf("json: %v", m)
	}

	if un := envOut(t, "--unset", "--shell", "sh"); !strings.HasPrefix(un, "unset HTTP_PROXY ") || !strings.Contains(un, "PEELING_MACHINE_API_TOKEN") {
		t.Errorf("unset: %q", un)
	}
}

// Without an address file, env describes the instance from --proxy-addr,
// --api-addr and --ca-dir (the defaults of run), and checks it listens.
func TestEnvFromFlags(t *testing.T) {
	a, _ := envInstance(t)
	out := envOut(t, "--proxy-addr", a.Proxy, "--api-addr", a.API, "--ca-dir", a.CADir, "--shell", "json")
	var m map[string]string
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatal(err)
	}
	if m["HTTP_PROXY"] != a.ProxyURL || m["SSL_CERT_FILE"] != a.CABundle || m["PEELING_MACHINE_API_URL"] != a.APIURL {
		t.Fatalf("%v", m)
	}
}

func TestEnvRefusals(t *testing.T) {
	a, path := envInstance(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().String()
	ln.Close()
	empty := t.TempDir()
	for name, args := range map[string][]string{
		"nothing listens": {"--proxy-addr", closed, "--ca-dir", a.CADir},
		"no CA":           {"--ca-dir", empty, "--no-check"},
		"addr file+flag":  {"--addr-file", path, "--ca-dir", a.CADir},
		"no addr file":    {"--addr-file", filepath.Join(empty, "none.json")},
		"unknown shell":   {"--addr-file", path, "--shell", "cmd"},
		"stray argument":  {"--addr-file", path, "extra"},
	} {
		if err := runEnv(args, &bytes.Buffer{}); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	// --no-check prints for an instance that is not running.
	if out := envOut(t, "--proxy-addr", closed, "--ca-dir", a.CADir, "--no-check"); !strings.Contains(out, closed) {
		t.Errorf("--no-check: %s", out)
	}
	// --with-token needs an API.
	noAPI := filepath.Join(t.TempDir(), "addrs.json")
	in, err := startInstance(freeConfig(t), headlessOpts{addrFile: noAPI, noAPI: true}, quietLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer in.stop()
	in.serve(nil)
	if err := runEnv([]string{"--addr-file", noAPI, "--with-token"}, &bytes.Buffer{}); err == nil {
		t.Error("--with-token without an API")
	}
}
