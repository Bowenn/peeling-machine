package mcp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/bowen/peeling-machine/internal/capture"
)

// Options configures the MCP server.
type Options struct {
	Client *Client
	// Redactor masks sensitive headers; nil shows them (--mcp-show-secrets).
	Redactor *Redactor
	Version  string
	// Logger gets diagnostics. It must not write to stdout, which carries
	// the protocol. Nil discards.
	Logger *slog.Logger
	// Now is the clock for last_seconds; nil is time.Now.
	Now func() time.Time
	// AllowWrite registers the tools that send requests and change
	// breakpoints, held exchanges and rewrite rules (--mcp-allow-write).
	// Without it they are not listed at all.
	AllowWrite bool
}

type handlers struct {
	c        *Client
	search   Searcher
	redactor *Redactor
	now      func() time.Time
	// sendMu keeps put_rewrite_rules (writer) from landing between a
	// replay's rewrite check and its send (readers): see redirectingRules.
	sendMu sync.RWMutex
}

const instructions = `Peeling Machine is a local HTTP/HTTPS debugging proxy. These tools read the traffic it has captured (decrypted: the most recent exchanges in memory, or a longer history kept in SQLite when the instance runs with --store=sqlite), and the breakpoints, held exchanges and rewrite rules that shape it.

Typical flow: get_stats for an overview, list_exchanges with filters to find candidates, get_exchange for headers and the decoded body of one exchange. To catch a request the user is about to trigger, note the newest id from list_exchanges and call wait_for_exchange with after_id.`

