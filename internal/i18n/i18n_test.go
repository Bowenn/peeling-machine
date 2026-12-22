package i18n

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func sha12(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])[:12]
}

func TestValueJSON(t *testing.T) {
	var v Value
	if err := json.Unmarshal([]byte(`"x"`), &v); err != nil || v.Text != "x" || v.Plural != nil {
		t.Fatalf("string: %+v %v", v, err)
	}
	v = Value{}
	if err := json.Unmarshal([]byte(`{"one":"a","other":"b"}`), &v); err != nil || v.Plural["one"] != "a" || v.Plural["other"] != "b" {
		t.Fatalf("plural: %+v %v", v, err)
	}
	for _, bad := range []string{`3`, `null`, `["a"]`, `{"one":3}`} {
		if err := json.Unmarshal([]byte(bad), &v); err == nil {
			t.Errorf("%s: no error", bad)
		}
	}
	for _, in := range []Value{{Text: "a <b>"}, {Plural: map[string]string{"one": "1", "other": "{n}"}}} {
		b, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		var out Value
		if err := json.Unmarshal(b, &out); err != nil || !reflect.DeepEqual(in, out) {
			t.Errorf("round trip %s: %+v %v", b, out, err)
		}
	}
}

func TestValueMarshalNoEscape(t *testing.T) {
	for _, c := range []struct {
		v    Value
		want string
	}{
		{Value{Text: "<ca-dir> & co"}, `"<ca-dir> & co"`},
		{Value{Plural: map[string]string{"other": "<b>{n}</b>"}}, `{"other":"<b>{n}</b>"}`},
	} {
		// An encoder without HTML escaping (as `locales template` writes)
		// keeps < > & as they are.
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		err := enc.Encode(map[string]Value{"k": c.v})
		got := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(buf.String()), `{"k":`), "}")
		if err != nil || got != c.want {
			t.Errorf("%+v: %s, %v; want %s", c.v, got, err, c.want)
		}
	}
}

func TestHash(t *testing.T) {
	if got, want := Hash(Value{Text: "Clear"}), sha12("Clear"); got != want {
		t.Errorf("string: %s, want %s", got, want)
	}
	p := Value{Plural: map[string]string{"other": "{n} items", "one": "1 <item>"}}
	if got, want := Hash(p), sha12(`{"one":"1 <item>","other":"{n} items"}`); got != want {
		t.Errorf("plural: %s, want %s", got, want)
	}
	if len(Hash(Value{Text: ""})) != 12 {
		t.Error("hash length")
	}
}

