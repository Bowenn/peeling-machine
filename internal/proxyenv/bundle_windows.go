//go:build windows

package proxyenv

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// systemStore reads the Windows roots: there is no bundle file to read.
var systemStore storeReader = readWindowsRoots

// windowsRootStores are the system stores the bundle takes its roots from:
// ROOT is the current user's Trusted Root Certification Authorities (the
// user's own roots, the machine's, Group Policy and Enterprise roots);
// AuthRoot is Third-Party Root Certification Authorities, the root
// program's roots Windows has installed, also on demand. Windows ships few
// roots in ROOT, so ROOT alone would miss roots Schannel trusts. Not CA:
// intermediates are no trust anchors, and servers send them.
var windowsRootStores = []string{"ROOT", "AuthRoot"}

// Certificate properties Windows keeps next to a store certificate.
const (
	certEnhkeyUsagePropID      = 9   // CERT_ENHKEY_USAGE_PROP_ID: purposes it is trusted for
	certDisallowedFiletimeProp = 104 // CERT_DISALLOWED_FILETIME_PROP_ID: distrusted from a date
)

var procCertGetCertificateContextProperty = windows.NewLazySystemDLL("crypt32.dll").NewProc("CertGetCertificateContextProperty")

// readWindowsRoots returns the DER certificates of windowsRootStores that
// Windows trusts for TLS servers: not in the Disallowed store, not limited
// to other purposes, not distrusted from a date (a bundle can't express
// "only certificates issued before"). A store that can't be opened is
// skipped; the error is returned only when none could be read.
func readWindowsRoots() ([][]byte, error) {
	var ders [][]byte
	var errs []error
	for _, name := range windowsRootStores {
		d, err := readWindowsStore(name, true)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s store: %w", name, err))
			continue
		}
		ders = append(ders, d...)
	}
	if len(errs) == len(windowsRootStores) {
		return nil, errors.Join(errs...)
	}
	disallowed, _ := readWindowsStore("Disallowed", false) // usually empty
	return withoutDisallowed(ders, disallowed), nil
}

// readWindowsStore lists a system store's certificates; with forTLS, only
// those its properties allow for server authentication.
func readWindowsStore(name string, forTLS bool) ([][]byte, error) {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	h, err := windows.CertOpenSystemStore(0, n)
	if err != nil {
		return nil, err
	}
	defer windows.CertCloseStore(h, 0)
	var ders [][]byte
	var c *windows.CertContext
	for {
		// Each call frees the context it is given.
		c, err = windows.CertEnumCertificatesInStore(h, c)
		if err != nil {
			if errors.Is(err, windows.Errno(windows.CRYPT_E_NOT_FOUND)) {
				return ders, nil // the end of the store
			}
			return ders, err
		}
		if c.EncodedCert == nil || c.Length == 0 {
			continue
		}
		if forTLS {
			if _, distrusted := certProperty(c, certDisallowedFiletimeProp); distrusted {
				continue
			}
			if eku, ok := certProperty(c, certEnhkeyUsagePropID); !serverAuthAllowed(eku, ok) {
				continue
			}
		}
		ders = append(ders, append([]byte(nil), unsafe.Slice(c.EncodedCert, c.Length)...))
	}
}

// certProperty reads a property of a store certificate; false when it has
// none.
func certProperty(c *windows.CertContext, id uint32) ([]byte, bool) {
	var size uint32
	r, _, _ := procCertGetCertificateContextProperty.Call(uintptr(unsafe.Pointer(c)), uintptr(id), 0, uintptr(unsafe.Pointer(&size)))
	if r == 0 {
		return nil, false // CRYPT_E_NOT_FOUND, or unreadable: treated as absent
	}
	if size == 0 {
		return []byte{}, true
	}
	buf := make([]byte, size)
	r, _, _ = procCertGetCertificateContextProperty.Call(uintptr(unsafe.Pointer(c)), uintptr(id), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r == 0 {
		return nil, false
	}
	return buf[:size], true
}
