package proxyenv

import (
	"bytes"
	"encoding/asn1"
	"encoding/json"
	"encoding/pem"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func testAddrs() Addrs {
	return NewAddrs("127.0.0.1:18080", "127.0.0.1:19090", "/ca", "/ca/ca.crt", "/ca/ca-bundle.pem", "/ca/api-token")
}

func varMap(vs []Var) map[string]string {
	m := map[string]string{}
	for _, v := range vs {
		if _, dup := m[v.Name]; dup {
			panic("duplicate " + v.Name)
		}
		m[v.Name] = v.Value
	}
	return m
}

func TestNewAddrs(t *testing.T) {
	a := NewAddrs("0.0.0.0:8080", "[::]:9090", "/ca", "/ca/ca.crt", "", "/ca/api-token")
	if a.ProxyURL != "http://127.0.0.1:8080" || a.SOCKS5URL != "socks5h://127.0.0.1:8080" || a.APIURL != "http://127.0.0.1:9090" || a.TokenFile != "/ca/api-token" {
		t.Fatalf("%+v", a)
	}
	a = NewAddrs("127.0.0.1:8080", "", "/ca", "/ca/ca.crt", "", "/ca/api-token")
	if a.API != "" || a.APIURL != "" || a.TokenFile != "" {
		t.Fatalf("no API: %+v", a)
	}
	if got := DialAddr("192.168.1.5:80"); got != "192.168.1.5:80" {
		t.Fatal(got)
	}
}

func TestAddrFileRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "addrs.json")
	a := testAddrs()
	if err := WriteAddrFile(path, a); err != nil {
		t.Fatal(err)
	}
	got, err := ReadAddrFile(path)
	if err != nil || got != a {
		t.Fatalf("%+v %v", got, err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o644 {
		t.Fatalf("mode %v", info.Mode())
	}
	os.WriteFile(path, []byte(`{"api":"x"}`), 0o644)
	if _, err := ReadAddrFile(path); err == nil {
		t.Fatal("an address file without a proxy was read")
	}
}

func TestVars(t *testing.T) {
	environ := []string{"PATH=/bin", "NO_PROXY=corp.internal, LOCALHOST", "no_proxy=.example.com,corp.internal"}
	m := varMap(Vars(testAddrs(), environ, Options{}))
	for _, n := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy"} {
		if m[n] != "http://127.0.0.1:18080" {
			t.Errorf("%s = %q", n, m[n])
		}
	}
	if m["ALL_PROXY"] != "http://127.0.0.1:18080" || m["all_proxy"] != m["ALL_PROXY"] {
		t.Errorf("ALL_PROXY = %q", m["ALL_PROXY"])
	}
	// The environment's entries first (once each, case aside), then the
	// loopback names it does not have yet.
	if want := "corp.internal,LOCALHOST,.example.com,127.0.0.1,::1"; m["NO_PROXY"] != want || m["no_proxy"] != want {
		t.Errorf("NO_PROXY = %q", m["NO_PROXY"])
	}
	if m["NODE_EXTRA_CA_CERTS"] != "/ca/ca.crt" || m["DENO_CERT"] != "/ca/ca.crt" {
		t.Errorf("additive variables: %v", m)
	}
	for _, n := range bundleNames {
		if m[n] != "/ca/ca-bundle.pem" {
			t.Errorf("%s = %q", n, m[n])
		}
	}
	if m["NODE_USE_ENV_PROXY"] != "1" || m["PEELING_MACHINE_API_URL"] != "http://127.0.0.1:19090" || m["PEELING_MACHINE_CA_DIR"] != "/ca" {
		t.Errorf("%v", m)
	}
	if _, ok := m["PEELING_MACHINE_API_TOKEN"]; ok {
		t.Error("token without asking")
	}

	m = varMap(Vars(testAddrs(), nil, Options{ProxyLoopback: true, Token: "s3cret"}))
	if m["NO_PROXY"] != "" || m["PEELING_MACHINE_API_TOKEN"] != "s3cret" {
		t.Errorf("proxy loopback + token: %q %q", m["NO_PROXY"], m["PEELING_MACHINE_API_TOKEN"])
	}

	// No bundle: the CA alone; no API: no API variables, no token.
	a := NewAddrs("127.0.0.1:18080", "", "/ca", "/ca/ca.crt", "", "")
	m = varMap(Vars(a, nil, Options{Token: "s3cret"}))
	if m["SSL_CERT_FILE"] != "/ca/ca.crt" {
		t.Errorf("SSL_CERT_FILE = %q", m["SSL_CERT_FILE"])
	}
	if _, ok := m["PEELING_MACHINE_API_URL"]; ok {
		t.Error("API URL without an API")
	}
	if _, ok := m["PEELING_MACHINE_API_TOKEN"]; ok {
		t.Error("token without an API")
	}

	names := map[string]bool{}
	for _, n := range Names() {
		names[n] = true
	}
	for _, v := range Vars(testAddrs(), nil, Options{Token: "x"}) {
		if !names[v.Name] {
			t.Errorf("Names misses %s", v.Name)
		}
	}
}

