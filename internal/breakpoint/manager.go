package breakpoint

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bowen/peeling-machine/internal/capture"
)

// DefaultHoldTimeout is how long a hold waits for a decision before it is
// released as-is, unless the rule or the --hold-timeout flag says otherwise.
const DefaultHoldTimeout = 2 * time.Minute

// DefaultHandoffTimeout bounds how long a release waits for the proxy to hand
// the exchange on (request written upstream / response written to the
// client) before an ordered batch moves to its next item anyway.
const DefaultHandoffTimeout = 10 * time.Second

// Outcome says how a hold ended.
type Outcome string

const (
	OutcomeReleased   Outcome = "released"    // released unchanged
	OutcomeEdited     Outcome = "edited"      // released with edits
	OutcomeTimeout    Outcome = "timeout"     // nobody decided in time; released unchanged
	OutcomeAborted    Outcome = "aborted"     // the client's connection is dropped
	OutcomeClientGone Outcome = "client_gone" // the client went away while held
)

// ErrRuleNotFound is returned for an unknown rule id.
var ErrRuleNotFound = errors.New("breakpoint rule not found")

// NotHeldError lists hold ids that are not (or no longer) held.
type NotHeldError struct{ IDs []uint64 }

func (e *NotHeldError) Error() string {
	return fmt.Sprintf("not held: %v", e.IDs)
}

// Hold is one paused exchange. The proxy fills the exported fields that
// describe what is held, then calls Register and Wait.
type Hold struct {
	ID         uint64
	ExchangeID uint64
	Phase      Phase
	RuleID     uint64
	HeldAt     time.Time
	ExpiresAt  time.Time

	// The held request (request phase) or response (response phase).
	Method      string         // request: method; response: the request's method
	URL         string         // absolute URL of the request
	Status      int            // response phase only
	Headers     capture.Header // as they will be forwarded
	BodyAllowed bool           // response phase: false for HEAD, 1xx, 204, 304
	// Body returns the held body as far as it is known. For the response
	// phase it is read ahead from upstream (up to the capture cap) while held,
	// so it may grow between calls. Must be safe for concurrent use.
	Body func() BodyView

	decision chan Decision
}

// BodyView is a held body for display and editing.
type BodyView struct {
	Data      []byte
	Truncated bool // the real body is longer than Data (capture cap)
	Complete  bool // Data is the whole body (or all of it up to the cap)
}

// Item is the API view of a Hold.
type Item struct {
	ID            uint64         `json:"id"`
	ExchangeID    uint64         `json:"exchange_id"`
	Phase         Phase          `json:"phase"`
	RuleID        uint64         `json:"rule_id"`
	HeldAt        time.Time      `json:"held_at"`
	ExpiresAt     time.Time      `json:"expires_at"`
	Method        string         `json:"method"`
	URL           string         `json:"url"`
	Status        int            `json:"status,omitempty"`
	Headers       capture.Header `json:"headers"`
	Body          []byte         `json:"body,omitempty"` // detail only
	BodySize      int            `json:"body_size"`
	BodyTruncated bool           `json:"body_truncated,omitempty"`
	BodyComplete  bool           `json:"body_complete"`
	BodyAllowed   bool           `json:"body_allowed"`
}

// Edit changes a held exchange on release. Absent fields keep what is held;
// Headers and Body, when present, replace it entirely.
type Edit struct {
	Method  string          `json:"method,omitempty"`  // request phase
	URL     string          `json:"url,omitempty"`     // request phase, absolute http(s)
	Status  int             `json:"status,omitempty"`  // response phase
	Headers *capture.Header `json:"headers,omitempty"` // both phases
	Body    *[]byte         `json:"body,omitempty"`    // both phases; base64 in JSON
}

func (e *Edit) empty() bool {
	return e == nil || (e.Method == "" && e.URL == "" && e.Status == 0 && e.Headers == nil && e.Body == nil)
}

