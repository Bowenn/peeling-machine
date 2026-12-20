// Package har converts captured exchanges to and from HAR 1.2 (HTTP
// Archive, http://www.softwareishard.com/blog/har-12-spec/), the format
// browser devtools and most HTTP tools import and export.
//
// Bodies follow the spec: response content is the decoded body (text, or
// base64 with encoding "base64" when it is not UTF-8 text), with
// Content-Encoding undone when that worked. Peeling Machine adds a few
// custom fields (the spec allows names starting with "_"):
//
//   - request.postData._encoding "base64": the body is binary (HAR 1.2 has no
//     encoding for postData).
//   - postData._truncated / content._truncated: only the first bytes of a
//     longer body were captured (the --body-cap).
//   - content._contentEncoded: decoding failed, so text is the body as it
//     came over the wire, still compressed.
//   - response._error: the upstream round trip failed (as in Chrome's HARs).
//   - entry._peelingMachine: the capture's id, state, replay link, rewrite
//     hits and breakpoint holds.
//   - entry._resourceType "websocket" and entry._webSocketMessages: a
//     WebSocket's frames, in the form Chrome's devtools write (and read)
//     them, with a ws:// or wss:// request URL. Import reads them back.
//
// HAR describes HTTP: raw TCP streams and UDP flows have no entry.
package har

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bowen/peeling-machine/internal/capture"
)

// Version is the HAR version written.
const Version = "1.2"

// File is a whole HAR document.
type File struct {
	Log Log `json:"log"`
}

// Log is the HAR root object.
type Log struct {
	Version string          `json:"version"`
	Creator Creator         `json:"creator"`
	Browser *Creator        `json:"browser,omitempty"`
	Pages   json.RawMessage `json:"pages,omitempty"`
	Entries []Entry         `json:"entries"`
	Comment string          `json:"comment,omitempty"`
}

// Creator names the tool that wrote the file.
type Creator struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Comment string `json:"comment,omitempty"`
}

// Entry is one request / response pair.
type Entry struct {
	Pageref         string   `json:"pageref,omitempty"`
	StartedDateTime string   `json:"startedDateTime"`
	Time            float64  `json:"time"`
	Request         Request  `json:"request"`
	Response        Response `json:"response"`
	Cache           Cache    `json:"cache"`
	Timings         Timings  `json:"timings"`
	ServerIPAddress string   `json:"serverIPAddress,omitempty"`
	Connection      string   `json:"connection,omitempty"`
	Comment         string   `json:"comment,omitempty"`
	PM              *PMInfo  `json:"_peelingMachine,omitempty"`
	// ResourceType and WebSocketMessages are Chrome's fields for a
	// WebSocket ("websocket" and its frames). WebSocketMessages is a
	// pointer so an empty list (a socket with no frames) is told apart
	// from none.
	ResourceType      string       `json:"_resourceType,omitempty"`
	WebSocketMessages *[]WSMessage `json:"_webSocketMessages,omitempty"`
}

// WSMessage is a WebSocket frame as Chrome's HAR writes it. Data is the
// text of a text frame and base64 for any other opcode.
type WSMessage struct {
	Type   string  `json:"type"`   // "send" (client) | "receive" (server)
	Time   float64 `json:"time"`   // Unix time, seconds
	Opcode int     `json:"opcode"` // 1 text, 2 binary, 8 close, 9 ping, 10 pong
	Data   string  `json:"data"`
	// Peeling Machine's: the captured data is shorter than the frame.
	Truncated bool `json:"_truncated,omitempty"`
	Size      int  `json:"_size,omitempty"`
}

// PMInfo is what a HAR entry cannot say about a capture.
type PMInfo struct {
	ID       uint64               `json:"id"`
	State    string               `json:"state,omitempty"`
	ReplayOf uint64               `json:"replay_of,omitempty"`
	Imported bool                 `json:"imported,omitempty"`
	Rewrites []capture.RewriteHit `json:"rewrites,omitempty"`
	Holds    []capture.HoldRecord `json:"holds,omitempty"`
}

type Request struct {
	Method      string      `json:"method"`
	URL         string      `json:"url"`
	HTTPVersion string      `json:"httpVersion"`
	Cookies     []Cookie    `json:"cookies"`
	Headers     []NameValue `json:"headers"`
	QueryString []NameValue `json:"queryString"`
	PostData    *PostData   `json:"postData,omitempty"`
	HeadersSize int64       `json:"headersSize"`
	BodySize    int64       `json:"bodySize"`
	Comment     string      `json:"comment,omitempty"`
}