func TestMerge(t *testing.T) {
	got := Merge([]string{"PATH=/bin", "HTTP_PROXY=old", "KEEP=1"}, []Var{{"HTTP_PROXY", "new"}, {"X", "y"}})
	want := []string{"PATH=/bin", "KEEP=1", "HTTP_PROXY=new", "X=y"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("%q", got)
	}
}

const tricky = `it's a \ "test" $HOME`

func TestFormatSh(t *testing.T) {
	vs := []Var{{"PM_A", tricky}, {"PM_B", "plain"}}
	out, err := Format("sh", vs, false)
	if err != nil {
		t.Fatal(err)
	}
	// The real shell reads the value back unchanged.
	got, err := exec.Command("/bin/sh", "-c", out+`printf '%s|%s' "$PM_A" "$PM_B"`).Output()
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != tricky+"|plain" {
		t.Fatalf("sh read back %q", got)
	}
	out, _ = Format("sh", vs, true)
	got, err = exec.Command("/bin/sh", "-c", "export PM_A=1 PM_B=2; "+out+`printf '%s' "${PM_A-unset}${PM_B-unset}"`).Output()
	if err != nil || string(got) != "unsetunset" {
		t.Fatalf("unset: %q %v", got, err)
	}
}

func TestFormatOthers(t *testing.T) {
	vs := []Var{{"PM_A", tricky}}
	cases := []struct{ shell, want, unset string }{
		{"fish", `set -gx PM_A 'it\'s a \\ "test" $HOME'` + "\n", "set -e PM_A\n"},
		{"powershell", `$env:PM_A = 'it''s a \ "test" $HOME'` + "\n", "Remove-Item -ErrorAction SilentlyContinue Env:PM_A\n"},
		{"dotenv", "PM_A=" + tricky + "\n", ""},
	}
	for _, c := range cases {
		got, err := Format(c.shell, vs, false)
		if err != nil || got != c.want {
			t.Errorf("%s: %q %v", c.shell, got, err)
		}
		got, err = Format(c.shell, vs, true)
		if c.unset == "" {
			if err == nil {
				t.Errorf("%s unset: no error", c.shell)
			}
		} else if err != nil || got != c.unset {
			t.Errorf("%s unset: %q %v", c.shell, got, err)
		}
	}
	if _, err := Format("dotenv", []Var{{"A", "x\ny"}}, false); err == nil {
		t.Error("dotenv wrote a line break")
	}
	if _, err := Format("cmd", vs, false); err == nil {
		t.Error("unknown shell accepted")
	}

	out, err := Format("json", []Var{{"B", "2"}, {"A", tricky}}, false)
	if err != nil || !strings.HasPrefix(out, `{"B":"2","A":`) {
		t.Fatalf("json keeps the order: %q %v", out, err)
	}
	var m map[string]*string
	if err := json.Unmarshal([]byte(out), &m); err != nil || *m["A"] != tricky {
		t.Fatalf("json: %v %v", m, err)
	}
	out, _ = Format("json", []Var{{"A", ""}}, true)
	if out != "{\"A\":null}\n" {
		t.Fatalf("json unset: %q", out)
	}
}

const fakeRoot = "-----BEGIN CERTIFICATE-----\nROOT\n-----END CERTIFICATE-----"

