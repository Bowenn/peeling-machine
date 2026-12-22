package breakpoint

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"
)

func TestRuleMatching(t *testing.T) {
	cases := []struct {
		rule Rule
		t    Target
		want bool
	}{
		{Rule{Phase: PhaseRequest}, Target{"GET", "a.com:443", "/"}, true},
		{Rule{Phase: PhaseRequest, Method: "post"}, Target{"GET", "a.com", "/"}, false},
		{Rule{Phase: PhaseRequest, Method: "post"}, Target{"POST", "a.com", "/"}, true},
		{Rule{Phase: PhaseRequest, Host: "*.example.com"}, Target{"GET", "api.example.com:8443", "/"}, true},
		{Rule{Phase: PhaseRequest, Host: "*.example.com"}, Target{"GET", "example.com", "/"}, false},
		{Rule{Phase: PhaseRequest, Host: "EXAMPLE.com"}, Target{"GET", "Example.COM", "/"}, true},
		{Rule{Phase: PhaseRequest, Host: "::1"}, Target{"GET", "[::1]:80", "/"}, true},
		{Rule{Phase: PhaseRequest, Path: "/api/*"}, Target{"GET", "a", "/api/users/7"}, true},
		{Rule{Phase: PhaseRequest, Path: "/api/*"}, Target{"GET", "a", "/other/api/x"}, false},
		{Rule{Phase: PhaseRequest, Path: "/exact"}, Target{"GET", "a", "/exact/more"}, false},
		{Rule{Phase: PhaseRequest, Path: "*/login"}, Target{"GET", "a", "/v1/auth/login"}, true},
		{Rule{Phase: PhaseResponse}, Target{"GET", "a", "/"}, false}, // wrong phase
	}
	for i, c := range cases {
		c.rule.Enabled = true
		if err := c.rule.Validate(); err != nil {
			t.Fatalf("%d: %v", i, err)
		}
		if got := c.rule.matches(PhaseRequest, c.t); got != c.want {
			t.Errorf("%d: %+v vs %+v = %v, want %v", i, c.rule, c.t, got, c.want)
		}
	}
}

func TestRuleValidation(t *testing.T) {
	for _, r := range []Rule{
		{Phase: "both"},
		{Phase: PhaseRequest, Method: "G T"},
		{Phase: PhaseRequest, Host: "[bad"},
		{Phase: PhaseRequest, TimeoutMS: -1},
		{Phase: PhaseRequest, TimeoutMS: MaxTimeout.Milliseconds() + 1},
		// Large enough that the value in nanoseconds overflows int64.
		{Phase: PhaseRequest, TimeoutMS: 9223372036855},
		{Phase: PhaseRequest, TimeoutMS: 1 << 62},
		{Phase: PhaseRequest, TimeoutMS: math.MaxInt64},
	} {
		if err := r.Validate(); err == nil {
			t.Errorf("%+v accepted", r)
		}
	}
}

func TestRulesCRUDAndFirstMatchWins(t *testing.T) {
	m := NewManager(0)
	if m.DefaultTimeout != DefaultHoldTimeout {
		t.Fatal(m.DefaultTimeout)
	}
	if _, ok := m.Match(PhaseRequest, Target{Method: "GET"}); ok {
		t.Fatal("matched with no rules")
	}
	a, _ := m.AddRule(Rule{Phase: PhaseRequest, Enabled: true, Path: "/a"})
	b, _ := m.AddRule(Rule{Phase: PhaseRequest, Enabled: true})
	if r, _ := m.Match(PhaseRequest, Target{Path: "/a"}); r.ID != a.ID {
		t.Fatalf("first match: %d", r.ID)
	}
	a.Enabled = false
	if _, err := m.UpdateRule(a.ID, a); err != nil {
		t.Fatal(err)
	}
	if r, _ := m.Match(PhaseRequest, Target{Path: "/a"}); r.ID != b.ID {
		t.Fatalf("disabled rule matched: %d", r.ID)
	}
	if _, err := m.UpdateRule(99, a); !errors.Is(err, ErrRuleNotFound) {
		t.Fatal(err)
	}
	if !m.DeleteRule(b.ID) || m.DeleteRule(b.ID) {
		t.Fatal("delete")
	}
	if _, ok := m.Match(PhaseRequest, Target{Path: "/a"}); ok {
		t.Fatal("matched a disabled rule")
	}
	if got := m.Rules(); len(got) != 1 || got[0].ID != a.ID {
		t.Fatalf("rules: %+v", got)
	}
	var nilM *Manager
	if _, ok := nilM.Match(PhaseRequest, Target{}); ok {
		t.Fatal("nil manager matched")
	}
}