type Response struct {
	Status      int         `json:"status"`
	StatusText  string      `json:"statusText"`
	HTTPVersion string      `json:"httpVersion"`
	Cookies     []Cookie    `json:"cookies"`
	Headers     []NameValue `json:"headers"`
	Content     Content     `json:"content"`
	RedirectURL string      `json:"redirectURL"`
	HeadersSize int64       `json:"headersSize"`
	BodySize    int64       `json:"bodySize"`
	Comment     string      `json:"comment,omitempty"`
	Error       string      `json:"_error,omitempty"`
}

type NameValue struct {
	Name    string `json:"name"`
	Value   string `json:"value"`
	Comment string `json:"comment,omitempty"`
}

type Cookie struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	Path     string `json:"path,omitempty"`
	Domain   string `json:"domain,omitempty"`
	Expires  string `json:"expires,omitempty"`
	HTTPOnly bool   `json:"httpOnly,omitempty"`
	Secure   bool   `json:"secure,omitempty"`
	Comment  string `json:"comment,omitempty"`
}

type PostData struct {
	MimeType  string  `json:"mimeType"`
	Params    []Param `json:"params,omitempty"`
	Text      string  `json:"text"`
	Comment   string  `json:"comment,omitempty"`
	Encoding  string  `json:"_encoding,omitempty"`
	Truncated bool    `json:"_truncated,omitempty"`
}

type Param struct {
	Name        string `json:"name"`
	Value       string `json:"value,omitempty"`
	FileName    string `json:"fileName,omitempty"`
	ContentType string `json:"contentType,omitempty"`
	Comment     string `json:"comment,omitempty"`
}

type Content struct {
	Size           int64  `json:"size"`
	Compression    int64  `json:"compression,omitempty"`
	MimeType       string `json:"mimeType"`
	Text           string `json:"text,omitempty"`
	Encoding       string `json:"encoding,omitempty"`
	Comment        string `json:"comment,omitempty"`
	Truncated      bool   `json:"_truncated,omitempty"`
	ContentEncoded bool   `json:"_contentEncoded,omitempty"`
}

type Cache struct {
	Comment string `json:"comment,omitempty"`
}

// Timings: send, wait and receive are required; -1 means not applicable.
type Timings struct {
	Blocked float64 `json:"blocked"`
	DNS     float64 `json:"dns"`
	Connect float64 `json:"connect"`
	Send    float64 `json:"send"`
	Wait    float64 `json:"wait"`
	Receive float64 `json:"receive"`
	SSL     float64 `json:"ssl"`
	Comment string  `json:"comment,omitempty"`
}

// timeLayout is ISO 8601 with milliseconds, as browsers write it.
const timeLayout = "2006-01-02T15:04:05.000Z07:00"

// maxDecoded bounds a decoded response body on export (a small compressed
// capture can expand a lot).
const maxDecoded = 64 << 20

