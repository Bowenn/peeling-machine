package proxyenv

import (
	"bytes"
	"encoding/pem"
	"os"
	"path/filepath"
	"slices"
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

// StoreBase is Bundle.Base when the roots came from the system's
// certificate store (Windows) rather than a file.
const StoreBase = "Windows certificate store (ROOT, AuthRoot)"

// Bundle describes the CA bundle WriteBundle wrote.
type Bundle struct {
	// Path is the bundle's path.
	Path string
	// Base is where the roots came from: a file, StoreBase, or "" when
	// none were found (the bundle then holds only the proxy's CA).
	Base string
	// StoreErr is why the system's certificate store could not be read,
	// for the warning (nil when it was read, or there is none).
	StoreErr error
}

// storeReader reads the DER certificates of the system's certificate store,
// on systems that keep their roots in one rather than in a file.
type storeReader func() ([][]byte, error)

// WriteBundle writes dir/ca-bundle.pem: the system's root certificates
// followed by caPEM. The variables that replace a trust store
// (SSL_CERT_FILE, REQUESTS_CA_BUNDLE, …) point at it, so a program trusts
// the proxy's CA and still verifies the hosts it reaches without the proxy.
// The roots come from environ's SSL_CERT_FILE when it names another
// readable file (a company bundle), else from the system's certificate
// store (Windows), else from the first system bundle found. The file is
// rewritten only when its content changes.
func WriteBundle(dir string, caPEM []byte, environ []string) (Bundle, error) {
	return writeBundle(dir, caPEM, environ, systemBundles, systemStore)
}

func writeBundle(dir string, caPEM []byte, environ []string, files []string, store storeReader) (Bundle, error) {
	bd := Bundle{Path: filepath.Join(dir, BundleName)}
	var roots []byte
	readFile := func(c string) bool {
		if sameFile(c, bd.Path) || sameFile(c, filepath.Join(dir, "ca.crt")) {
			return false // our own bundle, from an environment we set up
		}
		b, err := os.ReadFile(c)
		if err == nil && bytes.Contains(b, []byte("-----BEGIN CERTIFICATE-----")) {
			roots, bd.Base = b, c
			return true
		}
		return false
	}
	found := false
	if v, ok := lookup(environ, "SSL_CERT_FILE"); ok && v != "" {
		found = readFile(v)
	}
	if !found && store != nil {
		ders, err := store()
		if b := storePEM(ders, caPEM); len(b) > 0 {
			roots, bd.Base, found = b, StoreBase, true
		} else {
			bd.StoreErr = err
		}
	}
	for _, c := range files {
		if found {
			break
		}
		found = readFile(c)
	}
	var buf bytes.Buffer
	buf.Write(roots)
	if len(roots) > 0 && !bytes.HasSuffix(roots, []byte("\n")) {
		buf.WriteByte('\n')
	}
	buf.Write(caPEM)
	if old, err := os.ReadFile(bd.Path); err == nil && bytes.Equal(old, buf.Bytes()) {
		return bd, nil
	}
	return bd, writeAtomic(bd.Path, buf.Bytes(), 0o644)
}

// storePEM encodes a certificate store's DER certificates as PEM: each one
// once, sorted by DER (so the bundle changes only when the store does),
// without the certificates of caPEM, which the bundle appends itself.
func storePEM(ders [][]byte, caPEM []byte) []byte {
	skip := map[string]bool{}
	for rest := caPEM; ; {
		var blk *pem.Block
		if blk, rest = pem.Decode(rest); blk == nil {
			break
		}
		skip[string(blk.Bytes)] = true
	}
	var keep [][]byte
	for _, d := range ders {
		if len(d) == 0 || skip[string(d)] {
			continue
		}
		skip[string(d)] = true
		keep = append(keep, d)
	}
	slices.SortFunc(keep, bytes.Compare)
	var buf bytes.Buffer
	for _, d := range keep {
		_ = pem.Encode(&buf, &pem.Block{Type: "CERTIFICATE", Bytes: d})
	}
	return buf.Bytes()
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
