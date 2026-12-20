package mcp

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/bowen/peeling-machine/internal/capture"
)

// The action tools (C2). Reading breakpoints, held exchanges and rewrite
// rules is always available; everything that sends a request or changes
// how traffic flows is registered only with --mcp-allow-write. Like the
// read tools, these only call the HTTP API (docs/api.md), and every header
// they show goes through the Redactor. Edits are merged with the real
// values on this side, so an agent that only ever saw "[redacted]" can
// still resend a request with its real Authorization header.

const writeInstructions = `

Write tools are enabled (--mcp-allow-write): replay_exchange and resend_exchange send requests through the proxy; create/update/delete_breakpoint pause matching traffic; release_held, abort_held and release_held_in_order decide paused exchanges; put_rewrite_rules changes how traffic is rewritten, mocked or throttled. These act on the user's real traffic: say what you are about to change, prefer narrow breakpoint and rule matches, and remove breakpoints and rules you added once you are done. A breakpoint pauses the user's own requests until released (or its timeout). Header values shown as "[redacted]" are masks: leave such headers alone and the real value is kept; never send "[redacted]" as a value.`

// NameValue is a header in tool input and output.
type NameValue struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

func (h *handlers) nameValues(hd capture.Header) []NameValue {
	hd, _ = h.redactor.Header(hd)
	out := make([]NameValue, 0, len(hd))
	for _, kv := range hd {
		out = append(out, NameValue{kv[0], kv[1]})
	}
	return out
}

func registerActionTools(s *mcp.Server, h *handlers, allowWrite bool) {
	f := false
	readOnly := func(title string) *mcp.ToolAnnotations {
		return &mcp.ToolAnnotations{Title: title, ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &f}
	}
	write := func(title string, destructive, idempotent, openWorld bool) *mcp.ToolAnnotations {
		d, o := destructive, openWorld
		return &mcp.ToolAnnotations{Title: title, DestructiveHint: &d, IdempotentHint: idempotent, OpenWorldHint: &o}
	}

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_breakpoints",
		Annotations: readOnly("List breakpoint rules"),
		Description: `List the breakpoint rules: each pauses matching exchanges at the request phase (before anything goes upstream) or the response phase (after the response headers arrive, before the client gets anything), until released, aborted or timed out (timeout_ms, else default_timeout_ms). The first enabled matching rule wins. Paused exchanges are listed by list_held.`,
		InputSchema: mustSchema[struct{}](nil),
	}, h.listBreakpoints)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_held",
		Annotations: readOnly("List held exchanges"),
		Description: `List the exchanges paused at a breakpoint right now, oldest first: hold id (for release_held / abort_held / release_held_in_order), exchange id (for get_exchange), phase, method, URL, status (response phase), the headers as they will be forwarded (sensitive values redacted), body size, and when the hold times out and is released unchanged.`,
		InputSchema: mustSchema[struct{}](nil),
	}, h.listHeld)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_rewrite_rules",
		Annotations: readOnly("Get rewrite rules"),
		Description: `Show the rewrite rules (docs/rewrites.md) and their version: each rule matches requests (method, host glob, path glob, header name / value glob) and applies actions in order: set-header / remove-header (phase request or response), rewrite-url (url, or from/to regexp), delay (ms, per phase), bandwidth (kbps, per phase), return-status and mock-body (answer locally without contacting the origin). Every enabled matching rule applies. Sensitive header values in set-header actions and header matches are redacted.`,
		InputSchema: mustSchema[struct{}](nil),
	}, h.getRewrites)

	if !allowWrite {
		return
	}

	mcp.AddTool(s, &mcp.Tool{
		Name:        "replay_exchange",
		Annotations: write("Replay an exchange", false, false, true),
		Description: `Send a captured request again, unchanged (method, URL, headers with their real values, body), through the proxy's upstream like live traffic, and show the response. The replay is captured as a new exchange with replay_of set. When an enabled rewrite rule may send the request to another origin or Host, the redacted headers are left out (the result says which). A request whose captured body was cut at the capture cap is refused unless allow_truncated is true (then only the captured bytes are sent).`,
		InputSchema: mustSchema[ReplayInput](func(s *jsonschema.Schema) { limits(s, "id", 1, 0) }),
	}, h.replay)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "resend_exchange",
		Annotations: write("Edit and resend an exchange", false, false, true),
		Description: `Send an edited copy of a captured request and show the response: start from exchange id and change only what you give (method, absolute url, set_headers to add or replace headers, remove_headers, body as UTF-8 text or body_base64). Headers you leave alone keep their real captured values, including redacted ones, except when url, a Host in set_headers or an enabled rewrite rule sends the request to another origin or Host: then the redacted headers you did not set are left out (the result says which). The result is captured as a new exchange with replay_of set to id.`,
		InputSchema: mustSchema[ResendInput](func(s *jsonschema.Schema) { limits(s, "id", 1, 0) }),
	}, h.resend)

	phaseEnum := func(s *jsonschema.Schema) { s.Properties["phase"].Enum = []any{"request", "response"} }
	mcp.AddTool(s, &mcp.Tool{
		Name:        "create_breakpoint",
		Annotations: write("Create a breakpoint", false, false, false),
		Description: `Add a breakpoint rule. Matching exchanges pause until release_held, abort_held, release_held_in_order or the timeout (timeout_ms, else the instance default) releases them unchanged; meanwhile the user's client waits. Match as narrowly as you can (host, path, method) and delete the rule when done. host is a glob on the hostname without port ('*.example.com'); path is a glob on the path without query, where '*' also crosses '/' ('/api/*').`,
		InputSchema: mustSchema[BreakpointInput](phaseEnum),
	}, h.createBreakpoint)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "update_breakpoint",
		Annotations: write("Update a breakpoint", false, true, false),
		Description: `Change a breakpoint rule: only the fields you give change (e.g. enabled=false to pause it without deleting it). Exchanges already held stay held.`,
		InputSchema: mustSchema[UpdateBreakpointInput](func(s *jsonschema.Schema) {
			limits(s, "id", 1, 0)
			s.Properties["phase"].Enum = []any{"request", "response"}
		}),
	}, h.updateBreakpoint)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "delete_breakpoint",
		Annotations: write("Delete a breakpoint", true, true, false),
		Description: `Delete a breakpoint rule by id. Exchanges it already holds stay held until released, aborted or timed out.`,
		InputSchema: mustSchema[IDInput](func(s *jsonschema.Schema) { limits(s, "id", 1, 0) }),
	}, h.deleteBreakpoint)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "release_held",
		Annotations: write("Release a held exchange", false, false, true),
		Description: `Let one held exchange continue (id from list_held), optionally edited: method and url (request phase), status (response phase), set_headers / remove_headers, body or body_base64 (both phases). Headers you leave alone keep their real values, except when url or a Host in set_headers sends the request to another origin or Host: then the redacted headers you did not set are left out (dropped_headers says which). Without a body edit a held response keeps streaming. Returns once the proxy has handed the exchange on (request written upstream / response written to the client), or after 10 s.`,
		InputSchema: mustSchema[ReleaseInput](func(s *jsonschema.Schema) { limits(s, "id", 1, 0) }),
	}, h.release)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "abort_held",
		Annotations: write("Abort a held exchange", true, false, false),
		Description: `Abort one held exchange (id from list_held): the user's client connection is dropped and the exchange is recorded with an error. Nothing more is sent upstream.`,
		InputSchema: mustSchema[IDInput](func(s *jsonschema.Schema) { limits(s, "id", 1, 0) }),
	}, h.abort)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "release_held_in_order",
		Annotations: write("Release held exchanges in order", false, false, true),
		Description: `Release several held exchanges unchanged, one after the other in the given order (hold ids from list_held): each is handed on before the next is released, so the order is real at the wire (e.g. to reproduce a race by letting a later request reach the server first). Nothing is released if any id is not held. Ordering holds across connections; requests on one connection are serial anyway.`,
		InputSchema: mustSchema[OrderInput](nil),
	}, h.releaseInOrder)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "put_rewrite_rules",
		Annotations: write("Replace the rewrite rules", true, true, true),
		Description: `Replace the whole rewrite rule list (read it with get_rewrite_rules first, change it, send it back with the version you read; the write fails if the rules changed meanwhile, then read them again). Keep each rule's id when changing it; leave id empty for a new rule. Action fields by type: set-header {name, value, phase}, remove-header {name, phase}, rewrite-url {url} or {from, to} (regexp on the full URL), delay {ms, phase}, bandwidth {kbps, phase}, return-status {status}, mock-body {body, content_type}. phase is request (default for header and URL actions) or response. Values shown as "[redacted]" are restored to their real value when the rule id, match, action (type and phase) and header name are unchanged. With a rules file (--rewrites) the file is rewritten too.`,
		InputSchema: mustSchema[PutRewritesInput](func(s *jsonschema.Schema) {
			limits(s, "version", 1, 0)
		}),
	}, h.putRewrites)
}

