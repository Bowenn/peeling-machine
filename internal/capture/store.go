// Package capture records HTTP exchanges that pass through the proxy and
// fans them out to subscribers (the SSE stream, tests, etc.).
//
// An exchange is published twice over its life: once it is started (request
// captured, see SetReqBody) it is visible to readers and subscribers see it
// change; Finish completes it. Every read (List, Search, Get, events)
// returns a snapshot copy taken under the store lock, because the proxy
// keeps writing to the live exchange while it streams.
//
// Two Stores share that recording core: RingStore keeps the newest
// exchanges in memory, SQLiteStore keeps in-flight ones in memory and
// persists each one when it finishes (see sqlite.go).
package capture

import (
	"log/slog"
	"mime"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// Exchange lifecycle states, in order.
const (
	StatePending   = "pending"   // request captured, waiting for response headers
	StateReceiving = "receiving" // response headers in, body still streaming
	StateDone      = "done"      // finished, successfully or with Error

	// StateHeld is set while a breakpoint pauses the exchange, at either
	// phase (Hold.Phase says which). It is not part of the order above: a
	// request-phase hold returns to pending, a response-phase hold goes on
	// to receiving. Use Rev to tell which snapshot is newer.
	StateHeld = "held"
)

// Exchange kinds. An exchange is an HTTP request / response unless it says
// otherwise; the other kinds carry their traffic as Messages.
const (
	KindHTTP = "http" // one HTTP request and its response
	KindWS   = "ws"   // a WebSocket: the 101 handshake, then its frames as Messages
	KindTCP  = "tcp"  // a raw TCP stream: chunks as Messages (none for a TLS passthrough)
	KindUDP  = "udp"  // datagrams between a SOCKS5 client and one destination
)

// Kinds lists the exchange kinds, as Filter.Kind names them.
var Kinds = []string{KindHTTP, KindWS, KindTCP, KindUDP}

// Message senders.
const (
	FromClient = "client"
	FromServer = "server"
)

// Message is one unit of a stream exchange (ws, tcp, udp), in arrival
// order: a WebSocket message (its frames reassembled) or control frame, a
// chunk of a TCP stream as it was read, or one UDP datagram. Data is the
// captured copy, never what was forwarded: it is cut by the exchange's
// message caps (see MessageLimit), and Size is always the real length.
type Message struct {
	From string `json:"from"` // FromClient | FromServer: who sent it
	TUS  int64  `json:"t_us"` // microseconds since the exchange's StartedAt
	// Type is the WebSocket opcode name: text, binary, close, ping, pong
	// (empty for tcp / udp).
	Type      string `json:"type,omitempty"`
	Size      int    `json:"size"`                // real length of the payload, captured or not
	Data      []byte `json:"data,omitempty"`      // the captured payload (base64 in JSON)
	Truncated bool   `json:"truncated,omitempty"` // len(Data) < Size: the caps cut it
	// Compressed: the message was sent permessage-deflate compressed; Data
	// and Size are the inflated payload.
	Compressed bool `json:"compressed,omitempty"`
	// Error says why Data is not what was meant to be shown (it could not
	// be inflated, say); Data is then as sent.
	Error string `json:"error,omitempty"`
}

// StreamInfo counts the traffic of a stream exchange (ws, tcp, udp). The
// counts cover everything forwarded, captured or not.
type StreamInfo struct {
	ClientBytes    int64 `json:"client_bytes"`    // bytes from the client (raw, on the wire)
	ServerBytes    int64 `json:"server_bytes"`    // bytes from the server
	ClientMessages int   `json:"client_messages"` // messages from the client
	ServerMessages int   `json:"server_messages"` // messages from the server
	// SNI is the server name a TLS client asked for, when the proxy read
	// one (TLS passthrough).
	SNI string `json:"sni,omitempty"`
	// Passthrough: TLS tunneled without decryption (the passthrough list),
	// so there are byte counts but no messages.
	Passthrough bool `json:"passthrough,omitempty"`
}

// MessageLimit caps what an exchange keeps of its messages: at most Count
// messages (0: DefaultMaxMessages), and at most Bytes of Data over all of
// them (0: no byte cap). Past the byte cap messages are still listed (size
// and time) with no data, until the count cap; past that they are only
// counted. Either way MessagesTruncated is set.
type MessageLimit struct {
	Bytes int64
	Count int
}

// DefaultMaxMessages is MessageLimit.Count when it is 0.
const DefaultMaxMessages = 10000

// HoldInfo describes a breakpoint hold: the current one on Exchange.Hold,
// and (with its outcome) every finished one in Exchange.Holds.
type HoldInfo struct {
	ID        uint64    `json:"id"`         // hold id, as in /api/held/{id}
	Phase     string    `json:"phase"`      // "request" | "response"
	RuleID    uint64    `json:"rule_id"`    // the breakpoint rule that matched
	HeldAt    time.Time `json:"held_at"`    //
	ExpiresAt time.Time `json:"expires_at"` // auto-release time
}

// HoldRecord is a finished hold.
type HoldRecord struct {
	HoldInfo
	ReleasedAt time.Time `json:"released_at"`
	Outcome    string    `json:"outcome"` // released | edited | timeout | aborted | client_gone
}

// RewriteHit records a rewrite rule that changed an exchange: the rule's id
// and name, and the action types that took effect, in the order they first
// did (see docs/rewrites.md).
type RewriteHit struct {
	RuleID  string   `json:"rule_id"`
	Name    string   `json:"name,omitempty"`
	Actions []string `json:"actions"`
}

// EventKind says what happened to the Exchange carried by an Event.
type EventKind string

const (
	EventStarted  EventKind = "started"  // the request was captured and forwarded
	EventUpdated  EventKind = "updated"  // response headers arrived or more body was captured
	EventFinished EventKind = "finished" // final state; same moment Subscribe delivers
)

// Event is one change to an exchange, delivered by SubscribeEvents. Exchange
// is a snapshot: later changes never show up in it.
type Event struct {
	Kind     EventKind
	Exchange *Exchange
}

// DefaultUpdateInterval is how often, at most, a streaming exchange emits an
// EventUpdated.
const DefaultUpdateInterval = 250 * time.Millisecond

// maxTimingMarks bounds RespTiming per exchange.
const maxTimingMarks = 4096

// Header is a flat [name, value] pair list preserving order and duplicates.
type Header [][2]string

// Exchange is a single request/response round trip captured by the proxy.
// Body fields are truncated to the store's byte cap; Truncated flags say so.
type Exchange struct {
	ID            uint64     `json:"id"`
	Kind          string     `json:"kind"` // KindHTTP | KindWS | KindTCP | KindUDP; empty (old captures) means http
	StartedAt     time.Time  `json:"started_at"`
	DurationMS    int64      `json:"duration_ms"`
	Scheme        string     `json:"scheme"`
	Method        string     `json:"method"`
	Host          string     `json:"host"`
	Path          string     `json:"path"`
	ReqHeaders    Header     `json:"req_headers"`
	ReqBody       []byte     `json:"req_body,omitempty"`
	ReqTruncated  bool       `json:"req_truncated,omitempty"`
	Status        int        `json:"status"`
	RespHeaders   Header     `json:"resp_headers,omitempty"`
	RespBody      []byte     `json:"resp_body,omitempty"`
	RespTruncated bool       `json:"resp_truncated,omitempty"`
	Error         string     `json:"error,omitempty"`
	ReplayOf      uint64     `json:"replay_of,omitempty"`   // ID of the exchange this one replays; 0 = not a replay
	Imported      bool       `json:"imported,omitempty"`    // added by Insert (HAR import), not captured by this proxy
	State         string     `json:"state"`                 // StatePending | StateReceiving | StateDone | StateHeld
	RespTiming    [][2]int64 `json:"resp_timing,omitempty"` // stream bodies only: [captured bytes so far, ms since started_at] per upstream read

	// BodiesOmitted marks a snapshot taken without bodies (Query.NoBodies,
	// ?bodies=0): ReqBody, RespBody and RespTiming are left out, and
	// ReqSize / RespSize give the captured body lengths instead. Never set on
	// a stored exchange.
	BodiesOmitted bool `json:"bodies_omitted,omitempty"`
	ReqSize       int  `json:"req_size,omitempty"`
	RespSize      int  `json:"resp_size,omitempty"`

	Hold  *HoldInfo    `json:"hold,omitempty"`  // set while State is StateHeld
	Holds []HoldRecord `json:"holds,omitempty"` // finished breakpoint holds, oldest first
	// Rewrites lists the rewrite rules that changed this exchange.
	Rewrites []RewriteHit `json:"rewrites,omitempty"`
	// Messages are the frames, chunks or datagrams of a stream exchange
	// (ws, tcp, udp), oldest first, cut by its MessageLimit (then
	// MessagesTruncated is set). Like bodies, they are left out of a
	// snapshot taken without bodies.
	Messages          []Message `json:"messages,omitempty"`
	MessagesTruncated bool      `json:"messages_truncated,omitempty"`
	// Stream counts a stream exchange's traffic; zero (and omitted) for http.
	Stream StreamInfo `json:"stream,omitzero"`

	// Rev counts changes to the exchange. Of two snapshots of one exchange,
	// the one with the higher Rev is newer.
	Rev uint64 `json:"rev"`

	startedMono time.Time
	published   bool        // handed to the keeper (it may have dropped it since) and visible to readers
	timed       bool        // response is a stream type; record RespTiming
	dirty       bool        // changed since the last EventUpdated
	lastEmit    time.Time   // when the last EventUpdated went out
	timer       *time.Timer // pending trailing EventUpdated
	msgBytes    int64       // len(Data) summed over Messages
}

// Store is where captures live. The recording methods (Begin … Finish) are
// the proxy's hot path: no implementation may block them on I/O, and fan-out
// to subscribers never blocks (a slow subscriber drops events). The reading
// methods serve the API.
type Store interface {
	// Recording, in lifecycle order (see the methods on core).
	Begin(scheme string, r *http.Request) *Exchange
	SetReqBody(ex *Exchange, body []byte, cap int64)
	SetResponseHead(ex *Exchange, status int, h http.Header)
	UpdateRespBody(ex *Exchange, body []byte, cap int64)
	SetResponse(ex *Exchange, resp *http.Response, body []byte, cap int64)
	SetHeld(ex *Exchange, info HoldInfo, resp *http.Response)
	EndHold(ex *Exchange, outcome string)
	SetRequest(ex *Exchange, scheme string, r *http.Request, body []byte, bodySet bool, cap int64)
	SetRewrites(ex *Exchange, hits []RewriteHit)
	SetError(ex *Exchange, err error)
	Finish(ex *Exchange)

	// Streams (ws, tcp, udp): BeginStream starts and publishes a stream
	// exchange of its own (tcp, udp), OpenStream turns an exchange into an
	// open stream of kind (a WebSocket after its 101, a TCP stream once
	// connected) and AddStreamData records its traffic. Finish ends it.
	BeginStream(kind, scheme, host string, info StreamInfo) *Exchange
	OpenStream(ex *Exchange, kind string)
	AddStreamData(ex *Exchange, from string, wire int, msgs []Message, lim MessageLimit)

	// Insert adds a finished exchange from elsewhere (a HAR import): it
	// gets a fresh id, is published to subscribers and kept like a captured
	// one. It returns the stored snapshot.
	Insert(ex *Exchange) *Exchange

	// List returns up to limit newest exchanges (limit <= 0: all), newest
	// first. It is Search with an empty filter.
	List(limit int) []*Exchange
	// Search returns the exchanges matching q, newest first by id, in
	// flight or finished. The error is a bad filter or a storage failure.
	Search(q Query) (Page, error)
	// Get returns one exchange; false if it was never captured, evicted, or
	// removed by Clear or retention.
	Get(id uint64) (*Exchange, bool)
	// Clear removes every exchange. In-flight ones keep running but are not
	// recorded when they finish.
	Clear() error

	Subscribe() (<-chan *Exchange, func())
	SubscribeEvents() (<-chan Event, func())

	// Close stops background work and saves what is pending. Recording
	// after Close is harmless but no longer kept.
	Close() error
}

// keeper is what a Store adds to core: where published exchanges go. Both
// methods run under core.mu, so they must not block on I/O.
type keeper interface {
	// publishedLocked: ex became visible (started, or finished without
	// ever starting). Called once per exchange.
	publishedLocked(ex *Exchange)
	// finishedLocked: ex is done. Called once, after publishedLocked.
	finishedLocked(ex *Exchange)
}

// core is the recording half every Store shares: the Exchange lifecycle,
// snapshots and the started / updated / finished fan-out. mu also guards the
// keeper's own in-memory state.
type core struct {
	keep keeper
	log  *slog.Logger

	mu          sync.RWMutex
	subscribers map[int]chan *Exchange
	eventSubs   map[int]chan Event
	subSeq      int

	// UpdateInterval throttles EventUpdated per exchange; set it before use.
	UpdateInterval time.Duration

	nextID atomic.Uint64
}

func (s *core) init(keep keeper, log *slog.Logger) {
	if log == nil {
		log = slog.Default()
	}
	s.keep = keep
	s.log = log
	s.subscribers = map[int]chan *Exchange{}
	s.eventSubs = map[int]chan Event{}
	s.UpdateInterval = DefaultUpdateInterval
}

// Begin creates a new Exchange seeded from the incoming request. Body is not
// read here; the proxy fills ReqBody via SetReqBody before Finish.
func (s *core) Begin(scheme string, r *http.Request) *Exchange {
	ex := &Exchange{
		ID:          s.nextID.Add(1),
		Kind:        KindHTTP,
		StartedAt:   time.Now().UTC(),
		startedMono: time.Now(),
		Scheme:      scheme,
		Method:      r.Method,
		Host:        r.Host,
		Path:        r.URL.RequestURI(),
		ReqHeaders:  flattenHeader(r.Header),
		State:       StatePending,
	}
	return ex
}

// SetReqBody records the request body, honoring cap. The request half is
// then complete, so the exchange is published as started: it enters the ring
// and subscribers get an EventStarted.
func (s *core) SetReqBody(ex *Exchange, body []byte, cap int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ex.Rev++
	ex.ReqBody, ex.ReqTruncated = truncate(body, cap)
	if !ex.published {
		s.publishLocked(ex)
		s.emitLocked(EventStarted, ex)
	}
}

// SetResponseHead records the status and headers as soon as they arrive,
// before the body streams, and emits an EventUpdated right away.
func (s *core) SetResponseHead(ex *Exchange, status int, h http.Header) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ex.Rev++
	ex.Status = status
	ex.RespHeaders = flattenHeader(h)
	ex.State = StateReceiving
	ex.timed = isStreamType(h.Get("Content-Type"))
	if ex.published {
		s.emitLocked(EventUpdated, ex)
		ex.lastEmit = time.Now()
		ex.dirty = false
	}
}

