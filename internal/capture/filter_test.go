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

// The GUI upper-cases since / until before sending them; a script may not.
func TestFilterSinceUntilCase(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	ex := &Exchange{StartedAt: now.Add(-time.Hour), State: StateDone}
	for _, f := range []Filter{
		{Since: "2026-12-13t10:30:00z"},
		{Until: "2026-12-13t11:30:00z"},
		{Since: "2026-12-13t10:30:00+00:00", Until: "2026-12-13T11:30:00Z"},
	} {
		m, err := f.Compile(now)
		if err != nil {
			t.Errorf("%+v: %v", f, err)
			continue
		}
		if !m.Match(ex) {
			t.Errorf("%+v: no match", f)
		}
	}
	for _, f := range []Filter{{Since: "2026-02-30T00:00:00Z"}, {Until: "2026-12-13T24:00:00Z"}} {
		if _, err := f.Compile(now); err == nil {
			t.Errorf("%+v: want an error", f)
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
