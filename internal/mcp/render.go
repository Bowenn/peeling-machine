package mcp

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bowen/peeling-machine/internal/capture"
	"github.com/bowen/peeling-machine/internal/decode"
)

// Summary is one exchange in a list: enough to pick one for get_exchange.
type Summary struct {
	ID            uint64    `json:"id"`
	Kind          string    `json:"kind" jsonschema:"http (request / response), ws (WebSocket: handshake plus frames), tcp (raw TCP stream or TLS passthrough) or udp (datagrams to one destination)"`
	StartedAt     time.Time `json:"started_at"`
	Method        string    `json:"method"`
	URL           string    `json:"url"`
	Status        int       `json:"status" jsonschema:"response status; 0 when there is no response (yet, or because of an error)"`
	State         string    `json:"state" jsonschema:"pending (no response yet), receiving (body still streaming), held (paused at a breakpoint) or done"`
	DurationMS    int64     `json:"duration_ms"`
	ContentType   string    `json:"content_type,omitempty" jsonschema:"response Content-Type"`
	ReqBytes      int       `json:"req_bytes" jsonschema:"captured request body size"`
	RespBytes     int       `json:"resp_bytes" jsonschema:"captured response body size (still encoded, if compressed)"`
	ReqTruncated  bool      `json:"req_truncated,omitempty" jsonschema:"request body was longer than the capture cap"`
	RespTruncated bool      `json:"resp_truncated,omitempty" jsonschema:"response body was longer than the capture cap"`
	Error         string    `json:"error,omitempty" jsonschema:"upstream failure, if any"`
	ReplayOf      uint64    `json:"replay_of,omitempty" jsonschema:"id of the exchange this one replays"`
	Messages      int       `json:"messages,omitempty" jsonschema:"ws / tcp / udp: messages (frames, chunks or datagrams) both ways, captured or not"`
	StreamBytes   int64     `json:"stream_bytes,omitempty" jsonschema:"ws / tcp / udp: bytes forwarded both ways"`
	Passthrough   bool      `json:"passthrough,omitempty" jsonschema:"tcp: TLS tunneled without decryption (the passthrough list)"`
}

func exchangeURL(ex *Exchange) string {
	scheme := ex.Scheme
	if scheme == "" {
		scheme = "http"
	}
	return scheme + "://" + ex.Host + ex.Path
}

func summarize(ex *Exchange) Summary {
	return Summary{
		ID:            ex.ID,
		StartedAt:     ex.StartedAt,
		Method:        ex.Method,
		URL:           exchangeURL(ex),
		Status:        ex.Status,
		State:         ex.State,
		DurationMS:    ex.DurationMS,
		ContentType:   headerValue(ex.RespHeaders, "Content-Type"),
		ReqBytes:      max(len(ex.ReqBody), ex.ReqSize), // ReqSize: fetched with bodies=0
		RespBytes:     max(len(ex.RespBody), ex.RespSize),
		ReqTruncated:  ex.ReqTruncated,
		RespTruncated: ex.RespTruncated,
		Error:         ex.Error,
		ReplayOf:      ex.ReplayOf,
		Kind:          capture.KindOf(ex),
		Messages:      ex.Stream.ClientMessages + ex.Stream.ServerMessages,
		StreamBytes:   ex.Stream.ClientBytes + ex.Stream.ServerBytes,
		Passthrough:   ex.Stream.Passthrough,
	}
}

// Body rendering limits.
const (
	DefaultMaxBodyBytes = 16 << 10
	MaxMaxBodyBytes     = 1 << 20
	hexPreviewBytes     = 256
)

// renderOptions controls renderDetail.
type renderOptions struct {
	part     string // "both" | "request" | "response" | "none"
	maxBody  int
	redactor *Redactor
	// skipDecoded leaves out the raw messages of the directions these
	// decoded frames already show.
	skipDecoded *decode.Result
}

