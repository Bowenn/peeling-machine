package api

// The language of the server-rendered pages (/pair, /setup and the "Token
// required" page): ?lang= when it names an available language, else the
// browser's Accept-Language, else English (i18n.Set.Match). Catalog text
// is plain text; it reaches the page only escaped, and the few words a
// sentence sets in <strong> or <code> come in through {placeholders} the
// template fills with fixed markup (pageLang.F).

import (
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/bowen/peeling-machine/internal/i18n"
)

// locales is the Set the pages use: Server.Locales, else the built-in one.
func (s *Server) locales() *i18n.Set {
	if s.Locales != nil {
		return s.Locales
	}
	return i18n.Builtin()
}

// langLink is one entry of a page's language switch.
type langLink struct {
	Code, Name, Href string
	Current          bool
}

// pageLang is what a page template needs to speak the request's language.
type pageLang struct {
	Code   string // the chosen language, always a code of the Set
	Chosen bool   // ?lang= named it (links keep it)
	Title  string // the page's <title>
	Switch []langLink
	tr     i18n.Translator
}

// pageLang picks the request's language for the page at path. The switch
// links keep the request's query parameters except token and lang.
func (s *Server) pageLang(r *http.Request, path, titleKey string) pageLang {
	set := s.locales()
	q := r.URL.Query()
	code := set.Match(q.Get("lang"), r.Header.Get("Accept-Language"))
	pl := pageLang{Code: code, Chosen: queryChoseLang(set, q.Get("lang"), code), tr: set.Pages(code)}
	pl.Title = pl.T(titleKey)
	keep := url.Values{}
	for k, vs := range q {
		if k != "token" && k != "lang" {
			keep[k] = vs
		}
	}
	for _, l := range set.Languages() {
		link := langLink{Code: l.Code, Name: l.Name, Current: l.Code == code}
		v := url.Values{}
		for k, vs := range keep {
			v[k] = vs
		}
		v.Set("lang", l.Code)
		link.Href = path + "?" + v.Encode()
		pl.Switch = append(pl.Switch, link)
	}
	return pl
}

// queryChoseLang reports whether the ?lang= value named code itself, not
// just fell through to it.
func queryChoseLang(set *i18n.Set, query, code string) bool {
	if query == "" || set.Match(query, "") != code {
		return false
	}
	if code != "en" {
		return true
	}
	// Match gives "en" for anything it doesn't know too.
	return len(query) >= 2 && strings.EqualFold(query[:2], "en") && (len(query) == 2 || query[2] == '-' || query[2] == '_')
}

// withLang adds the chosen language to a page link.
func (pl pageLang) withLang(v url.Values) url.Values {
	if pl.Chosen {
		v.Set("lang", pl.Code)
	}
	return v
}

// T is the catalog text for key (escaped by the template like any string).
func (pl pageLang) T(key string) string { return pl.tr.T(key, nil) }

var pagePlaceholderRE = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)

// F is the catalog text for key, escaped, with each {name} replaced by the
// value after it in kv: a template.HTML from strong / code / link as it
// is, anything else escaped. A placeholder without a value stays visible.
func (pl pageLang) F(key string, kv ...any) (template.HTML, error) {
	if len(kv)%2 != 0 {
		return "", fmt.Errorf("F %s: odd number of arguments", key)
	}
	vals := map[string]string{}
	for i := 0; i < len(kv); i += 2 {
		name, ok := kv[i].(string)
		if !ok {
			return "", fmt.Errorf("F %s: placeholder name %v is not a string", key, kv[i])
		}
		switch v := kv[i+1].(type) {
		case template.HTML:
			vals[name] = string(v)
		default:
			vals[name] = template.HTMLEscapeString(fmt.Sprint(v))
		}
	}
	text := template.HTMLEscapeString(pl.tr.T(key, nil))
	return template.HTML(pagePlaceholderRE.ReplaceAllStringFunc(text, func(m string) string {
		if v, ok := vals[m[1:len(m)-1]]; ok {
			return v
		}
		return m
	})), nil
}

// pageFuncs are the markup helpers for F's placeholders; each escapes its
// text.
var pageFuncs = template.FuncMap{
	"strong": func(s string) template.HTML {
		return template.HTML("<strong>" + template.HTMLEscapeString(s) + "</strong>")
	},
	"code": func(s string) template.HTML {
		return template.HTML("<code>" + template.HTMLEscapeString(s) + "</code>")
	},
	"link": func(href, text string) template.HTML {
		return template.HTML(`<a href="` + template.HTMLEscapeString(href) + `">` + template.HTMLEscapeString(text) + "</a>")
	},
}

// langSwitch is the language switch at the bottom of every page.
const langSwitch = `{{define "langs"}}<nav class="langs" aria-label="{{.T "lang.label"}}">{{range .Switch}}{{if .Current}}<strong lang="{{.Code}}">{{.Name}}</strong>{{else}}<a href="{{.Href}}" hreflang="{{.Code}}" lang="{{.Code}}">{{.Name}}</a>{{end}} {{end}}</nav>{{end}}`
