package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/bowen/peeling-machine/internal/breakpoint"
	"github.com/bowen/peeling-machine/internal/capture"
)

// newBreakpointAPI is a token-protected API with a breakpoint manager.
func newBreakpointAPI(t *testing.T) (*breakpoint.Manager, string) {
	t.Helper()
	s, ts := newTokenAPI(t)
	s.Breakpoints = breakpoint.NewManager(time.Minute)
	return s.Breakpoints, ts.URL
}

func call(t *testing.T, method, u string, body any, token bool) (int, []byte) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, u, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token {
		req.Header.Set("Authorization", "Bearer "+testToken)
	}
	resp := do(t, nil, req)
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

// fakeHold queues a hold the way the proxy does and reports its decision.
func fakeHold(m *breakpoint.Manager, phase breakpoint.Phase, exID uint64, body string) (*breakpoint.Hold, <-chan breakpoint.Decision) {
	h := &breakpoint.Hold{
		ExchangeID: exID, Method: "GET", URL: "http://example.com/x", Status: 200,
		Headers: capture.Header{{"Host", "example.com"}}, BodyAllowed: true,
		Body: func() breakpoint.BodyView { return breakpoint.BodyView{Data: []byte(body), Complete: true} },
	}
	m.Register(h, breakpoint.Rule{ID: 1, Phase: phase})
	ch := make(chan breakpoint.Decision, 1)
	go func() {
		d := m.Wait(context.Background(), h)
		d.Handoff()
		ch <- d
	}()
	return h, ch
}

func TestBreakpointRulesAPI(t *testing.T) {
	_, base := newBreakpointAPI(t)

	code, b := call(t, "POST", base+"/api/breakpoints", map[string]any{
		"enabled": true, "phase": "response", "host": "*.example.com", "path": "/api/*", "method": "post", "timeout_ms": 5000,
	}, true)
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, b)
	}
	var rule breakpoint.Rule
	_ = json.Unmarshal(b, &rule)
	if rule.ID == 0 || rule.Method != "POST" || rule.TimeoutMS != 5000 {
		t.Fatalf("rule: %+v", rule)
	}

	for _, bad := range []any{
		map[string]any{"phase": "sometimes"},
		map[string]any{"phase": "request", "unknown": 1},
		map[string]any{"phase": "request", "host": "[x"},
	} {
		if code, b := call(t, "POST", base+"/api/breakpoints", bad, true); code != http.StatusBadRequest {
			t.Fatalf("bad rule %v: %d %s", bad, code, b)
		}
	}

	rule.Enabled = false
	code, b = call(t, "PUT", base+"/api/breakpoints/"+itoa(rule.ID), rule, true)
	if code != http.StatusOK || !strings.Contains(string(b), `"enabled":false`) {
		t.Fatalf("update: %d %s", code, b)
	}
	if code, _ := call(t, "PUT", base+"/api/breakpoints/999", rule, true); code != http.StatusNotFound {
		t.Fatalf("update missing: %d", code)
	}

	code, b = call(t, "GET", base+"/api/breakpoints", nil, true)
	var list struct {
		Rules            []breakpoint.Rule `json:"rules"`
		DefaultTimeoutMS int64             `json:"default_timeout_ms"`
	}
	_ = json.Unmarshal(b, &list)
	if code != 200 || len(list.Rules) != 1 || list.Rules[0].Enabled || list.DefaultTimeoutMS != 60000 {
		t.Fatalf("list: %d %s", code, b)
	}

	if code, _ := call(t, "DELETE", base+"/api/breakpoints/"+itoa(rule.ID), nil, true); code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}
	if code, _ := call(t, "DELETE", base+"/api/breakpoints/"+itoa(rule.ID), nil, true); code != http.StatusNotFound {
		t.Fatalf("delete again: %d", code)
	}
	call(t, "POST", base+"/api/breakpoints", map[string]any{"phase": "request"}, true)
	if code, _ := call(t, "DELETE", base+"/api/breakpoints", nil, true); code != http.StatusNoContent {
		t.Fatalf("clear: %d", code)
	}
	_, b = call(t, "GET", base+"/api/breakpoints", nil, true)
	if !strings.Contains(string(b), `"rules":[]`) {
		t.Fatalf("after clear: %s", b)
	}
}