// FromExchange converts a capture to a HAR entry.
func FromExchange(ex *capture.Exchange) Entry {
	scheme := ex.Scheme
	if scheme == "" {
		scheme = "http"
	}
	rawURL := scheme + "://" + ex.Host + ex.Path
	e := Entry{
		StartedDateTime: ex.StartedAt.UTC().Format(timeLayout),
		Time:            float64(ex.DurationMS),
		Request: Request{
			Method:      ex.Method,
			URL:         rawURL,
			HTTPVersion: "HTTP/1.1",
			Cookies:     requestCookies(ex.ReqHeaders),
			Headers:     nameValues(ex.ReqHeaders),
			QueryString: queryString(ex.Path),
			HeadersSize: -1,
			BodySize:    bodySize(ex.ReqBody, ex.ReqTruncated, ex.ReqHeaders),
		},
		Response: Response{
			Status:      ex.Status,
			StatusText:  http.StatusText(ex.Status),
			HTTPVersion: "HTTP/1.1",
			Cookies:     responseCookies(ex.RespHeaders),
			Headers:     nameValues(ex.RespHeaders),
			RedirectURL: ex.RespHeaders.Get("Location"),
			HeadersSize: -1,
			BodySize:    bodySize(ex.RespBody, ex.RespTruncated, ex.RespHeaders),
			Error:       ex.Error,
		},
		Timings: Timings{Blocked: -1, DNS: -1, Connect: -1, SSL: -1, Wait: float64(ex.DurationMS)},
		PM: &PMInfo{
			ID:       ex.ID,
			State:    ex.State,
			ReplayOf: ex.ReplayOf,
			Imported: ex.Imported,
			Rewrites: ex.Rewrites,
			Holds:    ex.Holds,
		},
	}
	if ex.Status == 0 {
		e.Response.HTTPVersion = ""
		e.Response.BodySize = -1
	}
	if len(ex.ReqBody) > 0 {
		pd := &PostData{MimeType: ex.ReqHeaders.Get("Content-Type"), Truncated: ex.ReqTruncated}
		pd.Text, pd.Encoding = encodeText(ex.ReqBody)
		if ex.ReqTruncated {
			pd.Comment = truncatedNote(len(ex.ReqBody))
		}
		e.Request.PostData = pd
	}
	e.Response.Content = content(ex)
	if ex.State != capture.StateDone && ex.State != "" {
		e.Comment = "still " + ex.State + " when exported"
	}
	if capture.KindOf(ex) == capture.KindWS {
		addWebSocket(&e, ex)
	}
	return e
}

// Exportable reports whether ex has a HAR entry: tcp and udp do not.
func Exportable(ex *capture.Exchange) bool {
	k := capture.KindOf(ex)
	return k == capture.KindHTTP || k == capture.KindWS
}

var wsOpcodes = map[string]int{"text": 1, "binary": 2, "close": 8, "ping": 9, "pong": 10}

// addWebSocket writes a ws exchange the way Chrome does: a ws(s):// URL,
// _resourceType and its frames in _webSocketMessages.
func addWebSocket(e *Entry, ex *capture.Exchange) {
	if strings.HasPrefix(e.Request.URL, "https://") {
		e.Request.URL = "wss://" + strings.TrimPrefix(e.Request.URL, "https://")
	} else if strings.HasPrefix(e.Request.URL, "http://") {
		e.Request.URL = "ws://" + strings.TrimPrefix(e.Request.URL, "http://")
	}
	e.ResourceType = "websocket"
	msgs := make([]WSMessage, 0, len(ex.Messages))
	start := float64(ex.StartedAt.UnixNano()) / 1e9
	for _, m := range ex.Messages {
		op, ok := wsOpcodes[m.Type]
		if !ok {
			op = 2
		}
		wm := WSMessage{Type: "receive", Time: start + float64(m.TUS)/1e6, Opcode: op}
		if m.From == capture.FromClient {
			wm.Type = "send"
		}
		data := m.Data
		if op == 1 && (m.Truncated || len(data) < m.Size) {
			// The capture cap can cut a text frame inside a character;
			// drop the partial one so the frame stays text (import reads
			// a text frame's data as text, not base64).
			data = trimPartialRune(data)
		}
		if op == 1 && utf8.Valid(data) {
			wm.Data = string(data)
		} else {
			wm.Data = base64.StdEncoding.EncodeToString(m.Data)
		}
		if m.Truncated || len(m.Data) < m.Size {
			wm.Truncated, wm.Size = true, m.Size
		}
		msgs = append(msgs, wm)
	}
	e.WebSocketMessages = &msgs
	if ex.MessagesTruncated {
		e.Comment = strings.TrimSpace(e.Comment + " (only the first WebSocket messages were captured)")
	}
}

// trimPartialRune drops an incomplete UTF-8 sequence at the end of b.
func trimPartialRune(b []byte) []byte {
	for i := len(b) - 1; i >= 0 && i >= len(b)-utf8.UTFMax; i-- {
		if utf8.RuneStart(b[i]) {
			if !utf8.FullRune(b[i:]) {
				return b[:i]
			}
			break
		}
	}
	return b
}

func truncatedNote(n int) string {
	return fmt.Sprintf("only the first %d bytes of a longer body were captured", n)
}

