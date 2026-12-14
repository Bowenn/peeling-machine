package capture

import (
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
	Host         string `json:"host,omitempty" jsonschema:"host glob, case-insensitive, matched against the hostname without port: 'api.example.com', '*.example.com' (subdomains only, not example.com itself), '*example.com' (both). Include a port ('localhost:3000') to match host:port. Several globs may be comma-separated (any matches)"`
	Method       string `json:"method,omitempty" jsonschema:"HTTP method, case-insensitive; several may be comma-separated, e.g. 'POST,PUT'"`
	Status       int    `json:"status,omitempty" jsonschema:"exact response status code, e.g. 404"`
	StatusMin    int    `json:"status_min,omitempty" jsonschema:"lowest status code to include, e.g. 400 (with status_max 499 for all 4xx). Exchanges without a response yet (status 0) never match a status filter"`
	StatusMax    int    `json:"status_max,omitempty" jsonschema:"highest status code to include, e.g. 599"`
	PathContains string `json:"path_contains,omitempty" jsonschema:"case-insensitive substring of the path including the query string, e.g. '/api/users' or 'page=2'"`
	ContentType  string `json:"content_type,omitempty" jsonschema:"case-insensitive substring of the response Content-Type, e.g. 'json' or 'text/event-stream'"`
	ErroredOnly  bool   `json:"errored_only,omitempty" jsonschema:"only exchanges whose upstream round trip failed (non-empty error, status 0): DNS, TLS, connection resets, refused targets"`
	Since        string `json:"since,omitempty" jsonschema:"only exchanges started at or after this RFC 3339 time, e.g. '2026-12-12T21:00:00Z'"`
	Until        string `json:"until,omitempty" jsonschema:"only exchanges started before this RFC 3339 time"`
	LastSeconds  int    `json:"last_seconds,omitempty" jsonschema:"only exchanges started within the last N seconds (combines with since/until)"`
}

// Matcher is a validated Filter, ready to match.
type Matcher struct {
	hosts     []string
	methods   []string
	status    int
	statusMin int
	statusMax int
	path      string
	ctype     string
	errored   bool
	since     time.Time
	until     time.Time
}

// Compile validates f. now anchors last_seconds.
func (f Filter) Compile(now time.Time) (*Matcher, error) {
	c := &Matcher{
		status:    f.Status,
		statusMin: f.StatusMin,
		statusMax: f.StatusMax,
		path:      strings.ToLower(f.PathContains),
		ctype:     strings.ToLower(f.ContentType),
		errored:   f.ErroredOnly,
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
	if c.status < 0 || c.statusMin < 0 || c.statusMax < 0 {
		return nil, fmt.Errorf("status codes must not be negative")
	}
	if c.statusMin != 0 && c.statusMax != 0 && c.statusMin > c.statusMax {
		return nil, fmt.Errorf("status_min %d is above status_max %d", c.statusMin, c.statusMax)
	}
	var err error
	if f.Since != "" {
		if c.since, err = time.Parse(time.RFC3339, f.Since); err != nil {
			return nil, fmt.Errorf("since: want RFC 3339, e.g. 2026-12-12T21:00:00Z: %v", err)
		}
	}
	if f.Until != "" {
		if c.until, err = time.Parse(time.RFC3339, f.Until); err != nil {
			return nil, fmt.Errorf("until: want RFC 3339, e.g. 2026-12-12T21:00:00Z: %v", err)
		}
	}
	if f.LastSeconds < 0 {
		return nil, fmt.Errorf("last_seconds must not be negative")
	}
	if f.LastSeconds > 0 {
		if t := now.Add(-time.Duration(f.LastSeconds) * time.Second); t.After(c.since) {
			c.since = t
		}
	}
	return c, nil
}

func splitList(s string) []string {
	var out []string
	for p := range strings.SplitSeq(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Match reports whether ex passes every set field.
func (c *Matcher) Match(ex *Exchange) bool {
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
		if c.status != 0 && ex.Status != c.status {
			return false
		}
		if c.statusMin != 0 && ex.Status < c.statusMin {
			return false
		}
		if c.statusMax != 0 && ex.Status > c.statusMax {
			return false
		}
	}
	if c.path != "" && !strings.Contains(strings.ToLower(ex.Path), c.path) {
		return false
	}
	if c.ctype != "" && !strings.Contains(strings.ToLower(ex.RespHeaders.Get("Content-Type")), c.ctype) {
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
	return true
}

func (c *Matcher) hasStatus() bool { return c.status != 0 || c.statusMin != 0 || c.statusMax != 0 }

// needsScan reports whether some field can only be checked in Go (globs and
// case-folded substrings), so a SQL query can only narrow the candidates.
func (c *Matcher) needsScan() bool { return len(c.hosts) > 0 || c.path != "" || c.ctype != "" }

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
	set("host", f.Host)
	set("method", f.Method)
	num("status", f.Status)
	num("status_min", f.StatusMin)
	num("status_max", f.StatusMax)
	set("path_contains", f.PathContains)
	set("content_type", f.ContentType)
	if f.ErroredOnly {
		q.Set("errored_only", "1")
	}
	set("since", f.Since)
	set("until", f.Until)
	num("last_seconds", f.LastSeconds)
	return q
}

// ParseFilter reads a Filter from query parameters (see Values). Numbers
// must be integers and errored_only a boolean (1/0, true/false).
func ParseFilter(q url.Values) (Filter, error) {
	f := Filter{
		Host:         q.Get("host"),
		Method:       q.Get("method"),
		PathContains: q.Get("path_contains"),
		ContentType:  q.Get("content_type"),
		Since:        q.Get("since"),
		Until:        q.Get("until"),
	}
	for _, p := range []struct {
		name string
		dst  *int
	}{{"status", &f.Status}, {"status_min", &f.StatusMin}, {"status_max", &f.StatusMax}, {"last_seconds", &f.LastSeconds}} {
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
	if v := q.Get("errored_only"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Filter{}, fmt.Errorf("errored_only: want true or false, got %q", v)
		}
		f.ErroredOnly = b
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
