// Package mcp is the `peeling-machine mcp` subcommand: a Model Context
// Protocol server on stdio that lets an agent read the traffic a running
// Peeling Machine has captured. It is a client of the HTTP API in
// docs/api.md (with the Track 0 bearer token) and never starts a proxy.
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"syscall"

	"github.com/bowen/peeling-machine/internal/capture"
	"github.com/bowen/peeling-machine/internal/decode"
)

// Exchange is the API's Exchange object (docs/api.md, "Data model").
type Exchange = capture.Exchange

// Detail is GET /api/exchanges/{id}?decode=1: the exchange plus its bodies
// with Content-Encoding undone, when there was one.
type Detail struct {
	Exchange
	ReqDecoded  *capture.DecodedBody `json:"req_decoded,omitempty"`
	RespDecoded *capture.DecodedBody `json:"resp_decoded,omitempty"`
	// Decoded is a tcp exchange's frames, decoded by the instance's
	// protocol decoders (docs/protocols.md); nil when none matched.
	Decoded *decode.Result `json:"decoded,omitempty"`
}

// Event is one frame of GET /api/stream?live=1.
type Event struct {
	Kind     string // "exchange_started" | "exchange_updated" | "exchange"
	Exchange Exchange
}

// ErrNotFound is returned for an id that is not (or no longer) captured.
var ErrNotFound = errors.New("exchange not found (never captured, evicted from the in-memory buffer, removed by retention, or cleared)")

// errNoServerSearch: the instance predates server-side search (A4).
var errNoServerSearch = errors.New("server-side search not supported")

// Client talks to a running Peeling Machine API.
type Client struct {
	BaseURL *url.URL
	// Token returns the bearer token for each request. Reading it per request
	// lets a rotated token (delete the file, restart the instance) take
	// effect without restarting the MCP server.
	Token func() (string, error)
	HTTP  *http.Client
}

// NewClient parses apiURL ("http://127.0.0.1:9090" or a bare
// "127.0.0.1:9090") and returns a client that sends token() as the bearer.
func NewClient(apiURL string, token func() (string, error)) (*Client, error) {
	s := strings.TrimSpace(apiURL)
	if s == "" {
		return nil, errors.New("empty API URL")
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return nil, fmt.Errorf("API URL %q: %w", apiURL, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		return nil, fmt.Errorf("API URL %q: want http://host:port", apiURL)
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawQuery, u.Fragment = "", ""
	// No proxy from the environment: HTTP_PROXY could send the bearer token
	// through another proxy (or through Peeling Machine itself, which would
	// record it) when the API is not on loopback.
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	return &Client{BaseURL: u, Token: token, HTTP: &http.Client{Transport: tr}}, nil
}

// TokenFile returns a token source that reads path on every call: the same
// file `peeling-machine api token` prints (<ca-dir>/api-token). It never
// creates the file; the running instance does that on its first start.
func TokenFile(path string) func() (string, error) {
	return func() (string, error) {
		b, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("no API token at %s: start Peeling Machine once (it creates the token), or pass --ca-dir for the directory it uses", path)
		}
		if err != nil {
			return "", fmt.Errorf("read API token: %w", err)
		}
		t := strings.TrimSpace(string(b))
		if t == "" {
			return "", fmt.Errorf("API token file %s is empty", path)
		}
		return t, nil
	}
}

// StaticToken returns a token source for a token given directly (env var).
func StaticToken(t string) func() (string, error) {
	return func() (string, error) { return t, nil }
}

func (c *Client) endpoint(p string, q url.Values) string {
	u := *c.BaseURL
	u.Path += p
	u.RawQuery = q.Encode()
	return u.String()
}

func (c *Client) do(ctx context.Context, p string, q url.Values, accept string) (*http.Response, error) {
	token, err := c.Token()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint(p, q), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", accept)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, c.unreachable(err)
	}
	if resp.StatusCode == http.StatusOK {
		return resp, nil
	}
	defer resp.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return nil, fmt.Errorf("the Peeling Machine at %s rejected the API token (401). The token must come from the --ca-dir the running instance uses; check `peeling-machine api token --ca-dir …` or set PEELING_MACHINE_API_TOKEN", c.BaseURL)
	case http.StatusForbidden:
		return nil, fmt.Errorf("the Peeling Machine at %s refused the request (403: %s). Use a loopback or IP address in --api-url", c.BaseURL, strings.TrimSpace(string(msg)))
	case http.StatusNotFound:
		return nil, ErrNotFound
	}
	return nil, fmt.Errorf("%s %s: %s: %s", req.Method, p, resp.Status, strings.TrimSpace(string(msg)))
}

func (c *Client) unreachable(err error) error {
	hint := ""
	if errors.Is(err, syscall.ECONNREFUSED) {
		hint = " Nothing is listening there."
	}
	return fmt.Errorf("cannot reach Peeling Machine at %s: is it running (`peeling-machine`), and is --api-url right?%s (%v)", c.BaseURL, hint, err)
}

func (c *Client) getJSON(ctx context.Context, p string, q url.Values, v any) error {
	resp, err := c.do(ctx, p, q, "application/json")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		return fmt.Errorf("decode %s: %w", p, err)
	}
	return nil
}

