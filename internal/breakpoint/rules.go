// Package breakpoint holds the breakpoint rules and the hold queue. The proxy
// asks Match whether an exchange should pause, registers a Hold and waits on
// it; the API lists holds and decides them (release as-is, release with
// edits, abort), one at a time or as an ordered batch.
//
// The package knows nothing about connections: a Hold is a rendezvous between
// the goroutine serving one exchange and whoever decides it. Waiting blocks
// only that goroutine, so a paused exchange never stalls other connections
// or the capture fan-out.
package breakpoint

import (
	"errors"
	"fmt"
	"net"
	"path"
	"strings"
	"time"
)

// Phase says where an exchange pauses.
type Phase string

const (
	// PhaseRequest pauses after the request is captured, before anything is
	// sent upstream.
	PhaseRequest Phase = "request"
	// PhaseResponse pauses after the upstream response headers arrive,
	// before anything is written to the client.
	PhaseResponse Phase = "response"
)

// MaxTimeout bounds a rule's timeout_ms.
const MaxTimeout = 24 * time.Hour

// Rule is one breakpoint. Empty match fields match anything.
type Rule struct {
	ID      uint64 `json:"id"`
	Enabled bool   `json:"enabled"`
	Phase   Phase  `json:"phase"`
	// Host is a glob on the hostname (no port), case-insensitive: "*" matches
	// any run of characters except "/", so "*.example.com" matches
	// "api.example.com" but not "example.com".
	Host string `json:"host,omitempty"`
	// Path is a glob on the URL path (no query); "*" here also matches "/",
	// so "/api/*" matches "/api/users/7".
	Path string `json:"path,omitempty"`
	// Method matches exactly, case-insensitive.
	Method string `json:"method,omitempty"`
	// TimeoutMS auto-releases a hold made by this rule; 0 = the default.
	TimeoutMS int64  `json:"timeout_ms,omitempty"`
	Name      string `json:"name,omitempty"`
}

// Validate checks r and normalizes it (method upper-cased, globs trimmed).
func (r *Rule) Validate() error {
	if r.Phase != PhaseRequest && r.Phase != PhaseResponse {
		return fmt.Errorf("phase must be %q or %q, got %q", PhaseRequest, PhaseResponse, r.Phase)
	}
	r.Method = strings.ToUpper(strings.TrimSpace(r.Method))
	for _, c := range r.Method {
		if c < 'A' || c > 'Z' {
			if c != '-' && c != '_' {
				return fmt.Errorf("invalid method %q", r.Method)
			}
		}
	}
	r.Host = strings.ToLower(strings.TrimSpace(r.Host))
	if _, err := path.Match(r.Host, ""); err != nil {
		return fmt.Errorf("invalid host glob %q: %v", r.Host, err)
	}
	r.Path = strings.TrimSpace(r.Path)
	if _, err := path.Match(r.Path, ""); err != nil {
		return fmt.Errorf("invalid path glob %q: %v", r.Path, err)
	}
	// Compared in milliseconds: converting a huge value to a Duration
	// first would overflow and could pass the check.
	if r.TimeoutMS < 0 || r.TimeoutMS > MaxTimeout.Milliseconds() {
		return fmt.Errorf("timeout_ms must be between 0 and %d", MaxTimeout.Milliseconds())
	}
	if len(r.Name) > 200 {
		return errors.New("name is longer than 200 characters")
	}
	return nil
}

// Target is what a rule is matched against.
type Target struct {
	Method string
	Host   string // hostname, with or without port
	Path   string // URL path, without query
}

func (r *Rule) matches(phase Phase, t Target) bool {
	if !r.Enabled || r.Phase != phase {
		return false
	}
	if r.Method != "" && !strings.EqualFold(r.Method, t.Method) {
		return false
	}
	if r.Host != "" && !globMatch(r.Host, strings.ToLower(hostOnly(t.Host))) {
		return false
	}
	if r.Path != "" && !pathGlobMatch(r.Path, t.Path) {
		return false
	}
	return true
}

func globMatch(pattern, s string) bool {
	ok, err := path.Match(pattern, s)
	return err == nil && ok
}

// pathGlobMatch is path.Match with "*" also crossing "/": the path is
// matched with "/" swapped for a byte path.Match treats as ordinary.
func pathGlobMatch(pattern, p string) bool {
	const sep = "\x00"
	return globMatch(strings.ReplaceAll(pattern, "/", sep), strings.ReplaceAll(p, "/", sep))
}

func hostOnly(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return h
	}
	return strings.Trim(hostport, "[]")
}
