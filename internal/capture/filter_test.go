package capture

import (
	"strings"
	"testing"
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
