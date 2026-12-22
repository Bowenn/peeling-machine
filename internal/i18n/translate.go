package i18n

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"
)

// Translator looks up catalog text in one language.
type Translator interface {
	// T is key's text with each {name} replaced by params[name]
	// (fmt.Sprint); a placeholder without a param stays as it is. A
	// plural value picks its form from params["n"]. A key the language
	// lacks gives English, a key English lacks gives the key.
	T(key string, params map[string]any) string
}

// Pages is the Translator for the pages section in code (an unknown code
// gives English).
func (s *Set) Pages(code string) Translator {
	st := s.state.Load()
	tr := translator{en: st.en.Pages, tag: language.English}
	if e, ok := st.langs[code]; ok {
		tr.vals, tr.tag = e.cat.Pages, e.tag
	}
	return tr
}

type translator struct {
	vals, en map[string]Value
	tag      language.Tag
}

func (tr translator) T(key string, params map[string]any) string {
	v, ok := tr.vals[key]
	tag := tr.tag
	if !ok {
		if v, ok = tr.en[key]; !ok {
			return key
		}
		tag = language.English
	}
	text := v.Text
	if v.Plural != nil {
		text = v.Plural["other"]
		if form, ok := v.Plural[pluralForm(tag, params["n"])]; ok {
			text = form
		}
	}
	return interpolate(text, params)
}

// interpolate replaces each {name} that params has.
func interpolate(text string, params map[string]any) string {
	if len(params) == 0 || !strings.Contains(text, "{") {
		return text
	}
	return placeholderRE.ReplaceAllStringFunc(text, func(m string) string {
		if p, ok := params[m[1:len(m)-1]]; ok {
			return fmt.Sprint(p)
		}
		return m
	})
}

// pluralForm is the CLDR cardinal category of n in tag's language, or
// "other" when n isn't a number.
func pluralForm(tag language.Tag, n any) string {
	var s string
	switch x := n.(type) {
	case int:
		s = strconv.FormatInt(int64(x), 10)
	case int8, int16, int32, int64:
		s = fmt.Sprint(x)
	case uint, uint8, uint16, uint32, uint64:
		s = fmt.Sprint(x)
	case float32:
		s = strconv.FormatFloat(float64(x), 'f', -1, 32)
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return "other"
		}
		s = strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return "other"
	}
	s = strings.TrimPrefix(s, "-")
	intPart, frac, _ := strings.Cut(s, ".")
	i, err := strconv.Atoi(intPart)
	if err != nil {
		i = math.MaxInt32 // too large to matter for any rule but "other"
	}
	f, _ := strconv.Atoi(frac)
	v := len(frac)
	switch plural.Cardinal.MatchPlural(tag, i, v, v, f, f) {
	case plural.Zero:
		return "zero"
	case plural.One:
		return "one"
	case plural.Two:
		return "two"
	case plural.Few:
		return "few"
	case plural.Many:
		return "many"
	}
	return "other"
}
