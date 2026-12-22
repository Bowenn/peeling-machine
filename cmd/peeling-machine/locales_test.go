package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bowen/peeling-machine/internal/i18n"
)

func runLocalesT(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errb bytes.Buffer
	code = runLocales(args, &out, &errb)
	return out.String(), errb.String(), code
}

func builtinEN(t *testing.T) *i18n.Catalog {
	t.Helper()
	return i18n.Builtin().Catalog("en")
}

func TestLocalesTemplate(t *testing.T) {
	out, errOut, code := runLocalesT(t, "template", "vi")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	c, err := i18n.Parse([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	en := builtinEN(t)
	_, problems, err := i18n.Validate(c, en)
	if err != nil || len(problems) != 0 {
		t.Fatalf("validate: %v %v", err, problems)
	}
	want := i18n.Meta{Code: "vi", Name: "Tiếng Việt", EnglishName: "Vietnamese", Translator: ""}
	if c.Meta != want {
		t.Errorf("meta %+v, want %+v", c.Meta, want)
	}
	if len(c.GUI) != len(en.GUI) || len(c.Pages) != len(en.Pages) {
		t.Errorf("%d / %d keys, want %d / %d", len(c.GUI), len(c.Pages), len(en.GUI), len(en.Pages))
	}
	for k, v := range en.GUI {
		if got, _ := json.Marshal(c.GUI[k]); string(got) != string(mustJSON(t, v)) {
			t.Errorf("gui.%s = %s, want English", k, got)
			break
		}
	}
	if strings.Contains(out, `\u003c`) || strings.Contains(out, `\u0026`) {
		t.Error("output escapes < or &")
	}
	if !strings.Contains(out, `"translator": ""`) {
		t.Error("translator not empty")
	}
}

func mustJSON(t *testing.T, v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestLocalesTemplateFrom(t *testing.T) {
	out, errOut, code := runLocalesT(t, "template", "ja-JP", "--from", "ja")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	c, err := i18n.Parse([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	ja := i18n.Builtin().Catalog("ja")
	if c.GUI["toolbar.clear"].Text != ja.GUI["toolbar.clear"].Text || c.Meta.Name != "日本語" || c.Meta.Code != "ja-JP" {
		t.Errorf("meta %+v, clear %q", c.Meta, c.GUI["toolbar.clear"].Text)
	}
	if _, problems, _ := i18n.Validate(c, builtinEN(t)); len(problems) != 0 {
		t.Errorf("problems %v", problems)
	}
	// The flag may also come before the code.
	if _, _, code := runLocalesT(t, "template", "--from", "ko", "ko"); code != 0 {
		t.Errorf("--from before the code: exit %d", code)
	}

	for _, args := range [][]string{
		{"template", "vi", "--from", "fr"},
		{"template", "en"},
		{"template", "EN"},
		{"template", "x!"},
		{"template"},
		{"template", "vi", "ko"},
	} {
		_, errOut, code := runLocalesT(t, args...)
		if code != 2 || errOut == "" {
			t.Errorf("%v: exit %d, stderr %q", args, code, errOut)
		}
	}
	if _, errOut, _ := runLocalesT(t, "template", "vi", "--from", "fr"); !strings.Contains(errOut, "zh-CN") {
		t.Errorf("--from fr doesn't list the built-ins: %q", errOut)
	}
}

// writeTemplate writes `locales template code` into dir/name after edit.
func writeTemplate(t *testing.T, dir, name, code string, edit func(c *i18n.Catalog)) string {
	t.Helper()
	out, _, rc := runLocalesT(t, "template", code)
	if rc != 0 {
		t.Fatal("template failed")
	}
	c, err := i18n.Parse([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		edit(c)
	}
	data, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLocalesCheck(t *testing.T) {
	dir := t.TempDir()
	broken := writeTemplate(t, dir, "vi.json", "vi", func(c *i18n.Catalog) {
		c.GUI["toolbar.clear"] = i18n.Value{Text: "Xóa"}
		c.Source["gui.toolbar.download-ca"] = "000000000000"        // stale
		c.GUI["app.clear-failed"] = i18n.Value{Text: "Lỗi: {eror}"} // dropped
		delete(c.GUI, "toolbar.breakpoints")                        // missing
	})
	out, _, code := runLocalesT(t, "check", broken)
	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	for _, want := range []string{
		"vi (Vietnamese)",
		"missing (1)", "gui.toolbar.breakpoints",
		"stale (1)", "gui.toolbar.download-ca",
		"dropped (1)", "gui.app.clear-failed: placeholders differ",
		"same as English",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}

	ok := writeTemplate(t, dir, "ja.json", "ja", func(c *i18n.Catalog) {
		c.GUI = map[string]i18n.Value{"toolbar.clear": {Text: "全部消す"}}
		c.Pages = map[string]i18n.Value{}
		c.Source = map[string]string{"gui.toolbar.clear": c.Source["gui.toolbar.clear"]}
	})
	out, _, code = runLocalesT(t, "check", ok)
	if code != 0 {
		t.Errorf("an override file: exit %d\n%s", code, out)
	}
	if !strings.Contains(out, "overrides the built-in 日本語") {
		t.Errorf("no override note:\n%s", out)
	}

	wrongName := writeTemplate(t, dir, "ko.json", "vi", nil)
	english := filepath.Join(dir, "en.json")
	if err := os.WriteFile(english, []byte(`{"meta": {"code": "en", "name": "English"}, "gui": {}, "pages": {}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	badJSON := filepath.Join(dir, "it.json")
	if err := os.WriteFile(badJSON, []byte(`{"meta": `), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ path, want string }{
		{wrongName, "file name"},
		{english, "English"},
		{badJSON, "catalog"},
		{filepath.Join(dir, "none.json"), "no such file"},
	} {
		out, errOut, code := runLocalesT(t, "check", c.path)
		if code != 1 || !strings.Contains(out+errOut, c.want) {
			t.Errorf("%s: exit %d, output %q %q", filepath.Base(c.path), code, out, errOut)
		}
	}
}

func TestLocalesList(t *testing.T) {
	dir := t.TempDir()
	writeTemplate(t, dir, "vi.json", "vi", func(c *i18n.Catalog) {
		keep := map[string]i18n.Value{"toolbar.clear": {Text: "Xóa"}}
		c.GUI, c.Pages = keep, map[string]i18n.Value{}
	})
	if err := os.WriteFile(filepath.Join(dir, "it.json"), []byte(`{`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errOut, code := runLocalesT(t, "list", "--locales", dir)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 7 { // header + 5 built-in + vi
		t.Fatalf("%d lines:\n%s", len(lines), out)
	}
	last := strings.Fields(lines[6])
	if last[0] != "vi" || !strings.Contains(lines[6], "Tiếng Việt") || !strings.Contains(lines[6], "user-provided") || !strings.HasSuffix(lines[6], "Tiếng Việt") || !strings.Contains(lines[6], "%") {
		t.Errorf("vi line %q", lines[6])
	}
	if !strings.Contains(out, "built-in") || !strings.HasPrefix(lines[1], "en") {
		t.Errorf("built-ins:\n%s", out)
	}
	if !strings.Contains(errOut, "it.json") {
		t.Errorf("no warning for the broken file: %q", errOut)
	}

	caDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(caDir, "locales"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeTemplate(t, filepath.Join(caDir, "locales"), "vi.json", "vi", nil)
	out, errOut, code = runLocalesT(t, "list", "--ca-dir", caDir)
	if code != 0 || !strings.Contains(out, "Tiếng Việt") || errOut != "" {
		t.Errorf("--ca-dir: exit %d\n%s\n%s", code, out, errOut)
	}
	// A missing default folder is fine and quiet.
	out, errOut, code = runLocalesT(t, "list", "--ca-dir", t.TempDir())
	if code != 0 || errOut != "" || strings.Count(out, "\n") != 6 {
		t.Errorf("missing default folder: exit %d\n%s\n%s", code, out, errOut)
	}
}

func TestLocalesUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"frob"}, {"check"}, {"check", "a", "b"}, {"list", "extra"}} {
		_, errOut, code := runLocalesT(t, args...)
		if code != 2 || !strings.Contains(errOut, "usage") {
			t.Errorf("%v: exit %d, stderr %q", args, code, errOut)
		}
	}
}

// check and list report the same completeness: translated keys only.
func TestLocalesCheckMatchesList(t *testing.T) {
	percent := func(t *testing.T, out, code string) string {
		t.Helper()
		for _, line := range strings.Split(out, "\n") {
			if f := strings.Fields(line); len(f) > 1 && f[0] == code {
				return f[1]
			}
		}
		t.Fatalf("no %s line in\n%s", code, out)
		return ""
	}
	dir := t.TempDir()
	fresh := writeTemplate(t, dir, "vi.json", "vi", nil)
	out, _, _ := runLocalesT(t, "check", fresh)
	if !strings.Contains(out, "translated 0% (0 of ") {
		t.Errorf("a fresh template:\n%s", out)
	}
	list, _, _ := runLocalesT(t, "list", "--locales", dir)
	if got := percent(t, list, "vi"); got != "0%" {
		t.Errorf("list: vi %s", got)
	}

	writeTemplate(t, dir, "vi.json", "vi", func(c *i18n.Catalog) {
		c.GUI["toolbar.clear"] = i18n.Value{Text: "Xóa"}
	})
	ja := writeTemplate(t, dir, "ja.json", "ja", func(c *i18n.Catalog) {
		c.GUI = map[string]i18n.Value{"toolbar.clear": {Text: "Clear"}} // back to English
		c.Pages = map[string]i18n.Value{}
	})
	list, _, _ = runLocalesT(t, "list", "--locales", dir)
	for _, c := range []struct{ code, path string }{{"vi", filepath.Join(dir, "vi.json")}, {"ja", ja}} {
		out, _, _ := runLocalesT(t, "check", c.path)
		want := "translated " + percent(t, list, c.code) + " ("
		if !strings.Contains(out, want) {
			t.Errorf("%s: check lacks %q:\n%s", c.code, want, out)
		}
	}
	if got := percent(t, list, "ja"); got == "100%" {
		t.Errorf("ja with a key set back to English: %s", got)
	}
}