// UpdateRespBody records the response body captured so far (honoring cap)
// while it streams. Subscribers get at most one EventUpdated per
// UpdateInterval, and a trailing one so the last bytes before a pause show up.
func (s *core) UpdateRespBody(ex *Exchange, body []byte, cap int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ex.State == StateDone {
		return
	}
	ex.Rev++
	ex.RespBody, ex.RespTruncated = truncate(body, cap)
	if ex.timed {
		mark := [2]int64{int64(len(ex.RespBody)), time.Since(ex.startedMono).Milliseconds()}
		if n := len(ex.RespTiming); n > 0 && ex.RespTiming[n-1][1] == mark[1] {
			// Copy on write: published snapshots share the backing array
			// and are encoded outside the lock.
			ex.RespTiming = append(slices.Clip(ex.RespTiming[:n-1]), mark)
		} else if n < maxTimingMarks {
			ex.RespTiming = append(ex.RespTiming, mark)
		}
	}
	s.touchLocked(ex)
}

// touchLocked emits a throttled EventUpdated for a change to ex: at most
// one per UpdateInterval, plus a trailing one so the last change before a
// pause shows up.
func (s *core) touchLocked(ex *Exchange) {
	if !ex.published {
		return
	}
	ex.dirty = true
	wait := s.UpdateInterval - time.Since(ex.lastEmit)
	if wait <= 0 {
		s.emitLocked(EventUpdated, ex)
		ex.lastEmit = time.Now()
		ex.dirty = false
		return
	}
	if ex.timer == nil {
		ex.timer = time.AfterFunc(wait, func() { s.flushUpdate(ex) })
	}
}