func (e *Edit) validate(h *Hold) error {
	if e.empty() {
		return nil
	}
	switch h.Phase {
	case PhaseRequest:
		if e.Status != 0 {
			return errors.New("status can only be edited on a response-phase hold")
		}
		if e.Method != "" && !validToken(e.Method) {
			return fmt.Errorf("invalid method %q", e.Method)
		}
		if strings.EqualFold(e.Method, "CONNECT") {
			return errors.New("method cannot be CONNECT")
		}
		if e.URL != "" {
			u, err := url.Parse(e.URL)
			if err != nil {
				return fmt.Errorf("invalid url: %v", err)
			}
			if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return fmt.Errorf("url must be absolute http:// or https://, got %q", e.URL)
			}
		}
	case PhaseResponse:
		if e.Method != "" || e.URL != "" {
			return errors.New("method and url can only be edited on a request-phase hold")
		}
		if e.Status != 0 && (e.Status < 200 || e.Status > 599) {
			return fmt.Errorf("status must be 200-599, got %d", e.Status)
		}
		if e.Body != nil && !h.BodyAllowed {
			return errors.New("this response cannot carry a body (HEAD request, or 1xx/204/304 status)")
		}
	}
	if e.Headers != nil {
		for _, kv := range *e.Headers {
			if !validToken(kv[0]) {
				return fmt.Errorf("invalid header name %q", kv[0])
			}
			if !validHeaderValue(kv[1]) {
				return fmt.Errorf("invalid value for header %q", kv[0])
			}
		}
	}
	return nil
}

// Decision is what Wait returns to the proxy.
type Decision struct {
	Outcome Outcome
	Edit    *Edit // set when Outcome is OutcomeEdited

	handed chan struct{}
	once   *sync.Once
}

// Handoff tells the releaser the exchange has been handed on: the request is
// written upstream (request phase) or the response is written to the client
// as far as it had arrived (response phase). Safe to call more than once,
// and on a Decision nobody waits for.
func (d Decision) Handoff() {
	if d.once != nil {
		d.once.Do(func() { close(d.handed) })
	}
}

func newDecision(o Outcome, e *Edit) Decision {
	return Decision{Outcome: o, Edit: e, handed: make(chan struct{}), once: new(sync.Once)}
}

func (d Decision) waitHandoff(timeout time.Duration) bool {
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case <-d.handed:
		return true
	case <-t.C:
		return false
	}
}

// Result reports one decided hold.
type Result struct {
	ID         uint64  `json:"id"`
	ExchangeID uint64  `json:"exchange_id"`
	Phase      Phase   `json:"phase"`
	Outcome    Outcome `json:"outcome"`
	// HandedOff is false when the proxy did not hand the exchange on within
	// the handoff timeout (e.g. a slow upstream dial); an ordered batch then
	// went on to its next item without waiting further.
	HandedOff bool `json:"handed_off"`
}

// Manager owns the breakpoint rules and the holds they create.
type Manager struct {
	DefaultTimeout time.Duration
	HandoffTimeout time.Duration

	mu       sync.Mutex
	rules    []Rule
	nextRule uint64
	holds    map[uint64]*Hold
	nextHold uint64
	enabled  int // enabled rules, so Match is a no-op without them
}

// NewManager returns a Manager whose holds time out after defaultTimeout
// (DefaultHoldTimeout when <= 0) unless their rule says otherwise.
func NewManager(defaultTimeout time.Duration) *Manager {
	if defaultTimeout <= 0 {
		defaultTimeout = DefaultHoldTimeout
	}
	return &Manager{
		DefaultTimeout: defaultTimeout,
		HandoffTimeout: DefaultHandoffTimeout,
		holds:          map[uint64]*Hold{},
	}
}

// --- rules ---

// Rules returns the rules in match order (first match wins).
func (m *Manager) Rules() []Rule {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.rules)
}

