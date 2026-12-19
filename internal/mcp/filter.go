package mcp

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/bowen/peeling-machine/internal/capture"
)

// Filter selects exchanges: the search-style tools' input, and the same
// model the API's server-side search and the GUI's query use (see
// capture.Filter; its jsonschema tags are what the agent reads).
type Filter = capture.Filter

// SearchRequest is one search: a filter plus paging.
type SearchRequest struct {
	Filter   Filter
	BeforeID uint64 // > 0: only ids below it (paging)
	AfterID  uint64 // > 0: only ids above it
	Limit    int    // > 0: cap on the result; total still counts every match
	NoBodies bool   // bodies are not needed (summaries, stats): sizes come in ReqSize / RespSize
}

// Searcher finds exchanges, newest first.
type Searcher interface {
	Search(ctx context.Context, r SearchRequest) (out []Exchange, total int, err error)
}

// serverSearch asks the API to filter (GET /api/exchanges with the filter
// fields, A4), so only the page crosses the wire and the whole history of
// a SQLite store is searched. An instance from before server-side search
// answers without "total"; then it falls back to clientSearch.
type serverSearch struct {
	c        *Client
	now      func() time.Time
	fallback Searcher
}

func (s serverSearch) Search(ctx context.Context, r SearchRequest) ([]Exchange, int, error) {
	// Validate here for a clear message, and turn last_seconds into since
	// on our clock rather than the server's.
	now := s.now()
	if _, err := r.Filter.Compile(now); err != nil {
		return nil, 0, err
	}
	if r.Filter.LastSeconds > 0 {
		t := now.Add(-time.Duration(r.Filter.LastSeconds) * time.Second).UTC()
		if since, err := time.Parse(time.RFC3339, r.Filter.Since); err != nil || t.After(since) {
			r.Filter.Since = t.Format(time.RFC3339Nano)
		}
		r.Filter.LastSeconds = 0
	}
	out, total, err := s.c.Search(ctx, r)
	if errors.Is(err, errNoServerSearch) {
		return s.fallback.Search(ctx, r)
	}
	return out, total, err
}

// clientSearch filters the whole buffer locally: for instances without
// server-side search.
type clientSearch struct {
	c   *Client
	now func() time.Time
}

func (s clientSearch) Search(ctx context.Context, r SearchRequest) ([]Exchange, int, error) {
	m, err := r.Filter.Compile(s.now())
	if err != nil {
		return nil, 0, err
	}
	all, err := s.c.List(ctx)
	if err != nil {
		return nil, 0, err
	}
	var out []Exchange
	total := 0
	for i := range all {
		ex := &all[i]
		if r.BeforeID > 0 && ex.ID >= r.BeforeID || r.AfterID > 0 && ex.ID <= r.AfterID {
			continue
		}
		if !m.Match(ex) {
			continue
		}
		total++
		if r.Limit <= 0 || len(out) < r.Limit {
			out = append(out, *ex)
		}
	}
	return out, total, nil
}

func splitList(s string) []string {
	var out []string
	for p := range strings.SplitSeq(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