// NewServer builds the MCP server: the read tools, plus the write tools
// when o.AllowWrite is set (actions.go).
func NewServer(o Options) *mcp.Server {
	now := o.Now
	if now == nil {
		now = time.Now
	}
	// The SDK logs every session start and end at Info; only pass its
	// warnings and errors on.
	sdkLogger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if o.Logger != nil {
		sdkLogger = slog.New(minLevel{o.Logger.Handler(), slog.LevelWarn})
	}
	version := o.Version
	if version == "" {
		version = "dev"
	}
	h := &handlers{
		c:        o.Client,
		search:   serverSearch{c: o.Client, now: now, fallback: clientSearch{c: o.Client, now: now}},
		redactor: o.Redactor,
		now:      now,
	}

	instr := instructions
	if o.AllowWrite {
		instr += writeInstructions
	} else {
		instr += "\n\nThis server is read-only: sending requests and changing breakpoints, held exchanges or rewrite rules needs the user to restart it with --mcp-allow-write."
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "peeling-machine", Title: "Peeling Machine", Version: version},
		&mcp.ServerOptions{Instructions: instr, Logger: sdkLogger})

	readOnly := func(title string) *mcp.ToolAnnotations {
		f := false
		return &mcp.ToolAnnotations{Title: title, ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &f}
	}

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_exchanges",
		Annotations: readOnly("List captured exchanges"),
		Description: `Search the HTTP(S) exchanges Peeling Machine has captured, newest first. All filters are optional and combine with AND. Each result is a summary (id, time, method, full URL, status, state, duration, response content type, captured body sizes, error); call get_exchange with an id for headers and bodies. 'total' counts every match; page with before_id set to the smallest id you got. The search runs on the instance: its in-memory buffer (the most recent exchanges, 1000 by default) or, with --store=sqlite, its whole saved history.`,
		InputSchema: mustSchema[ListInput](func(s *jsonschema.Schema) {
			limits(s, "limit", 1, maxListLimit)
		}),
	}, h.list)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_exchange",
		Annotations: readOnly("Get one exchange"),
		Description: fmt.Sprintf(`Show one captured exchange by id: request line, status, timing, error, request and response headers (sorted by name) and bodies. Bodies are shown with Content-Encoding (gzip, br, zstd, deflate) undone; UTF-8 bodies as text with JSON pretty-printed; binary bodies as a short hex dump. Each body is cut to max_body_bytes (default %d) with a note saying how much was left out. A note also says when Peeling Machine's own capture was cut (--body-cap, 1 MiB by default), meaning the real body was longer. A WebSocket, TCP or UDP exchange lists its messages instead of bodies; a TCP stream that one of the instance's protocol decoders (--protocols) matches is shown as decoded frames with their fields, and frames that failed to decode show the error and their raw bytes. Sensitive headers (%s) are redacted unless the server runs with --mcp-show-secrets.`,
			DefaultMaxBodyBytes, "Authorization, Proxy-Authorization, Cookie, Set-Cookie, X-Api-Key, X-Auth-Token and any configured extras"),
		InputSchema: mustSchema[GetInput](func(s *jsonschema.Schema) {
			limits(s, "id", 1, 0)
			limits(s, "max_body_bytes", 1, MaxMaxBodyBytes)
			s.Properties["body"].Enum = []any{"both", "request", "response", "none"}
		}),
	}, h.get)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_stats",
		Annotations: readOnly("Traffic statistics"),
		Description: `Summarize the captured exchanges (the newest 20000 at most; 'matched' says when more matched): totals, in-flight, held (paused at a breakpoint) and errored counts, counts by status class (1xx–5xx, plus no_response) and by method, average and maximum duration of finished exchanges, the time span covered, and the busiest hosts with their error, 4xx and 5xx counts. Accepts the same optional filters as list_exchanges, to get stats for a subset (e.g. one host).`,
		InputSchema: mustSchema[StatsInput](func(s *jsonschema.Schema) {
			limits(s, "top_hosts", 1, 200)
		}),
	}, h.stats)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "wait_for_exchange",
		Annotations: readOnly("Wait for a matching exchange"),
		Description: `Block until an exchange matching the filters is captured, then return its summary (call get_exchange for details). Use it to catch a request the user is about to trigger. event 'finished' (default) waits until the response is complete; 'started' returns as soon as the exchange matches while still in flight (useful for long streams; status and content_type filters can only match once response headers arrived). With after_id set, an exchange with a higher id that is already captured is returned at once, so nothing is missed between a list_exchanges call and this one; without it only exchanges seen after this call count. Returns matched=false when timeout_seconds (default 30, max 300) passes.`,
		InputSchema: mustSchema[WaitInput](func(s *jsonschema.Schema) {
			limits(s, "timeout_seconds", 1, maxWaitSeconds)
			s.Properties["event"].Enum = []any{"finished", "started"}
		}),
	}, h.wait)

	registerActionTools(s, h, o.AllowWrite)
	return s
}

// Run serves MCP on stdin/stdout until the client disconnects or ctx ends.
func Run(ctx context.Context, o Options) error {
	if o.Logger != nil {
		pctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		if err := o.Client.Ping(pctx); err != nil {
			// Keep serving: the client may start the proxy later, and each
			// tool call reports the problem to the agent.
			o.Logger.Warn("Peeling Machine API not usable yet; tools will report errors until it is", "err", err)
		} else {
			o.Logger.Info("connected to Peeling Machine", "api", o.Client.BaseURL.String())
		}
		cancel()
	}
	return NewServer(o).Run(ctx, &mcp.StdioTransport{})
}

func mustSchema[T any](edit func(*jsonschema.Schema)) *jsonschema.Schema {
	s, err := jsonschema.For[T](nil)
	if err != nil {
		panic(err)
	}
	// Filter.Status is a StatusList: a string, or a number as before lists.
	if p := s.Properties["status"]; p != nil {
		p.Type, p.Types = "", []string{"string", "integer"}
	}
	if edit != nil {
		edit(s)
	}
	return s
}

func limits(s *jsonschema.Schema, prop string, lo, hi float64) {
	p := s.Properties[prop]
	if p == nil {
		panic("no schema property " + prop)
	}
	p.Minimum = &lo
	if hi > 0 {
		p.Maximum = &hi
	}
}

