// Package rewrite holds rewrite rules: a match on the request plus actions
// that change the exchange on its way through the proxy (set or remove
// headers, rewrite the URL, add latency, throttle bandwidth, or answer
// locally without contacting upstream).
//
// The package knows nothing about connections or the capture store. The
// proxy matches a request once (Manager.Match), then applies the resulting
// Plan at its two seams: ApplyRequest before the request goes upstream, and
// ApplyResponse once the response head is in. Throttle shapes a body stream.
// The schema is documented in docs/rewrites.md.
package rewrite

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"path"
	"regexp"
	"strings"
)

// Phase says which half of an exchange an action works on.
type Phase string

const (
	PhaseRequest  Phase = "request"  // before the request goes upstream
	PhaseResponse Phase = "response" // after the response head arrives, before the client sees it
)

// Action types.
const (
	ActionSetHeader    = "set-header"
	ActionRemoveHeader = "remove-header"
	ActionRewriteURL   = "rewrite-url"
	ActionDelay        = "delay"
	ActionBandwidth    = "bandwidth"
	ActionReturnStatus = "return-status"
	ActionMockBody     = "mock-body"
)

// Limits.
const (
	MaxRules       = 1000
	MaxActions     = 32
	MaxDelayMS     = 5 * 60 * 1000 // a delay is a hold too: it must end
	MaxKbps        = 10_000_000    // 10 Gbit/s
	MaxMockBody    = 16 << 20
	maxIDLen       = 64
	maxNameLen     = 200
	maxPatternLen  = 1024
	maxHeaderValue = 8 << 10
)

// File is the rules file and the body of GET/PUT /api/rewrites.
type File struct {
	Rules []Rule `json:"rules"`
}

// Rule is one entry: when Match matches a request, Actions apply to that
// exchange. Every enabled matching rule applies, in file order.
type Rule struct {
	// ID names the rule in exchange records (Exchange.rewrites). Optional in
	// the file: a missing one is assigned ("rule-<n>") on load.
	ID      string `json:"id"`
	Name    string `json:"name,omitempty"`
	Enabled bool   `json:"enabled"` // defaults to true when omitted
	Match   Match  `json:"match"`
	// Actions run in order. At least one.
	Actions []Action `json:"actions"`
}

// Match selects requests. Empty fields match anything; all set fields must
// match. Requests are matched once, as the client sent them.
type Match struct {
	// Method matches exactly, case-insensitive.
	Method string `json:"method,omitempty"`
	// Host is a glob on the hostname (no port), case-insensitive; "*"
	// matches any run of characters, so "*.example.com" matches
	// "api.example.com" but not "example.com".
	Host string `json:"host,omitempty"`
	// Path is a glob on the URL path (no query); "*" also crosses "/", so
	// "/api/*" matches "/api/users/7".
	Path string `json:"path,omitempty"`
	// Headers must all match a request header.
	Headers []HeaderMatch `json:"headers,omitempty"`
}

// HeaderMatch matches one request header by name; Value, when set, is a
// case-insensitive glob ("*" crosses "/") that one of its values must match.
type HeaderMatch struct {
	Name  string `json:"name"`
	Value string `json:"value,omitempty"`
}

// Action is one change. Which fields apply depends on Type; see
// docs/rewrites.md. Fields that don't belong to the type are rejected.
type Action struct {
	Type  string `json:"type"`
	Phase Phase  `json:"phase,omitempty"`

	Name  string `json:"name,omitempty"`  // set-header, remove-header
	Value string `json:"value,omitempty"` // set-header

	URL  string `json:"url,omitempty"`  // rewrite-url: replace scheme + host (+ path, query if given)
	From string `json:"from,omitempty"` // rewrite-url: regexp on the full URL ...
	To   string `json:"to,omitempty"`   // ... replaced by To ($1 expands)

	MS   int64 `json:"ms,omitempty"`   // delay
	Kbps int64 `json:"kbps,omitempty"` // bandwidth, kilobits per second (1 kbps = 125 bytes/s)

	Status      int    `json:"status,omitempty"`       // return-status
	Body        string `json:"body,omitempty"`         // mock-body
	ContentType string `json:"content_type,omitempty"` // mock-body

	url *url.URL
	re  *regexp.Regexp
}

