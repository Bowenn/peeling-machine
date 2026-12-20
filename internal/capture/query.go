package capture

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The GUI's typed filter query (web/src/filterQuery.ts, parseQuery), ported
// so Filter.Query means the same on the server: a GUI search can be sent
// verbatim. Both sides run the cases in testdata/query_cases.json.
//
//	kind:ws,tcp                     exchange kinds: http, ws, tcp, udp (any)
//	host:*.api.dev,localhost:3000   host globs (any)
//	method:POST,PUT                 methods (any)
//	status:404,5xx,400-499          codes, classes, ranges (any)
//	path:/users  (path_contains:)   path substring; repeated terms all match
//	type:json    (content_type:)    Content-Type substring; repeated terms all match
//	state:held,live  (is:held)      lifecycle state (any)
//	is:error     (errored_only:true)
//	has:body     (has_body:true)
//	last:5m      (last_seconds:300)
//	since:<RFC 3339>  until:<RFC 3339>
//	bare words                      host, path or status contains; all must match
//
// Lists within one term and repeated list keys are ORed; different keys,
// repeated path / type terms and bare words are ANDed. Values may be
// double-quoted (path:"a b"); \" and \\ escape inside quotes.

// ParsedQuery is a query split into a Filter and the parts a Filter has no
// field for.
type ParsedQuery struct {
	Filter Filter
	Paths  []string // lowercased path substrings, all must match
	Types  []string // lowercased Content-Type substrings, all must match
	Text   []string // lowercased bare words, all must match
}

var queryKeys = map[string]string{
	"kind": "kind", "host": "host", "method": "method", "status": "status",
	"path": "path", "path_contains": "path", "type": "type", "content_type": "type",
	"state": "state", "is": "is", "has": "has", "has_body": "has_body",
	"errored_only": "errored_only", "last": "last", "last_seconds": "last_seconds",
	"since": "since", "until": "until",
}

var (
	queryStatusRE  = regexp.MustCompile(`^(?:[1-5][0-9][0-9]|[1-5]xx|[1-5][0-9][0-9]-[1-5][0-9][0-9])$`)
	queryMethodRE  = regexp.MustCompile(`^[A-Z][A-Z0-9_-]*$`)
	queryDurRE     = regexp.MustCompile(`^(\d+)([smhd]?)$`)
	queryRFC3339RE = regexp.MustCompile(`(?i)^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})$`)
	queryKeyRE     = regexp.MustCompile(`^[a-z_]+$`)
	queryDigitsRE  = regexp.MustCompile(`^\d+$`)
)

// ParseQuery parses a GUI query. Unlike the GUI, which ignores a term that
// does not parse, it fails, naming every bad term.
func ParseQuery(q string) (ParsedQuery, error) {
	var p ParsedQuery
	var hosts, methods, statuses, states, kinds []string
	var errs []error
	for _, raw := range tokenizeQuery(q) {
		if err := p.apply(raw, &hosts, &methods, &statuses, &states, &kinds); err != nil {
			errs = append(errs, fmt.Errorf("query: %s (in %q)", err, raw))
		}
	}
	if len(errs) > 0 {
		return ParsedQuery{}, errors.Join(errs...)
	}
	p.Filter.Host = strings.Join(hosts, ",")
	p.Filter.Method = strings.Join(methods, ",")
	p.Filter.Status = StatusList(strings.Join(statuses, ","))
	p.Filter.State = strings.Join(states, ",")
	p.Filter.Kind = strings.Join(kinds, ",")
	return p, nil
}