// flushUpdate is the trailing edge of the touchLocked throttle.
func (s *core) flushUpdate(ex *Exchange) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ex.timer = nil
	if ex.State == StateDone || !ex.dirty {
		return
	}
	s.emitLocked(EventUpdated, ex)
	ex.lastEmit = time.Now()
	ex.dirty = false
}

// SetResponse records response fields, honoring cap on the body.
func (s *core) SetResponse(ex *Exchange, resp *http.Response, body []byte, cap int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ex.Rev++
	ex.Status = resp.StatusCode
	ex.RespHeaders = flattenHeader(resp.Header)
	ex.RespBody, ex.RespTruncated = truncate(body, cap)
}

// SetHeld marks ex as paused by a breakpoint and emits an EventUpdated. For
// a response-phase hold, resp carries the upstream status and headers, which
// are recorded as they arrived.
func (s *core) SetHeld(ex *Exchange, info HoldInfo, resp *http.Response) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ex.Rev++
	if resp != nil {
		ex.Status = resp.StatusCode
		ex.RespHeaders = flattenHeader(resp.Header)
	}
	ex.State = StateHeld
	ex.Hold = &info
	if ex.published {
		s.emitLocked(EventUpdated, ex)
	}
}

// EndHold records how the current hold ended and moves ex back into its
// lifecycle: pending after a request-phase hold, receiving after a
// response-phase one. It emits an EventUpdated.
func (s *core) EndHold(ex *Exchange, outcome string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ex.Hold == nil {
		return
	}
	ex.Rev++
	// Copy-on-append: snapshots share the old slice.
	holds := make([]HoldRecord, len(ex.Holds), len(ex.Holds)+1)
	copy(holds, ex.Holds)
	ex.Holds = append(holds, HoldRecord{HoldInfo: *ex.Hold, ReleasedAt: time.Now().UTC(), Outcome: outcome})
	if ex.Hold.Phase == "response" {
		ex.State = StateReceiving
	} else {
		ex.State = StatePending
	}
	ex.Hold = nil
	if ex.published {
		s.emitLocked(EventUpdated, ex)
	}
}

