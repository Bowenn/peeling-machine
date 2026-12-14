package main

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bowen/peeling-machine/internal/capture"
	"github.com/bowen/peeling-machine/internal/config"
)

func TestOpenStore(t *testing.T) {
	cfg, err := config.Default()
	if err != nil {
		t.Fatal(err)
	}
	cfg.CADir = t.TempDir()

	s, desc, err := openStore(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.(*capture.RingStore); !ok || !strings.HasPrefix(desc, "ring") {
		t.Fatalf("default store: %T %q", s, desc)
	}

	// --store=sqlite defaults to captures.db in --ca-dir, and its history
	// survives a reopen (a restart of the binary).
	cfg.Store = "sqlite"
	s, desc, err = openStore(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(cfg.CADir, "captures.db")
	if !strings.Contains(desc, want) || !strings.Contains(desc, "max 100000 rows") || !strings.Contains(desc, "max age 168h") {
		t.Fatalf("sqlite store: %q", desc)
	}
	ex := s.Begin("http", httptest.NewRequest("GET", "http://kept.test/", nil))
	s.Finish(ex)
	s.Close()
	s, _, err = openStore(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := s.Get(ex.ID); !ok || got.Host != "kept.test" {
		t.Fatalf("after reopen: %+v %v", got, ok)
	}
	s.Close()

	cfg.StoreMaxRows, cfg.StoreMaxAge = 0, 0
	if s, desc, err = openStore(cfg, nil); err != nil || !strings.Contains(desc, "no retention limit") {
		t.Fatalf("no limits: %q %v", desc, err)
	}
	s.Close()

	for _, bad := range []config.Config{
		{Store: "redis", CADir: cfg.CADir},
		{Store: "sqlite", CADir: cfg.CADir, StoreMaxRows: -1},
		{Store: "sqlite", CADir: cfg.CADir, StoreMaxAge: -time.Second},
	} {
		if _, _, err := openStore(bad, nil); err == nil {
			t.Errorf("%+v: want an error", bad)
		}
	}
}
