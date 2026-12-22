package i18n

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// dirLog collects a logger's lines.
type dirLog struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *dirLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *dirLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// lines are the logged lines containing every one of subs.
func (l *dirLog) lines(subs ...string) []string {
	var out []string
	for _, line := range strings.Split(l.String(), "\n") {
		if line == "" {
			continue
		}
		ok := true
		for _, s := range subs {
			if !strings.Contains(line, s) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, line)
		}
	}
	return out
}

func (l *dirLog) warns() []string { return l.lines("level=WARN") }

// dirRig is a folder of language files and a Set watching it, driven by
// Check rather than the poll loop.
type dirRig struct {
	t   *testing.T
	dir string
	set *Set
	log *dirLog
	mod time.Time // the next file's mtime, moved on by every write
}

func newDirRig(t *testing.T) *dirRig {
	t.Helper()
	r := &dirRig{t: t, dir: filepath.Join(t.TempDir(), "locales"), log: &dirLog{}, mod: time.Now().Add(-time.Hour)}
	if err := os.Mkdir(r.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return r
}

// open starts the Set over the folder.
func (r *dirRig) open(optional bool) *Set {
	r.t.Helper()
	s, err := fromDir(r.dir, dirOptions{optional: optional, log: slog.New(slog.NewTextHandler(r.log, nil))})
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(s.Stop)
	r.set = s
	return s
}

// writeRaw writes a file with a fresh mtime, so the watcher sees the
// change even on a filesystem with coarse timestamps.
func (r *dirRig) writeRaw(name string, data []byte) {
	r.t.Helper()
	p := filepath.Join(r.dir, name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		r.t.Fatal(err)
	}
	r.mod = r.mod.Add(time.Second)
	if err := os.Chtimes(p, r.mod, r.mod); err != nil {
		r.t.Fatal(err)
	}
}

func (r *dirRig) write(name string, c *Catalog) {
	r.t.Helper()
	b, err := json.Marshal(c)
	if err != nil {
		r.t.Fatal(err)
	}
	r.writeRaw(name, b)
}

func (r *dirRig) remove(name string) {
	r.t.Helper()
	if err := os.Remove(filepath.Join(r.dir, name)); err != nil {
		r.t.Fatal(err)
	}
}

// english is the built-in English catalog.
func english(t *testing.T) *Catalog {
	t.Helper()
	return Builtin().state.Load().en
}

// outside builds a catalog translating the given keys ("gui.k" / "pages.k")
// with current source hashes.
func outside(t *testing.T, code, name, englishName string, vals map[string]string) *Catalog {
	t.Helper()
	en := english(t)
	c := &Catalog{Meta: Meta{Code: code, Name: name, EnglishName: englishName, Translator: "community"},
		GUI: map[string]Value{}, Pages: map[string]Value{}, Source: map[string]string{}}
	for full, text := range vals {
		section, key, _ := strings.Cut(full, ".")
		switch section {
		case "gui":
			c.GUI[key] = Value{Text: text}
			c.Source[full] = Hash(en.GUI[key])
		case "pages":
			c.Pages[key] = Value{Text: text}
			c.Source[full] = Hash(en.Pages[key])
		default:
			t.Fatalf("bad key %q", full)
		}
	}
	return c
}

func vietnamese(t *testing.T) *Catalog {
	return outside(t, "vi", "Tiếng Việt", "Vietnamese", map[string]string{
		"gui.toolbar.clear":    "Xóa",
		"gui.app.clear-failed": "Xóa thất bại: {error}",
		"pages.setup.heading":  "Thiết lập thiết bị này",
	})
}

func findLang(t *testing.T, s *Set, code string) (Language, bool) {
	t.Helper()
	for _, l := range s.Languages() {
		if l.Code == code {
			return l, true
		}
	}
	return Language{}, false
}

func TestDirAddsLanguage(t *testing.T) {
	r := newDirRig(t)
	r.write("vi.json", vietnamese(t))
	s := r.open(false)

	l, ok := findLang(t, s, "vi")
	if !ok {
		t.Fatalf("vi not listed: %+v", s.Languages())
	}
	langs := s.Languages()
	if langs[len(langs)-1].Code != "vi" || langs[0].Code != "en" {
		t.Errorf("order %+v", langs)
	}
	en := english(t)
	want := Language{Code: "vi", Name: "Tiếng Việt", EnglishName: "Vietnamese", UserProvided: true,
		Completeness: 3 / float64(len(en.GUI)+len(en.Pages))}
	if l != want {
		t.Errorf("vi = %+v, want %+v", l, want)
	}
	gui := s.GUI("vi")
	if gui["toolbar.clear"].Text != "Xóa" || gui["toolbar.download-ca"].Text != en.GUI["toolbar.download-ca"].Text || len(gui) != len(en.GUI) {
		t.Errorf("GUI(vi): clear %q, %d keys", gui["toolbar.clear"].Text, len(gui))
	}
	if got := s.Pages("vi").T("setup.heading", nil); got != "Thiết lập thiết bị này" {
		t.Errorf("Pages(vi) = %q", got)
	}
	if !s.Has("vi") || s.Has("VI") || s.Has("fr") {
		t.Error("Has")
	}
	if s.Dir() != r.dir {
		t.Errorf("Dir = %q", s.Dir())
	}
	if w := r.log.warns(); len(w) != 0 {
		t.Errorf("warnings: %q", w)
	}
}

// Completeness counts translated keys: values equal to English (a fresh
// template) count as untranslated.
func TestDirCompletenessCountsTranslated(t *testing.T) {
	r := newDirRig(t)
	en := english(t)
	c := &Catalog{Meta: Meta{Code: "vi", Name: "Tiếng Việt", EnglishName: "Vietnamese"}, GUI: map[string]Value{}, Pages: map[string]Value{}, Source: map[string]string{}}
	for k, v := range en.GUI {
		c.GUI[k], c.Source["gui."+k] = v, Hash(v)
	}
	for k, v := range en.Pages {
		c.Pages[k], c.Source["pages."+k] = v, Hash(v)
	}
	r.write("vi.json", c)
	s := r.open(false)
	if l, _ := findLang(t, s, "vi"); l.Completeness != 0 {
		t.Errorf("an all-English file: completeness %v, want 0", l.Completeness)
	}
	c.GUI["toolbar.clear"] = Value{Text: "Xóa"}
	r.write("vi.json", c)
	s.Check()
	if l, _ := findLang(t, s, "vi"); l.Completeness != 1/float64(len(en.GUI)+len(en.Pages)) {
		t.Errorf("one translated key: completeness %v", l.Completeness)
	}
	// An override counts the merged language.
	before, _ := findLang(t, s, "ja")
	r.write("ja.json", outside(t, "ja", "日本語", "Japanese", map[string]string{"gui.toolbar.clear": "Clear"}))
	s.Check()
	after, _ := findLang(t, s, "ja")
	if after.Completeness >= before.Completeness {
		t.Errorf("overriding a key with the English text: %v → %v", before.Completeness, after.Completeness)
	}
	if want := Completeness(s.Catalog("ja"), en); after.Completeness != want {
		t.Errorf("ja completeness %v, Completeness of the merged catalog %v", after.Completeness, want)
	}
}

func TestDirOverlaysBuiltin(t *testing.T) {
	r := newDirRig(t)
	r.write("ja.json", outside(t, "ja", "日本語 (mine)", "Japanese", map[string]string{"gui.toolbar.clear": "全部消す"}))
	s := r.open(false)

	builtin := Builtin().GUI("ja")
	gui := s.GUI("ja")
	if gui["toolbar.clear"].Text != "全部消す" {
		t.Errorf("override not applied: %q", gui["toolbar.clear"].Text)
	}
	delete(gui, "toolbar.clear")
	delete(builtin, "toolbar.clear")
	if !reflect.DeepEqual(gui, builtin) {
		t.Error("other ja keys differ from the built-in ones")
	}
	l, _ := findLang(t, s, "ja")
	if !l.Builtin || !l.UserProvided || l.Name != "日本語" {
		t.Errorf("ja = %+v", l)
	}
	if got := Builtin().GUI("ja")["toolbar.clear"].Text; got == "全部消す" {
		t.Error("the built-in set was changed")
	}
}

// Review Focus 4: a misspelt placeholder drops that key only, with one
// warning.
func TestDirMisspeltPlaceholder(t *testing.T) {
	r := newDirRig(t)
	c := outside(t, "ja", "日本語", "Japanese", map[string]string{
		"gui.toolbar.clear":    "全部消す",
		"gui.app.clear-failed": "消せませんでした: {eror}",
	})
	r.write("ja.json", c)
	s := r.open(false)

	gui := s.GUI("ja")
	if gui["toolbar.clear"].Text != "全部消す" {
		t.Error("the good override was not applied")
	}
	if got, want := gui["app.clear-failed"], Builtin().GUI("ja")["app.clear-failed"]; got.Text != want.Text {
		t.Errorf("broken key = %q, want the built-in %q", got.Text, want.Text)
	}
	w := r.log.warns()
	if len(w) != 1 || !strings.Contains(w[0], "app.clear-failed") || !strings.Contains(w[0], ReasonPlaceholders) {
		t.Errorf("warnings %q", w)
	}
	s.Check()
	if len(r.log.warns()) != 1 {
		t.Error("warned again without a change")
	}
}

func TestDirIgnoresEnglish(t *testing.T) {
	r := newDirRig(t)
	c := outside(t, "en", "English", "English", map[string]string{"gui.toolbar.clear": "Wipe"})
	c.Source = nil
	r.write("en.json", c)
	s := r.open(false)

	if s.GUI("en")["toolbar.clear"].Text != "Clear" {
		t.Error("en.json was applied")
	}
	if l, _ := findLang(t, s, "en"); l.UserProvided {
		t.Error("English marked user-provided")
	}
	w := r.log.warns()
	if len(w) != 1 || !strings.Contains(w[0], "en.json") {
		t.Errorf("warnings %q", w)
	}
	s.Check()
	if len(r.log.warns()) != 1 {
		t.Error("warned again without a change")
	}
}

func TestDirRefusesFiles(t *testing.T) {
	r := newDirRig(t)
	big := vietnamese(t)
	big.Meta.Code = "de"
	big.GUI["toolbar.clear"] = Value{Text: strings.Repeat("x", 1000)}
	b, _ := json.Marshal(big)
	b = append(b, []byte(strings.Repeat(" ", MaxFileSize+1-len(b)))...)
	r.writeRaw("de.json", b)
	wrongName := vietnamese(t)
	wrongName.Meta.Code = "ko"
	r.write("fr.json", wrongName)
	badTag := vietnamese(t)
	badTag.Meta.Code = "xx-!!"
	r.write("xx-!!.json", badTag)
	r.writeRaw("it.json", []byte(`{"meta": {"code": "it", "name": "Italiano"}, "gui": {`))
	r.write("vi.json", vietnamese(t))
	s := r.open(false)

	for _, code := range []string{"de", "fr", "ko-x", "xx-!!", "it"} {
		if _, ok := findLang(t, s, code); ok {
			t.Errorf("%s loaded", code)
		}
	}
	if l, _ := findLang(t, s, "ko"); l.UserProvided {
		t.Error("fr.json (meta.code ko) overlaid ko")
	}
	if _, ok := findLang(t, s, "vi"); !ok {
		t.Error("vi not loaded next to the broken files")
	}
	for _, name := range []string{"de.json", "fr.json", "xx-!!.json", "it.json"} {
		if n := len(r.log.lines("level=WARN", name)); n != 1 {
			t.Errorf("%s: %d warnings, want 1: %q", name, n, r.log.warns())
		}
	}
}

func TestDirBrokenEditKeepsPrevious(t *testing.T) {
	r := newDirRig(t)
	r.write("vi.json", vietnamese(t))
	s := r.open(false)

	r.writeRaw("vi.json", []byte(`{"meta": `))
	s.Check()
	if s.GUI("vi")["toolbar.clear"].Text != "Xóa" {
		t.Fatal("broken edit dropped the previous version")
	}
	if n := len(r.log.warns()); n != 1 {
		t.Fatalf("%d warnings after a broken edit", n)
	}
	s.Check()
	if n := len(r.log.warns()); n != 1 {
		t.Errorf("%d warnings after a second check of the same version", n)
	}
	r.writeRaw("vi.json", []byte(`{"meta": {}`))
	s.Check()
	if n := len(r.log.warns()); n != 2 {
		t.Errorf("%d warnings after a second broken version", n)
	}
	good := vietnamese(t)
	good.GUI["toolbar.clear"] = Value{Text: "Xóa hết"}
	r.write("vi.json", good)
	s.Check()
	if s.GUI("vi")["toolbar.clear"].Text != "Xóa hết" {
		t.Error("good edit not applied")
	}
}

func TestDirRemovedFileDropsLanguage(t *testing.T) {
	r := newDirRig(t)
	r.write("vi.json", vietnamese(t))
	r.write("ja.json", outside(t, "ja", "日本語", "Japanese", map[string]string{"gui.toolbar.clear": "全部消す"}))
	s := r.open(false)

	r.remove("vi.json")
	r.remove("ja.json")
	s.Check()
	if _, ok := findLang(t, s, "vi"); ok || s.Has("vi") {
		t.Error("vi still listed")
	}
	if !reflect.DeepEqual(s.GUI("ja"), Builtin().GUI("ja")) {
		t.Error("ja keeps the removed override")
	}
	if l, _ := findLang(t, s, "ja"); l.UserProvided {
		t.Error("ja still user-provided")
	}
	if w := r.log.warns(); len(w) != 0 {
		t.Errorf("warnings: %q", w)
	}
}

// Review Focus 3: Traditional Chinese falls to Simplified only while no
// Traditional language is available.
func TestDirZhTW(t *testing.T) {
	r := newDirRig(t)
	s := r.open(false)
	if got := s.Match("", "zh-TW"); got != "zh-CN" {
		t.Fatalf("without zh-TW.json: %q", got)
	}
	r.write("zh-TW.json", outside(t, "zh-TW", "繁體中文", "Traditional Chinese", map[string]string{"gui.toolbar.clear": "清除"}))
	s.Check()
	for _, accept := range []string{"zh-TW", "zh-HK,zh;q=0.8", "zh-Hant"} {
		if got := s.Match("", accept); got != "zh-TW" {
			t.Errorf("Accept-Language %q: %q", accept, got)
		}
	}
	if got := s.Match("zh-TW", ""); got != "zh-TW" {
		t.Errorf("?lang=zh-TW: %q", got)
	}
	if got := s.Match("", "zh-CN"); got != "zh-CN" {
		t.Errorf("zh-CN: %q", got)
	}
}

// Review Focus 2: editor leftovers and other files are skipped quietly.
func TestDirSkipsLeftovers(t *testing.T) {
	r := newDirRig(t)
	junk := []byte(`not json`)
	for _, name := range []string{".vi.json.swp", ".vi.json-123.tmp", "vi.json~", "notes.txt", ".hidden.json"} {
		r.writeRaw(name, junk)
	}
	if err := os.Mkdir(filepath.Join(r.dir, "x.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	r.write("vi.json", vietnamese(t))
	s := r.open(false)
	if _, ok := findLang(t, s, "vi"); !ok {
		t.Error("vi not loaded")
	}
	if n := len(s.Languages()); n != 6 {
		t.Errorf("%d languages", n)
	}
	if w := r.log.warns(); len(w) != 0 {
		t.Errorf("warnings: %q", w)
	}
}

// Review Focus 5: the default folder may not exist yet, and may appear
// while the server runs.
func TestDirMissing(t *testing.T) {
	r := newDirRig(t)
	if err := os.Remove(r.dir); err != nil {
		t.Fatal(err)
	}
	s := r.open(true)
	s.Check()
	if r.log.String() != "" {
		t.Errorf("a missing default folder logged: %q", r.log.String())
	}
	if n := len(s.Languages()); n != 5 {
		t.Errorf("%d languages", n)
	}
	if err := os.Mkdir(r.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	r.write("vi.json", vietnamese(t))
	s.Check()
	if _, ok := findLang(t, s, "vi"); !ok {
		t.Error("vi not picked up once the folder appeared")
	}

	// An explicit folder that is missing is warned about once.
	r2 := newDirRig(t)
	if err := os.Remove(r2.dir); err != nil {
		t.Fatal(err)
	}
	s2 := r2.open(false)
	s2.Check()
	s2.Check()
	if n := len(r2.log.warns()); n != 1 {
		t.Errorf("%d warnings for a missing explicit folder: %q", n, r2.log.warns())
	}

	// A path that isn't a folder is an error.
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := fromDir(file, dirOptions{log: slog.New(slog.NewTextHandler(&dirLog{}, nil))}); err == nil {
		t.Error("a file as the folder: no error")
	}
}

func TestDirCaseDuplicates(t *testing.T) {
	r := newDirRig(t)
	r.write("zh-TW.json", outside(t, "zh-TW", "繁體中文", "Traditional Chinese", map[string]string{"gui.toolbar.clear": "清除"}))
	lower := outside(t, "zh-tw", "繁體中文", "Traditional Chinese", map[string]string{"gui.toolbar.clear": "清除 (lower)"})
	r.write("zh-tw.json", lower)
	entries, _ := os.ReadDir(r.dir)
	if len(entries) != 2 {
		t.Skip("the filesystem folds case")
	}
	s := r.open(false)
	n := 0
	for _, l := range s.Languages() {
		if strings.EqualFold(l.Code, "zh-TW") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d zh-TW languages", n)
	}
	if got := s.GUI("zh-TW")["toolbar.clear"].Text; got != "清除" {
		t.Errorf("zh-TW = %q, want the first file's", got)
	}
	if w := r.log.lines("level=WARN", "zh-tw.json"); len(w) != 1 {
		t.Errorf("warnings %q", r.log.warns())
	}
}

func TestDirConcurrentReads(t *testing.T) {
	r := newDirRig(t)
	r.write("vi.json", vietnamese(t))
	s := r.open(false)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 50; i++ {
			if i%2 == 0 {
				r.remove("vi.json")
			} else {
				r.write("vi.json", vietnamese(t))
			}
			s.Check()
		}
	}()
	for {
		select {
		case <-done:
			return
		default:
		}
		_ = s.Languages()
		_ = s.GUI("vi")
		_ = s.Match("vi", "ja")
		_ = s.Pages("vi").T("setup.heading", nil)
		_ = s.Has("vi")
	}
}