// SetRequest replaces the recorded request with an edited one (released
// from a breakpoint with edits), so the capture shows what was forwarded.
// body replaces ReqBody only when bodySet is true.
func (s *core) SetRequest(ex *Exchange, scheme string, r *http.Request, body []byte, bodySet bool, cap int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ex.Rev++
	ex.Scheme = scheme
	ex.Method = r.Method
	ex.Host = r.Host
	ex.Path = r.URL.RequestURI()
	ex.ReqHeaders = flattenHeader(r.Header)
	if bodySet {
		ex.ReqBody, ex.ReqTruncated = truncate(body, cap)
	}
}

// SetRewrites replaces the record of rewrite rules that touched ex (the
// proxy passes the whole list each time it grows) and emits an
// EventUpdated.
func (s *core) SetRewrites(ex *Exchange, hits []RewriteHit) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ex.Rev++
	ex.Rewrites = hits // a fresh slice each call: snapshots keep the old one
	if ex.published {
		s.emitLocked(EventUpdated, ex)
	}
}

// SetError stores a transport-level error message on the exchange.
func (s *core) SetError(ex *Exchange, err error) {
	if err != nil {
		s.mu.Lock()
		ex.Rev++
		ex.Error = err.Error()
		s.mu.Unlock()
	}
}

