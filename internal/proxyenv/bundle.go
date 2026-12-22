package proxyenv

import (
	"bytes"
	"os"
	"path/filepath"
)

// BundleName is the CA bundle's file name in the CA directory.
const BundleName = "ca-bundle.pem"

// systemBundles are where systems keep their root certificates as one PEM
// file (the list crypto/x509 reads on Linux, plus macOS's and the BSDs').
var systemBundles = []string{
	"/etc/ssl/certs/ca-certificates.crt",                // Debian, Ubuntu, Gentoo, Arch, Alpine
	"/etc/pki/tls/certs/ca-bundle.crt",                  // Fedora, RHEL 6
	"/etc/ssl/ca-bundle.pem",                            // openSUSE
	"/etc/pki/tls/cacert.pem",                           // OpenELEC
	"/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem", // CentOS, RHEL 7
	"/etc/ssl/cert.pem",                                 // macOS, Alpine, FreeBSD, OpenBSD
	"/usr/local/share/certs/ca-root-nss.crt",            // FreeBSD
}

// WriteBundle writes dir/ca-bundle.pem: the system's root certificates
// followed by caPEM. The variables that replace a trust store
// (SSL_CERT_FILE, REQUESTS_CA_BUNDLE, …) point at it, so a program trusts
// the proxy's CA and still verifies the hosts it reaches without the proxy.
// The roots come from environ's SSL_CERT_FILE when it names another
// readable file (a company bundle), else from the first system bundle
// found. It returns the bundle's path and the roots' file ("" when none
// was found: the bundle then holds only caPEM). The file is rewritten only
// when its content changes.
func WriteBundle(dir string, caPEM []byte, environ []string) (path, base string, err error) {
	path = filepath.Join(dir, BundleName)
	var roots []byte
	candidates := systemBundles
	if v, ok := lookup(environ, "SSL_CERT_FILE"); ok && v != "" {
		candidates = append([]string{v}, candidates...)
	}
	for _, c := range candidates {
		if sameFile(c, path) || sameFile(c, filepath.Join(dir, "ca.crt")) {
			continue // our own bundle, from an environment we set up
		}
		b, err := os.ReadFile(c)
		if err == nil && bytes.Contains(b, []byte("-----BEGIN CERTIFICATE-----")) {
			roots, base = b, c
			break
		}
	}
	var buf bytes.Buffer
	buf.Write(roots)
	if len(roots) > 0 && !bytes.HasSuffix(roots, []byte("\n")) {
		buf.WriteByte('\n')
	}
	buf.Write(caPEM)
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, buf.Bytes()) {
		return path, base, nil
	}
	return path, base, writeAtomic(path, buf.Bytes(), 0o644)
}

// sameFile reports whether a and b are one file (both must exist).
func sameFile(a, b string) bool {
	ai, err := os.Stat(a)
	if err != nil {
		return false
	}
	bi, err := os.Stat(b)
	return err == nil && os.SameFile(ai, bi)
}
