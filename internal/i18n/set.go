package i18n

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/text/language"
)

//go:embed locales/*.json
var localesFS embed.FS

// builtinOrder is the order of the built-in languages in menus; other
// codes follow sorted.
var builtinOrder = []string{"en", "zh-CN", "ja", "ko", "es"}

// Language describes one available language.
type Language struct {
	Code         string  `json:"code"`
	Name         string  `json:"name"`
	EnglishName  string  `json:"english_name"`
	Builtin      bool    `json:"builtin"`
	UserProvided bool    `json:"user_provided"`
	Completeness float64 `json:"completeness"` // share of English keys translated (Completeness)
}

// entry is one language of a Set.
type entry struct {
	cat          *Catalog // validated; English for "en"
	tag          language.Tag
	builtin      bool
	userProvided bool
}

// setState is what a Set holds at one moment. It is never modified once
// stored, so readers need no lock; a reload (outside languages) builds a
// new one and swaps it in.
type setState struct {
	en      *Catalog
	langs   map[string]*entry
	order   []string // codes, English first
	matcher language.Matcher
	hant    bool // a Traditional Chinese language is available
}

// Set is the languages a server offers: English, the built-in
// translations and, later, languages from outside the binary. It is safe
// for concurrent use.
type Set struct {
	state atomic.Pointer[setState]
	dir   *dirWatch // the outside folder (FromDir), or nil
}

// Has reports whether code is exactly the code of an available language.
func (s *Set) Has(code string) bool {
	_, ok := s.state.Load().langs[code]
	return ok
}

// Dir is the outside folder the Set reads, or "".
func (s *Set) Dir() string {
	if s.dir == nil {
		return ""
	}
	return s.dir.dir
}

// Check reloads the outside folder now (one poll tick), for tests and
// one-shot readers. A Set without a folder ignores it.
func (s *Set) Check() {
	if s.dir != nil {
		s.dir.check()
	}
}

// Stop ends the outside folder's poll loop; the languages stay as they
// are. Safe to call more than once, and on a Set without a folder.
func (s *Set) Stop() {
	if s.dir != nil {
		s.dir.stopLoop()
	}
}

// NewSet builds a Set from built-in catalogs: exactly one must be English
// ("en"). Every other catalog is validated against it and keys Validate
// drops are left out (strict callers run Validate themselves).
func NewSet(builtin ...*Catalog) (*Set, error) {
	var en *Catalog
	for _, c := range builtin {
		if c != nil && c.Meta.Code == "en" {
			if en != nil {
				return nil, errors.New("two English catalogs")
			}
			en = c
		}
	}
	if en == nil {
		return nil, errors.New("no English catalog")
	}
	langs := map[string]*entry{}
	for _, c := range builtin {
		if c == nil {
			continue
		}
		kept, _, err := Validate(c, en)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", c.Meta.Code, err)
		}
		if c == en {
			kept.Source = nil
		}
		code := canonicalCode(kept.Meta.Code)
		if _, dup := langs[code]; dup {
			return nil, fmt.Errorf("two catalogs for %s", code)
		}
		langs[code] = &entry{cat: kept, tag: language.Make(code), builtin: true}
	}
	s := &Set{}
	s.state.Store(newState(langs))
	return s, nil
}

// canonicalCode is the code as built-in files spell it when it names one
// of them ("zh-cn" → "zh-CN"), else the tag's canonical form.
func canonicalCode(code string) string {
	for _, b := range builtinOrder {
		if strings.EqualFold(code, b) {
			return b
		}
	}
	if t, err := language.Parse(code); err == nil {
		return t.String()
	}
	return code
}

func newState(langs map[string]*entry) *setState {
	st := &setState{en: langs["en"].cat, langs: langs}
	rank := map[string]int{}
	for i, c := range builtinOrder {
		rank[c] = i
	}
	for code := range langs {
		st.order = append(st.order, code)
	}
	sort.Slice(st.order, func(i, j int) bool {
		ri, oki := rank[st.order[i]]
		rj, okj := rank[st.order[j]]
		switch {
		case oki && okj:
			return ri < rj
		case oki != okj:
			return oki
		}
		return st.order[i] < st.order[j]
	})
	tags := make([]language.Tag, len(st.order))
	for i, code := range st.order {
		tags[i] = langs[code].tag
		if isHant(tags[i]) {
			st.hant = true
		}
	}
	st.matcher = language.NewMatcher(tags)
	return st
}