// BeginStream creates a stream exchange (tcp, udp) for traffic to host
// ("host:port") and publishes it as started: there is no request to wait
// for. It is pending until OpenStream (connected).
func (s *core) BeginStream(kind, scheme, host string, info StreamInfo) *Exchange {
	ex := &Exchange{
		ID:          s.nextID.Add(1),
		Kind:        kind,
		StartedAt:   time.Now().UTC(),
		startedMono: time.Now(),
		Scheme:      scheme,
		Host:        host,
		State:       StatePending,
		Stream:      info,
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ex.Rev++
	s.publishLocked(ex)
	s.emitLocked(EventStarted, ex)
	return ex
}

// OpenStream marks ex as an open stream of kind: state receiving, from now
// on until Finish its traffic arrives through AddStreamData. It emits an
// EventUpdated right away.
func (s *core) OpenStream(ex *Exchange, kind string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ex.State == StateDone {
		return
	}
	ex.Rev++
	ex.Kind = kind
	ex.State = StateReceiving
	if ex.published {
		s.emitLocked(EventUpdated, ex)
		ex.lastEmit = time.Now()
		ex.dirty = false
	}
}

// AddStreamData records traffic of a stream exchange sent by from: wire
// raw bytes (counted in Stream), and msgs, the messages those bytes
// completed (often one, none while a WebSocket frame is still arriving,
// several for a read holding more than one frame). Each message's Data is
// copied, up to lim; the caller may reuse its buffers. Messages are stamped
// with the time they are recorded. Updates are throttled like body updates.
func (s *core) AddStreamData(ex *Exchange, from string, wire int, msgs []Message, lim MessageLimit) {
	if wire == 0 && len(msgs) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ex.State == StateDone {
		return
	}
	ex.Rev++
	client := from == FromClient
	if client {
		ex.Stream.ClientBytes += int64(wire)
		ex.Stream.ClientMessages += len(msgs)
	} else {
		ex.Stream.ServerBytes += int64(wire)
		ex.Stream.ServerMessages += len(msgs)
	}
	count := lim.Count
	if count <= 0 {
		count = DefaultMaxMessages
	}
	now := time.Since(ex.startedMono).Microseconds()
	for _, m := range msgs {
		if len(ex.Messages) >= count {
			ex.MessagesTruncated = true
			break
		}
		m.From, m.TUS = from, now
		data := m.Data
		if lim.Bytes > 0 {
			room := max(lim.Bytes-ex.msgBytes, 0)
			if int64(len(data)) > room {
				data = data[:room]
				m.Truncated = true
			}
		}
		if len(data) < m.Size {
			m.Truncated = true
		}
		if m.Truncated {
			ex.MessagesTruncated = true
		}
		m.Data = nil
		if len(data) > 0 {
			m.Data = append([]byte(nil), data...)
		}
		ex.msgBytes += int64(len(m.Data))
		// Appending past the length is safe: snapshots only read up to theirs.
		ex.Messages = append(ex.Messages, m)
	}
	s.touchLocked(ex)
}

// Finish finalizes the exchange, publishes it if it was never started (e.g.
// the request body could not be read), hands it to the keeper and fans out
// to subscribers.
func (s *core) Finish(ex *Exchange) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ex.timer != nil {
		ex.timer.Stop()
		ex.timer = nil
	}
	ex.Rev++
	ex.DurationMS = time.Since(ex.startedMono).Milliseconds()
	ex.State = StateDone
	ex.Hold = nil
	if !ex.published {
		s.publishLocked(ex)
	}
	s.keep.finishedLocked(ex)
	s.emitLocked(EventFinished, ex)
}