func TestParse(t *testing.T) {
	good := `{"meta":{"code":"ja","name":"日本語","english_name":"Japanese","translator":"claude"},"gui":{"a":"x"},"pages":{},"source":{"gui.a":"0123456789ab"}}`
	c, err := Parse([]byte(good))
	if err != nil {
		t.Fatal(err)
	}
	if c.Meta.Code != "ja" || c.Meta.EnglishName != "Japanese" || c.GUI["a"].Text != "x" || c.Source["gui.a"] != "0123456789ab" {
		t.Errorf("parsed %+v", c)
	}
	for name, in := range map[string]string{
		"unknown field": `{"meta":{"code":"ja","name":"x"},"extra":1}`,
		"no meta":       `{"gui":{}}`,
		"not json":      `{`,
		"trailing":      `{"meta":{"code":"ja","name":"x"}} {}`,
		"too big":       `{"meta":{"code":"ja","name":"x"},"gui":{"a":"` + strings.Repeat("x", MaxFileSize) + `"}}`,
	} {
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func testEN() *Catalog {
	return &Catalog{
		Meta: Meta{Code: "en", Name: "English", EnglishName: "English"},
		GUI: map[string]Value{
			"toolbar.clear": {Text: "Clear"},
			"list.count":    {Plural: map[string]string{"one": "{n} exchange", "other": "{n} exchanges"}},
			"rules.saved":   {Text: "Saved {count} rules"},
			"good":          {Text: "Good"},
		},
		Pages: map[string]Value{"setup.title": {Text: "Set up this device"}},
	}
}

// translated returns a catalog for code with one good key and the given
// extra gui key, every source hash current.
func translated(code string, key string, v Value) *Catalog {
	en := testEN()
	c := &Catalog{
		Meta:   Meta{Code: code, Name: "Test", EnglishName: "Test", Translator: "claude"},
		GUI:    map[string]Value{"good": {Text: "Bien"}, key: v},
		Pages:  map[string]Value{},
		Source: map[string]string{"gui.good": Hash(en.GUI["good"])},
	}
	if ev, ok := en.GUI[key]; ok {
		c.Source["gui."+key] = Hash(ev)
	}
	return c
}

func TestValidateDrops(t *testing.T) {
	cases := []struct {
		name, key string
		v         Value
		reason    string
	}{
		{"unknown key", "nope", Value{Text: "x"}, "unknown key"},
		{"bad key shape", "Bad Key", Value{Text: "x"}, "unknown key"},
		{"placeholders differ", "rules.saved", Value{Text: "{cuont} reglas guardadas"}, "placeholders differ"},
		{"placeholder missing", "rules.saved", Value{Text: "reglas guardadas"}, "placeholders differ"},
		{"plural placeholder", "list.count", Value{Plural: map[string]string{"one": "{n} x", "other": "{m} x"}}, "placeholders differ"},
		{"plural without other", "list.count", Value{Plural: map[string]string{"one": "{n} x"}}, "plural without other"},
		{"bad plural category", "list.count", Value{Plural: map[string]string{"other": "{n} x", "lots": "{n} x"}}, "bad plural category"},
		{"too long", "toolbar.clear", Value{Text: strings.Repeat("x", MaxValueLen+1)}, "too long"},
		{"control character", "toolbar.clear", Value{Text: "a\tb"}, "control character"},
		{"del", "toolbar.clear", Value{Text: "a\x7fb"}, "control character"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := translated("es", tc.key, tc.v)
			kept, dropped, err := Validate(c, testEN())
			if err != nil {
				t.Fatal(err)
			}
			want := []Problem{{Key: "gui." + tc.key, Reason: tc.reason}}
			if !reflect.DeepEqual(dropped, want) {
				t.Fatalf("dropped %v, want %v", dropped, want)
			}
			if _, ok := kept.GUI[tc.key]; ok {
				t.Error("dropped key kept")
			}
			if kept.GUI["good"].Text != "Bien" {
				t.Error("good key lost")
			}
			if _, ok := c.GUI[tc.key]; !ok {
				t.Error("input modified")
			}
		})
	}
}

func TestValidateKeepsGood(t *testing.T) {
	c := translated("es", "toolbar.clear", Value{Text: "Borrar\nlínea"})
	kept, dropped, err := Validate(c, testEN())
	if err != nil || len(dropped) != 0 || kept.GUI["toolbar.clear"].Text != "Borrar\nlínea" {
		t.Fatalf("kept %+v dropped %v err %v", kept, dropped, err)
	}
	// A plural English key may be a plain string in a language without
	// plural forms, and the reverse.
	c = translated("ja", "list.count", Value{Text: "{n} 件"})
	if _, dropped, _ := Validate(c, testEN()); len(dropped) != 0 {
		t.Errorf("string for plural: %v", dropped)
	}
	if _, dropped, err := Validate(testEN(), testEN()); err != nil || len(dropped) != 0 {
		t.Errorf("English against itself: %v %v", dropped, err)
	}
}

func TestValidateStale(t *testing.T) {
	c := translated("es", "toolbar.clear", Value{Text: "Borrar"})
	c.Source["gui.toolbar.clear"] = "000000000000"
	delete(c.Source, "gui.good")
	kept, problems, err := Validate(c, testEN())
	if err != nil {
		t.Fatal(err)
	}
	want := []Problem{{Key: "gui.good", Reason: "stale"}, {Key: "gui.toolbar.clear", Reason: "stale"}}
	if !reflect.DeepEqual(problems, want) {
		t.Fatalf("problems %v, want %v", problems, want)
	}
	if kept.GUI["toolbar.clear"].Text != "Borrar" || kept.GUI["good"].Text != "Bien" {
		t.Error("stale keys must be kept")
	}
}

func TestValidateFileErrors(t *testing.T) {
	for name, m := range map[string]Meta{
		"script code": {Code: "<script>", Name: "x"},
		"empty code":  {Code: "", Name: "x"},
		"path code":   {Code: "../../", Name: "x"},
		"empty name":  {Code: "ja", Name: ""},
	} {
		c := translated("es", "good", Value{Text: "x"})
		c.Meta = m
		if _, _, err := Validate(c, testEN()); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestCompleteness(t *testing.T) {
	en := testEN() // 5 keys
	c := &Catalog{Meta: Meta{Code: "es", Name: "Español"},
		GUI: map[string]Value{
			"toolbar.clear": {Text: "Borrar"},                                                             // translated
			"good":          {Text: "Good"},                                                               // same as English: untranslated
			"list.count":    {Plural: map[string]string{"one": "{n} exchange", "other": "{n} exchanges"}}, // same plural forms
			"rules.saved":   {Plural: map[string]string{"other": "Saved {count} rules"}},                  // a plural where English has a string
			"unknown":       {Text: "x"},                                                                  // not an English key
		},
		Pages: map[string]Value{"setup.title": {Text: "Set up this device"}},
	}
	if got := Completeness(c, en); got != 2.0/5 {
		t.Errorf("Completeness = %v, want 0.4", got)
	}
	if got := Completeness(en, en); got != 1 {
		t.Errorf("English = %v", got)
	}
	for f, want := range map[float64]int{0: 0, 0.29: 29, 0.999: 99, 1: 100, 2.0 / 3: 66} {
		if got := Percent(f); got != want {
			t.Errorf("Percent(%v) = %d, want %d", f, got, want)
		}
	}
}