func content(ex *capture.Exchange) Content {
	c := Content{MimeType: ex.RespHeaders.Get("Content-Type"), Truncated: ex.RespTruncated}
	body := ex.RespBody
	// All Content-Encoding lines, joined, as the detail endpoint's
	// ?decode=1 reads them.
	if ce := strings.Join(ex.RespHeaders.Values("Content-Encoding"), ", "); len(body) > 0 && capture.HasContentCoding(ce) {
		dec, cut, err := capture.DecodeBody(ce, body, maxDecoded)
		switch {
		case err == nil:
			c.Compression = int64(len(dec) - len(body))
			body = dec
			if cut {
				c.Truncated = true
			}
		case ex.RespTruncated && len(dec) > 0:
			// A capture cut at the cap decodes only part-way: keep what
			// was recovered, decoded, and say it is partial.
			body = dec
		default:
			c.ContentEncoded = true
			c.Comment = "could not undo Content-Encoding " + ce + ": " + err.Error() + "; text is the encoded body"
		}
	}
	c.Size = int64(len(body))
	c.Text, c.Encoding = encodeText(body)
	if c.Truncated && c.Comment == "" {
		c.Comment = truncatedNote(len(ex.RespBody))
	}
	return c
}

// encodeText returns b as text when it is printable UTF-8, else as base64
// with encoding "base64".
func encodeText(b []byte) (string, string) {
	if isText(b) {
		return string(b), ""
	}
	return base64.StdEncoding.EncodeToString(b), "base64"
}

// isText: valid UTF-8 without control bytes other than tab, CR, LF, FF.
func isText(b []byte) bool {
	if !utf8.Valid(b) {
		return false
	}
	for _, c := range b {
		if c < 0x20 && c != '\t' && c != '\n' && c != '\r' && c != '\f' {
			return false
		}
		if c == 0x7f {
			return false
		}
	}
	return true
}

func bodySize(b []byte, truncated bool, h capture.Header) int64 {
	if !truncated {
		return int64(len(b))
	}
	if n, err := strconv.ParseInt(h.Get("Content-Length"), 10, 64); err == nil && n >= 0 {
		return n
	}
	return -1
}

func nameValues(h capture.Header) []NameValue {
	out := make([]NameValue, 0, len(h))
	for _, kv := range h {
		out = append(out, NameValue{Name: kv[0], Value: kv[1]})
	}
	return out
}

// queryString splits the query of a request URI in order, keeping
// duplicates; undecodable parts stay as they are.
func queryString(path string) []NameValue {
	out := []NameValue{}
	_, q, ok := strings.Cut(path, "?")
	if !ok {
		return out
	}
	for part := range strings.SplitSeq(q, "&") {
		if part == "" {
			continue
		}
		k, v, _ := strings.Cut(part, "=")
		if dk, err := url.QueryUnescape(k); err == nil {
			k = dk
		}
		if dv, err := url.QueryUnescape(v); err == nil {
			v = dv
		}
		out = append(out, NameValue{Name: k, Value: v})
	}
	return out
}

func requestCookies(h capture.Header) []Cookie {
	out := []Cookie{}
	for _, kv := range h {
		if !strings.EqualFold(kv[0], "Cookie") {
			continue
		}
		cs, err := http.ParseCookie(kv[1])
		if err != nil {
			continue
		}
		for _, c := range cs {
			out = append(out, Cookie{Name: c.Name, Value: c.Value})
		}
	}
	return out
}

func responseCookies(h capture.Header) []Cookie {
	out := []Cookie{}
	for _, kv := range h {
		if !strings.EqualFold(kv[0], "Set-Cookie") {
			continue
		}
		c, err := http.ParseSetCookie(kv[1])
		if err != nil {
			continue
		}
		hc := Cookie{Name: c.Name, Value: c.Value, Path: c.Path, Domain: c.Domain, HTTPOnly: c.HttpOnly, Secure: c.Secure}
		if !c.Expires.IsZero() {
			hc.Expires = c.Expires.UTC().Format(timeLayout)
		}
		out = append(out, hc)
	}
	return out
}

// ErrSkip marks an entry that cannot become a capture (not http(s), no
// host, an undecodable body). Import skips it and reports why.
var ErrSkip = errors.New("skipped")

