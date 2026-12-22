package i18n

import (
	"io/fs"
	"reflect"
	"strings"
	"testing"
)

// testSet has English and four translations, ja with every key, the others
// with only some.
func testSet(t *testing.T) *Set {
	t.Helper()
	// The pages section repeats the gui keys, so Pages(code).T can be
	// tested on them.
	en := testEN()
	for k, v := range en.GUI {
		en.Pages[k] = v
	}
	mk := func(code, name, english string, gui map[string]Value) *Catalog {
		c := &Catalog{Meta: Meta{Code: code, Name: name, EnglishName: english, Translator: "claude"}, GUI: gui, Pages: map[string]Value{}, Source: map[string]string{}}
		for k, v := range gui {
			c.Pages[k] = v
			c.Source["gui."+k] = Hash(en.GUI[k])
			c.Source["pages."+k] = Hash(en.GUI[k])
		}
		return c
	}
	ja := mk("ja", "日本語", "Japanese", map[string]Value{
		"toolbar.clear": {Text: "クリア"},
		"list.count":    {Plural: map[string]string{"other": "{n} 件"}},
		"rules.saved":   {Text: "{count} 件のルールを保存しました"},
		"good":          {Text: "良い"},
	})
	ja.Pages["setup.title"] = Value{Text: "このデバイスを設定"}
	ja.Source["pages.setup.title"] = Hash(en.Pages["setup.title"])
	es := mk("es", "Español", "Spanish", map[string]Value{
		"toolbar.clear": {Text: "Borrar"},
		"list.count":    {Plural: map[string]string{"one": "{n} intercambio", "other": "{n} intercambios"}},
	})
	s, err := NewSet(en, ja, mk("ko", "한국어", "Korean", map[string]Value{}), mk("zh-CN", "简体中文", "Simplified Chinese", map[string]Value{}), es)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestNewSetNeedsEnglish(t *testing.T) {
	ja := &Catalog{Meta: Meta{Code: "ja", Name: "日本語"}}
	if _, err := NewSet(ja); err == nil {
		t.Error("no English: no error")
	}
	if _, err := NewSet(testEN(), testEN()); err == nil {
		t.Error("two English: no error")
	}
}

func TestMatch(t *testing.T) {
	s := testSet(t)
	cases := []struct{ query, accept, want string }{
		{"", "", "en"},
		{"ja", "ko", "ja"},
		{"", "ko-KR,ko;q=0.9", "ko"},
		{"", "zh-TW", "zh-CN"},
		{"", "zh-HK", "zh-CN"},
		{"", "zh-Hant-HK, en;q=0.8", "zh-CN"},
		{"", "zh", "zh-CN"},
		{"", "es-MX", "es"},
		{"", "es-419,es;q=0.9", "es"},
		{"", "fr", "en"},
		{"", "fr, ja;q=0.5", "ja"},
		{"", "en-GB, ja;q=0.5", "en"},
		{"<script>", "ja", "ja"},
		{"../../", "", "en"},
		{strings.Repeat("a", 5<<10), "", "en"},
		{"zh-cn", "", "zh-CN"},
		{"JA", "", "ja"},
		{"fr", "ko", "ko"},
		{"", "garbage;;;q=x", "en"},
		{"", strings.Repeat("ja,", 3000), "en"},
	}
	for _, tc := range cases {
		if got := s.Match(tc.query, tc.accept); got != tc.want {
			q := tc.query
			if len(q) > 20 {
				q = q[:20] + "…"
			}
			a := tc.accept
			if len(a) > 20 {
				a = a[:20] + "…"
			}
			t.Errorf("Match(%q, %q) = %q, want %q", q, a, got, tc.want)
		}
	}
}

func TestTranslator(t *testing.T) {
	s := testSet(t)
	ja, es, en := s.Pages("ja"), s.Pages("es"), s.Pages("en")
	if got := ja.T("rules.saved", map[string]any{"count": 3}); got != "3 件のルールを保存しました" {
		t.Errorf("interpolation: %q", got)
	}
	if got := es.T("rules.saved", map[string]any{"count": 3}); got != "Saved 3 rules" {
		t.Errorf("missing key → English: %q", got)
	}
	if got := es.T("no.such.key", nil); got != "no.such.key" {
		t.Errorf("unknown key: %q", got)
	}
	if got := en.T("list.count", map[string]any{"n": 1}); got != "1 exchange" {
		t.Errorf("en one: %q", got)
	}
	if got := en.T("list.count", map[string]any{"n": 2}); got != "2 exchanges" {
		t.Errorf("en other: %q", got)
	}
	if got := en.T("list.count", map[string]any{"n": 1.5}); got != "1.5 exchanges" {
		t.Errorf("en float: %q", got)
	}
	if got := es.T("list.count", map[string]any{"n": int64(1)}); got != "1 intercambio" {
		t.Errorf("es one: %q", got)
	}
	if got := ja.T("list.count", map[string]any{"n": 1}); got != "1 件" {
		t.Errorf("ja other: %q", got)
	}
	if got := en.T("rules.saved", nil); got != "Saved {count} rules" {
		t.Errorf("no param keeps the placeholder: %q", got)
	}
	if got := s.Pages("vi").T("toolbar.clear", nil); got != "Clear" {
		t.Errorf("unknown language → English: %q", got)
	}
	if got := ja.T("setup.title", nil); got != "このデバイスを設定" {
		t.Errorf("pages: %q", got)
	}
}

func TestLanguages(t *testing.T) {
	got := testSet(t).Languages()
	var codes []string
	for _, l := range got {
		codes = append(codes, l.Code)
		if !l.Builtin || l.UserProvided {
			t.Errorf("%s: builtin %v user %v", l.Code, l.Builtin, l.UserProvided)
		}
	}
	if want := []string{"en", "zh-CN", "ja", "ko", "es"}; !reflect.DeepEqual(codes, want) {
		t.Fatalf("order %v, want %v", codes, want)
	}
	byCode := map[string]Language{}
	for _, l := range got {
		byCode[l.Code] = l
	}
	if byCode["en"].Completeness != 1 || byCode["ja"].Completeness != 1 || byCode["ko"].Completeness != 0 {
		t.Errorf("completeness %+v", byCode)
	}
	if c := byCode["es"].Completeness; c != 4.0/9 { // 2 + 2 of 4 + 5 keys
		t.Errorf("es completeness %v", c)
	}
	if byCode["ja"].Name != "日本語" || byCode["ja"].EnglishName != "Japanese" {
		t.Errorf("names %+v", byCode["ja"])
	}
}

func TestGUIMerged(t *testing.T) {
	s := testSet(t)
	es := s.GUI("es")
	if es["toolbar.clear"].Text != "Borrar" || es["good"].Text != "Good" || len(es) != 4 {
		t.Errorf("merged %+v", es)
	}
	es["toolbar.clear"] = Value{Text: "changed"}
	if s.GUI("es")["toolbar.clear"].Text != "Borrar" {
		t.Error("GUI returned shared state")
	}
	if s.GUI("vi")["toolbar.clear"].Text != "Clear" {
		t.Error("unknown language → English")
	}
}

// TestBuiltinCatalogsComplete is the gate for the shipped catalogs: every
// translation validates against English with no problem at all (nothing
// dropped, nothing stale), has every English key, and says who translated
// it.
func TestBuiltinCatalogsComplete(t *testing.T) {
	en := loadEmbedded(t, "en")
	if len(en.Source) != 0 {
		t.Error("en.json has a source section")
	}
	if _, problems, err := Validate(en, en); err != nil || len(problems) != 0 {
		t.Fatalf("en.json: %v %v", err, problems)
	}
	files, _ := fs.Glob(localesFS, "locales/*.json")
	var codes []string
	for _, f := range files {
		code := strings.TrimSuffix(strings.TrimPrefix(f, "locales/"), ".json")
		codes = append(codes, code)
		if code == "en" {
			continue
		}
		c := loadEmbedded(t, code)
		if c.Meta.Code != code {
			t.Errorf("%s: meta.code %q", f, c.Meta.Code)
		}
		if c.Meta.Translator != "claude" {
			t.Errorf("%s: translator %q", f, c.Meta.Translator)
		}
		_, problems, err := Validate(c, en)
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		for _, p := range problems {
			t.Errorf("%s: %s", f, p)
		}
		for section, keys := range map[string]map[string]Value{"gui": en.GUI, "pages": en.Pages} {
			have := c.GUI
			if section == "pages" {
				have = c.Pages
			}
			for k := range keys {
				if _, ok := have[k]; !ok {
					t.Errorf("%s: %s.%s missing", f, section, k)
				}
			}
		}
		for k := range c.Source {
			sec, key, _ := strings.Cut(k, ".")
			_, inGUI := en.GUI[key]
			_, inPages := en.Pages[key]
			if !(sec == "gui" && inGUI) && !(sec == "pages" && inPages) {
				t.Errorf("%s: source has %s, which English doesn't", f, k)
			}
		}
	}
	if want := []string{"en", "es", "ja", "ko", "zh-CN"}; !reflect.DeepEqual(codes, want) {
		t.Errorf("built-in codes %v, want %v", codes, want)
	}
	// Builtin must load them.
	if got := len(Builtin().Languages()); got != len(codes) {
		t.Errorf("Builtin has %d languages", got)
	}
}

func loadEmbedded(t *testing.T, code string) *Catalog {
	t.Helper()
	b, err := localesFS.ReadFile("locales/" + code + ".json")
	if err != nil {
		t.Fatal(err)
	}
	c, err := Parse(b)
	if err != nil {
		t.Fatalf("%s.json: %v", code, err)
	}
	return c
}
