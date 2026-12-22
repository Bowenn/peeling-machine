package proxyenv

import (
	"encoding/asn1"
)

// What Windows says about a store certificate beyond the certificate
// itself, decided here (no build tag) so every OS tests it.

// oidServerAuth is the TLS server authentication key purpose.
var oidServerAuth = asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 3, 1}

// serverAuthAllowed reads a store certificate's CERT_ENHKEY_USAGE_PROP_ID
// property (a DER SEQUENCE OF OBJECT IDENTIFIER set in the store, which
// narrows what Windows trusts the root for). No property: every purpose.
// A property without server authentication, an empty one (no purpose at
// all) or one that doesn't decode: not for TLS servers.
func serverAuthAllowed(prop []byte, present bool) bool {
	if !present {
		return true
	}
	var oids []asn1.ObjectIdentifier
	if rest, err := asn1.Unmarshal(prop, &oids); err != nil || len(rest) > 0 {
		return false
	}
	for _, o := range oids {
		if o.Equal(oidServerAuth) {
			return true
		}
	}
	return false
}

// withoutDisallowed drops from ders the certificates of the Disallowed
// store (certificates Windows explicitly distrusts).
func withoutDisallowed(ders, disallowed [][]byte) [][]byte {
	if len(disallowed) == 0 {
		return ders
	}
	bad := make(map[string]bool, len(disallowed))
	for _, d := range disallowed {
		bad[string(d)] = true
	}
	var keep [][]byte
	for _, d := range ders {
		if !bad[string(d)] {
			keep = append(keep, d)
		}
	}
	return keep
}