// Insert records ex as a finished exchange: a fresh id, state done, no
// hold, Imported set. It goes through the same keeper as a captured one, so
// SQLiteStore persists it through its write queue, and subscribers get an
// EventFinished. The caller hands ex over and must not touch it afterwards.
func (s *core) Insert(ex *Exchange) *Exchange {
	s.mu.Lock()
	defer s.mu.Unlock()
	ex.ID = s.nextID.Add(1)
	if ex.Kind == "" {
		ex.Kind = KindHTTP
	}
	ex.State = StateDone
	ex.Hold = nil
	ex.Imported = true
	ex.Rev = 1
	ex.startedMono = time.Now()
	ex.timer = nil
	s.publishLocked(ex)
	s.keep.finishedLocked(ex)
	s.emitLocked(EventFinished, ex)
	return snapshot(ex)
}

// publishLocked makes ex visible to readers.
func (s *core) publishLocked(ex *Exchange) {
	ex.published = true
	s.keep.publishedLocked(ex)
}

// emitLocked fans a snapshot of ex out to subscribers. Sends never block: a
// slow subscriber drops events rather than stalling the proxy path. Sending
// under the lock keeps one exchange's events in order.
func (s *core) emitLocked(kind EventKind, ex *Exchange) {
	if len(s.eventSubs) == 0 && (kind != EventFinished || len(s.subscribers) == 0) {
		return
	}
	snap := snapshot(ex)
	for _, ch := range s.eventSubs {
		select {
		case ch <- Event{Kind: kind, Exchange: snap}:
		default:
		}
	}
	if kind == EventFinished {
		for _, ch := range s.subscribers {
			select {
			case ch <- snap:
			default:
			}
		}
	}
}

