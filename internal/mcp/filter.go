package mcp

import (
	"context"
	"fmt"
	"net"
	"path"
	"slices"
	"strings"
	"time"
)

// Filter selects exchanges. Every set field must match (AND). It is the
// input schema of the search-style tools, so the jsonschema tags are what
// the agent reads.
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

// compiled is a validated Filter, ready to match.
type compiled struct {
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

func (f Filter) compile(now time.Time) (*compiled, error) {
	c := &compiled{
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

func (c *compiled) match(ex *Exchange) bool {
	if len(c.hosts) > 0 && !matchHost(c.hosts, ex.Host) {
		return false
	}
	if len(c.methods) > 0 && !slices.Contains(c.methods, strings.ToUpper(ex.Method)) {
		return false
	}
	if c.status != 0 || c.statusMin != 0 || c.statusMax != 0 {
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
	if c.ctype != "" && !strings.Contains(strings.ToLower(headerValue(ex.RespHeaders, "Content-Type")), c.ctype) {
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

// Searcher finds exchanges. Today the only implementation filters
// client-side over GET /api/exchanges; when A4 adds server-side search, a
// second implementation can translate Filter into query parameters and the
// tools stay unchanged.
type Searcher interface {
	// Search returns matching exchanges, newest first. beforeID > 0 keeps
	// only ids below it (paging); limit > 0 caps the result. total counts
	// every match before the limit.
	Search(ctx context.Context, f Filter, beforeID uint64, limit int) (out []Exchange, total int, err error)
}

// clientSearch filters the whole buffer locally.
type clientSearch struct {
	c   *Client
	now func() time.Time
}

func (s clientSearch) Search(ctx context.Context, f Filter, beforeID uint64, limit int) ([]Exchange, int, error) {
	cf, err := f.compile(s.now())
	if err != nil {
		return nil, 0, err
	}
	all, err := s.c.List(ctx)
	if err != nil {
		return nil, 0, err
	}
	var out []Exchange
	total := 0
	for i := range all {
		ex := &all[i]
		if beforeID > 0 && ex.ID >= beforeID {
			continue
		}
		if !cf.match(ex) {
			continue
		}
		total++
		if limit <= 0 || len(out) < limit {
			out = append(out, *ex)
		}
	}
	return out, total, nil
}