func TestHeldAPI(t *testing.T) {
	m, base := newBreakpointAPI(t)
	h1, d1 := fakeHold(m, breakpoint.PhaseRequest, 10, "req body")
	h2, d2 := fakeHold(m, breakpoint.PhaseResponse, 11, "resp body")
	h3, d3 := fakeHold(m, breakpoint.PhaseRequest, 12, "")
	h4, d4 := fakeHold(m, breakpoint.PhaseRequest, 13, "")

	code, b := call(t, "GET", base+"/api/held", nil, true)
	var list struct {
		Held []breakpoint.Item `json:"held"`
	}
	_ = json.Unmarshal(b, &list)
	if code != 200 || len(list.Held) != 4 || list.Held[0].ID != h1.ID || list.Held[0].Body != nil || list.Held[1].BodySize != 9 {
		t.Fatalf("list: %d %s", code, b)
	}

	code, b = call(t, "GET", base+"/api/held/"+itoa(h2.ID), nil, true)
	var it breakpoint.Item
	_ = json.Unmarshal(b, &it)
	if code != 200 || string(it.Body) != "resp body" || it.Phase != "response" || it.ExchangeID != 11 {
		t.Fatalf("detail: %d %s", code, b)
	}
	if code, _ := call(t, "GET", base+"/api/held/999", nil, true); code != http.StatusNotFound {
		t.Fatal("missing hold detail")
	}

	// Edit validation is per phase: no status on a request hold.
	if code, b := call(t, "POST", base+"/api/held/"+itoa(h1.ID)+"/release", map[string]any{"status": 500}, true); code != http.StatusBadRequest {
		t.Fatalf("bad edit: %d %s", code, b)
	}
	code, b = call(t, "POST", base+"/api/held/"+itoa(h2.ID)+"/release", map[string]any{
		"status": 503, "body": []byte("new"), "headers": [][2]string{{"X-A", "1"}},
	}, true)
	if code != 200 || !strings.Contains(string(b), `"outcome":"edited"`) || !strings.Contains(string(b), `"handed_off":true`) {
		t.Fatalf("edit release: %d %s", code, b)
	}
	d := <-d2
	if d.Outcome != breakpoint.OutcomeEdited || d.Edit.Status != 503 || string(*d.Edit.Body) != "new" {
		t.Fatalf("decision: %+v", d)
	}

	// Ordered batch: unknown ids refuse the whole batch.
	code, b = call(t, "POST", base+"/api/held/release", map[string]any{"order": []uint64{h3.ID, 999}}, true)
	if code != http.StatusConflict || !strings.Contains(string(b), `"not_held":[999]`) {
		t.Fatalf("batch with unknown id: %d %s", code, b)
	}
	if code, _ := call(t, "POST", base+"/api/held/release", map[string]any{"order": []uint64{}}, true); code != http.StatusBadRequest {
		t.Fatal("empty batch accepted")
	}
	code, b = call(t, "POST", base+"/api/held/release", map[string]any{"order": []uint64{h4.ID, h1.ID}}, true)
	var batch struct {
		Released []breakpoint.Result `json:"released"`
	}
	_ = json.Unmarshal(b, &batch)
	if code != 200 || len(batch.Released) != 2 || batch.Released[0].ID != h4.ID || batch.Released[1].ID != h1.ID {
		t.Fatalf("batch: %d %s", code, b)
	}
	<-d1
	<-d4

	// Plain release with no body, then abort.
	code, b = call(t, "POST", base+"/api/held/"+itoa(h3.ID)+"/abort", nil, true)
	if code != 200 || !strings.Contains(string(b), `"outcome":"aborted"`) {
		t.Fatalf("abort: %d %s", code, b)
	}
	if (<-d3).Outcome != breakpoint.OutcomeAborted {
		t.Fatal("abort outcome")
	}
	if code, _ := call(t, "POST", base+"/api/held/"+itoa(h3.ID)+"/release", nil, true); code != http.StatusNotFound {
		t.Fatalf("release after abort: %d", code)
	}
	h5, d5 := fakeHold(m, breakpoint.PhaseRequest, 14, "")
	if code, b := call(t, "POST", base+"/api/held/"+itoa(h5.ID)+"/release", nil, true); code != 200 || !strings.Contains(string(b), `"outcome":"released"`) {
		t.Fatalf("release: %d %s", code, b)
	}
	<-d5
}

func TestBreakpointRoutesRequireToken(t *testing.T) {
	m, base := newBreakpointAPI(t)
	h, _ := fakeHold(m, breakpoint.PhaseRequest, 1, "")
	routes := []struct{ method, path string }{
		{"GET", "/api/breakpoints"},
		{"POST", "/api/breakpoints"},
		{"DELETE", "/api/breakpoints"},
		{"PUT", "/api/breakpoints/1"},
		{"DELETE", "/api/breakpoints/1"},
		{"GET", "/api/held"},
		{"GET", "/api/held/" + itoa(h.ID)},
		{"POST", "/api/held/release"},
		{"POST", "/api/held/" + itoa(h.ID) + "/release"},
		{"POST", "/api/held/" + itoa(h.ID) + "/abort"},
	}
	for _, rt := range routes {
		if code, _ := call(t, rt.method, base+rt.path, map[string]any{}, false); code != http.StatusUnauthorized {
			t.Errorf("%s %s without token: %d", rt.method, rt.path, code)
		}
	}
	if len(m.List()) != 1 {
		t.Fatal("an unauthorized call changed the queue")
	}
}

func TestBreakpointsUnavailable(t *testing.T) {
	_, ts := newAPI(t)
	for _, p := range []string{"/api/breakpoints", "/api/held"} {
		if code, _ := call(t, "GET", ts.URL+p, nil, false); code != http.StatusServiceUnavailable {
			t.Fatalf("%s: %d", p, code)
		}
	}
}

func itoa(n uint64) string {
	b, _ := json.Marshal(n)
	return string(b)
}
