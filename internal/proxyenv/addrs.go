// Package proxyenv describes a running instance to the programs that use
// it: its addresses (the address file a run writes with --addr-file), the
// environment variables that send a program's traffic through the proxy and
// make it trust the CA (record, `peeling-machine env`, the VS Code
// extension through `env --shell json`), and the CA bundle those variables
// point at. See docs/ci.md.
package proxyenv

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
)

// Addrs is what an instance writes to its address file: where it listens
// and where its CA material is. It never holds the API token, only the
// file it is in.
type Addrs struct {
	// Proxy is the proxy's bound address (host:port); ProxyURL and
	// SOCKS5URL are how a client on this machine reaches it.
	Proxy     string `json:"proxy"`
	ProxyURL  string `json:"proxy_url"`
	SOCKS5URL string `json:"socks5_url"`
	// API is the API's bound address and APIURL its base URL (the GUI is
	// at APIURL + "/"); both empty when the API is off.
	API    string `json:"api,omitempty"`
	APIURL string `json:"api_url,omitempty"`
	// CADir holds the CA, the token and the bundle. CACert is the root
	// certificate (PEM); CABundle is the system roots plus that root, for
	// the variables that replace a program's trust store.
	CADir     string `json:"ca_dir"`
	CACert    string `json:"ca_cert"`
	CABundle  string `json:"ca_bundle,omitempty"`
	TokenFile string `json:"token_file,omitempty"`
	PID       int    `json:"pid,omitempty"`
}

// NewAddrs describes an instance listening on proxyAddr and apiAddr (""
// when the API is off), with its CA material in caDir.
func NewAddrs(proxyAddr, apiAddr, caDir, caCert, bundle, tokenFile string) Addrs {
	p := DialAddr(proxyAddr)
	a := Addrs{
		Proxy:     proxyAddr,
		ProxyURL:  "http://" + p,
		SOCKS5URL: "socks5h://" + p,
		CADir:     caDir,
		CACert:    caCert,
		CABundle:  bundle,
		PID:       os.Getpid(),
	}
	if apiAddr != "" {
		a.API = apiAddr
		a.APIURL = "http://" + DialAddr(apiAddr)
		a.TokenFile = tokenFile
	}
	return a
}

// DialAddr turns a listen address into one a client on this machine can
// connect to: a wildcard host (0.0.0.0, ::, empty) becomes 127.0.0.1.
func DialAddr(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

// JSON is a as one line of JSON (with the newline).
func (a Addrs) JSON() []byte {
	b, _ := json.Marshal(a) // only strings and an int
	return append(b, '\n')
}

// WriteAddrFile writes a to path atomically, so a script that waits for
// the file to appear never reads half of it.
func WriteAddrFile(path string, a Addrs) error {
	return writeAtomic(path, a.JSON(), 0o644)
}

// ReadAddrFile reads an address file.
func ReadAddrFile(path string) (Addrs, error) {
	var a Addrs
	b, err := os.ReadFile(path)
	if err != nil {
		return a, err
	}
	if err := json.Unmarshal(b, &a); err != nil {
		return a, fmt.Errorf("%s: %w", path, err)
	}
	if a.Proxy == "" || a.ProxyURL == "" {
		return a, fmt.Errorf("%s: no proxy address", path)
	}
	return a, nil
}

// writeAtomic writes data to a temporary file next to path, then renames it
// over path.
func writeAtomic(path string, data []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // no-op after the rename
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(mode); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
