//go:build windows

package proxyenv

import (
	"crypto/x509"
	"testing"
)

// The real store: a Windows machine always has some trusted roots.
func TestReadWindowsRoots(t *testing.T) {
	ders, err := readWindowsRoots()
	if err != nil {
		t.Fatal(err)
	}
	if len(ders) == 0 {
		t.Fatal("no certificates in ROOT / AuthRoot")
	}
	parsed := 0
	for _, d := range ders {
		if len(d) == 0 || d[0] != 0x30 {
			t.Fatalf("not DER: % x", d[:min(len(d), 8)])
		}
		if _, err := x509.ParseCertificate(d); err == nil {
			parsed++
		}
	}
	if parsed == 0 {
		t.Fatal("no certificate parses")
	}
	if b := storePEM(ders, nil); len(b) == 0 {
		t.Fatal("empty PEM")
	}
}