// --- inputs and outputs ---

type IDInput struct {
	ID uint64 `json:"id"`
}

type ReplayInput struct {
	ID             uint64 `json:"id" jsonschema:"exchange id to send again"`
	AllowTruncated bool   `json:"allow_truncated,omitempty" jsonschema:"send a request whose captured body was cut at the capture cap anyway (only the captured bytes)"`
}

// RequestEdit is shared by resend_exchange and release_held.
type RequestEdit struct {
	SetHeaders    []NameValue `json:"set_headers,omitempty" jsonschema:"headers to add or replace (every existing value of that name is replaced)"`
	RemoveHeaders []string    `json:"remove_headers,omitempty" jsonschema:"header names to remove, case-insensitive"`
	Body          *string     `json:"body,omitempty" jsonschema:"new body as UTF-8 text (an empty string sends no body)"`
	BodyBase64    string      `json:"body_base64,omitempty" jsonschema:"new body as base64, for binary bodies; not together with body"`
}

type ResendInput struct {
	ID     uint64 `json:"id" jsonschema:"exchange id to start from"`
	Method string `json:"method,omitempty" jsonschema:"new method"`
	URL    string `json:"url,omitempty" jsonschema:"new absolute http:// or https:// URL"`
	RequestEdit
	AllowTruncated bool `json:"allow_truncated,omitempty" jsonschema:"keep a captured body that was cut at the capture cap (only the captured bytes are sent); not needed when body or body_base64 replaces it"`
}

type BreakpointRule struct {
	ID        uint64 `json:"id"`
	Enabled   bool   `json:"enabled"`
	Phase     string `json:"phase"`
	Host      string `json:"host,omitempty"`
	Path      string `json:"path,omitempty"`
	Method    string `json:"method,omitempty"`
	TimeoutMS int64  `json:"timeout_ms,omitempty"`
	Name      string `json:"name,omitempty"`
}

type BreakpointsOutput struct {
	Rules            []BreakpointRule `json:"rules"`
	DefaultTimeoutMS int64            `json:"default_timeout_ms" jsonschema:"how long a hold lasts when its rule sets no timeout_ms"`
}

type BreakpointInput struct {
	Phase     string `json:"phase" jsonschema:"request (pause before anything goes upstream) or response (pause after the response headers arrive)"`
	Host      string `json:"host,omitempty" jsonschema:"hostname glob without port, e.g. 'api.example.com' or '*.example.com'; empty matches any"`
	Path      string `json:"path,omitempty" jsonschema:"path glob without the query; '*' also crosses '/', e.g. '/api/*'; empty matches any"`
	Method    string `json:"method,omitempty" jsonschema:"exact method, e.g. POST; empty matches any"`
	TimeoutMS int64  `json:"timeout_ms,omitempty" jsonschema:"release unchanged after this many milliseconds; 0 uses the instance default"`
	Name      string `json:"name,omitempty" jsonschema:"label shown in the GUI"`
	Enabled   *bool  `json:"enabled,omitempty" jsonschema:"default true"`
}