func (p *ParsedQuery) apply(raw string, hosts, methods, statuses, states, kinds *[]string) error {
	colon := strings.IndexByte(raw, ':')
	if strings.HasPrefix(raw, `"`) {
		colon = -1
	}
	if colon <= 0 {
		if w := strings.ToLower(unquoteQuery(raw)); w != "" {
			p.Text = addUnique(p.Text, w)
		}
		return nil
	}
	keyIn := strings.ToLower(raw[:colon])
	value := unquoteQuery(raw[colon+1:])
	key, ok := queryKeys[keyIn]
	if !ok {
		// 'localhost:3000' or 'http://…' is text to look for, 'hots:x' a typo.
		if !queryKeyRE.MatchString(keyIn) || value != "" && (value[0] == '/' || value[0] >= '0' && value[0] <= '9') {
			p.Text = addUnique(p.Text, strings.ToLower(unquoteQuery(raw)))
			return nil
		}
		return fmt.Errorf("unknown field %q", keyIn)
	}
	if strings.TrimFunc(value, isQuerySpace) == "" {
		return fmt.Errorf("%s: needs a value", keyIn)
	}
	switch key {
	case "kind":
		ks := splitList(strings.ToLower(value))
		for _, k := range ks {
			if !slices.Contains(Kinds, k) {
				return fmt.Errorf("kind: want one of %s, got %q", strings.Join(Kinds, ", "), k)
			}
		}
		for _, k := range ks {
			*kinds = addUnique(*kinds, k)
		}
	case "host":
		for _, g := range splitList(strings.ToLower(value)) {
			if _, err := path.Match(g, ""); err != nil {
				return fmt.Errorf("host: invalid glob %q", g)
			}
			*hosts = addUnique(*hosts, g)
		}
	case "method":
		for _, m := range splitList(strings.ToUpper(value)) {
			if !queryMethodRE.MatchString(m) {
				return fmt.Errorf("method: invalid %q", value)
			}
			*methods = addUnique(*methods, m)
		}
	case "status":
		ts := splitList(strings.ToLower(value))
		for _, t := range ts {
			if !queryStatusRE.MatchString(t) {
				return fmt.Errorf("status: want 404, 4xx or 400-499, got %q", t)
			}
			if r, _ := statusRanges(StatusList(t)); len(r) == 0 || r[0][0] > r[0][1] {
				return fmt.Errorf("status: %s is an empty range", t)
			}
		}
		for _, t := range ts {
			*statuses = addUnique(*statuses, t)
		}
	case "path":
		p.Paths = addUnique(p.Paths, strings.ToLower(value))
	case "type":
		p.Types = addUnique(p.Types, strings.ToLower(value))
	case "state":
		ss := splitList(strings.ToLower(value))
		for _, s := range ss {
			if !slices.Contains(filterStates, s) {
				return fmt.Errorf("state: want one of %s, got %q", strings.Join(filterStates, ", "), s)
			}
		}
		for _, s := range ss {
			*states = addUnique(*states, s)
		}
	case "is":
		v := strings.ToLower(value)
		switch {
		case v == "error" || v == "errored":
			p.Filter.ErroredOnly = true
		case slices.Contains(filterStates, v):
			*states = addUnique(*states, v)
		default:
			return fmt.Errorf("is: want error or a state (%s), got %q", strings.Join(filterStates, ", "), v)
		}
	case "has":
		if strings.ToLower(value) != "body" {
			return fmt.Errorf(`has: only "has:body" is supported`)
		}
		p.Filter.HasBody = true
	case "has_body", "errored_only":
		var b bool
		switch strings.ToLower(value) {
		case "true", "1", "yes":
			b = true
		case "false", "0", "no":
		default:
			return fmt.Errorf("%s: want true or false", keyIn)
		}
		if key == "has_body" {
			p.Filter.HasBody = b
		} else {
			p.Filter.ErroredOnly = b
		}
	case "last", "last_seconds":
		digits, mult := "", 1
		if key == "last" {
			if m := queryDurRE.FindStringSubmatch(strings.ToLower(strings.TrimFunc(value, isQuerySpace))); m != nil {
				digits, mult = m[1], map[string]int{"": 1, "s": 1, "m": 60, "h": 3600, "d": 86400}[m[2]]
			}
		} else if queryDigitsRE.MatchString(value) {
			digits = value
		}
		if digits == "" {
			return fmt.Errorf("%s: want a duration like 30s, 5m, 1h or 2d", keyIn)
		}
		// Atoi fails only past the int range, which is over the bound too.
		n, err := strconv.Atoi(digits)
		if err != nil || n > MaxLastSeconds/mult {
			return fmt.Errorf("%s: at most 36500d (100 years)", keyIn)
		}
		p.Filter.LastSeconds = n * mult
	case "since", "until":
		v := strings.ToUpper(value)
		if _, err := time.Parse(time.RFC3339, v); err != nil || !queryRFC3339RE.MatchString(v) {
			return fmt.Errorf("%s: want RFC 3339, e.g. 2026-12-12T21:00:00Z", keyIn)
		}
		if key == "since" {
			p.Filter.Since = v
		} else {
			p.Filter.Until = v
		}
	}
	return nil
}

func addUnique(list []string, v string) []string {
	if slices.Contains(list, v) {
		return list
	}
	return append(list, v)
}

// isQuerySpace reports whether r separates query terms. The set is spelled
// out because each language's own class differs (JavaScript's \s has U+FEFF
// and not U+0085): it is unicode.IsSpace, pinned by TestQuerySpace, and
// QUERY_SPACE in web/src/filterQuery.ts is the same list.
func isQuerySpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0x85, 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000:
		return true
	}
	return r >= 0x2000 && r <= 0x200A
}

// tokenizeQuery splits on whitespace (isQuerySpace), keeping double-quoted
// runs together; tokens keep their quotes.
func tokenizeQuery(q string) []string {
	var out []string
	var cur strings.Builder
	inQuote := false
	rs := []rune(q)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch {
		case inQuote:
			cur.WriteRune(c)
			if c == '\\' && i+1 < len(rs) {
				i++
				cur.WriteRune(rs[i])
			} else if c == '"' {
				inQuote = false
			}
		case isQuerySpace(c):
			if cur.Len() > 0 {
				out = append(out, cur.String())
			}
			cur.Reset()
		default:
			cur.WriteRune(c)
			if c == '"' {
				inQuote = true
			}
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// unquoteQuery drops surrounding quotes (or an unclosed leading one) and
// undoes backslash escapes inside them.
func unquoteQuery(s string) string {
	var inner string
	switch {
	case len(s) >= 2 && strings.HasPrefix(s, `"`) && strings.HasSuffix(s, `"`):
		inner = s[1 : len(s)-1]
	case strings.HasPrefix(s, `"`):
		inner = s[1:]
	default:
		return s
	}
	var b strings.Builder
	for i := 0; i < len(inner); i++ {
		if inner[i] == '\\' && i+1 < len(inner) {
			i++
		}
		b.WriteByte(inner[i])
	}
	return b.String()
}
