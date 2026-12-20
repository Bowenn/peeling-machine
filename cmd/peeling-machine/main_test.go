package main

import (
	"strings"
	"testing"
)

func TestNegativeBodyCapRefused(t *testing.T) {
	err := run([]string{"--body-cap=-1", "--ca-dir", t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "--body-cap") {
		t.Fatalf("err = %v", err)
	}
}