// renderDetail is the text an agent gets from get_exchange.
func renderDetail(d *Detail, o renderOptions) string {
	ex := &d.Exchange
	kind := capture.KindOf(ex)
	if kind == capture.KindTCP || kind == capture.KindUDP {
		return renderStream(ex, d.Decoded, o)
	}
	var b strings.Builder
	if kind == capture.KindWS {
		fmt.Fprintf(&b, "Exchange %d: WebSocket %s %s\n", ex.ID, ex.Method, exchangeURL(ex))
	} else {
		fmt.Fprintf(&b, "Exchange %d: %s %s\n", ex.ID, ex.Method, exchangeURL(ex))
	}
	status := "no response"
	if ex.Status != 0 {
		status = fmt.Sprintf("%d %s", ex.Status, http.StatusText(ex.Status))
	}
	fmt.Fprintf(&b, "Status: %s | state: %s | duration: %d ms | started: %s\n",
		status, ex.State, ex.DurationMS, ex.StartedAt.UTC().Format(time.RFC3339Nano))
	if ex.ReplayOf != 0 {
		fmt.Fprintf(&b, "Replay of exchange %d\n", ex.ReplayOf)
	}
	if ex.Error != "" {
		fmt.Fprintf(&b, "Error: %s\n", ex.Error)
	}
	if h := ex.Hold; h != nil {
		fmt.Fprintf(&b, "Held at a %s breakpoint (rule %d, hold %d) since %s; auto-releases at %s\n",
			h.Phase, h.RuleID, h.ID, h.HeldAt.UTC().Format(time.RFC3339), h.ExpiresAt.UTC().Format(time.RFC3339))
	}
	if len(ex.Rewrites) > 0 {
		parts := make([]string, len(ex.Rewrites))
		for i, h := range ex.Rewrites {
			name := ""
			if h.Name != "" {
				name = fmt.Sprintf(" %q", h.Name)
			}
			parts[i] = fmt.Sprintf("%s%s (%s)", h.RuleID, name, strings.Join(h.Actions, ", "))
		}
		fmt.Fprintf(&b, "Changed by rewrite rules: %s\n", strings.Join(parts, "; "))
	}

	anyRedacted := false
	section := func(title string, h capture.Header, body []byte, truncated bool, dec *capture.DecodedBody, showBody bool) {
		rh, red := o.redactor.Header(h)
		anyRedacted = anyRedacted || red
		fmt.Fprintf(&b, "\n=== %s headers ===\n", title)
		writeHeaders(&b, rh)
		if showBody {
			fmt.Fprintf(&b, "\n=== %s body ===\n", title)
			b.WriteString(renderBody(body, truncated, dec, headerValue(h, "Content-Type"), o.maxBody))
		}
	}
	showReq := o.part == "both" || o.part == "request"
	showResp := o.part == "both" || o.part == "response"
	section("Request", ex.ReqHeaders, ex.ReqBody, ex.ReqTruncated, d.ReqDecoded, showReq)
	if ex.Status != 0 || len(ex.RespHeaders) > 0 {
		section("Response", ex.RespHeaders, ex.RespBody, ex.RespTruncated, d.RespDecoded, showResp)
	} else {
		b.WriteString("\n=== Response ===\n(none")
		if ex.State != capture.StateDone {
			b.WriteString(" yet: the exchange is still in flight")
		}
		b.WriteString(")\n")
	}
	if kind == capture.KindWS {
		renderMessages(&b, ex, o)
	}
	if anyRedacted {
		b.WriteString("\nNote: sensitive header values are shown as [redacted]. The user can restart the MCP server with --mcp-show-secrets to reveal them.\n")
	}
	return b.String()
}

// maxShownMessages bounds the messages get_exchange lists.
const maxShownMessages = 200