func TestWriteBundle(t *testing.T) {
	dir := t.TempDir()
	company := filepath.Join(t.TempDir(), "company.pem")
	os.WriteFile(company, []byte(fakeRoot), 0o644)
	caPEM := []byte("-----BEGIN CERTIFICATE-----\nOURS\n-----END CERTIFICATE-----\n")

	bd, err := WriteBundle(dir, caPEM, []string{"SSL_CERT_FILE=" + company})
	path := bd.Path
	if err != nil || bd.Base != company || path != filepath.Join(dir, BundleName) {
		t.Fatalf("%+v %v", bd, err)
	}
	b, _ := os.ReadFile(path)
	if string(b) != fakeRoot+"\n"+string(caPEM) {
		t.Fatalf("bundle %q", b)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o644 {
		t.Fatalf("mode %v", info.Mode())
	}

	// An environment set up by env already points SSL_CERT_FILE at the
	// bundle: it must not be folded into itself.
	bd, err = WriteBundle(dir, caPEM, []string{"SSL_CERT_FILE=" + path})
	if err != nil || bd.Base == path {
		t.Fatalf("base %q %v", bd.Base, err)
	}
	b, _ = os.ReadFile(path)
	if strings.Count(string(b), "OURS") != 1 {
		t.Fatal("the CA is in the bundle twice")
	}
}

func derPEM(der []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

// The store's certificates come out once each, sorted by DER, without the
// proxy's own CA (users install it into the Windows ROOT store), which the
// bundle appends last.
func TestStorePEMDedupe(t *testing.T) {
	a, b, ours := []byte{0x30, 1}, []byte{0x30, 2}, []byte{0x30, 9}
	got := storePEM([][]byte{b, a, b, ours}, derPEM(ours))
	want := append(derPEM(a), derPEM(b)...)
	if !bytes.Equal(got, want) {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// A bundle written by an older version (the proxy's CA only) is rewritten
// with the store's roots in front of the CA.
func TestWriteBundleFromStore(t *testing.T) {
	dir := t.TempDir()
	caPEM := derPEM([]byte{0x30, 9})
	path := filepath.Join(dir, BundleName)
	os.WriteFile(path, caPEM, 0o644)
	store := func() ([][]byte, error) { return [][]byte{{0x30, 1}}, nil }
	bd, err := writeBundle(dir, caPEM, nil, nil, store)
	if err != nil || bd.Base != StoreBase || bd.StoreErr != nil || bd.Path != path {
		t.Fatalf("%+v %v", bd, err)
	}
	b, _ := os.ReadFile(path)
	if want := append(derPEM([]byte{0x30, 1}), caPEM...); !bytes.Equal(b, want) {
		t.Fatalf("bundle %q", b)
	}
}

// SSL_CERT_FILE in the environment still wins: the store is not read.
func TestWriteBundleEnvWinsOverStore(t *testing.T) {
	dir := t.TempDir()
	company := filepath.Join(t.TempDir(), "company.pem")
	os.WriteFile(company, []byte(fakeRoot), 0o644)
	store := func() ([][]byte, error) { t.Fatal("store read"); return nil, nil }
	bd, err := writeBundle(dir, []byte("CA\n"), []string{"SSL_CERT_FILE=" + company}, nil, store)
	if err != nil || bd.Base != company {
		t.Fatalf("%+v %v", bd, err)
	}
}

// A store that fails or is empty leaves the bundle with the CA only, and
// says why.
func TestWriteBundleStoreFails(t *testing.T) {
	caPEM := derPEM([]byte{0x30, 9})
	for _, tc := range []struct {
		name    string
		store   storeReader
		wantErr string
	}{
		{"fails", func() ([][]byte, error) { return nil, errors.New("access denied") }, "access denied"},
		{"empty", func() ([][]byte, error) { return nil, nil }, ""},
		{"only our CA", func() ([][]byte, error) { return [][]byte{{0x30, 9}}, nil }, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			bd, err := writeBundle(dir, caPEM, nil, []string{filepath.Join(dir, "missing.pem")}, tc.store)
			if err != nil || bd.Base != "" {
				t.Fatalf("%+v %v", bd, err)
			}
			if (bd.StoreErr == nil) != (tc.wantErr == "") || (bd.StoreErr != nil && !strings.Contains(bd.StoreErr.Error(), tc.wantErr)) {
				t.Fatalf("store error %v", bd.StoreErr)
			}
			b, _ := os.ReadFile(bd.Path)
			if !bytes.Equal(b, caPEM) {
				t.Fatalf("bundle %q", b)
			}
		})
	}
}

// A store certificate's usage property narrows what Windows trusts it for:
// only roots allowed for server authentication go in the bundle.
func TestServerAuthAllowed(t *testing.T) {
	enc := func(oids ...asn1.ObjectIdentifier) []byte {
		if oids == nil {
			oids = []asn1.ObjectIdentifier{}
		}
		b, err := asn1.Marshal(oids)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	codeSigning := asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 3, 3}
	for _, tc := range []struct {
		name    string
		prop    []byte
		present bool
		want    bool
	}{
		{"no property", nil, false, true},
		{"server auth", enc(codeSigning, oidServerAuth), true, true},
		{"code signing only", enc(codeSigning), true, false},
		{"no purpose", enc(), true, false},
		{"garbage", []byte{0xff, 0x00}, true, false},
	} {
		if got := serverAuthAllowed(tc.prop, tc.present); got != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
}

func TestWithoutDisallowed(t *testing.T) {
	a, b, c := []byte{0x30, 1}, []byte{0x30, 2}, []byte{0x30, 3}
	got := withoutDisallowed([][]byte{a, b, c}, [][]byte{b})
	if len(got) != 2 || !bytes.Equal(got[0], a) || !bytes.Equal(got[1], c) {
		t.Fatalf("%x", got)
	}
}