var (
	builtinOnce sync.Once
	builtinSet  *Set
)

// Builtin is the Set of the embedded catalogs. It panics if one of them
// doesn't parse, which TestBuiltinCatalogsComplete rules out.
func Builtin() *Set {
	builtinOnce.Do(func() {
		files, err := fs.Glob(localesFS, "locales/*.json")
		if err != nil {
			panic(err)
		}
		var cats []*Catalog
		for _, f := range files {
			b, err := localesFS.ReadFile(f)
			if err != nil {
				panic(err)
			}
			c, err := Parse(b)
			if err != nil {
				panic(fmt.Sprintf("i18n: %s: %v", f, err))
			}
			cats = append(cats, c)
		}
		s, err := NewSet(cats...)
		if err != nil {
			panic("i18n: built-in catalogs: " + err.Error())
		}
		builtinSet = s
	})
	return builtinSet
}

// Languages lists the available languages, English first.
func (s *Set) Languages() []Language {
	st := s.state.Load()
	out := make([]Language, 0, len(st.order))
	for _, code := range st.order {
		e := st.langs[code]
		l := Language{Code: code, Name: e.cat.Meta.Name, EnglishName: e.cat.Meta.EnglishName, Builtin: e.builtin, UserProvided: e.userProvided, Completeness: 1}
		if code != "en" {
			l.Completeness = Completeness(e.cat, st.en)
		}
		out = append(out, l)
	}
	return out
}

// GUI is the gui section for code merged over English key by key: every
// English key, translated where code's catalog has it. An unknown code
// gives English. The map is the caller's.
func (s *Set) GUI(code string) map[string]Value {
	st := s.state.Load()
	out := make(map[string]Value, len(st.en.GUI))
	for k, v := range st.en.GUI {
		out[k] = v.clone()
	}
	if e, ok := st.langs[code]; ok && code != "en" {
		for k, v := range e.cat.GUI {
			out[k] = v.clone()
		}
	}
	return out
}

// Catalog is a copy of the catalog behind an available code (validated;
// an overridden built-in language merged with its outside file; no
// source), or nil.
func (s *Set) Catalog(code string) *Catalog {
	e, ok := s.state.Load().langs[code]
	if !ok {
		return nil
	}
	out := &Catalog{Meta: e.cat.Meta, GUI: make(map[string]Value, len(e.cat.GUI)), Pages: make(map[string]Value, len(e.cat.Pages))}
	for k, v := range e.cat.GUI {
		out.GUI[k] = v.clone()
	}
	for k, v := range e.cat.Pages {
		out.Pages[k] = v.clone()
	}
	return out
}

// Completeness is the share of English keys (gui and pages together) that
// c translates: a key counts when c has it and its value differs from
// English's, so a fresh `locales template` file is 0 and strings that
// legitimately stay the same ("JSON") count as untranslated. English
// itself is 1.
func Completeness(c, en *Catalog) float64 {
	if c == en {
		return 1
	}
	total := len(en.GUI) + len(en.Pages)
	if total == 0 {
		return 1
	}
	n := 0
	count := func(vals, english map[string]Value) {
		for k, ev := range english {
			if v, ok := vals[k]; ok && !sameValue(v, ev) {
				n++
			}
		}
	}
	count(c.GUI, en.GUI)
	count(c.Pages, en.Pages)
	return float64(n) / float64(total)
}

// Percent is a completeness as a whole percentage, rounded down (so only
// a complete language shows 100).
func Percent(completeness float64) int {
	return int(math.Floor(completeness*100 + 1e-9))
}

// sameValue reports whether two values are the same text: equal strings,
// or equal plural forms.
func sameValue(a, b Value) bool {
	if (a.Plural == nil) != (b.Plural == nil) {
		return false
	}
	if a.Plural == nil {
		return a.Text == b.Text
	}
	if len(a.Plural) != len(b.Plural) {
		return false
	}
	for k, s := range a.Plural {
		if t, ok := b.Plural[k]; !ok || s != t {
			return false
		}
	}
	return true
}

// Tag is the language tag of an available code, or English's.
func (s *Set) Tag(code string) language.Tag {
	if e, ok := s.state.Load().langs[code]; ok {
		return e.tag
	}
	return language.English
}