type UpdateBreakpointInput struct {
	ID        uint64  `json:"id" jsonschema:"rule id from list_breakpoints"`
	Phase     *string `json:"phase,omitempty"`
	Host      *string `json:"host,omitempty"`
	Path      *string `json:"path,omitempty"`
	Method    *string `json:"method,omitempty"`
	TimeoutMS *int64  `json:"timeout_ms,omitempty"`
	Name      *string `json:"name,omitempty"`
	Enabled   *bool   `json:"enabled,omitempty"`
}

type HeldItem struct {
	ID            uint64      `json:"id" jsonschema:"hold id, for release_held, abort_held and release_held_in_order"`
	ExchangeID    uint64      `json:"exchange_id" jsonschema:"the exchange, for get_exchange"`
	Phase         string      `json:"phase"`
	RuleID        uint64      `json:"rule_id"`
	HeldAt        time.Time   `json:"held_at"`
	ExpiresAt     time.Time   `json:"expires_at" jsonschema:"when the hold is released unchanged"`
	Method        string      `json:"method"`
	URL           string      `json:"url"`
	Status        int         `json:"status,omitempty" jsonschema:"response phase: the upstream status"`
	Headers       []NameValue `json:"headers" jsonschema:"request (request phase) or response (response phase) headers as they will be forwarded; sensitive values redacted"`
	BodySize      int         `json:"body_size" jsonschema:"bytes of the held body known so far"`
	BodyTruncated bool        `json:"body_truncated,omitempty"`
	BodyComplete  bool        `json:"body_complete"`
	BodyAllowed   bool        `json:"body_allowed" jsonschema:"false when the response cannot carry a body (HEAD, 1xx, 204, 304)"`
}

type HeldOutput struct {
	Held []HeldItem `json:"held"`
}

// heldItem is the API's breakpoint.Item.
type heldItem struct {
	ID            uint64         `json:"id"`
	ExchangeID    uint64         `json:"exchange_id"`
	Phase         string         `json:"phase"`
	RuleID        uint64         `json:"rule_id"`
	HeldAt        time.Time      `json:"held_at"`
	ExpiresAt     time.Time      `json:"expires_at"`
	Method        string         `json:"method"`
	URL           string         `json:"url"`
	Status        int            `json:"status,omitempty"`
	Headers       capture.Header `json:"headers"`
	Body          []byte         `json:"body,omitempty"`
	BodySize      int            `json:"body_size"`
	BodyTruncated bool           `json:"body_truncated,omitempty"`
	BodyComplete  bool           `json:"body_complete"`
	BodyAllowed   bool           `json:"body_allowed"`
}

type ReleaseInput struct {
	ID     uint64 `json:"id" jsonschema:"hold id from list_held"`
	Method string `json:"method,omitempty" jsonschema:"request phase: new method"`
	URL    string `json:"url,omitempty" jsonschema:"request phase: new absolute URL"`
	Status int    `json:"status,omitempty" jsonschema:"response phase: new status, 200-599"`
	RequestEdit
}

// HoldResult is the API's breakpoint.Result.
type HoldResult struct {
	ID         uint64 `json:"id"`
	ExchangeID uint64 `json:"exchange_id"`
	Phase      string `json:"phase"`
	Outcome    string `json:"outcome" jsonschema:"released, edited or aborted"`
	HandedOff  bool   `json:"handed_off" jsonschema:"false when the proxy did not hand the exchange on within 10 s"`
	// DroppedHeaders: release_held with a url on another origin, or a Host
	// header for another host, leaves out the redacted headers the agent
	// did not set itself.
	DroppedHeaders []string `json:"dropped_headers,omitempty" jsonschema:"sensitive headers left out because url or a Host header moved the request to another origin or Host; give them in set_headers to send them"`
}

type OrderInput struct {
	Order []uint64 `json:"order" jsonschema:"hold ids, in the order to release them"`
}

type OrderOutput struct {
	Released []HoldResult `json:"released"`
}

// RewriteRule mirrors rewrite.Rule (docs/rewrites.md).
type RewriteRule struct {
	ID      string          `json:"id,omitempty" jsonschema:"keep it when changing a rule; empty for a new rule (the server assigns rule-<n>)"`
	Name    string          `json:"name,omitempty"`
	Enabled *bool           `json:"enabled,omitempty" jsonschema:"default true"`
	Match   RewriteMatch    `json:"match,omitempty" jsonschema:"empty fields match anything; an empty match applies to every request"`
	Actions []RewriteAction `json:"actions"`
}

type RewriteMatch struct {
	Method  string               `json:"method,omitempty"`
	Host    string               `json:"host,omitempty" jsonschema:"hostname glob without port"`
	Path    string               `json:"path,omitempty" jsonschema:"path glob without the query; '*' crosses '/'"`
	Headers []RewriteHeaderMatch `json:"headers,omitempty" jsonschema:"request headers that must be present (value: optional glob)"`
}

type RewriteHeaderMatch struct {
	Name  string `json:"name"`
	Value string `json:"value,omitempty"`
}

type RewriteAction struct {
	Type        string `json:"type" jsonschema:"set-header, remove-header, rewrite-url, delay, bandwidth, return-status or mock-body"`
	Phase       string `json:"phase,omitempty" jsonschema:"request or response"`
	Name        string `json:"name,omitempty"`
	Value       string `json:"value,omitempty"`
	URL         string `json:"url,omitempty"`
	From        string `json:"from,omitempty"`
	To          string `json:"to,omitempty"`
	MS          int64  `json:"ms,omitempty"`
	Kbps        int64  `json:"kbps,omitempty"`
	Status      int    `json:"status,omitempty"`
	Body        string `json:"body,omitempty"`
	ContentType string `json:"content_type,omitempty"`
}

