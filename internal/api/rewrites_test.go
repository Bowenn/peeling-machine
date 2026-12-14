package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bowen/peeling-machine/internal/rewrite"
)

func newRewritesAPI(t *testing.T, m *rewrite.Manager) string {
	t.Helper()
	s, ts := newTokenAPI(t)
	s.Rewrites = m
	return ts.URL
}

func decodeRewrites(t *testing.T, b []byte) rewritesBody {
	t.Helper()
	var out rewritesBody
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("decode %s: %v", b, err)
	}
	return out
}

func TestRewritesEndpoints(t *testing.T) {
	base := newRewritesAPI(t, rewrite.NewManager())

	if code, _ := call(t, "GET", base+"/api/rewrites", nil, false); code != http.StatusUnauthorized {
		t.Fatalf("no token: %d, want 401", code)
	}
	code, b := call(t, "GET", base+"/api/rewrites", nil, true)
	if code != 200 || !strings.Contains(string(b), `"rules":[]`) {
		t.Fatalf("empty GET: %d %s", code, b)
	}
	v0 := decodeRewrites(t, b).Version

	put := map[string]any{"rules": []map[string]any{{
		"name":    "mock",
		"match":   map[string]any{"host": "api.example.com"},
		"actions": []map[string]any{{"type": "return-status", "status": 503}},
	}}}
	code, b = call(t, "PUT", base+"/api/rewrites", put, true)
	if code != 200 {
		t.Fatalf("PUT: %d %s", code, b)
	}
	got := decodeRewrites(t, b)
	if len(got.Rules) != 1 || got.Rules[0].ID != "rule-1" || !got.Rules[0].Enabled ||
		got.Rules[0].Actions[0].Phase != rewrite.PhaseRequest || got.Version <= v0 || got.Path != "" {
		t.Fatalf("PUT result: %+v", got)
	}
	if code, b2 := call(t, "GET", base+"/api/rewrites", nil, true); code != 200 || decodeRewrites(t, b2).Version != got.Version {
		t.Fatalf("GET after PUT: %d %s", code, b2)
	}

	// Refusals leave the rules alone.
	bad := []struct {
		name string
		body any
		code int
	}{
		{"invalid rule", map[string]any{"rules": []map[string]any{{"actions": []map[string]any{{"type": "delay"}}}}}, 400},
		{"unknown field", map[string]any{"rules": []any{}, "extra": 1}, 400},
		{"unknown rule field", map[string]any{"rules": []map[string]any{{"bogus": 1, "actions": []map[string]any{{"type": "delay", "ms": 1}}}}}, 400},
		{"no rules", map[string]any{}, 400},
		{"stale version", map[string]any{"rules": []any{}, "version": v0}, 409},
	}
	for _, c := range bad {
		code, b := call(t, "PUT", base+"/api/rewrites", c.body, true)
		if code != c.code || !strings.Contains(string(b), `"error"`) {
			t.Errorf("%s: %d %s, want %d", c.name, code, b, c.code)
		}
	}
	if _, b := call(t, "GET", base+"/api/rewrites", nil, true); decodeRewrites(t, b).Version != got.Version {
		t.Fatalf("a refused PUT changed the rules: %s", b)
	}

	// The current version passes; [] clears.
	code, b = call(t, "PUT", base+"/api/rewrites", map[string]any{"rules": []any{}, "version": got.Version}, true)
	if code != 200 || len(decodeRewrites(t, b).Rules) != 0 {
		t.Fatalf("clear: %d %s", code, b)
	}
}

func TestRewritesFileBacked(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rewrites.json")
	m, err := rewrite.FromFile(path, time.Hour, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	base := newRewritesAPI(t, m)
	put := map[string]any{"rules": []map[string]any{{
		"id": "slow", "actions": []map[string]any{{"type": "bandwidth", "kbps": 64}},
	}}}
	code, b := call(t, "PUT", base+"/api/rewrites", put, true)
	if code != 200 || decodeRewrites(t, b).Path != path {
		t.Fatalf("PUT: %d %s", code, b)
	}
	raw, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(raw), `"id": "slow"`) {
		t.Fatalf("file: %s %v", raw, err)
	}
}

func TestRewritesUnavailable(t *testing.T) {
	base := newRewritesAPI(t, nil)
	if code, _ := call(t, "GET", base+"/api/rewrites", nil, true); code != http.StatusServiceUnavailable {
		t.Fatalf("GET without a manager: %d", code)
	}
	if code, _ := call(t, "PUT", base+"/api/rewrites", map[string]any{"rules": []any{}}, true); code != http.StatusServiceUnavailable {
		t.Fatalf("PUT without a manager: %d", code)
	}
}
