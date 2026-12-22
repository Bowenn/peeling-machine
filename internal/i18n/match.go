package i18n

import "golang.org/x/text/language"

const (
	maxQueryLen  = 35      // longest ?lang= worth parsing (BCP 47 tags are short)
	maxAcceptLen = 4 << 10 // longest Accept-Language worth parsing
)

var zhCN = language.MustParse("zh-CN")

// isHant reports whether t is Chinese in Traditional script (zh-TW, zh-HK,
// zh-MO, zh-Hant…), counting the script the region implies.
func isHant(t language.Tag) bool {
	base, _ := t.Base()
	if base.String() != "zh" {
		return false
	}
	script, _ := t.Script()
	return script.String() == "Hant"
}

// Match picks the language for a request: query (a ?lang= value) when it
// names an available language, else the best match for the
// Accept-Language header, else English. Traditional Chinese falls to
// Simplified while no Traditional Chinese language is available. The
// result is always a code of the Set, never the input.
func (s *Set) Match(query, acceptLanguage string) string {
	st := s.state.Load()
	if query != "" && len(query) <= maxQueryLen {
		if t, err := language.Parse(query); err == nil {
			if code, ok := st.match(t); ok {
				return code
			}
		}
	}
	if acceptLanguage != "" && len(acceptLanguage) <= maxAcceptLen {
		if tags, _, err := language.ParseAcceptLanguage(acceptLanguage); err == nil && len(tags) > 0 {
			if code, ok := st.match(tags...); ok {
				return code
			}
		}
	}
	return "en"
}

// match runs the matcher over tags, in preference order.
func (st *setState) match(tags ...language.Tag) (string, bool) {
	if !st.hant {
		for i, t := range tags {
			if isHant(t) {
				tags[i] = zhCN
			}
		}
	}
	// The first preference that matches well wins: the matcher alone
	// would take "zh-HK, zh" to zh-CN (an exact match for the later
	// "zh") over zh-TW (a High one for "zh-HK").
	if len(tags) > 1 {
		for _, t := range tags {
			if _, i, conf := st.matcher.Match(t); conf >= language.High && i >= 0 && i < len(st.order) {
				return st.order[i], true
			}
		}
	}
	_, i, conf := st.matcher.Match(tags...)
	if conf == language.No || i < 0 || i >= len(st.order) {
		return "", false
	}
	return st.order[i], true
}