type RewritesOutput struct {
	Rules   []RewriteRule `json:"rules"`
	Version uint64        `json:"version" jsonschema:"pass it to put_rewrite_rules"`
	Path    string        `json:"path,omitempty" jsonschema:"the rules file, when the instance runs with --rewrites"`
}

type PutRewritesInput struct {
	Rules   []RewriteRule `json:"rules" jsonschema:"the complete new rule list ([] removes every rule)"`
	Version uint64        `json:"version" jsonschema:"the version get_rewrite_rules returned"`
}

// --- read handlers ---

func (h *handlers) listBreakpoints(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, BreakpointsOutput, error) {
	var out BreakpointsOutput
	if err := h.c.Call(ctx, http.MethodGet, "/api/breakpoints", nil, nil, &out); err != nil {
		return nil, out, err
	}
	if out.Rules == nil {
		out.Rules = []BreakpointRule{}
	}
	return nil, out, nil
}

func (h *handlers) listHeld(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, HeldOutput, error) {
	var in struct {
		Held []heldItem `json:"held"`
	}
	if err := h.c.Call(ctx, http.MethodGet, "/api/held", nil, nil, &in); err != nil {
		return nil, HeldOutput{}, err
	}
	out := HeldOutput{Held: make([]HeldItem, 0, len(in.Held))}
	for _, it := range in.Held {
		out.Held = append(out.Held, HeldItem{
			ID: it.ID, ExchangeID: it.ExchangeID, Phase: it.Phase, RuleID: it.RuleID,
			HeldAt: it.HeldAt, ExpiresAt: it.ExpiresAt, Method: it.Method, URL: it.URL, Status: it.Status,
			Headers: h.nameValues(it.Headers), BodySize: it.BodySize, BodyTruncated: it.BodyTruncated,
			BodyComplete: it.BodyComplete, BodyAllowed: it.BodyAllowed,
		})
	}
	return nil, out, nil
}

func (h *handlers) fetchRewrites(ctx context.Context) (RewritesOutput, error) {
	var out RewritesOutput
	err := h.c.Call(ctx, http.MethodGet, "/api/rewrites", nil, nil, &out)
	if out.Rules == nil {
		out.Rules = []RewriteRule{}
	}
	return out, err
}

func (h *handlers) getRewrites(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, RewritesOutput, error) {
	out, err := h.fetchRewrites(ctx)
	if err != nil {
		return nil, RewritesOutput{}, err
	}
	out.Rules = h.maskRules(out.Rules)
	return nil, out, nil
}

// --- replay ---

func (h *handlers) replay(ctx context.Context, req *mcp.CallToolRequest, in ReplayInput) (*mcp.CallToolResult, any, error) {
	if in.ID == 0 {
		return nil, nil, errors.New("id is required")
	}
	if h.redactor != nil {
		// An unedited resend: it checks the rewrite rules before sending
		// the captured (redacted) headers anywhere.
		return h.resend(ctx, req, ResendInput{ID: in.ID, AllowTruncated: in.AllowTruncated})
	}
	var q url.Values
	if in.AllowTruncated {
		q = url.Values{"allow_truncated": {"true"}}
	}
	var ex Exchange
	if err := h.c.Call(ctx, http.MethodPost, "/api/exchanges/"+strconv.FormatUint(in.ID, 10)+"/replay", q, nil, &ex); err != nil {
		return nil, nil, err
	}
	return h.sentResult(ctx, &ex)
}

// replayRequest is the body of POST /api/replay.
type replayRequest struct {
	Method   string         `json:"method"`
	URL      string         `json:"url"`
	Headers  capture.Header `json:"headers,omitempty"`
	Body     []byte         `json:"body,omitempty"`
	ReplayOf uint64         `json:"replay_of,omitempty"`
}

func (h *handlers) resend(ctx context.Context, _ *mcp.CallToolRequest, in ResendInput) (*mcp.CallToolResult, any, error) {
	if in.ID == 0 {
		return nil, nil, errors.New("id is required")
	}
	h.sendMu.RLock()
	defer h.sendMu.RUnlock()
	body, bodySet, err := in.body()
	if err != nil {
		return nil, nil, err
	}
	if err := h.checkHeaders(in.SetHeaders); err != nil {
		return nil, nil, err
	}
	var src Exchange // raw: headers and body as captured
	if err := h.c.Call(ctx, http.MethodGet, "/api/exchanges/"+strconv.FormatUint(in.ID, 10), nil, nil, &src); err != nil {
		return nil, nil, fmt.Errorf("exchange %d: %w", in.ID, err)
	}
	// The API refuses these too, but only after this side has built a
	// tcp:// URL from them, with a message about the URL.
	if k := capture.KindOf(&src); k == capture.KindTCP || k == capture.KindUDP {
		return nil, nil, fmt.Errorf("exchange %d is a %s stream: only HTTP requests can be replayed", in.ID, k)
	}
	if src.ReqTruncated && !bodySet && !in.AllowTruncated {
		return nil, nil, fmt.Errorf("exchange %d has a truncated request body (only the first %d bytes were captured): pass allow_truncated=true to send those bytes, or a new body", in.ID, len(src.ReqBody))
	}
	rr := replayRequest{
		Method:   src.Method,
		URL:      exchangeURL(&src),
		Headers:  editHeaders(src.ReqHeaders, in.SetHeaders, in.RemoveHeaders),
		Body:     src.ReqBody,
		ReplayOf: src.ID,
	}
	if in.Method != "" {
		rr.Method = strings.ToUpper(in.Method)
	}
	var dropped []string
	var why string
	if in.URL != "" {
		rr.URL = in.URL
		if !sameOrigin(exchangeURL(&src), in.URL) {
			rr.Headers = dropHost(rr.Headers, in.SetHeaders)
			rr.Headers, dropped = h.dropSensitive(rr.Headers, in.SetHeaders)
			why = "are not sent to another origin"
		}
	}
	if len(dropped) == 0 && hostMoves(in.SetHeaders, rr.URL) {
		rr.Headers, dropped = h.dropSensitive(rr.Headers, in.SetHeaders)
		why = "are not sent to another Host"
	}
	if len(dropped) == 0 {
		// A rewrite rule can move the request just as well as url can.
		ids, err := h.redirectingRules(ctx, rr.Method, rr.URL)
		if err != nil {
			return nil, nil, fmt.Errorf("checking the rewrite rules before sending: %w", err)
		}
		if len(ids) > 0 {
			rr.Headers, dropped = h.dropSensitive(rr.Headers, in.SetHeaders)
			why = fmt.Sprintf("are not sent where rewrite rule %s may send this request (another origin or Host)", strings.Join(ids, ", "))
		}
	}
	if bodySet {
		rr.Body = body
	}
	var ex Exchange
	if err := h.c.Call(ctx, http.MethodPost, "/api/replay", nil, rr, &ex); err != nil {
		return nil, nil, err
	}
	res, out, err := h.sentResult(ctx, &ex)
	if res != nil && len(dropped) > 0 {
		note := fmt.Sprintf("Left out %s: redacted values captured for %s %s. Give them in set_headers to send them.\n", strings.Join(dropped, ", "), originOf(exchangeURL(&src)), why)
		res.Content = append([]mcp.Content{&mcp.TextContent{Text: note}}, res.Content...)
	}
	return res, out, err
}

