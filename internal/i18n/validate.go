package i18n

import (
	"errors"
	"fmt"
	"regexp"
	"sort"

	"golang.org/x/text/language"
)

// Problem is one key Validate dropped, or reports as stale. Key is
// "<section>.<key>", like Catalog.Source.
type Problem struct {
	Key    string `json:"key"`
	Reason string `json:"reason"`
}

func (p Problem) String() string { return p.Key + ": " + p.Reason }

// The reasons Validate gives.
const (
	ReasonUnknownKey   = "unknown key"
	ReasonPlaceholders = "placeholders differ"
	ReasonNoOther      = "plural without other"
	ReasonBadCategory  = "bad plural category"
	ReasonTooLong      = "too long"
	ReasonControl      = "control character"
	ReasonStale        = "stale" // reported, the key is kept
)

var (
	keyRE         = regexp.MustCompile(`^[a-z0-9]+(?:[._-][a-z0-9]+)*$`)
	placeholderRE = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)
	categories    = map[string]bool{"zero": true, "one": true, "two": true, "few": true, "many": true, "other": true}
)

// placeholders is the set of {name} in every string of v.
func placeholders(v Value) map[string]bool {
	out := map[string]bool{}
	for _, s := range v.strings() {
		for _, m := range placeholderRE.FindAllStringSubmatch(s, -1) {
			out[m[1]] = true
		}
	}
	return out
}

func sameSet(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

// Validate checks c against English. A fault of the whole file (a meta code
// that is not a BCP 47 tag, no name) is an error. Faulty keys are left out
// of kept, each with a Problem; keys whose source hash is missing or no
// longer matches English are kept and reported as stale. c is not
// modified. Validate(en, en) checks English itself, which has no source.
func Validate(c, en *Catalog) (kept *Catalog, dropped []Problem, err error) {
	if c == nil || en == nil {
		return nil, nil, errors.New("catalog missing")
	}
	if c.Meta.Code == "" {
		return nil, nil, errors.New("meta.code is empty")
	}
	if len(c.Meta.Code) > 35 {
		return nil, nil, errors.New("meta.code is too long")
	}
	if _, perr := language.Parse(c.Meta.Code); perr != nil {
		return nil, nil, fmt.Errorf("meta.code %q is not a language tag", c.Meta.Code)
	}
	if c.Meta.Name == "" {
		return nil, nil, errors.New("meta.name is empty")
	}
	isEnglish := c == en || c.Meta.Code == en.Meta.Code
	kept = &Catalog{Meta: c.Meta, GUI: map[string]Value{}, Pages: map[string]Value{}}
	if len(c.Source) > 0 {
		kept.Source = make(map[string]string, len(c.Source))
		for k, h := range c.Source {
			kept.Source[k] = h
		}
	}
	check := func(section string, vals, english, out map[string]Value) {
		for key, v := range vals {
			full := section + "." + key
			ev, known := english[key]
			if reason := valueProblem(key, v, ev, known); reason != "" {
				dropped = append(dropped, Problem{Key: full, Reason: reason})
				continue
			}
			out[key] = v.clone()
			if !isEnglish && c.Source[full] != Hash(ev) {
				dropped = append(dropped, Problem{Key: full, Reason: ReasonStale})
			}
		}
	}
	check("gui", c.GUI, en.GUI, kept.GUI)
	check("pages", c.Pages, en.Pages, kept.Pages)
	sort.Slice(dropped, func(i, j int) bool {
		if dropped[i].Key != dropped[j].Key {
			return dropped[i].Key < dropped[j].Key
		}
		return dropped[i].Reason < dropped[j].Reason
	})
	return kept, dropped, nil
}

// valueProblem is why a value can't be kept, or "".
func valueProblem(key string, v, english Value, known bool) string {
	if !known || !keyRE.MatchString(key) {
		return ReasonUnknownKey
	}
	if v.Plural != nil {
		if _, ok := v.Plural["other"]; !ok {
			return ReasonNoOther
		}
		for cat := range v.Plural {
			if !categories[cat] {
				return ReasonBadCategory
			}
		}
	}
	for _, s := range v.strings() {
		if len(s) > MaxValueLen {
			return ReasonTooLong
		}
		for _, r := range s {
			if (r < 0x20 && r != '\n') || r == 0x7f {
				return ReasonControl
			}
		}
	}
	if !sameSet(placeholders(v), placeholders(english)) {
		return ReasonPlaceholders
	}
	return ""
}
