package config

import "testing"

func TestDefaultsAreLoopback(t *testing.T) {
	cfg, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{cfg.ProxyAddr, cfg.APIAddr} {
		if !IsLoopbackAddr(a) {
			t.Errorf("default %q is not loopback", a)
		}
	}
}

func TestIsLoopbackAddr(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1:8080":   true,
		"127.0.0.2:8080":   true,
		"localhost:9090":   true,
		"[::1]:9090":       true,
		":8080":            false,
		"0.0.0.0:8080":     false,
		"[::]:8080":        false,
		"192.168.1.5:9090": false,
		"mybox.local:9090": false,
		"garbage":          false,
	}
	for in, want := range cases {
		if got := IsLoopbackAddr(in); got != want {
			t.Errorf("IsLoopbackAddr(%q) = %v, want %v", in, got, want)
		}
	}
}