// UnmarshalJSON decodes strictly (unknown fields are an error) and
// defaults Enabled to true.
func (r *Rule) UnmarshalJSON(b []byte) error {
	type plain Rule
	aux := struct {
		*plain
		Enabled *bool `json:"enabled"`
	}{plain: (*plain)(r)}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&aux); err != nil {
		return err
	}
	r.Enabled = aux.Enabled == nil || *aux.Enabled
	return nil
}

// ParseFile decodes and validates a rules file. Nothing partial is ever
// returned: one bad rule fails the whole file.
func ParseFile(raw []byte) ([]Rule, error) {
	var f File
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("parse rewrites: %w", err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return nil, errors.New("parse rewrites: trailing data after the JSON object")
	}
	return Validate(f.Rules)
}

// Validate checks and normalizes rules (IDs assigned, globs trimmed, method
// upper-cased, phases defaulted, patterns compiled) and returns them as a
// new slice. The input is not modified.
func Validate(in []Rule) ([]Rule, error) {
	if len(in) > MaxRules {
		return nil, fmt.Errorf("too many rules (%d, max %d)", len(in), MaxRules)
	}
	out := make([]Rule, len(in))
	seen := map[string]bool{}
	for i := range in {
		r := in[i].clone()
		if err := r.validate(); err != nil {
			return nil, fmt.Errorf("rule %d%s: %w", i+1, idSuffix(in[i].ID), err)
		}
		if r.ID != "" {
			if seen[r.ID] {
				return nil, fmt.Errorf("rule %d: duplicate id %q", i+1, r.ID)
			}
			seen[r.ID] = true
		}
		out[i] = r
	}
	// Assign missing IDs after the explicit ones are known, so an assigned
	// ID never collides with one written later in the file.
	n := 0
	for i := range out {
		if out[i].ID != "" {
			continue
		}
		for {
			n++
			id := fmt.Sprintf("rule-%d", n)
			if !seen[id] {
				out[i].ID, seen[id] = id, true
				break
			}
		}
	}
	return out, nil
}

func idSuffix(id string) string {
	if id == "" {
		return ""
	}
	return fmt.Sprintf(" (%q)", id)
}

func (r Rule) clone() Rule {
	c := r
	c.Match.Headers = append([]HeaderMatch(nil), r.Match.Headers...)
	c.Actions = append([]Action(nil), r.Actions...)
	return c
}

func (r *Rule) validate() error {
	r.ID = strings.TrimSpace(r.ID)
	if len(r.ID) > maxIDLen {
		return fmt.Errorf("id is longer than %d characters", maxIDLen)
	}
	for _, c := range r.ID {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
			return fmt.Errorf("id %q: use letters, digits, '-', '_' and '.' only", r.ID)
		}
	}
	if len(r.Name) > maxNameLen {
		return fmt.Errorf("name is longer than %d characters", maxNameLen)
	}
	if err := r.Match.validate(); err != nil {
		return fmt.Errorf("match: %w", err)
	}
	if len(r.Actions) == 0 {
		return errors.New("at least one action is required")
	}
	if len(r.Actions) > MaxActions {
		return fmt.Errorf("too many actions (%d, max %d)", len(r.Actions), MaxActions)
	}
	for i := range r.Actions {
		if err := r.Actions[i].validate(); err != nil {
			return fmt.Errorf("action %d (%s): %w", i+1, r.Actions[i].Type, err)
		}
	}
	return nil
}

func (m *Match) validate() error {
	m.Method = strings.ToUpper(strings.TrimSpace(m.Method))
	if m.Method != "" && !validToken(m.Method) {
		return fmt.Errorf("invalid method %q", m.Method)
	}
	m.Host = strings.ToLower(strings.TrimSpace(m.Host))
	if err := checkGlob("host", m.Host); err != nil {
		return err
	}
	m.Path = strings.TrimSpace(m.Path)
	if err := checkGlob("path", m.Path); err != nil {
		return err
	}
	for i := range m.Headers {
		h := &m.Headers[i]
		h.Name = strings.TrimSpace(h.Name)
		if !validToken(h.Name) {
			return fmt.Errorf("headers[%d]: invalid header name %q", i, h.Name)
		}
		if err := checkGlob("header value", h.Value); err != nil {
			return fmt.Errorf("headers[%d]: %w", i, err)
		}
	}
	return nil
}