// AddRule validates r, gives it an id and appends it.
func (m *Manager) AddRule(r Rule) (Rule, error) {
	if err := r.Validate(); err != nil {
		return Rule{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextRule++
	r.ID = m.nextRule
	m.rules = append(m.rules, r)
	m.recountLocked()
	return r, nil
}

// UpdateRule replaces rule id, keeping its place in the order.
func (m *Manager) UpdateRule(id uint64, r Rule) (Rule, error) {
	if err := r.Validate(); err != nil {
		return Rule{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.rules {
		if m.rules[i].ID == id {
			r.ID = id
			m.rules[i] = r
			m.recountLocked()
			return r, nil
		}
	}
	return Rule{}, ErrRuleNotFound
}

// DeleteRule removes rule id. Holds it made stay held.
func (m *Manager) DeleteRule(id uint64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.rules {
		if m.rules[i].ID == id {
			m.rules = slices.Delete(m.rules, i, i+1)
			m.recountLocked()
			return true
		}
	}
	return false
}

// ClearRules removes every rule. Current holds stay held.
func (m *Manager) ClearRules() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rules = nil
	m.enabled = 0
}

func (m *Manager) recountLocked() {
	m.enabled = 0
	for _, r := range m.rules {
		if r.Enabled {
			m.enabled++
		}
	}
}

// Match returns the first enabled rule for phase that matches t. Safe to
// call on a nil Manager (no breakpoints).
func (m *Manager) Match(phase Phase, t Target) (Rule, bool) {
	if m == nil {
		return Rule{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.enabled == 0 {
		return Rule{}, false
	}
	for i := range m.rules {
		if m.rules[i].matches(phase, t) {
			return m.rules[i], true
		}
	}
	return Rule{}, false
}

// --- holds ---

// Register queues h under rule: it gets an id, its hold time and its
// deadline. Call Wait next, from the goroutine serving the exchange.
func (m *Manager) Register(h *Hold, rule Rule) {
	timeout := m.DefaultTimeout
	if rule.TimeoutMS > 0 {
		timeout = time.Duration(rule.TimeoutMS) * time.Millisecond
	}
	h.RuleID = rule.ID
	h.Phase = rule.Phase
	h.decision = make(chan Decision, 1)
	if h.Body == nil {
		h.Body = func() BodyView { return BodyView{Complete: true} }
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextHold++
	h.ID = m.nextHold
	h.HeldAt = time.Now().UTC()
	h.ExpiresAt = h.HeldAt.Add(timeout)
	m.holds[h.ID] = h
}

// Wait blocks until h is decided, its deadline passes (OutcomeTimeout) or
// ctx ends (OutcomeClientGone). Only the calling goroutine blocks.
func (m *Manager) Wait(ctx context.Context, h *Hold) Decision {
	timer := time.NewTimer(time.Until(h.ExpiresAt))
	defer timer.Stop()
	var fallback Outcome
	select {
	case d := <-h.decision:
		return d
	case <-timer.C:
		fallback = OutcomeTimeout
	case <-ctx.Done():
		fallback = OutcomeClientGone
	}
	if fallback == OutcomeTimeout && ctx.Err() != nil {
		// Both at once: a client that left is gone, so a request hold is
		// never sent upstream for nobody.
		fallback = OutcomeClientGone
	}
	if m.claim(h.ID) != nil {
		return newDecision(fallback, nil)
	}
	// Someone claimed it first; their decision is on its way (an ordered
	// batch may still be releasing the items before this one).
	return <-h.decision
}

// claim removes hold id from the queue; whoever claims it decides it.
func (m *Manager) claim(id uint64) *Hold {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.holds[id]
	delete(m.holds, id)
	return h
}

// List returns the held items, oldest first, without bodies.
func (m *Manager) List() []Item {
	m.mu.Lock()
	hs := make([]*Hold, 0, len(m.holds))
	for _, h := range m.holds {
		hs = append(hs, h)
	}
	m.mu.Unlock()
	sort.Slice(hs, func(i, j int) bool { return hs[i].ID < hs[j].ID })
	out := make([]Item, 0, len(hs))
	for _, h := range hs {
		out = append(out, item(h, false))
	}
	return out
}

// Get returns one held item with its body.
func (m *Manager) Get(id uint64) (Item, bool) {
	m.mu.Lock()
	h := m.holds[id]
	m.mu.Unlock()
	if h == nil {
		return Item{}, false
	}
	return item(h, true), true
}

func item(h *Hold, withBody bool) Item {
	b := h.Body()
	it := Item{
		ID: h.ID, ExchangeID: h.ExchangeID, Phase: h.Phase, RuleID: h.RuleID,
		HeldAt: h.HeldAt, ExpiresAt: h.ExpiresAt,
		Method: h.Method, URL: h.URL, Status: h.Status, Headers: h.Headers,
		BodySize: len(b.Data), BodyTruncated: b.Truncated, BodyComplete: b.Complete,
		BodyAllowed: h.BodyAllowed,
	}
	if it.Headers == nil {
		it.Headers = capture.Header{}
	}
	if withBody {
		it.Body = b.Data
	}
	return it
}

// Release lets hold id go on, with edits when e is non-empty, and waits
// (up to HandoffTimeout) until the proxy has handed it on.
func (m *Manager) Release(id uint64, e *Edit) (Result, error) {
	m.mu.Lock()
	h := m.holds[id]
	if h == nil {
		m.mu.Unlock()
		return Result{}, &NotHeldError{IDs: []uint64{id}}
	}
	if err := e.validate(h); err != nil {
		m.mu.Unlock()
		return Result{}, err
	}
	delete(m.holds, id)
	m.mu.Unlock()
	return m.decide(h, e), nil
}

// Abort drops the client's connection for hold id; the exchange is
// recorded with an error.
func (m *Manager) Abort(id uint64) (Result, error) {
	h := m.claim(id)
	if h == nil {
		return Result{}, &NotHeldError{IDs: []uint64{id}}
	}
	d := newDecision(OutcomeAborted, nil)
	h.decision <- d
	return result(h, d, d.waitHandoff(m.HandoffTimeout)), nil
}

// ReleaseInOrder releases the given holds one after another, each only after
// the previous one has been handed on, so the order is the order on the
// wire. Every id must be held; otherwise nothing is released. All of them
// are taken off the queue at once, so none times out while waiting its turn.
func (m *Manager) ReleaseInOrder(ids []uint64) ([]Result, error) {
	if len(ids) == 0 {
		return nil, errors.New("order is empty")
	}
	seen := map[uint64]bool{}
	for _, id := range ids {
		if seen[id] {
			return nil, fmt.Errorf("id %d appears twice in order", id)
		}
		seen[id] = true
	}
	m.mu.Lock()
	var missing []uint64
	for _, id := range ids {
		if m.holds[id] == nil {
			missing = append(missing, id)
		}
	}
	if missing != nil {
		m.mu.Unlock()
		return nil, &NotHeldError{IDs: missing}
	}
	hs := make([]*Hold, len(ids))
	for i, id := range ids {
		hs[i] = m.holds[id]
		delete(m.holds, id)
	}
	m.mu.Unlock()

	out := make([]Result, 0, len(hs))
	for _, h := range hs {
		out = append(out, m.decide(h, nil))
	}
	return out, nil
}

// decide sends a release to a claimed hold and waits for its handoff.
func (m *Manager) decide(h *Hold, e *Edit) Result {
	d := newDecision(OutcomeReleased, nil)
	if !e.empty() {
		d = newDecision(OutcomeEdited, e)
	}
	h.decision <- d
	return result(h, d, d.waitHandoff(m.HandoffTimeout))
}

func result(h *Hold, d Decision, handed bool) Result {
	return Result{ID: h.ID, ExchangeID: h.ExchangeID, Phase: h.Phase, Outcome: d.Outcome, HandedOff: handed}
}

// validToken reports whether s is an RFC 9110 token (method, header name).
func validToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0:
		default:
			return false
		}
	}
	return true
}

// validHeaderValue rejects control characters other than horizontal tab.
func validHeaderValue(v string) bool {
	for i := 0; i < len(v); i++ {
		if c := v[i]; (c < ' ' && c != '\t') || c == 0x7f {
			return false
		}
	}
	return true
}