// redirectingRules lists the enabled rewrite rules that may match a
// request (method, rawURL) and may move it to another origin or Host. The
// redacted headers must not follow such a request: the agent could have
// written the rule (put_rewrite_rules) to collect them. The check leans to
// "yes": the path and header parts of a match are not checked (a rule that
// may match counts), and only a rewrite-url with a fixed url on the same
// origin, or a Host set to the URL's own host, is known to stay. Without
// a redactor, or on an instance without rewrite rules, there is nothing to
// check. The caller holds sendMu, so the rules cannot change between this
// check and the send.
func (h *handlers) redirectingRules(ctx context.Context, method, rawURL string) ([]string, error) {
	if h.redactor == nil {
		return nil, nil
	}
	cur, err := h.fetchRewrites(ctx)
	var ae *APIError
	if errors.As(err, &ae) && (ae.Status == http.StatusServiceUnavailable || ae.Status == http.StatusNotFound) {
		return nil, nil // no rewrite rules on this instance
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	for i, r := range cur.Rules {
		if (r.Enabled != nil && !*r.Enabled) || !mayMatch(r.Match, method, rawURL) {
			continue
		}
		for _, a := range r.Actions {
			if movesRequest(a, rawURL) {
				id := r.ID
				if id == "" {
					id = "#" + strconv.Itoa(i+1)
				}
				ids = append(ids, id)
				break
			}
		}
	}
	return ids, nil
}

// mayMatch is false only when the rule's method or host certainly does not
// match (rewrite.Match: method case-insensitive, host a path.Match glob on
// the lower-case hostname without port). Path and header matches are not
// checked, and a glob that does not parse counts as a match.
func mayMatch(m RewriteMatch, method, rawURL string) bool {
	if m.Method != "" && !strings.EqualFold(strings.TrimSpace(m.Method), method) {
		return false
	}
	if host := strings.ToLower(strings.TrimSpace(m.Host)); host != "" {
		u, err := url.Parse(rawURL)
		if err != nil {
			return true
		}
		ok, err := path.Match(host, strings.ToLower(u.Hostname()))
		return ok || err != nil
	}
	return true
}

// movesRequest reports whether a may send the request to another origin
// or with another Host header. Response-phase actions never do; neither do
// the types that only edit headers, wait or answer locally. Anything else,
// including a type this side does not know, does (failing closed).
func movesRequest(a RewriteAction, rawURL string) bool {
	if strings.EqualFold(strings.TrimSpace(a.Phase), "response") {
		return false
	}
	switch strings.TrimSpace(a.Type) {
	case "remove-header", "delay", "bandwidth", "return-status", "mock-body":
		return false
	case "set-header":
		if !strings.EqualFold(strings.TrimSpace(a.Name), "Host") {
			return false
		}
		u, err := url.Parse(rawURL)
		return err != nil || !strings.EqualFold(strings.TrimSpace(a.Value), u.Host)
	case "rewrite-url":
		// A fixed url replaces scheme and host (rewrite.rewriteURL); a
		// from/to regexp may produce anything.
		return a.URL == "" || a.From != "" || !sameOrigin(rawURL, a.URL)
	}
	return true
}

// originOf is scheme://host:port with the default port made explicit, or
// "" for a URL that does not parse.
func originOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[scheme]
	}
	return scheme + "://" + strings.ToLower(u.Hostname()) + ":" + port
}

func sameOrigin(a, b string) bool {
	oa := originOf(a)
	return oa != "" && oa == originOf(b)
}

// hostMoves reports whether set gives a Host header naming another host
// than rawURL's. The request then still goes to rawURL's address, but the
// API and the proxy send that Host (buildReplayRequest, applyRequestEdit),
// so another site on the same address answers it: another virtual host on
// a CDN, say. A value that is not a plain host[:port] counts as another.
func hostMoves(set []NameValue, rawURL string) bool {
	for _, nv := range set {
		if !strings.EqualFold(strings.TrimSpace(nv.Name), "Host") {
			continue
		}
		u, err := url.Parse(rawURL)
		if err != nil {
			return true
		}
		v := strings.TrimSpace(nv.Value)
		hu, err := url.Parse(u.Scheme + "://" + v)
		if err != nil || hu.Host != v || !sameOrigin(rawURL, hu.String()) {
			return true
		}
	}
	return false
}

// dropHost removes a captured Host header, unless the agent set Host
// itself. The proxy lists a held request's Host first, and HAR imports may
// carry one; sent with a url on another origin, it would override the new
// url's host (buildReplayRequest, applyRequestEdit) and keep the old site.
func dropHost(hd capture.Header, set []NameValue) capture.Header {
	for _, nv := range set {
		if strings.EqualFold(strings.TrimSpace(nv.Name), "Host") {
			return hd
		}
	}
	return slices.DeleteFunc(slices.Clone(hd), func(kv [2]string) bool { return strings.EqualFold(kv[0], "Host") })
}