func hold(m *Manager, timeoutMS int64) (*Hold, <-chan Decision) {
	h := &Hold{ExchangeID: 1, Method: "GET", URL: "http://a/"}
	m.Register(h, Rule{ID: 5, Phase: PhaseRequest, TimeoutMS: timeoutMS})
	ch := make(chan Decision, 1)
	go func() {
		d := m.Wait(context.Background(), h)
		d.Handoff()
		ch <- d
	}()
	return h, ch
}

func TestReleaseInOrderValidates(t *testing.T) {
	m := NewManager(time.Minute)
	h1, d1 := hold(m, 0)
	h2, d2 := hold(m, 0)
	if _, err := m.ReleaseInOrder(nil); err == nil {
		t.Fatal("empty order accepted")
	}
	if _, err := m.ReleaseInOrder([]uint64{h1.ID, h1.ID}); err == nil {
		t.Fatal("duplicate accepted")
	}
	var nh *NotHeldError
	if _, err := m.ReleaseInOrder([]uint64{h2.ID, 42}); !errors.As(err, &nh) || nh.IDs[0] != 42 {
		t.Fatalf("missing id: %v", err)
	}
	if len(m.List()) != 2 {
		t.Fatal("a failed batch released something")
	}
	res, err := m.ReleaseInOrder([]uint64{h2.ID, h1.ID})
	if err != nil || len(res) != 2 || res[0].ID != h2.ID || !res[0].HandedOff {
		t.Fatalf("%+v %v", res, err)
	}
	if (<-d1).Outcome != OutcomeReleased || (<-d2).Outcome != OutcomeReleased {
		t.Fatal("outcome")
	}
}

func TestTimeoutAndHandoffTimeout(t *testing.T) {
	m := NewManager(time.Minute)
	h, d := hold(m, 30)
	if got := (<-d).Outcome; got != OutcomeTimeout {
		t.Fatal(got)
	}
	if _, err := m.Release(h.ID, nil); err == nil {
		t.Fatal("released a timed-out hold")
	}
	if h.ExpiresAt.Sub(h.HeldAt) != 30*time.Millisecond || h.RuleID != 5 {
		t.Fatalf("hold: %+v", h)
	}

	// A proxy that never hands on does not wedge the releaser.
	m.HandoffTimeout = 20 * time.Millisecond
	h2 := &Hold{}
	m.Register(h2, Rule{ID: 1, Phase: PhaseResponse})
	go m.Wait(context.Background(), h2) // never calls Handoff
	res, err := m.Release(h2.ID, nil)
	if err != nil || res.HandedOff {
		t.Fatalf("%+v %v", res, err)
	}
}

// A client that left by the time the deadline passes is gone, not timed
// out: a timed-out request hold is sent upstream, a gone one never.
func TestTimedOutRequestHoldOfGoneClientNotSent(t *testing.T) {
	for i := 0; i < 50; i++ {
		m := NewManager(time.Minute)
		h := &Hold{ExchangeID: 1, Method: "GET", URL: "http://a/"}
		m.Register(h, Rule{ID: 1, Phase: PhaseRequest, TimeoutMS: 1})
		time.Sleep(5 * time.Millisecond)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if got := m.Wait(ctx, h).Outcome; got != OutcomeClientGone {
			t.Fatalf("round %d: %s", i, got)
		}
	}
}
