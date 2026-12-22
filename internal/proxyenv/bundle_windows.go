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

// readWindowsRoots returns the DER certificates of windowsRootStores. A
// store that can't be opened is skipped; the error is returned only when
// none could be read.
func readWindowsRoots() ([][]byte, error) {
	var ders [][]byte
	var errs []error
	for _, name := range windowsRootStores {
		d, err := readWindowsStore(name)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s store: %w", name, err))
			continue
		}
		ders = append(ders, d...)
	}
	if len(errs) == len(windowsRootStores) {
		return nil, errors.Join(errs...)
	}
	return ders, nil
}

func readWindowsStore(name string) ([][]byte, error) {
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
		ders = append(ders, append([]byte(nil), unsafe.Slice(c.EncodedCert, c.Length)...))
	}
}