// dropSensitive removes the headers the redactor hides, except those the
// agent set itself. Redaction keeps secrets from the agent; sending them
// to an origin the agent picked would hand them over all the same.
func (h *handlers) dropSensitive(hd capture.Header, set []NameValue) (capture.Header, []string) {
	if h.redactor == nil {
		return hd, nil
	}
	own := map[string]bool{}
	for _, nv := range set {
		own[http.CanonicalHeaderKey(nv.Name)] = true
	}
	var out capture.Header
	var dropped []string
	for _, kv := range hd {
		name := http.CanonicalHeaderKey(kv[0])
		if h.redactor.names[name] && !own[name] {
			if !slices.Contains(dropped, name) {
				dropped = append(dropped, name)
			}
			continue
		}
		out = append(out, kv)
	}
	// Captured headers come in map order; sort so the note reads the same
	// every time.
	slices.Sort(dropped)
	return out, dropped
}

// sentResult shows a replayed exchange: summary line, then the response as
// get_exchange renders it (decoded, redacted).
func (h *handlers) sentResult(ctx context.Context, ex *Exchange) (*mcp.CallToolResult, any, error) {
	head := fmt.Sprintf("Sent as exchange %d (replay of %d).\n", ex.ID, ex.ReplayOf)
	d, err := h.c.Get(ctx, ex.ID)
	if err != nil { // evicted already, or a race with clear: show what the replay answered
		d = &Detail{Exchange: *ex}
	}
	text := head + renderDetail(d, renderOptions{part: "response", maxBody: DefaultMaxBodyBytes, redactor: h.redactor})
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
}

func (e RequestEdit) body() ([]byte, bool, error) {
	switch {
	case e.Body != nil && e.BodyBase64 != "":
		return nil, false, errors.New("give body or body_base64, not both")
	case e.Body != nil:
		return []byte(*e.Body), true, nil
	case e.BodyBase64 != "":
		b, err := base64.StdEncoding.DecodeString(e.BodyBase64)
		if err != nil {
			return nil, false, fmt.Errorf("body_base64: %v", err)
		}
		return b, true, nil
	}
	return nil, false, nil
}

// checkHeaders refuses a redaction mask sent back as a value: it would
// replace the real secret with the literal text.
func (h *handlers) checkHeaders(set []NameValue) error {
	if h.redactor == nil {
		return nil
	}
	for _, nv := range set {
		if strings.Contains(nv.Value, redacted) {
			return fmt.Errorf("header %s: %q is the mask you were shown, not the real value; leave the header out of set_headers to keep its real value", nv.Name, redacted)
		}
	}
	return nil
}

// editHeaders applies remove, then set (replacing every value of a set
// name), keeping the order of what stays.
func editHeaders(h capture.Header, set []NameValue, remove []string) capture.Header {
	drop := map[string]bool{}
	for _, n := range remove {
		drop[http.CanonicalHeaderKey(strings.TrimSpace(n))] = true
	}
	for _, nv := range set {
		drop[http.CanonicalHeaderKey(nv.Name)] = true
	}
	out := capture.Header{}
	for _, kv := range h {
		if !drop[http.CanonicalHeaderKey(kv[0])] {
			out = append(out, kv)
		}
	}
	for _, nv := range set {
		out = append(out, [2]string{nv.Name, nv.Value})
	}
	return out
}

// --- breakpoints ---

func (h *handlers) createBreakpoint(ctx context.Context, _ *mcp.CallToolRequest, in BreakpointInput) (*mcp.CallToolResult, BreakpointRule, error) {
	r := BreakpointRule{Enabled: true, Phase: in.Phase, Host: in.Host, Path: in.Path, Method: in.Method, TimeoutMS: in.TimeoutMS, Name: in.Name}
	if in.Enabled != nil {
		r.Enabled = *in.Enabled
	}
	var out BreakpointRule
	err := h.c.Call(ctx, http.MethodPost, "/api/breakpoints", nil, ruleBody(r), &out)
	return nil, out, err
}

// ruleBody is a rule without its id, as POST / PUT take it.
func ruleBody(r BreakpointRule) any {
	return struct {
		Enabled   bool   `json:"enabled"`
		Phase     string `json:"phase"`
		Host      string `json:"host,omitempty"`
		Path      string `json:"path,omitempty"`
		Method    string `json:"method,omitempty"`
		TimeoutMS int64  `json:"timeout_ms,omitempty"`
		Name      string `json:"name,omitempty"`
	}{r.Enabled, r.Phase, r.Host, r.Path, r.Method, r.TimeoutMS, r.Name}
}

func (h *handlers) updateBreakpoint(ctx context.Context, _ *mcp.CallToolRequest, in UpdateBreakpointInput) (*mcp.CallToolResult, BreakpointRule, error) {
	var list BreakpointsOutput
	if err := h.c.Call(ctx, http.MethodGet, "/api/breakpoints", nil, nil, &list); err != nil {
		return nil, BreakpointRule{}, err
	}
	var r *BreakpointRule
	for i := range list.Rules {
		if list.Rules[i].ID == in.ID {
			r = &list.Rules[i]
		}
	}
	if r == nil {
		return nil, BreakpointRule{}, fmt.Errorf("no breakpoint rule %d (list_breakpoints shows the rules)", in.ID)
	}
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = *v
		}
	}
	set(&r.Phase, in.Phase)
	set(&r.Host, in.Host)
	set(&r.Path, in.Path)
	set(&r.Method, in.Method)
	set(&r.Name, in.Name)
	if in.TimeoutMS != nil {
		r.TimeoutMS = *in.TimeoutMS
	}
	if in.Enabled != nil {
		r.Enabled = *in.Enabled
	}
	var out BreakpointRule
	err := h.c.Call(ctx, http.MethodPut, "/api/breakpoints/"+strconv.FormatUint(in.ID, 10), nil, ruleBody(*r), &out)
	return nil, out, err
}