// renderStream is get_exchange for a tcp / udp exchange: no HTTP, just the
// destination, counts and messages.
func renderStream(ex *Exchange, dec *decode.Result, o renderOptions) string {
	var b strings.Builder
	what := "TCP stream"
	if capture.KindOf(ex) == capture.KindUDP {
		what = "UDP flow"
	}
	fmt.Fprintf(&b, "Exchange %d: %s to %s\n", ex.ID, what, ex.Host)
	fmt.Fprintf(&b, "State: %s | duration: %d ms | started: %s\n",
		ex.State, ex.DurationMS, ex.StartedAt.UTC().Format(time.RFC3339Nano))
	if ex.Error != "" {
		fmt.Fprintf(&b, "Error: %s\n", ex.Error)
	}
	if ex.Stream.Passthrough {
		sni := ex.Stream.SNI
		if sni == "" {
			sni = "none sent"
		}
		fmt.Fprintf(&b, "TLS passthrough (on the passthrough list, not decrypted); SNI: %s\n", sni)
	}
	if dec != nil {
		renderFrames(&b, dec, o)
		o.skipDecoded = dec
	}
	renderMessages(&b, ex, o)
	return b.String()
}

// renderFrames lists the frames a protocol decoder made of the stream,
// with their fields; frames that failed to decode show their raw bytes.
// Like messages, body "request" / "response" picks a direction and the
// payloads share max_body_bytes.
func renderFrames(b *strings.Builder, dec *decode.Result, o renderOptions) {
	proto := func(name string) string {
		if name == "" {
			return "not decoded (no protocol matched)"
		}
		return fmt.Sprintf("protocol %q", name)
	}
	fmt.Fprintf(b, "\n=== Decoded frames ===\nclient → server: %s | server → client: %s\n", proto(dec.Client), proto(dec.Server))
	if dec.Truncated {
		fmt.Fprintf(b, "[only the first %d frames were decoded]\n", decode.MaxFrames)
	}
	if o.part == "none" {
		return
	}
	skip := func(f decode.Frame) bool {
		return o.part == "request" && f.From != capture.FromClient || o.part == "response" && f.From != capture.FromServer
	}
	budget, shown := o.maxBody, 0
	for i, f := range dec.Frames {
		if skip(f) {
			continue
		}
		if shown == maxShownMessages || budget <= 0 {
			more := 0
			for _, r := range dec.Frames[i:] {
				if !skip(r) {
					more++
				}
			}
			fmt.Fprintf(b, "[%d more frames not shown; raise max_body_bytes or narrow body to request / response]\n", more)
			break
		}
		shown++
		arrow := "client → server"
		if f.From == capture.FromServer {
			arrow = "server → client"
		}
		fmt.Fprintf(b, "\nFrame %d +%.3f ms %s, %d bytes at offset %d (message #%d)\n",
			i+1, float64(f.TUS)/1000, arrow, f.Size, f.Offset, f.Message+1)
		for _, fv := range f.Fields {
			text := fieldText(fv, budget)
			budget -= len(text)
			fmt.Fprintf(b, "  %s (%s) = %s\n", fv.Name, fv.Type, text)
		}
		if f.Error != "" {
			fmt.Fprintf(b, "[%s]\n", f.Error)
			if len(f.Data) > 0 {
				b.WriteString(renderBody(f.Data, false, nil, "", budget))
				budget -= len(f.Data)
			}
		} else if len(f.Fields) == 0 && len(f.Data) > 0 {
			// Framing only: the frame is its payload.
			b.WriteString(renderBody(f.Data, false, nil, "", budget))
			budget -= len(f.Data)
		}
	}
}

// fieldText renders one decoded field on a line: numbers as they are,
// strings quoted, json compact, bytes as hex; cut to limit bytes. It works
// from the value's JSON, as the API sent it.
func fieldText(fv decode.FieldValue, limit int) string {
	raw, err := json.Marshal(fv.Value)
	if err != nil {
		return "(unreadable)"
	}
	s := string(raw)
	switch fv.Type {
	case decode.TypeBytes:
		var b []byte
		if json.Unmarshal(raw, &b) == nil {
			s = "0x" + hex.EncodeToString(b)
			if len(b) == 0 {
				s = "(empty)"
			}
		}
	case decode.TypeUint64:
		var v string
		if json.Unmarshal(raw, &v) == nil {
			s = v
		}
	case decode.TypeJSON:
		var buf bytes.Buffer
		if json.Compact(&buf, raw) == nil {
			s = buf.String()
		}
	}
	limit = max(limit, 16)
	if len(s) > limit {
		return fmt.Sprintf("%s… [%d more bytes]", s[:limit], len(s)-limit)
	}
	return s
}