func checkGlob(what, p string) error {
	if len(p) > maxPatternLen {
		return fmt.Errorf("%s glob is longer than %d characters", what, maxPatternLen)
	}
	if _, err := path.Match(p, ""); err != nil {
		return fmt.Errorf("invalid %s glob %q: %v", what, p, err)
	}
	return nil
}

// forbiddenHeader names headers a rule may not set or remove: hop-by-hop
// headers (the proxy strips them; RFC 7230 §6.1) and the framing headers,
// which follow the body.
func forbiddenHeader(name string) bool {
	switch strings.ToLower(name) {
	case "connection", "proxy-connection", "keep-alive", "proxy-authenticate",
		"proxy-authorization", "te", "trailer", "transfer-encoding", "upgrade",
		"content-length":
		return true
	}
	return false
}

// fieldsSet lists the type-specific fields that are set on a, so each type
// can reject the ones that don't belong to it.
func (a *Action) fieldsSet() []string {
	var out []string
	add := func(set bool, name string) {
		if set {
			out = append(out, name)
		}
	}
	add(a.Name != "", "name")
	add(a.Value != "", "value")
	add(a.URL != "", "url")
	add(a.From != "", "from")
	add(a.To != "", "to")
	add(a.MS != 0, "ms")
	add(a.Kbps != 0, "kbps")
	add(a.Status != 0, "status")
	add(a.Body != "", "body")
	add(a.ContentType != "", "content_type")
	return out
}

func (a *Action) only(allowed ...string) error {
	for _, f := range a.fieldsSet() {
		ok := false
		for _, al := range allowed {
			if f == al {
				ok = true
				break
			}
		}
		if !ok {
			return fmt.Errorf("field %q does not apply to %s", f, a.Type)
		}
	}
	return nil
}

func (a *Action) phase(def Phase, allowed ...Phase) error {
	if a.Phase == "" {
		a.Phase = def
	}
	for _, p := range allowed {
		if a.Phase == p {
			return nil
		}
	}
	return fmt.Errorf("phase %q is not valid here (want %v)", a.Phase, allowed)
}

func (a *Action) validate() error {
	a.Type = strings.TrimSpace(a.Type)
	both := []Phase{PhaseRequest, PhaseResponse}
	switch a.Type {
	case ActionSetHeader, ActionRemoveHeader:
		if a.Type == ActionSetHeader {
			if err := a.only("name", "value"); err != nil {
				return err
			}
		} else if err := a.only("name"); err != nil {
			return err
		}
		if err := a.phase(PhaseRequest, both...); err != nil {
			return err
		}
		a.Name = strings.TrimSpace(a.Name)
		if !validToken(a.Name) {
			return fmt.Errorf("invalid header name %q", a.Name)
		}
		if forbiddenHeader(a.Name) {
			return fmt.Errorf("%s is managed by the proxy and can't be changed by a rule", a.Name)
		}
		if a.Type == ActionRemoveHeader && a.Phase == PhaseRequest && strings.EqualFold(a.Name, "Host") {
			return errors.New("the request's Host can't be removed (set it instead)")
		}
		if len(a.Value) > maxHeaderValue || !validHeaderValue(a.Value) {
			return errors.New("invalid header value")
		}
	case ActionRewriteURL:
		if err := a.only("url", "from", "to"); err != nil {
			return err
		}
		if err := a.phase(PhaseRequest, PhaseRequest); err != nil {
			return err
		}
		switch {
		case a.URL != "" && (a.From != "" || a.To != ""):
			return errors.New("use either url, or from + to")
		case a.URL != "":
			u, err := parseTarget(a.URL)
			if err != nil {
				return err
			}
			a.url = u
		case a.From != "":
			re, err := regexp.Compile(a.From)
			if err != nil {
				return fmt.Errorf("from: %v", err)
			}
			if a.To == "" {
				return errors.New("to is required with from")
			}
			a.re = re
		default:
			return errors.New("url (or from + to) is required")
		}
	case ActionDelay:
		if err := a.only("ms"); err != nil {
			return err
		}
		if err := a.phase(PhaseRequest, both...); err != nil {
			return err
		}
		if a.MS <= 0 || a.MS > MaxDelayMS {
			return fmt.Errorf("ms must be between 1 and %d", MaxDelayMS)
		}
	case ActionBandwidth:
		if err := a.only("kbps"); err != nil {
			return err
		}
		if err := a.phase(PhaseResponse, both...); err != nil {
			return err
		}
		if a.Kbps <= 0 || a.Kbps > MaxKbps {
			return fmt.Errorf("kbps must be between 1 and %d", MaxKbps)
		}
	case ActionReturnStatus:
		if err := a.only("status"); err != nil {
			return err
		}
		if err := a.phase(PhaseRequest, PhaseRequest); err != nil {
			return err
		}
		if a.Status < 200 || a.Status > 599 {
			return errors.New("status must be between 200 and 599")
		}
	case ActionMockBody:
		if err := a.only("body", "content_type"); err != nil {
			return err
		}
		if err := a.phase(PhaseRequest, PhaseRequest); err != nil {
			return err
		}
		if len(a.Body) > MaxMockBody {
			return fmt.Errorf("body is larger than %d bytes", MaxMockBody)
		}
		if a.ContentType != "" && !validHeaderValue(a.ContentType) {
			return errors.New("invalid content_type")
		}
	case "":
		return errors.New("type is required")
	default:
		return fmt.Errorf("unknown type %q (want set-header, remove-header, rewrite-url, delay, bandwidth, return-status or mock-body)", a.Type)
	}
	return nil
}

