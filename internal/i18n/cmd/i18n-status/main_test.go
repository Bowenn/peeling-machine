package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func marker(src, hash string) string {
	return "<!-- i18n-source: " + src + " sha256:" + hash + " -->\n> [!NOTE]\n> notice\n"
}

func TestReport(t *testing.T) {
	en := []byte("# Guide\n\nText.\n")
	enOld := []byte("# Guide\n\nOld text.\n")
	fsys := fstest.MapFS{
		"README.md":                  {Data: []byte("# demo\n")},
		"docs/guide/en/README.md":    {Data: en},
		"docs/guide/en/01-one.md":    {Data: en},
		"docs/guide/en/02-two.md":    {Data: en},
		"README.zh-CN.md":            {Data: []byte("# demo\n\nbar\n\n" + marker("README.md", hash([]byte("# demo\n"))))},
		"docs/guide/zh-CN/README.md": {Data: []byte("# 指南\n\nbar\n\n" + marker("docs/guide/en/README.md", hash(en)))},
		"docs/guide/zh-CN/01-one.md": {Data: []byte("# 一\n\n" + marker("docs/guide/en/01-one.md", hash(enOld)))},
		"docs/guide/zh-CN/02-two.md": {Data: []byte("# 二\n\nno marker\n")},
		// ja has only the README, so its guide files are missing.
		"README.ja.md": {Data: []byte("# demo\n\nbar\n\n" + marker("README.md", hash([]byte("# demo\n"))))},
	}
	got := map[string]entry{}
	for _, e := range report(fsys, []string{"zh-CN", "ja"}) {
		got[e.Path] = e
	}
	for _, current := range []string{"README.zh-CN.md", "docs/guide/zh-CN/README.md", "README.ja.md"} {
		if e, ok := got[current]; ok {
			t.Errorf("%s is current but listed: %+v", current, e)
		}
	}
	if e := got["docs/guide/zh-CN/01-one.md"]; e.Problem != "stale" || e.Marker != hash(enOld) || e.Current != hash(en) || e.Source != "docs/guide/en/01-one.md" {
		t.Errorf("stale entry = %+v", e)
	}
	if e := got["docs/guide/zh-CN/02-two.md"]; e.Problem != "no marker" {
		t.Errorf("no-marker entry = %+v", e)
	}
	if e := got["docs/guide/ja/01-one.md"]; e.Problem != "missing" {
		t.Errorf("missing entry = %+v", e)
	}
	if len(got) != 5 { // 01-one stale, 02-two no marker, ja: index, 01, 02 missing
		t.Errorf("got %d entries, want 5: %+v", len(got), got)
	}
}

func TestRunExitsZero(t *testing.T) {
	dir := t.TempDir()
	write := func(p, s string) {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module x\n")
	write("README.md", "# demo\n\nnew\n")
	for _, code := range languages {
		write("README."+code+".md", "# demo\n\nbar\n\n"+marker("README.md", "000000000000"))
	}
	var out, errOut bytes.Buffer
	if code := run([]string{"-root", dir}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(out.String(), "stale    README.ja.md") || !strings.Contains(out.String(), "4 need updating") {
		t.Errorf("output:\n%s", out.String())
	}

	out.Reset()
	for _, code := range languages {
		write("README."+code+".md", "# demo\n\nbar\n\n"+marker("README.md", hash([]byte("# demo\n\nnew\n"))))
	}
	run([]string{"-root", dir}, &out, &errOut)
	if !strings.Contains(out.String(), "all 4 translations current") {
		t.Errorf("output:\n%s", out.String())
	}

	if code := run([]string{"-root", filepath.Join(dir, "nope")}, &out, &errOut); code != 0 {
		t.Errorf("missing root: exit %d", code)
	}
	if code := run([]string{"-bogus"}, &out, &errOut); code != 0 {
		t.Errorf("bad flag: exit %d", code)
	}
}