// --- list_exchanges ---

const (
	defaultListLimit = 50
	maxListLimit     = 1000
)

type ListInput struct {
	Filter
	BeforeID uint64 `json:"before_id,omitempty" jsonschema:"only exchanges with an id below this (paging: pass the smallest id of the previous page)"`
	Limit    int    `json:"limit,omitempty" jsonschema:"maximum number of summaries to return (default 50, max 1000)"`
}

type ListOutput struct {
	Total     int       `json:"total" jsonschema:"number of exchanges matching the filters, before limit"`
	Returned  int       `json:"returned"`
	Exchanges []Summary `json:"exchanges" jsonschema:"newest first"`
}

func (h *handlers) list(ctx context.Context, _ *mcp.CallToolRequest, in ListInput) (*mcp.CallToolResult, ListOutput, error) {
	limit := in.Limit
	if limit <= 0 {
		limit = defaultListLimit
	}
	limit = min(limit, maxListLimit)
	exs, total, err := h.search.Search(ctx, SearchRequest{Filter: in.Filter, BeforeID: in.BeforeID, Limit: limit, NoBodies: true})
	if err != nil {
		return nil, ListOutput{}, err
	}
	out := ListOutput{Total: total, Returned: len(exs), Exchanges: make([]Summary, 0, len(exs))}
	for i := range exs {
		out.Exchanges = append(out.Exchanges, summarize(&exs[i]))
	}
	return nil, out, nil
}

// --- get_exchange ---

type GetInput struct {
	ID           uint64 `json:"id" jsonschema:"exchange id, from list_exchanges"`
	Body         string `json:"body,omitempty" jsonschema:"which bodies to include: both (default), request, response or none (headers only). For ws / tcp / udp exchanges it picks the messages: request = client to server, response = server to client"`
	MaxBodyBytes int    `json:"max_body_bytes,omitempty" jsonschema:"cap on each shown body, in bytes of rendered text (default 16384, max 1048576)"`
}

func (h *handlers) get(ctx context.Context, _ *mcp.CallToolRequest, in GetInput) (*mcp.CallToolResult, any, error) {
	if in.ID == 0 {
		return nil, nil, errors.New("id is required")
	}
	part := in.Body
	if part == "" {
		part = "both"
	}
	maxBody := in.MaxBodyBytes
	if maxBody <= 0 {
		maxBody = DefaultMaxBodyBytes
	}
	maxBody = min(maxBody, MaxMaxBodyBytes)
	d, err := h.c.Get(ctx, in.ID)
	if errors.Is(err, ErrNotFound) {
		return nil, nil, fmt.Errorf("exchange %d: %w", in.ID, err)
	}
	if err != nil {
		return nil, nil, err
	}
	text := renderDetail(d, renderOptions{part: part, maxBody: maxBody, redactor: h.redactor})
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
}

// --- get_stats ---

type StatsInput struct {
	Filter
	TopHosts int `json:"top_hosts,omitempty" jsonschema:"how many of the busiest hosts to list (default 20, max 200)"`
}

type HostStats struct {
	Host      string `json:"host"`
	Count     int    `json:"count"`
	Errors    int    `json:"errors" jsonschema:"upstream failures (no response)"`
	Status4xx int    `json:"status_4xx"`
	Status5xx int    `json:"status_5xx"`
}

// maxStatsExchanges bounds get_stats over a large SQLite history: the
// newest ones are counted.
const maxStatsExchanges = 20000

