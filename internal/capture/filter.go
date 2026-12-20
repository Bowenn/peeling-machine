package capture

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Filter selects exchanges. Every set field must match (AND). It is the one
// filter model shared by the server-side search (GET /api/exchanges), the
// MCP tools (their input schema, so the jsonschema tags are what an agent
// reads) and the GUI's typed query (web/src/filterQuery.ts, toServerFilter).
// The JSON names are also the query parameter names (see Values).
type Filter struct {
	Kind         string     `json:"kind,omitempty" jsonschema:"exchange kind, comma-separated (any matches): http (request / response), ws (WebSocket, with its frames as messages), tcp (raw TCP stream or TLS passthrough), udp (datagrams)"`
	Host         string     `json:"host,omitempty" jsonschema:"host glob, case-insensitive, matched against the hostname without port: 'api.example.com', '*.example.com' (subdomains only, not example.com itself), '*example.com' (both). Include a port ('localhost:3000') to match host:port. Several globs may be comma-separated (any matches)"`
	Method       string     `json:"method,omitempty" jsonschema:"HTTP method, case-insensitive; several may be comma-separated, e.g. 'POST,PUT'"`
	Status       StatusList `json:"status,omitempty" jsonschema:"response status codes, comma-separated (any matches): exact codes, classes and ranges, e.g. '404', '5xx' or '404,5xx,400-403'. A plain number (404) works too. Exchanges without a response yet (status 0) never match a status filter"`
	StatusMin    int        `json:"status_min,omitempty" jsonschema:"lowest status code to include, e.g. 400 (with status_max 499 for all 4xx). Exchanges without a response yet (status 0) never match a status filter"`
	StatusMax    int        `json:"status_max,omitempty" jsonschema:"highest status code to include, e.g. 599"`
	PathContains string     `json:"path_contains,omitempty" jsonschema:"case-insensitive substring of the path including the query string, e.g. '/api/users' or 'page=2'"`
	ContentType  string     `json:"content_type,omitempty" jsonschema:"case-insensitive substring of the response Content-Type, e.g. 'json' or 'text/event-stream'"`
	State        string     `json:"state,omitempty" jsonschema:"lifecycle state, comma-separated (any matches): pending (waiting for response headers), receiving (body streaming), held (paused at a breakpoint), done, or live (anything not done yet)"`
	HasBody      bool       `json:"has_body,omitempty" jsonschema:"only exchanges with a non-empty captured response body"`
	ErroredOnly  bool       `json:"errored_only,omitempty" jsonschema:"only exchanges whose upstream round trip failed (non-empty error, status 0): DNS, TLS, connection resets, refused targets"`
	Since        string     `json:"since,omitempty" jsonschema:"only exchanges started at or after this RFC 3339 time, e.g. '2026-12-12T21:00:00Z'"`
	Until        string     `json:"until,omitempty" jsonschema:"only exchanges started before this RFC 3339 time"`
	LastSeconds  int        `json:"last_seconds,omitempty" jsonschema:"only exchanges started within the last N seconds (combines with since/until)"`
	Query        string     `json:"query,omitempty" jsonschema:"a filter in the GUI's query syntax, ANDed with the other fields, e.g. 'host:*.example.com method:POST status:4xx,5xx path:/api type:json is:error state:live has:body last:5m'. Bare words match a substring of host, path or status. A GUI search can be passed verbatim"`
}

// StatusList is Filter.Status: comma-separated codes ("404"), classes
// ("5xx") and inclusive ranges ("400-403"), any of which may match. In JSON
// it also accepts a plain number, the field's type before lists existed.
type StatusList string

// UnmarshalJSON accepts a string or a number.
func (l *StatusList) UnmarshalJSON(b []byte) error {
	var n json.Number
	if err := json.Unmarshal(b, &n); err == nil {
		*l = StatusList(n.String())
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("status: want a string like \"404,5xx\" or a number")
	}
	*l = StatusList(s)
	return nil
}