// snapshot copies ex for readers outside the lock. Body slices are shared:
// the proxy only ever appends past their length or replaces them.
func snapshot(ex *Exchange) *Exchange {
	c := *ex
	c.timer = nil
	if c.State != StateDone {
		c.DurationMS = time.Since(c.startedMono).Milliseconds()
	}
	return &c
}

// Subscribe returns a channel receiving every Finish'd Exchange plus a cancel fn.
// Buffer is small on purpose: the proxy must not block on slow consumers.
func (s *core) Subscribe() (<-chan *Exchange, func()) {
	ch := make(chan *Exchange, 64)
	s.mu.Lock()
	s.subSeq++
	id := s.subSeq
	s.subscribers[id] = ch
	s.mu.Unlock()

	cancel := func() {
		s.mu.Lock()
		if _, ok := s.subscribers[id]; ok {
			delete(s.subscribers, id)
			close(ch)
		}
		s.mu.Unlock()
	}
	return ch, cancel
}

// SubscribeEvents is Subscribe for the whole life of an exchange: started,
// throttled updates while it streams, and finished. Same non-blocking rules.
func (s *core) SubscribeEvents() (<-chan Event, func()) {
	ch := make(chan Event, 256)
	s.mu.Lock()
	s.subSeq++
	id := s.subSeq
	s.eventSubs[id] = ch
	s.mu.Unlock()

	cancel := func() {
		s.mu.Lock()
		if _, ok := s.eventSubs[id]; ok {
			delete(s.eventSubs, id)
			close(ch)
		}
		s.mu.Unlock()
	}
	return ch, cancel
}

// isStreamType reports whether a Content-Type is an event stream whose
// arrival times are worth keeping (SSE, NDJSON / JSON Lines).
func isStreamType(ct string) bool {
	mt, _, err := mime.ParseMediaType(ct)
	if err != nil {
		return false
	}
	switch mt {
	case "text/event-stream", "application/x-ndjson", "application/ndjson",
		"application/jsonl", "application/x-jsonlines", "application/json-seq",
		"application/stream+json":
		return true
	}
	return false
}

func flattenHeader(h http.Header) Header {
	out := make(Header, 0, len(h))
	for k, vs := range h {
		for _, v := range vs {
			out = append(out, [2]string{k, v})
		}
	}
	return out
}

func truncate(b []byte, cap int64) ([]byte, bool) {
	if cap <= 0 || int64(len(b)) <= cap {
		return b, false
	}
	return b[:cap], true
}