type Stats struct {
	Total         int            `json:"total" jsonschema:"exchanges counted (after filters)"`
	Matched       int            `json:"matched,omitempty" jsonschema:"set when more exchanges matched than were counted (only the newest 20000 are): the number that matched"`
	InFlight      int            `json:"in_flight" jsonschema:"not finished yet (pending, receiving or held)"`
	Held          int            `json:"held" jsonschema:"paused at a breakpoint right now (also counted in in_flight)"`
	Errors        int            `json:"errors" jsonschema:"upstream failures (non-empty error)"`
	Replays       int            `json:"replays" jsonschema:"exchanges created by replay"`
	ByStatusClass map[string]int `json:"by_status_class" jsonschema:"keys 1xx..5xx, and no_response for exchanges without a status"`
	ByMethod      map[string]int `json:"by_method"`
	ByKind        map[string]int `json:"by_kind" jsonschema:"http, ws, tcp, udp"`
	AvgDurationMS int64          `json:"avg_duration_ms" jsonschema:"over finished exchanges"`
	MaxDurationMS int64          `json:"max_duration_ms" jsonschema:"over finished exchanges"`
	SlowestID     uint64         `json:"slowest_id,omitempty" jsonschema:"id of the finished exchange with max_duration_ms"`
	Oldest        *time.Time     `json:"oldest,omitempty" jsonschema:"start time of the oldest exchange counted"`
	Newest        *time.Time     `json:"newest,omitempty" jsonschema:"start time of the newest exchange counted"`
	Hosts         []HostStats    `json:"hosts" jsonschema:"busiest hosts first"`
	OtherHosts    int            `json:"other_hosts,omitempty" jsonschema:"number of further hosts not listed"`
}

func (h *handlers) stats(ctx context.Context, _ *mcp.CallToolRequest, in StatsInput) (*mcp.CallToolResult, Stats, error) {
	exs, matched, err := h.search.Search(ctx, SearchRequest{Filter: in.Filter, Limit: maxStatsExchanges, NoBodies: true})
	if err != nil {
		return nil, Stats{}, err
	}
	top := in.TopHosts
	if top <= 0 {
		top = 20
	}
	st := computeStats(exs, min(top, 200))
	if matched > st.Total {
		st.Matched = matched
	}
	return nil, st, nil
}

func computeStats(exs []Exchange, topHosts int) Stats {
	st := Stats{ByStatusClass: map[string]int{}, ByMethod: map[string]int{}, ByKind: map[string]int{}, Hosts: []HostStats{}}
	hosts := map[string]*HostStats{}
	var durSum int64
	var done int
	for i := range exs {
		ex := &exs[i]
		st.Total++
		if ex.State != capture.StateDone {
			st.InFlight++
			if ex.State == capture.StateHeld {
				st.Held++
			}
		} else {
			done++
			durSum += ex.DurationMS
			if ex.DurationMS > st.MaxDurationMS || st.SlowestID == 0 {
				st.MaxDurationMS, st.SlowestID = ex.DurationMS, ex.ID
			}
		}
		if ex.Error != "" {
			st.Errors++
		}
		if ex.ReplayOf != 0 {
			st.Replays++
		}
		class := "no_response"
		if ex.Status >= 100 && ex.Status < 600 {
			class = fmt.Sprintf("%dxx", ex.Status/100)
		}
		st.ByStatusClass[class]++
		st.ByKind[capture.KindOf(ex)]++
		if ex.Method != "" {
			st.ByMethod[ex.Method]++
		}
		t := ex.StartedAt
		if st.Oldest == nil || t.Before(*st.Oldest) {
			st.Oldest = &t
		}
		if st.Newest == nil || t.After(*st.Newest) {
			t2 := t
			st.Newest = &t2
		}
		hs := hosts[ex.Host]
		if hs == nil {
			hs = &HostStats{Host: ex.Host}
			hosts[ex.Host] = hs
		}
		hs.Count++
		if ex.Error != "" {
			hs.Errors++
		}
		switch ex.Status / 100 {
		case 4:
			hs.Status4xx++
		case 5:
			hs.Status5xx++
		}
	}
	if done > 0 {
		st.AvgDurationMS = durSum / int64(done)
	}
	for _, hs := range hosts {
		st.Hosts = append(st.Hosts, *hs)
	}
	sort.Slice(st.Hosts, func(i, j int) bool {
		if st.Hosts[i].Count != st.Hosts[j].Count {
			return st.Hosts[i].Count > st.Hosts[j].Count
		}
		return st.Hosts[i].Host < st.Hosts[j].Host
	})
	if len(st.Hosts) > topHosts {
		st.OtherHosts = len(st.Hosts) - topHosts
		st.Hosts = st.Hosts[:topHosts]
	}
	return st
}