// ToExchange converts an entry to a finished capture, ready for
// capture.Store.Insert. The entry's own id (_peelingMachine.id) is returned
// separately, so an import can keep replay links within one file. Bodies are
// not capped here.
func ToExchange(e *Entry) (ex *capture.Exchange, origID uint64, err error) {
	u, err := url.Parse(e.Request.URL)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: url %q: %v", ErrSkip, e.Request.URL, err)
	}
	ws := e.WebSocketMessages != nil && (u.Scheme == "ws" || u.Scheme == "wss")
	switch {
	case ws && u.Scheme == "ws":
		u.Scheme = "http"
	case ws:
		u.Scheme = "https"
	case u.Scheme != "http" && u.Scheme != "https":
		return nil, 0, fmt.Errorf("%w: url %q is not http or https", ErrSkip, e.Request.URL)
	}
	if u.Host == "" {
		return nil, 0, fmt.Errorf("%w: url %q has no host", ErrSkip, e.Request.URL)
	}
	started, err := parseTime(e.StartedDateTime)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: startedDateTime %q: %v", ErrSkip, e.StartedDateTime, err)
	}
	method := strings.ToUpper(strings.TrimSpace(e.Request.Method))
	if method == "" {
		method = http.MethodGet
	}
	if !validToken(method) {
		return nil, 0, fmt.Errorf("%w: invalid method %q", ErrSkip, e.Request.Method)
	}
	ex = &capture.Exchange{
		StartedAt:  started.UTC(),
		Scheme:     u.Scheme,
		Method:     method,
		Host:       u.Host,
		Path:       u.RequestURI(),
		ReqHeaders: headers(e.Request.Headers),
		Status:     e.Response.Status,
		Error:      e.Response.Error,
	}
	if ex.Status < 0 || ex.Status > 999 {
		ex.Status = 0
	}
	if e.Time > 0 && !math.IsInf(e.Time, 0) && !math.IsNaN(e.Time) {
		ex.DurationMS = int64(math.Round(min(e.Time, math.MaxInt32)))
	}
	if pd := e.Request.PostData; pd != nil {
		ex.ReqTruncated = pd.Truncated
		switch {
		case pd.Text != "":
			if ex.ReqBody, err = decodeText(pd.Text, pd.Encoding); err != nil {
				return nil, 0, fmt.Errorf("%w: request body: %v", ErrSkip, err)
			}
		case len(pd.Params) > 0:
			v := url.Values{}
			for _, p := range pd.Params {
				v.Add(p.Name, p.Value)
			}
			ex.ReqBody = []byte(v.Encode())
		}
	}
	c := &e.Response.Content
	if c.Text != "" {
		if ex.RespBody, err = decodeText(c.Text, c.Encoding); err != nil {
			return nil, 0, fmt.Errorf("%w: response body: %v", ErrSkip, err)
		}
	}
	ex.RespTruncated = c.Truncated
	ex.RespHeaders = headers(e.Response.Headers)
	if len(ex.RespBody) > 0 && !c.ContentEncoded {
		// HAR content is the decoded body: a Content-Encoding header kept
		// next to it would make readers try to decode it again.
		ex.RespHeaders = without(ex.RespHeaders, "Content-Encoding")
	}
	if pm := e.PM; pm != nil {
		origID = pm.ID
		ex.ReplayOf = pm.ReplayOf
		ex.Rewrites = pm.Rewrites
		ex.Holds = pm.Holds
	}
	if ws {
		readWebSocket(ex, *e.WebSocketMessages)
	}
	return ex, origID, nil
}

var wsOpNames = map[int]string{1: "text", 2: "binary", 8: "close", 9: "ping", 10: "pong"}

// readWebSocket turns Chrome-style frames into a ws exchange's messages.
// Data that is not valid base64 (for a non-text frame) is kept as text.
func readWebSocket(ex *capture.Exchange, msgs []WSMessage) {
	ex.Kind = capture.KindWS
	start := float64(ex.StartedAt.UnixNano()) / 1e9
	for _, wm := range msgs {
		m := capture.Message{From: capture.FromServer, Type: wsOpNames[wm.Opcode]}
		if m.Type == "" {
			m.Type = fmt.Sprintf("opcode-%d", wm.Opcode)
		}
		if wm.Type == "send" {
			m.From = capture.FromClient
		}
		m.Data = []byte(wm.Data)
		if wm.Opcode != 1 {
			if b, err := base64.StdEncoding.DecodeString(wm.Data); err == nil {
				m.Data = b
			}
		}
		m.Size = len(m.Data)
		if wm.Truncated && wm.Size > m.Size {
			m.Size, m.Truncated = wm.Size, true
		}
		if t := (wm.Time - start) * 1e6; t > 0 && !math.IsInf(t, 0) && !math.IsNaN(t) {
			m.TUS = int64(min(t, math.MaxInt64/2))
		}
		if len(m.Data) == 0 {
			m.Data = nil
		}
		ex.Messages = append(ex.Messages, m)
		if m.From == capture.FromClient {
			ex.Stream.ClientMessages++
			ex.Stream.ClientBytes += int64(m.Size)
		} else {
			ex.Stream.ServerMessages++
			ex.Stream.ServerBytes += int64(m.Size)
		}
	}
}

