package mcp

import (
	"net/http"
	"strings"

	"github.com/bowen/peeling-machine/internal/capture"
)

// DefaultRedactHeaders are hidden from the agent unless --mcp-show-secrets
// is set. --mcp-redact-header adds to this list.
var DefaultRedactHeaders = []string{
	"Authorization",
	"Proxy-Authorization",
	"Cookie",
	"Set-Cookie",
	"X-Api-Key",
	"X-Auth-Token",
}

const redacted = "[redacted]"

// Redactor masks sensitive header values. A nil *Redactor shows everything.
type Redactor struct {
	names map[string]bool // canonical header names
}

// NewRedactor returns a redactor for the default names plus extra.
func NewRedactor(extra []string) *Redactor {
	r := &Redactor{names: map[string]bool{}}
	for _, n := range append(append([]string{}, DefaultRedactHeaders...), extra...) {
		if n = strings.TrimSpace(n); n != "" {
			r.names[http.CanonicalHeaderKey(n)] = true
		}
	}
	return r
}

// Names lists the redacted header names (for docs and the server banner).
func (r *Redactor) Names() []string {
	if r == nil {
		return nil
	}
	out := make([]string, 0, len(r.names))
	for n := range r.names {
		out = append(out, n)
	}
	return out
}

// Header returns a copy of h with sensitive values masked, and whether
// anything was masked. What stays visible is what helps debugging without
// being a secret: the auth scheme, cookie names, Set-Cookie attributes.
func (r *Redactor) Header(h capture.Header) (capture.Header, bool) {
	if r == nil || len(h) == 0 {
		return h, false
	}
	out := make(capture.Header, len(h))
	any := false
	for i, kv := range h {
		out[i] = kv
		name := http.CanonicalHeaderKey(kv[0])
		if !r.names[name] || kv[1] == "" {
			continue
		}
		any = true
		out[i][1] = maskValue(name, kv[1])
	}
	return out, any
}

func maskValue(name, v string) string {
	switch name {
	case "Authorization", "Proxy-Authorization":
		// "Bearer abc" -> "Bearer [redacted]": the scheme tells the agent
		// which kind of auth was sent.
		if scheme, _, ok := strings.Cut(strings.TrimSpace(v), " "); ok && scheme != "" {
			return scheme + " " + redacted
		}
		return redacted
	case "Cookie":
		// "a=1; b=2" -> "a=[redacted]; b=[redacted]"
		parts := strings.Split(v, ";")
		for i, p := range parts {
			p = strings.TrimSpace(p)
			if n, _, ok := strings.Cut(p, "="); ok {
				parts[i] = n + "=" + redacted
			} else {
				parts[i] = redacted
			}
		}
		return strings.Join(parts, "; ")
	case "Set-Cookie":
		// "sid=xyz; Path=/; HttpOnly" -> "sid=[redacted]; Path=/; HttpOnly"
		first, attrs, _ := strings.Cut(v, ";")
		n, _, ok := strings.Cut(first, "=")
		if !ok {
			return redacted
		}
		out := strings.TrimSpace(n) + "=" + redacted
		if attrs != "" {
			out += ";" + attrs
		}
		return out
	}
	return redacted
}

func headerValue(h capture.Header, name string) string {
	for _, kv := range h {
		if strings.EqualFold(kv[0], name) {
			return kv[1]
		}
	}
	return ""
}