// Ping checks that the instance is up and accepts the token.
func (c *Client) Ping(ctx context.Context) error {
	var out struct {
		Exchanges []json.RawMessage `json:"exchanges"`
	}
	return c.getJSON(ctx, "/api/exchanges", url.Values{"limit": {"1"}}, &out)
}

// listAll is larger than any store; the API returns what it has.
const listAll = 1 << 30

// List returns every captured exchange, newest first (clientSearch only).
func (c *Client) List(ctx context.Context) ([]Exchange, error) {
	var out struct {
		Exchanges []Exchange `json:"exchanges"`
	}
	if err := c.getJSON(ctx, "/api/exchanges", url.Values{"limit": {strconv.Itoa(listAll)}}, &out); err != nil {
		return nil, err
	}
	return out.Exchanges, nil
}

// Search runs the server-side search (GET /api/exchanges with the filter
// as query parameters). It returns errNoServerSearch when the instance
// answers without "total", i.e. ignored the filter.
func (c *Client) Search(ctx context.Context, r SearchRequest) ([]Exchange, int, error) {
	q := r.Filter.Values()
	limit := r.Limit
	if limit <= 0 {
		limit = listAll
	}
	q.Set("limit", strconv.Itoa(limit))
	if r.BeforeID > 0 {
		q.Set("before_id", strconv.FormatUint(r.BeforeID, 10))
	}
	if r.AfterID > 0 {
		q.Set("after_id", strconv.FormatUint(r.AfterID, 10))
	}
	if r.NoBodies {
		q.Set("bodies", "0")
	}
	var out struct {
		Exchanges []Exchange `json:"exchanges"`
		Total     *int       `json:"total"`
	}
	if err := c.getJSON(ctx, "/api/exchanges", q, &out); err != nil {
		return nil, 0, err
	}
	if out.Total == nil {
		return nil, 0, errNoServerSearch
	}
	return out.Exchanges, *out.Total, nil
}

// Get returns one exchange with decoded bodies (?decode=1).
func (c *Client) Get(ctx context.Context, id uint64) (*Detail, error) {
	var d Detail
	if err := c.getJSON(ctx, "/api/exchanges/"+strconv.FormatUint(id, 10), url.Values{"decode": {"1"}}, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

// Stream subscribes to /api/stream?live=1 and calls fn for every frame until
// fn returns false, ctx ends, or the stream breaks. It calls ready once the
// subscription is open, so callers can backfill without a gap; ready
// returning false ends the stream there (nil error).
func (c *Client) Stream(ctx context.Context, ready func() bool, fn func(Event) bool) error {
	resp, err := c.do(ctx, "/api/stream", url.Values{"live": {"1"}}, "text/event-stream")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	// The API subscribes before it sends its headers, so from here on the
	// stream carries every event (short of one the non-blocking fan-out
	// drops for a slow reader); callers backfill after ready for what was
	// captured before.
	if ready != nil && !ready() {
		return nil
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 256<<20) // one frame carries a whole capture, base64
	var kind string
	var data strings.Builder
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if data.Len() > 0 {
				ev := Event{Kind: kind}
				if kind == "" {
					ev.Kind = "message"
				}
				if err := json.Unmarshal([]byte(data.String()), &ev.Exchange); err == nil {
					if !fn(ev) {
						return nil
					}
				}
			}
			kind = ""
			data.Reset()
		case strings.HasPrefix(line, ":"):
			// comment / keepalive
		case strings.HasPrefix(line, "event:"):
			kind = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("event stream: %w", err)
	}
	return errors.New("event stream closed by Peeling Machine (did it stop?)")
}

// APIError is a refusal from the API on a call made with Call: the HTTP
// status and the API's own message (its {"error": …} text).
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("Peeling Machine refused: %s (HTTP %d)", e.Message, e.Status)
}

// Call sends method p with in as the JSON body (nil: none) and decodes a
// 2xx answer into out (nil: ignored). Unlike the GET helpers, a 404 is an
// *APIError with the API's message, since it may name a breakpoint, a hold
// or an exchange.
func (c *Client) Call(ctx context.Context, method, p string, q url.Values, in, out any) error {
	token, err := c.Token()
	if err != nil {
		return err
	}
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.endpoint(p, q), body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return c.unreachable(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if out == nil || resp.StatusCode == http.StatusNoContent {
			return nil
		}
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return fmt.Errorf("decode %s %s: %w", method, p, err)
		}
		return nil
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return fmt.Errorf("the Peeling Machine at %s rejected the API token (401). The token must come from the --ca-dir the running instance uses; check `peeling-machine api token --ca-dir …` or set PEELING_MACHINE_API_TOKEN", c.BaseURL)
	case http.StatusForbidden:
		return fmt.Errorf("the Peeling Machine at %s refused the request (403: %s). Use a loopback or IP address in --api-url", c.BaseURL, strings.TrimSpace(string(raw)))
	}
	msg := strings.TrimSpace(string(raw))
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(raw, &e) == nil && e.Error != "" {
		msg = e.Error
	}
	if resp.StatusCode == http.StatusNotFound && msg == "404 page not found" {
		msg = method + " " + p + " does not exist on this instance (is it older than this MCP server?)"
	}
	return &APIError{Status: resp.StatusCode, Message: msg}
}