// --- wait_for_exchange ---

const (
	defaultWaitSeconds = 30
	maxWaitSeconds     = 300
)

type WaitInput struct {
	Filter
	AfterID        uint64 `json:"after_id,omitempty" jsonschema:"only exchanges with an id above this; ones already captured are returned at once. Usually the newest id from list_exchanges"`
	Event          string `json:"event,omitempty" jsonschema:"finished (default): the response is complete; started: as soon as an in-flight exchange matches"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty" jsonschema:"how long to wait (default 30, max 300)"`
}

type WaitOutput struct {
	Matched  bool     `json:"matched"`
	Exchange *Summary `json:"exchange,omitempty"`
	Message  string   `json:"message,omitempty"`
}

func (h *handlers) wait(ctx context.Context, _ *mcp.CallToolRequest, in WaitInput) (*mcp.CallToolResult, WaitOutput, error) {
	cf, err := in.Filter.Compile(h.now())
	if err != nil {
		return nil, WaitOutput{}, err
	}
	finished := in.Event != "started"
	if in.Event != "" && in.Event != "started" && in.Event != "finished" {
		return nil, WaitOutput{}, fmt.Errorf("event must be finished or started, not %q", in.Event)
	}
	timeout := in.TimeoutSeconds
	if timeout <= 0 {
		timeout = defaultWaitSeconds
	}
	timeout = min(timeout, maxWaitSeconds)

	ok := func(ex *Exchange) bool {
		if in.AfterID > 0 && ex.ID <= in.AfterID {
			return false
		}
		if finished && ex.State != capture.StateDone {
			return false
		}
		return cf.Match(ex)
	}

	wctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	var found *Exchange
	var backfillErr error
	ready := func() bool {
		if in.AfterID == 0 {
			return true
		}
		// Summaries only: an old after_id would otherwise download every
		// match's bodies on each call.
		all, _, err := h.search.Search(wctx, SearchRequest{Filter: in.Filter, AfterID: in.AfterID, NoBodies: true})
		if err != nil {
			backfillErr = err
			return false
		}
		// Oldest first, so the first match after after_id wins.
		for i := len(all) - 1; i >= 0; i-- {
			if ok(&all[i]) {
				found = &all[i]
				return false
			}
		}
		return true
	}
	err = h.c.Stream(wctx, ready, func(ev Event) bool {
		if ok(&ev.Exchange) {
			ex := ev.Exchange
			found = &ex
			return false
		}
		return true
	})
	if found != nil {
		s := summarize(found)
		return nil, WaitOutput{Matched: true, Exchange: &s}, nil
	}
	if backfillErr != nil {
		return nil, WaitOutput{}, backfillErr
	}
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return nil, WaitOutput{Message: fmt.Sprintf("no matching exchange within %d s", timeout)}, nil
	}
	if err == nil {
		err = errors.New("event stream ended without a match")
	}
	return nil, WaitOutput{}, err
}

// minLevel drops records below level before they reach h.
type minLevel struct {
	slog.Handler
	level slog.Level
}

func (m minLevel) Enabled(ctx context.Context, l slog.Level) bool {
	return l >= m.level && m.Handler.Enabled(ctx, l)
}

func (m minLevel) WithAttrs(as []slog.Attr) slog.Handler {
	return minLevel{m.Handler.WithAttrs(as), m.level}
}

func (m minLevel) WithGroup(name string) slog.Handler {
	return minLevel{m.Handler.WithGroup(name), m.level}
}