type DeleteOutput struct {
	Deleted uint64 `json:"deleted"`
}

func (h *handlers) deleteBreakpoint(ctx context.Context, _ *mcp.CallToolRequest, in IDInput) (*mcp.CallToolResult, DeleteOutput, error) {
	err := h.c.Call(ctx, http.MethodDelete, "/api/breakpoints/"+strconv.FormatUint(in.ID, 10), nil, nil, nil)
	if err != nil {
		return nil, DeleteOutput{}, err
	}
	return nil, DeleteOutput{Deleted: in.ID}, nil
}

// --- the hold queue ---

// holdEdit is the API's breakpoint.Edit.
type holdEdit struct {
	Method  string          `json:"method,omitempty"`
	URL     string          `json:"url,omitempty"`
	Status  int             `json:"status,omitempty"`
	Headers *capture.Header `json:"headers,omitempty"`
	Body    *[]byte         `json:"body,omitempty"`
}

func (h *handlers) release(ctx context.Context, _ *mcp.CallToolRequest, in ReleaseInput) (*mcp.CallToolResult, HoldResult, error) {
	body, bodySet, err := in.body()
	if err != nil {
		return nil, HoldResult{}, err
	}
	if err := h.checkHeaders(in.SetHeaders); err != nil {
		return nil, HoldResult{}, err
	}
	var edit *holdEdit
	var dropped []string
	if in.Method != "" || in.URL != "" || in.Status != 0 || bodySet || len(in.SetHeaders) > 0 || len(in.RemoveHeaders) > 0 {
		edit = &holdEdit{Method: strings.ToUpper(in.Method), URL: in.URL, Status: in.Status}
		if bodySet {
			edit.Body = &body
		}
		newOrigin := in.URL != "" && h.redactor != nil
		if len(in.SetHeaders) > 0 || len(in.RemoveHeaders) > 0 || newOrigin {
			// The edit replaces the whole header list: start from the real
			// held headers, not the redacted ones the agent saw.
			var it heldItem
			if err := h.c.Call(ctx, http.MethodGet, "/api/held/"+strconv.FormatUint(in.ID, 10), nil, nil, &it); err != nil {
				return nil, HoldResult{}, err
			}
			hd := editHeaders(it.Headers, in.SetHeaders, in.RemoveHeaders)
			target := it.URL
			if in.URL != "" {
				target = in.URL
				if !sameOrigin(it.URL, in.URL) {
					hd = dropHost(hd, in.SetHeaders)
				}
			}
			if newOrigin && !sameOrigin(it.URL, in.URL) || hostMoves(in.SetHeaders, target) {
				hd, dropped = h.dropSensitive(hd, in.SetHeaders)
			}
			if len(in.SetHeaders) > 0 || len(in.RemoveHeaders) > 0 || len(dropped) > 0 {
				edit.Headers = &hd
			}
		}
	}
	var out HoldResult
	var payload any
	if edit != nil {
		payload = edit
	}
	err = h.c.Call(ctx, http.MethodPost, "/api/held/"+strconv.FormatUint(in.ID, 10)+"/release", nil, payload, &out)
	out.DroppedHeaders = dropped
	return nil, out, err
}

func (h *handlers) abort(ctx context.Context, _ *mcp.CallToolRequest, in IDInput) (*mcp.CallToolResult, HoldResult, error) {
	var out HoldResult
	err := h.c.Call(ctx, http.MethodPost, "/api/held/"+strconv.FormatUint(in.ID, 10)+"/abort", nil, nil, &out)
	return nil, out, err
}

func (h *handlers) releaseInOrder(ctx context.Context, _ *mcp.CallToolRequest, in OrderInput) (*mcp.CallToolResult, OrderOutput, error) {
	if len(in.Order) == 0 {
		return nil, OrderOutput{}, errors.New("order is empty: give the hold ids to release, first to last")
	}
	var out OrderOutput
	err := h.c.Call(ctx, http.MethodPost, "/api/held/release", nil, map[string]any{"order": in.Order}, &out)
	return nil, out, err
}

// --- rewrite rules ---

func (h *handlers) putRewrites(ctx context.Context, _ *mcp.CallToolRequest, in PutRewritesInput) (*mcp.CallToolResult, RewritesOutput, error) {
	h.sendMu.Lock() // not while a replay is between its rule check and its send
	defer h.sendMu.Unlock()
	if in.Rules == nil {
		in.Rules = []RewriteRule{}
	}
	normRules(in.Rules)
	if h.redactor != nil {
		cur, err := h.fetchRewrites(ctx)
		if err != nil {
			return nil, RewritesOutput{}, err
		}
		if cur.Version != in.Version {
			return nil, RewritesOutput{}, fmt.Errorf("the rules changed since version %d (now %d): call get_rewrite_rules again and redo the change", in.Version, cur.Version)
		}
		if err := h.restoreRules(in.Rules, cur.Rules); err != nil {
			return nil, RewritesOutput{}, err
		}
	}
	var out RewritesOutput
	err := h.c.Call(ctx, http.MethodPut, "/api/rewrites", nil, map[string]any{"rules": in.Rules, "version": in.Version}, &out)
	var ae *APIError
	if errors.As(err, &ae) && ae.Status == http.StatusConflict {
		return nil, RewritesOutput{}, fmt.Errorf("%w; call get_rewrite_rules again and redo the change", err)
	}
	if err != nil {
		return nil, RewritesOutput{}, err
	}
	if out.Rules == nil {
		out.Rules = []RewriteRule{}
	}
	out.Rules = h.maskRules(out.Rules)
	return nil, out, nil
}

// maskOne masks value as the redactor would for a header called name.
func (h *handlers) maskOne(name, value string) string {
	if h.redactor == nil || value == "" {
		return value
	}
	m, _ := h.redactor.Header(capture.Header{{name, value}})
	return m[0][1]
}