// decodeText reads a body back. "base64" is HAR's content encoding; any
// other value is refused rather than guessed.
func decodeText(text, encoding string) ([]byte, error) {
	switch strings.ToLower(encoding) {
	case "":
		return []byte(text), nil
	case "base64":
		b, err := base64.StdEncoding.DecodeString(text)
		if err != nil {
			// Some writers drop the padding or wrap lines.
			b, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(strings.Join(strings.Fields(text), ""), "="))
		}
		return b, err
	}
	return nil, fmt.Errorf("unknown encoding %q", encoding)
}

func parseTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999Z0700", "2006-01-02T15:04:05.999999999"} {
		if t, err := time.Parse(layout, s); err == nil {
			if t.Before(minTime) || t.After(maxTime) {
				return time.Time{}, errors.New("year out of range (1678 to 2262)")
			}
			return t, nil
		}
	}
	return time.Time{}, errors.New("want an ISO 8601 date-time")
}

// Start times are kept and searched as Unix nanoseconds (the SQLite store's
// started_ns), which hold years 1678 to 2262 only.
var (
	minTime = time.Unix(0, math.MinInt64)
	maxTime = time.Unix(0, math.MaxInt64)
)

// headers converts HAR headers, leaving out HTTP/2 pseudo-headers
// (":authority", …) and anything that is not a valid header line, so a
// replay of the import cannot smuggle header lines.
func headers(nvs []NameValue) capture.Header {
	out := make(capture.Header, 0, len(nvs))
	for _, nv := range nvs {
		if !validToken(nv.Name) || !validValue(nv.Value) {
			continue
		}
		out = append(out, [2]string{nv.Name, nv.Value})
	}
	return out
}

func without(h capture.Header, name string) capture.Header {
	out := h[:0:0]
	for _, kv := range h {
		if !strings.EqualFold(kv[0], name) {
			out = append(out, kv)
		}
	}
	return out
}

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

func validValue(v string) bool {
	for i := 0; i < len(v); i++ {
		if c := v[i]; (c < ' ' && c != '\t') || c == 0x7f {
			return false
		}
	}
	return true
}

// Writer streams a HAR document: the log header, entries one at a time,
// then the closing brackets. Nothing is buffered beyond one entry.
type Writer struct {
	w   io.Writer
	n   int
	buf bytes.Buffer
	enc *json.Encoder
}

// NewWriter writes the start of a HAR log to w.
func NewWriter(w io.Writer, creator Creator, comment string) (*Writer, error) {
	hw := &Writer{w: w}
	hw.enc = json.NewEncoder(&hw.buf)
	hw.enc.SetEscapeHTML(false)
	head := struct {
		Version string  `json:"version"`
		Creator Creator `json:"creator"`
		Comment string  `json:"comment,omitempty"`
	}{Version, creator, comment}
	b, err := json.Marshal(head)
	if err != nil {
		return nil, err
	}
	// {"log":{...head fields..., "entries":[
	if _, err := fmt.Fprintf(w, "{\"log\":%s,\"entries\":[\n", b[:len(b)-1]); err != nil {
		return nil, err
	}
	return hw, nil
}

// Write appends one entry.
func (hw *Writer) Write(e *Entry) error {
	hw.buf.Reset()
	if hw.n > 0 {
		hw.buf.WriteString(",")
	}
	if err := hw.enc.Encode(e); err != nil {
		return err
	}
	hw.n++
	_, err := hw.w.Write(hw.buf.Bytes())
	return err
}

// Count is the number of entries written.
func (hw *Writer) Count() int { return hw.n }

// Close ends the document.
func (hw *Writer) Close() error {
	_, err := io.WriteString(hw.w, "]}}\n")
	return err
}