// statusRanges parses a StatusList into inclusive [lo, hi] ranges.
func statusRanges(l StatusList) ([][2]int, error) {
	var out [][2]int
	for _, t := range splitList(string(l)) {
		t = strings.ToLower(t)
		bad := fmt.Errorf("status: want a code (404), a class (5xx) or a range (400-403), got %q", t)
		var lo, hi int
		switch {
		case len(t) == 3 && strings.HasSuffix(t, "xx") && t[0] >= '1' && t[0] <= '9':
			lo = int(t[0]-'0') * 100
			hi = lo + 99
		case strings.Contains(t, "-"):
			a, b, _ := strings.Cut(t, "-")
			var err1, err2 error
			lo, err1 = strconv.Atoi(a)
			hi, err2 = strconv.Atoi(b)
			if err1 != nil || err2 != nil || lo <= 0 {
				return nil, bad
			}
			if lo > hi {
				return nil, fmt.Errorf("status: %s is an empty range", t)
			}
		default:
			n, err := strconv.Atoi(t)
			if err != nil {
				return nil, bad
			}
			if n < 0 {
				return nil, fmt.Errorf("status codes must not be negative")
			}
			if n == 0 {
				continue // 0 has always meant "no status filter"
			}
			lo, hi = n, n
		}
		out = append(out, [2]int{lo, hi})
	}
	return out, nil
}

// States a Filter.State may name. StateLive is a GUI term: any state but
// done.
const StateLive = "live"

var filterStates = []string{StatePending, StateReceiving, StateHeld, StateDone, StateLive}

// Matcher is a validated Filter, ready to match.
type Matcher struct {
	kinds     []string
	hosts     []string
	methods   []string
	statuses  [][2]int // any range matches
	statusMin int
	statusMax int
	paths     []string // lowercased substrings, all must match
	ctypes    []string // lowercased substrings, all must match
	texts     []string // query bare words: host, path or status contains; all must match
	states    []string // StateLive kept as is
	hasBody   bool
	errored   bool
	since     time.Time
	until     time.Time
	sub       *Matcher // Filter.Query, ANDed with the rest
}

// MaxLastSeconds bounds Filter.LastSeconds (and last: in a query) to 100
// years: far beyond any capture, and well inside time.Duration, which wraps
// past about 292 years.
const MaxLastSeconds = 100 * 365 * 86400

// Compile validates f. now anchors last_seconds.
func (f Filter) Compile(now time.Time) (*Matcher, error) {
	c := &Matcher{
		statusMin: f.StatusMin,
		statusMax: f.StatusMax,
		hasBody:   f.HasBody,
		errored:   f.ErroredOnly,
	}
	if f.PathContains != "" {
		c.paths = []string{strings.ToLower(f.PathContains)}
	}
	if f.ContentType != "" {
		c.ctypes = []string{strings.ToLower(f.ContentType)}
	}
	for _, h := range splitList(f.Host) {
		h = strings.ToLower(h)
		if _, err := path.Match(h, ""); err != nil {
			return nil, fmt.Errorf("host: invalid glob %q", h)
		}
		c.hosts = append(c.hosts, h)
	}
	for _, m := range splitList(f.Method) {
		c.methods = append(c.methods, strings.ToUpper(m))
	}
	for _, k := range splitList(f.Kind) {
		k = strings.ToLower(k)
		if !slices.Contains(Kinds, k) {
			return nil, fmt.Errorf("kind: want one of %s, got %q", strings.Join(Kinds, ", "), k)
		}
		if !slices.Contains(c.kinds, k) {
			c.kinds = append(c.kinds, k)
		}
	}
	var err error
	if c.statuses, err = statusRanges(f.Status); err != nil {
		return nil, err
	}
	if c.statusMin < 0 || c.statusMax < 0 {
		return nil, fmt.Errorf("status codes must not be negative")
	}
	if c.statusMin != 0 && c.statusMax != 0 && c.statusMin > c.statusMax {
		return nil, fmt.Errorf("status_min %d is above status_max %d", c.statusMin, c.statusMax)
	}
	for _, st := range splitList(f.State) {
		st = strings.ToLower(st)
		if !slices.Contains(filterStates, st) {
			return nil, fmt.Errorf("state: want one of %s, got %q", strings.Join(filterStates, ", "), st)
		}
		if !slices.Contains(c.states, st) {
			c.states = append(c.states, st)
		}
	}
	// Upper-cased as in the query (since:), so a lowercase 't' / 'z' works
	// here too.
	if f.Since != "" {
		if c.since, err = time.Parse(time.RFC3339, strings.ToUpper(f.Since)); err != nil {
			return nil, fmt.Errorf("since: want RFC 3339, e.g. 2026-12-12T21:00:00Z: %v", err)
		}
	}
	if f.Until != "" {
		if c.until, err = time.Parse(time.RFC3339, strings.ToUpper(f.Until)); err != nil {
			return nil, fmt.Errorf("until: want RFC 3339, e.g. 2026-12-12T21:00:00Z: %v", err)
		}
	}
	if f.LastSeconds < 0 {
		return nil, fmt.Errorf("last_seconds must not be negative")
	}
	if f.LastSeconds > MaxLastSeconds {
		return nil, fmt.Errorf("last_seconds: at most %d (100 years)", MaxLastSeconds)
	}
	if f.LastSeconds > 0 {
		if t := now.Add(-time.Duration(f.LastSeconds) * time.Second); t.After(c.since) {
			c.since = t
		}
	}
	if f.Query != "" {
		qf, err := ParseQuery(f.Query)
		if err != nil {
			return nil, err
		}
		if c.sub, err = qf.Filter.Compile(now); err != nil {
			return nil, fmt.Errorf("query: %v", err)
		}
		c.sub.paths = append(c.sub.paths, qf.Paths...)
		c.sub.ctypes = append(c.sub.ctypes, qf.Types...)
		c.sub.texts = qf.Text
	}
	return c, nil
}

