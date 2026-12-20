package capture

import (
	"strings"
	"testing"
	"time"
)

func TestMatchHost(t *testing.T) {
	cases := []struct {
		pat, host string
		want      bool
	}{
		{"example.com", "example.com", true},
		{"example.com", "example.com:443", true},
		{"example.com", "api.example.com", false},
		{"*.example.com", "api.example.com", true},
		{"*.example.com", "a.b.example.com", true},
		{"*.example.com", "example.com", false},
		{"*example.com", "example.com", true},
		{"localhost:3000", "localhost:3000", true},
		{"localhost:3000", "localhost:4000", false},
		{"localhost:3000", "localhost", false},
		{"*:8443", "x.test:8443", true},
		{"[::1]:3000", "[::1]:3000", true},
		{"::1", "[::1]:3000", true},
		{"*", "anything.test:1", true},
	}
	for _, c := range cases {
		if got := matchHost([]string{strings.ToLower(c.pat)}, c.host); got != c.want {
			t.Errorf("matchHost(%q, %q) = %v, want %v", c.pat, c.host, got, c.want)
		}
	}
}

// last_seconds past the bound would wrap time.Duration and match nothing.
func TestFilterLastSecondsBound(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	m, err := Filter{LastSeconds: MaxLastSeconds}.Compile(now)
	if err != nil {
		t.Fatal(err)
	}
	if !m.Match(&Exchange{StartedAt: now.AddDate(-50, 0, 0)}) {
		t.Error("100 years: an exchange from 50 years ago should match")
	}
	for _, n := range []int{MaxLastSeconds + 1, 107000 * 86400} {
		if _, err := (Filter{LastSeconds: n}).Compile(now); err == nil {
			t.Errorf("last_seconds %d: want an error", n)
		}
	}
}