// renderMessages lists a stream's messages: client ones for body
// "request", server ones for "response", none for "none". Each payload is
// rendered like a body; together they stay within max_body_bytes.
func renderMessages(b *strings.Builder, ex *Exchange, o renderOptions) {
	st := ex.Stream
	fmt.Fprintf(b, "\n=== Messages ===\nclient → server: %d messages, %d bytes | server → client: %d messages, %d bytes\n",
		st.ClientMessages, st.ClientBytes, st.ServerMessages, st.ServerBytes)
	if ex.MessagesTruncated {
		b.WriteString("[only the first messages / bytes were captured (--message-cap, --body-cap); the counts above cover everything]\n")
	}
	if st.Passthrough || o.part == "none" {
		return
	}
	if d := o.skipDecoded; d != nil {
		// The frames above already show these bytes.
		if d.Client != "" && d.Server != "" {
			b.WriteString("[raw messages left out: the decoded frames above show their bytes]\n")
			return
		}
		dir := capture.FromClient
		if d.Server != "" {
			dir = capture.FromServer
		}
		fmt.Fprintf(b, "[raw %s messages left out: the decoded frames above show their bytes]\n", dir)
		part := o.part
		switch {
		case part == "both" || part == "":
			if dir == capture.FromClient {
				o.part = "response"
			} else {
				o.part = "request"
			}
		case part == "request" && dir == capture.FromClient, part == "response" && dir == capture.FromServer:
			return
		}
	}
	budget := o.maxBody
	shown := 0
	skip := func(m capture.Message) bool {
		return o.part == "request" && m.From != capture.FromClient || o.part == "response" && m.From != capture.FromServer
	}
	for i, m := range ex.Messages {
		if skip(m) {
			continue
		}
		if shown == maxShownMessages || budget <= 0 {
			// Count only what body would have listed, not the other direction.
			more := 0
			for _, r := range ex.Messages[i:] {
				if !skip(r) {
					more++
				}
			}
			fmt.Fprintf(b, "[%d more captured messages not shown; raise max_body_bytes or narrow body to request / response]\n", more)
			break
		}
		shown++
		arrow := "client → server"
		if m.From == capture.FromServer {
			arrow = "server → client"
		}
		typ := ""
		if m.Type != "" {
			typ = " " + m.Type
		}
		flags := ""
		if m.Compressed {
			flags += ", inflated"
		}
		if m.Truncated || len(m.Data) < m.Size {
			flags += fmt.Sprintf(", %d bytes captured", len(m.Data))
		}
		fmt.Fprintf(b, "\n#%d +%.3f ms %s%s, %d bytes%s\n", i+1, float64(m.TUS)/1000, arrow, typ, m.Size, flags)
		if m.Error != "" {
			fmt.Fprintf(b, "[%s]\n", m.Error)
		}
		if len(m.Data) == 0 {
			continue
		}
		text := renderBody(m.Data, false, nil, "", budget)
		budget -= len(m.Data)
		b.WriteString(text)
	}
}

func writeHeaders(b *strings.Builder, h capture.Header) {
	if len(h) == 0 {
		b.WriteString("(none)\n")
		return
	}
	// The API does not keep the order between header names; sort by name for
	// a stable view, keeping repeated values in their received order.
	hs := append(capture.Header(nil), h...)
	sort.SliceStable(hs, func(i, j int) bool { return strings.ToLower(hs[i][0]) < strings.ToLower(hs[j][0]) })
	for _, kv := range hs {
		fmt.Fprintf(b, "%s: %s\n", kv[0], kv[1])
	}
}