func splitList(s string) []string {
	var out []string
	for p := range strings.SplitSeq(s, ",") {
		if p = strings.TrimFunc(p, isQuerySpace); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Match reports whether ex passes every set field. A snapshot taken without
// bodies (BodiesOmitted) is judged by RespSize for has_body.
func (c *Matcher) Match(ex *Exchange) bool {
	if len(c.kinds) > 0 && !slices.Contains(c.kinds, KindOf(ex)) {
		return false
	}
	if len(c.hosts) > 0 && !matchHost(c.hosts, ex.Host) {
		return false
	}
	if len(c.methods) > 0 && !slices.Contains(c.methods, strings.ToUpper(ex.Method)) {
		return false
	}
	if c.hasStatus() {
		if ex.Status == 0 {
			return false
		}
		if len(c.statuses) > 0 && !slices.ContainsFunc(c.statuses, func(r [2]int) bool { return ex.Status >= r[0] && ex.Status <= r[1] }) {
			return false
		}
		if c.statusMin != 0 && ex.Status < c.statusMin {
			return false
		}
		if c.statusMax != 0 && ex.Status > c.statusMax {
			return false
		}
	}
	if len(c.paths) > 0 {
		p := strings.ToLower(ex.Path)
		for _, w := range c.paths {
			if !strings.Contains(p, w) {
				return false
			}
		}
	}
	if len(c.ctypes) > 0 {
		ct := strings.ToLower(ex.RespHeaders.Get("Content-Type"))
		for _, w := range c.ctypes {
			if !strings.Contains(ct, w) {
				return false
			}
		}
	}
	if len(c.texts) > 0 {
		h, p, st := strings.ToLower(ex.Host), strings.ToLower(ex.Path), strconv.Itoa(ex.Status)
		for _, w := range c.texts {
			if !strings.Contains(h, w) && !strings.Contains(p, w) && !strings.Contains(st, w) {
				return false
			}
		}
	}
	if len(c.states) > 0 && !c.matchState(ex.State) {
		return false
	}
	if c.hasBody && respLen(ex) == 0 {
		return false
	}
	if c.errored && ex.Error == "" {
		return false
	}
	if !c.since.IsZero() && ex.StartedAt.Before(c.since) {
		return false
	}
	if !c.until.IsZero() && !ex.StartedAt.Before(c.until) {
		return false
	}
	return c.sub == nil || c.sub.Match(ex)
}

// KindOf is ex.Kind, with an empty kind (captures from before kinds)
// read as http.
func KindOf(ex *Exchange) string {
	if ex.Kind == "" {
		return KindHTTP
	}
	return ex.Kind
}

func respLen(ex *Exchange) int {
	if ex.BodiesOmitted {
		return ex.RespSize
	}
	return len(ex.RespBody)
}

// matchState: an empty state reads as done (as the GUI does for servers
// from before live exchanges).
func (c *Matcher) matchState(st string) bool {
	if st == "" {
		st = StateDone
	}
	for _, want := range c.states {
		if want == st || want == StateLive && st != StateDone {
			return true
		}
	}
	return false
}

func (c *Matcher) hasStatus() bool {
	return len(c.statuses) > 0 || c.statusMin != 0 || c.statusMax != 0
}

// needsScan reports whether some field can only be checked in Go (globs and
// case-folded substrings), so a SQL query can only narrow the candidates.
func (c *Matcher) needsScan() bool {
	return len(c.hosts) > 0 || len(c.paths) > 0 || len(c.ctypes) > 0 || len(c.texts) > 0 ||
		c.sub != nil && c.sub.needsScan()
}

// matchHost uses the same glob rules as the proxy rules file
// (docs/proxies.md): path.Match, so '*' spans dots. A pattern with a port is
// matched against host:port, any other against the bare hostname.
func matchHost(patterns []string, host string) bool {
	host = strings.ToLower(host)
	bare := host
	if h, _, err := net.SplitHostPort(host); err == nil {
		bare = h
	}
	for _, p := range patterns {
		target := bare
		if _, _, err := net.SplitHostPort(p); err == nil {
			target = host
		}
		// Equality first: path.Match would read "[::1]" as a character class.
		if p == target {
			return true
		}
		if ok, _ := path.Match(p, target); ok {
			return true
		}
	}
	return false
}

// Values encodes f as query parameters, named as in its JSON (unset fields
// are left out). ParseFilter reads them back.
func (f Filter) Values() url.Values {
	q := url.Values{}
	set := func(k, v string) {
		if v != "" {
			q.Set(k, v)
		}
	}
	num := func(k string, n int) {
		if n != 0 {
			q.Set(k, strconv.Itoa(n))
		}
	}
	set("kind", f.Kind)
	set("host", f.Host)
	set("method", f.Method)
	set("status", string(f.Status))
	num("status_min", f.StatusMin)
	num("status_max", f.StatusMax)
	set("path_contains", f.PathContains)
	set("content_type", f.ContentType)
	set("state", f.State)
	if f.HasBody {
		q.Set("has_body", "1")
	}
	if f.ErroredOnly {
		q.Set("errored_only", "1")
	}
	set("since", f.Since)
	set("until", f.Until)
	num("last_seconds", f.LastSeconds)
	set("query", f.Query)
	return q
}

// ParseFilter reads a Filter from query parameters (see Values). Numbers
// must be integers and has_body / errored_only booleans (1/0, true/false);
// status and state are checked by Compile.
func ParseFilter(q url.Values) (Filter, error) {
	f := Filter{
		Kind:         q.Get("kind"),
		Host:         q.Get("host"),
		Method:       q.Get("method"),
		Status:       StatusList(q.Get("status")),
		State:        q.Get("state"),
		PathContains: q.Get("path_contains"),
		ContentType:  q.Get("content_type"),
		Since:        q.Get("since"),
		Until:        q.Get("until"),
		Query:        q.Get("query"),
	}
	for _, p := range []struct {
		name string
		dst  *int
	}{{"status_min", &f.StatusMin}, {"status_max", &f.StatusMax}, {"last_seconds", &f.LastSeconds}} {
		v := q.Get(p.name)
		if v == "" {
			continue
		}
		n, err := strconv.Atoi(v)
		if err != nil {
			return Filter{}, fmt.Errorf("%s: want an integer, got %q", p.name, v)
		}
		*p.dst = n
	}
	for _, p := range []struct {
		name string
		dst  *bool
	}{{"has_body", &f.HasBody}, {"errored_only", &f.ErroredOnly}} {
		v := q.Get(p.name)
		if v == "" {
			continue
		}
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Filter{}, fmt.Errorf("%s: want true or false, got %q", p.name, v)
		}
		*p.dst = b
	}
	return f, nil
}

// Query is one search: a filter plus paging. Results are newest first by
// id (ids are handed out when a request starts).
type Query struct {
	Filter Filter
	// BeforeID > 0 keeps only ids below it: pass the smallest id of the
	// previous page to get the next (older) one.
	BeforeID uint64
	// AfterID > 0 keeps only ids above it (what arrived since a known id).
	AfterID uint64
	// Limit > 0 caps the page; Total still counts every match.
	Limit int
	// NoBodies leaves ReqBody, RespBody and RespTiming out of the results.
	NoBodies bool
	// Now anchors Filter.LastSeconds; zero means time.Now().
	Now time.Time
}

// Page is a Search result.
type Page struct {
	Exchanges []*Exchange // newest first
	Total     int         // every match, before Limit
}

func (q Query) compile() (*Matcher, error) {
	now := q.Now
	if now.IsZero() {
		now = time.Now()
	}
	return q.Filter.Compile(now)
}

// inRange checks the id cursors.
func (q Query) inRange(id uint64) bool {
	return (q.BeforeID == 0 || id < q.BeforeID) && (q.AfterID == 0 || id > q.AfterID)
}

// Get returns the first value of the named header, case-insensitively.
func (h Header) Get(name string) string {
	for _, kv := range h {
		if strings.EqualFold(kv[0], name) {
			return kv[1]
		}
	}
	return ""
}
