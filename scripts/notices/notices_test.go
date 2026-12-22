package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLicenseFiles(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"LICENSE":     "MIT\r\nline two",
		"license.md":  "md licence\n",
		"NOTICE":      "notice\n",
		"COPYING.txt": "copying\n",
		"PATENTS":     "patents\n",
		"README.md":   "not a licence\n",
		"main.go":     "package x\n",
	})
	if err := os.Mkdir(filepath.Join(dir, "licenses"), 0o755); err != nil {
		t.Fatal(err)
	}

	got, err := licenseFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range got {
		names = append(names, f.Name)
	}
	if want := "COPYING.txt LICENSE NOTICE PATENTS license.md"; strings.Join(names, " ") != want {
		t.Fatalf("files %q, want %q", strings.Join(names, " "), want)
	}
	if got[1].Text != "MIT\nline two\n" {
		t.Fatalf("LICENSE text %q: want CRLF normalized and a final newline", got[1].Text)
	}
}

func TestLicenseFilesMissing(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"README.md": "hi\n"})
	if _, err := licenseFiles(dir); err == nil || !strings.Contains(err.Error(), dir) {
		t.Fatalf("err = %v, want an error naming %s", err, dir)
	}
}

func TestGoFiles(t *testing.T) {
	// The usual layout: LICENSE and PATENTS in GOROOT.
	goroot := t.TempDir()
	writeFiles(t, goroot, map[string]string{"LICENSE": "BSD\n", "PATENTS": "grant\n", "VERSION": "go1\n"})
	files, err := goFiles(goroot)
	if err != nil || len(files) != 2 || files[0].Name != "LICENSE" || files[1].Name != "PATENTS" {
		t.Fatalf("got %+v, %v", files, err)
	}

	// Homebrew: LICENSE one level up.
	parent := t.TempDir()
	goroot = filepath.Join(parent, "libexec")
	if err := os.Mkdir(goroot, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, parent, map[string]string{"LICENSE": "BSD\n"})
	writeFiles(t, goroot, map[string]string{"PATENTS": "grant\n"})
	files, err = goFiles(goroot)
	if err != nil || len(files) != 2 || files[0].Name != "LICENSE" || files[0].Text != "BSD\n" {
		t.Fatalf("parent LICENSE: got %+v, %v", files, err)
	}

	// Nowhere: an error.
	if _, err := goFiles(t.TempDir()); err == nil {
		t.Fatal("no LICENSE anywhere: want an error")
	}
}

func TestParsePnpm(t *testing.T) {
	data := []byte(`{
  "MIT": [
    {"name": "react-dom", "versions": ["19.3.1"], "paths": ["/w/react-dom"], "license": "MIT"},
    {"name": "react", "versions": ["19.3.1", "18.0.0"], "paths": ["/w/react19", "/w/react18"], "license": "MIT"}
  ],
  "ISC": [
    {"name": "abc", "versions": ["1.0.0"], "paths": ["/w/abc"], "license": "ISC"}
  ]
}`)
	got, err := parsePnpm(data)
	if err != nil {
		t.Fatal(err)
	}
	want := []jsPackage{
		{Name: "abc", Version: "1.0.0", Dir: "/w/abc", License: "ISC"},
		{Name: "react", Version: "18.0.0", Dir: "/w/react18", License: "MIT"},
		{Name: "react", Version: "19.3.1", Dir: "/w/react19", License: "MIT"},
		{Name: "react-dom", Version: "19.3.1", Dir: "/w/react-dom", License: "MIT"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("package %d: got %+v, want %+v", i, got[i], want[i])
		}
	}

	if _, err := parsePnpm([]byte(`{"MIT":[{"name":"x","versions":["1","2"],"paths":["/a"]}]}`)); err == nil {
		t.Fatal("versions and paths of different lengths: want an error")
	}
	if _, err := parsePnpm([]byte(`not json`)); err == nil {
		t.Fatal("bad JSON: want an error")
	}
}

func TestTrimAt(t *testing.T) {
	text := "# Core license\nMIT\n\n# Licenses of bundled dependencies\nlots\n"
	if got := trimAt(text, "# Licenses of bundled dependencies"); got != "# Core license\nMIT\n" {
		t.Fatalf("got %q", got)
	}
	if got := trimAt("MIT\n", "# missing"); got != "MIT\n" {
		t.Fatalf("no marker: got %q", got)
	}
}

func TestRenderStable(t *testing.T) {
	comps := []component{
		{Name: "react", Version: "19.3.1", Ecosystem: ecoJS, Files: []licenseFile{{Name: "LICENSE", Text: "react MIT\n"}}},
		{Name: "golang.org/x/net", Version: "v0.65.0", Ecosystem: ecoGo, Files: []licenseFile{{Name: "LICENSE", Text: "net BSD\n"}, {Name: "PATENTS", Text: "patents\n"}}},
		{Name: "github.com/a/b", Version: "v1.0.0", Ecosystem: ecoGo, Files: []licenseFile{{Name: "LICENSE", Text: "ab MIT\n"}}},
		{Name: "vite", Version: "8.4.4", Ecosystem: ecoJS, Note: "runtime helpers", Files: []licenseFile{{Name: "LICENSE.md", Text: "vite MIT\n"}}},
	}
	goLic := []licenseFile{{Name: "LICENSE", Text: "Go BSD\n"}}
	var a, b bytes.Buffer
	if err := render(&a, goLic, comps); err != nil {
		t.Fatal(err)
	}
	// Reversed input gives the same file.
	rev := make([]component, len(comps))
	for i := range comps {
		rev[len(comps)-1-i] = comps[i]
	}
	if err := render(&b, goLic, rev); err != nil {
		t.Fatal(err)
	}
	if a.String() != b.String() {
		t.Fatal("output depends on input order")
	}
	out := a.String()
	if !strings.HasPrefix(out, "Third-party notices for Peeling Machine\n") {
		t.Fatalf("header missing:\n%s", out)
	}

	contents := []string{
		"  Go standard library and runtime\n",
		"  github.com/a/b v1.0.0\n",
		"  golang.org/x/net v0.65.0\n",
		"  react 19.3.1 (npm)\n",
		"  vite 8.4.4 (npm; runtime helpers)\n",
	}
	last := -1
	for _, line := range contents {
		i := strings.Index(out, line)
		if i < 0 || i < last {
			t.Fatalf("contents line %q missing or out of order:\n%s", line, out)
		}
		last = i
	}

	sep := strings.Repeat("-", 80) + "\n"
	if n := strings.Count(out, sep); n != 5 {
		t.Fatalf("%d separators, want 5 (one per entry)", n)
	}
	for _, s := range []string{"Go BSD\n", "net BSD\n", "--- PATENTS ---\npatents\n", "vite MIT\n"} {
		if !strings.Contains(out, s) {
			t.Fatalf("missing %q", s)
		}
	}
	if !strings.HasSuffix(out, "\n") || strings.HasSuffix(out, "\n\n") {
		t.Fatal("file should end with exactly one newline")
	}
}