// maskRules copies rules with sensitive header values masked: set-header
// values and header-match value globs for the redacted header names.
func (h *handlers) maskRules(rules []RewriteRule) []RewriteRule {
	if h.redactor == nil {
		return rules
	}
	out := make([]RewriteRule, len(rules))
	for i, r := range rules {
		r.Match.Headers = append([]RewriteHeaderMatch(nil), r.Match.Headers...)
		for j := range r.Match.Headers {
			r.Match.Headers[j].Value = h.maskOne(r.Match.Headers[j].Name, r.Match.Headers[j].Value)
		}
		r.Actions = append([]RewriteAction(nil), r.Actions...)
		for j := range r.Actions {
			if r.Actions[j].Type == "set-header" {
				r.Actions[j].Value = h.maskOne(r.Actions[j].Name, r.Actions[j].Value)
			}
		}
		out[i] = r
	}
	return out
}

// restoreRules puts the real values back where the agent sent a mask
// unchanged: same rule id, same header name (and action type and phase),
// and the value is exactly what maskRules showed. Any other "[redacted]"
// is an error rather than a literal value.
func (h *handlers) restoreRules(in, cur []RewriteRule) error {
	// Only a rule that still applies where it did may get its secrets
	// back: same match (as shown, masks included) and the same URL
	// rewrites. Otherwise the agent could point a stored secret at a host
	// of its choosing.
	masked := h.maskRules(cur)
	byID := map[string]*RewriteRule{}
	for i := range cur {
		byID[cur[i].ID] = &cur[i]
	}
	shown := map[string]*RewriteRule{}
	for i := range masked {
		shown[masked[i].ID] = &masked[i]
	}
	// Any other rule can redirect the same traffic too, so a change to the
	// URL-changing actions anywhere in the list restores nothing.
	type redirect struct {
		match   RewriteMatch
		enabled bool
		actions []RewriteAction
	}
	redirects := func(rs []RewriteRule) []redirect {
		out := []redirect{}
		for _, r := range rs {
			if as := urlActions(r.Actions); len(as) > 0 {
				out = append(out, redirect{normMatch(r.Match), r.Enabled == nil || *r.Enabled, as})
			}
		}
		return out
	}
	sameRedirects := reflect.DeepEqual(redirects(masked), redirects(in))
	for i := range in {
		r := &in[i]
		old := byID[r.ID]
		if old != nil && (!sameRedirects || !reflect.DeepEqual(normMatch(shown[r.ID].Match), normMatch(r.Match))) {
			old = nil
		}
		for j := range r.Match.Headers {
			m := &r.Match.Headers[j]
			if !strings.Contains(m.Value, redacted) {
				continue
			}
			found := false
			if old != nil {
				for _, om := range old.Match.Headers {
					if strings.EqualFold(om.Name, m.Name) && h.maskOne(om.Name, om.Value) == m.Value {
						m.Value, found = om.Value, true
						break
					}
				}
			}
			if !found {
				return fmt.Errorf("rule %q: header match %s has a %q value: masks are restored only for an existing rule with the same match, when no rule's rewrite-url or Host actions changed; give the real value", r.ID, m.Name, redacted)
			}
		}
		for j := range r.Actions {
			a := &r.Actions[j]
			if a.Type != "set-header" || !strings.Contains(a.Value, redacted) {
				continue
			}
			found := false
			if old != nil {
				for _, oa := range old.Actions {
					if oa.Type == "set-header" && strings.EqualFold(oa.Name, a.Name) && actionPhase(oa) == actionPhase(*a) && h.maskOne(oa.Name, oa.Value) == a.Value {
						a.Value, found = oa.Value, true
						break
					}
				}
			}
			if !found {
				return fmt.Errorf("rule %q: set-header %s has a %q value: masks are restored only for an existing rule with the same match and a set-header of that name in the same phase, when no rule's rewrite-url or Host actions changed; give the real value", r.ID, a.Name, redacted)
			}
		}
	}
	return nil
}

// actionPhase is a header action's phase as the server stores it (empty is
// request). A request secret moved to the response phase would be sent to
// every client the rule answers, so restoring compares it.
func actionPhase(a RewriteAction) string {
	if p := strings.ToLower(strings.TrimSpace(a.Phase)); p != "" {
		return p
	}
	return "request"
}

// normMatch makes an absent and an empty header list compare equal.
func normMatch(m RewriteMatch) RewriteMatch {
	if len(m.Headers) == 0 {
		m.Headers = nil
	}
	m.Method = strings.ToUpper(m.Method)
	return m
}

// normRules trims and cases the fields the server normalizes (rewrite.Rule
// validation), so the checks here see what the server will store.
func normRules(rs []RewriteRule) {
	for i := range rs {
		r := &rs[i]
		r.ID = strings.TrimSpace(r.ID)
		r.Match.Method = strings.ToUpper(strings.TrimSpace(r.Match.Method))
		r.Match.Host = strings.ToLower(strings.TrimSpace(r.Match.Host))
		r.Match.Path = strings.TrimSpace(r.Match.Path)
		for j := range r.Match.Headers {
			r.Match.Headers[j].Name = strings.TrimSpace(r.Match.Headers[j].Name)
		}
		for j := range r.Actions {
			r.Actions[j].Type = strings.TrimSpace(r.Actions[j].Type)
			r.Actions[j].Name = strings.TrimSpace(r.Actions[j].Name)
		}
	}
}

// urlActions are a rule's actions that may change where a request goes:
// rewrite-url, a Host header, and (failing closed) any type not known to
// be harmless.
func urlActions(as []RewriteAction) []RewriteAction {
	out := []RewriteAction{}
	for _, a := range as {
		switch a.Type {
		case "remove-header", "delay", "bandwidth", "return-status", "mock-body":
			continue
		case "set-header":
			if !strings.EqualFold(a.Name, "Host") {
				continue
			}
		}
		out = append(out, a)
	}
	return out
}