// renderBody turns a captured body into agent-readable text: decoded if it
// had a Content-Encoding, pretty-printed if JSON, a hex preview if binary,
// and never longer than max bytes (plus notes).
func renderBody(raw []byte, captureTruncated bool, dec *capture.DecodedBody, contentType string, max int) string {
	var notes []string
	body := raw
	if dec != nil {
		switch {
		case len(dec.Body) > 0:
			body = dec.Body
			notes = append(notes, fmt.Sprintf("decoded from Content-Encoding %q (%d bytes captured on the wire)", dec.Encoding, len(raw)))
			if dec.Error != "" {
				notes = append(notes, fmt.Sprintf("decoding stopped early (%s); this is what was recovered", dec.Error))
			}
			if dec.Truncated {
				notes = append(notes, "decoded output stopped at the API's 8 MiB decode cap")
			}
		case dec.Error != "":
			notes = append(notes, fmt.Sprintf("could not undo Content-Encoding %q (%s); showing the raw captured bytes", dec.Encoding, dec.Error))
		}
	}
	if len(body) == 0 {
		return "(empty)\n"
	}
	if captureTruncated {
		notes = append(notes, fmt.Sprintf("the capture is incomplete: the real body was longer than the %d bytes Peeling Machine stored (--body-cap)", len(raw)))
	}

	var b strings.Builder
	desc := fmt.Sprintf("%d bytes", len(body))
	if contentType != "" {
		desc += ", " + contentType
	}

	if isText(body) {
		text := string(body)
		pretty := false
		if looksJSON(contentType, body) {
			var buf bytes.Buffer
			if json.Indent(&buf, body, "", "  ") == nil {
				text, pretty = buf.String(), true
			}
		}
		if pretty {
			desc += ", JSON pretty-printed"
		}
		fmt.Fprintf(&b, "(%s)\n", desc)
		for _, n := range notes {
			fmt.Fprintf(&b, "[%s]\n", n)
		}
		shown := text
		if len(text) > max {
			shown = cutUTF8(text, max)
		}
		b.WriteString(shown)
		if !strings.HasSuffix(shown, "\n") {
			b.WriteByte('\n')
		}
		if len(shown) < len(text) {
			what := "body"
			if pretty {
				what = "pretty-printed body"
			}
			fmt.Fprintf(&b, "[truncated: showing the first %d of %d bytes of the %s; call again with a larger max_body_bytes (up to %d) to see more]\n",
				len(shown), len(text), what, MaxMaxBodyBytes)
		}
		return b.String()
	}

	n := min(len(body), hexPreviewBytes, max)
	fmt.Fprintf(&b, "(%s, binary)\n", desc)
	for _, note := range notes {
		fmt.Fprintf(&b, "[%s]\n", note)
	}
	b.WriteString(hex.Dump(body[:n]))
	if n < len(body) {
		fmt.Fprintf(&b, "[binary body: hex dump of the first %d of %d bytes]\n", n, len(body))
	}
	return b.String()
}

// isText reports whether body is UTF-8 text: valid UTF-8 (a rune cut by the
// capture cap at the very end is allowed) without NUL bytes or many other
// control characters.
func isText(body []byte) bool {
	if bytes.IndexByte(body, 0) >= 0 {
		return false
	}
	check := body
	for i := 0; i < utf8.UTFMax-1 && len(check) > 0 && !utf8.Valid(check); i++ {
		check = check[:len(check)-1]
	}
	if !utf8.Valid(check) {
		return false
	}
	ctrl := 0
	for _, c := range check {
		if c < 0x20 && c != '\n' && c != '\r' && c != '\t' && c != '\f' && c != 0x1b {
			ctrl++
		}
	}
	return ctrl*100 <= len(check) // at most 1%
}

func looksJSON(contentType string, body []byte) bool {
	if strings.Contains(strings.ToLower(contentType), "json") && !strings.Contains(strings.ToLower(contentType), "ndjson") &&
		!strings.Contains(strings.ToLower(contentType), "jsonl") && !strings.Contains(strings.ToLower(contentType), "json-seq") {
		return true
	}
	t := bytes.TrimSpace(body)
	return len(t) > 0 && (t[0] == '{' || t[0] == '[')
}

// cutUTF8 returns s cut to at most n bytes without splitting a rune.
func cutUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