// parseTarget checks a rewrite-url target: an absolute http(s) URL with a
// host and no credentials.
func parseTarget(s string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil {
		return nil, fmt.Errorf("url: %v", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("url %q must start with http:// or https://", s)
	}
	if u.Host == "" || u.Hostname() == "" {
		return nil, fmt.Errorf("url %q has no host", s)
	}
	if u.User != nil {
		return nil, fmt.Errorf("url %q must not carry credentials", s)
	}
	if u.Fragment != "" {
		return nil, fmt.Errorf("url %q must not carry a fragment", s)
	}
	return u, nil
}

// --- matching ---

func (m *Match) matches(t Target) bool {
	if m.Method != "" && !strings.EqualFold(m.Method, t.Method) {
		return false
	}
	if m.Host != "" && !globMatch(m.Host, strings.ToLower(hostOnly(t.Host))) {
		return false
	}
	if m.Path != "" && !wideGlobMatch(m.Path, t.Path) {
		return false
	}
	for _, hm := range m.Headers {
		vals := headerValues(t.Header, hm.Name)
		if strings.EqualFold(hm.Name, "Host") && t.HostHeader != "" {
			vals = []string{t.HostHeader}
		}
		if len(vals) == 0 {
			return false
		}
		if hm.Value == "" {
			continue
		}
		ok := false
		for _, v := range vals {
			if wideGlobMatch(strings.ToLower(hm.Value), strings.ToLower(v)) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

// headerValues looks a header up case-insensitively without requiring the
// map to be canonicalized.
func headerValues(h map[string][]string, name string) []string {
	if v, ok := h[canonical(name)]; ok {
		return v
	}
	for k, v := range h {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return nil
}

func globMatch(pattern, s string) bool {
	ok, err := path.Match(pattern, s)
	return err == nil && ok
}

// wideGlobMatch is path.Match with "*" also crossing "/": "/" is swapped
// for a byte path.Match treats as ordinary.
func wideGlobMatch(pattern, s string) bool {
	const sep = "\x00"
	return globMatch(strings.ReplaceAll(pattern, "/", sep), strings.ReplaceAll(s, "/", sep))
}

func hostOnly(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return h
	}
	return strings.Trim(hostport, "[]")
}

// validToken reports whether s is an RFC 7230 token (header names, methods).
func validToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0:
		default:
			return false
		}
	}
	return true
}

// validHeaderValue rejects control characters other than tab (CR and LF
// above all: no header injection through a rule).
func validHeaderValue(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; (c < ' ' && c != '\t') || c == 0x7f {
			return false
		}
	}
	return true
}
