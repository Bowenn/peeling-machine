package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/bowen/peeling-machine/internal/capture"
	"github.com/bowen/peeling-machine/internal/har"
)

// HAR export and import (docs/api.md "HAR"). Export takes the same search
// parameters as GET /api/exchanges and streams; import adds entries through
// Store.Insert, so they get fresh ids, reach live clients and are saved
// like captures.

// Variables so tests can make them small; nothing changes them at run time.
var (
	// harIDPage is how many ids export's first pass reads per search.
	harIDPage = 1000
	// harChunk is how many exchanges (with bodies) export holds at once.
	harChunk = 100

	// maxImportBytes bounds a POST /api/import.har body.
	maxImportBytes int64 = 256 << 20
	// maxImportEntries bounds the entries of one import.
	maxImportEntries = 100_000
)

const (
	// importFlushEvery: with a store that writes in the background
	// (SQLite), wait for the write queue every so many entries, so a large
	// import never overflows the queue and drops its own exchanges.
	importFlushEvery = 1000
	// maxImportErrors bounds the skipped-entry reasons in the answer.
	maxImportErrors = 20
)

// Creator is what exported HAR files name as their creator.
var Creator = har.Creator{Name: "Peeling Machine", Version: "dev"}

// GET /api/export.har
//
// Two passes keep memory bounded on a large SQLite history: the matching
// ids first (pages without bodies), then the exchanges in id order, a
// chunk at a time, written as they are read. Entries are oldest first, as
// browsers write them. limit keeps the newest matches only (default: all).
func (s *Server) exportHAR(w http.ResponseWriter, r *http.Request) {
	q, err := searchQuery(r.URL.Query(), 0)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ids, streams, err := s.matchingIDs(q)
	if err != nil {
		http.Error(w, "search: "+err.Error(), http.StatusInternalServerError)
		return
	}
	slices.Reverse(ids) // oldest first
	comment := ""
	if streams > 0 {
		comment = fmt.Sprintf("%d raw TCP / UDP exchanges matched and are not in this file: HAR describes HTTP", streams)
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition",
		fmt.Sprintf(`attachment; filename="peeling-machine-%s.har"`, time.Now().Format("20060102-150405")))
	w.Header().Set("X-Total-Count", fmt.Sprint(len(ids)))
	if streams > 0 {
		w.Header().Set("X-Skipped-Count", fmt.Sprint(streams))
	}
	hw, err := har.NewWriter(w, Creator, comment)
	if err != nil {
		return
	}
	for len(ids) > 0 {
		chunk := ids[:min(harChunk, len(ids))]
		ids = ids[len(chunk):]
		want := make(map[uint64]bool, len(chunk))
		for _, id := range chunk {
			want[id] = true
		}
		page, err := s.Store.Search(capture.Query{
			Filter:   q.Filter,
			Now:      q.Now,
			AfterID:  chunk[0] - 1,
			BeforeID: chunk[len(chunk)-1] + 1,
		})
		if err != nil {
			// The headers are out: break the response rather than end it
			// as a valid but incomplete file.
			panic(http.ErrAbortHandler)
		}
		for i := len(page.Exchanges) - 1; i >= 0; i-- {
			ex := page.Exchanges[i]
			if !want[ex.ID] {
				continue
			}
			e := har.FromExchange(ex)
			if err := hw.Write(&e); err != nil {
				return
			}
		}
	}
	_ = hw.Close()
}

// matchingIDs is export's first pass: every id q matches (q.Limit caps
// it to the newest), newest first, leaving out the exchanges HAR cannot
// hold (tcp, udp), which it counts.
func (s *Server) matchingIDs(q capture.Query) ([]uint64, int, error) {
	var ids []uint64
	streams := 0
	before := q.BeforeID
	for {
		n := harIDPage
		if q.Limit > 0 {
			n = min(n, q.Limit-len(ids))
		}
		page, err := s.Store.Search(capture.Query{
			Filter: q.Filter, Now: q.Now, BeforeID: before, AfterID: q.AfterID, Limit: n, NoBodies: true,
		})
		if err != nil {
			return nil, 0, err
		}
		for _, ex := range page.Exchanges {
			if har.Exportable(ex) {
				ids = append(ids, ex.ID)
			} else {
				streams++
			}
		}
		if len(page.Exchanges) < n || (q.Limit > 0 && len(ids) >= q.Limit) {
			return ids, streams, nil
		}
		before = page.Exchanges[len(page.Exchanges)-1].ID
	}
}

// ImportResult is the answer to POST /api/import.har.
type ImportResult struct {
	Imported int `json:"imported"`
	// FirstID and LastID bound the ids the imported exchanges got (ids
	// are fresh and consecutive unless live traffic interleaved).
	FirstID uint64        `json:"first_id,omitempty"`
	LastID  uint64        `json:"last_id,omitempty"`
	Skipped int           `json:"skipped"`
	Errors  []ImportError `json:"errors,omitempty"` // the first skipped entries and why
}

type ImportError struct {
	Index int    `json:"index"` // position in log.entries
	Error string `json:"error"`
}

// POST /api/import.har
func (s *Server) importHAR(w http.ResponseWriter, r *http.Request) {
	type item struct {
		ex   *capture.Exchange
		orig uint64
	}
	var res ImportResult
	var items []item
	// Entries are decoded and converted one at a time (their capped
	// exchanges are kept, the decoded entries are not), and nothing is
	// inserted until the whole file has been read: a bad file imports
	// nothing.
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxImportBytes))
	err := har.ReadEntries(dec, maxImportEntries, func(i int, e *har.Entry) {
		ex, orig, err := har.ToExchange(e)
		if err != nil {
			res.Skipped++
			if len(res.Errors) < maxImportErrors {
				res.Errors = append(res.Errors, ImportError{Index: i, Error: err.Error()})
			}
			return
		}
		s.capBodies(ex)
		items = append(items, item{ex, orig})
	})
	if err != nil {
		var tooBig *http.MaxBytesError
		switch {
		case errors.As(err, &tooBig):
			writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("HAR file is larger than %d MiB", maxImportBytes>>20))
		case errors.Is(err, har.ErrTooManyEntries):
			writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("HAR file has more than %d entries; at most %d are imported at once", maxImportEntries, maxImportEntries))
		default:
			writeError(w, http.StatusBadRequest, "not a HAR file: "+err.Error())
		}
		return
	}
	// Oldest first, so ids follow time as they do for captures.
	slices.SortStableFunc(items, func(a, b item) int { return a.ex.StartedAt.Compare(b.ex.StartedAt) })

	flusher, _ := s.Store.(interface{ Flush() })
	newID := map[uint64]uint64{}
	for i, it := range items {
		// A replay link survives when its original is in the same file
		// (and was imported first); other links would point at unrelated
		// exchanges here.
		it.ex.ReplayOf = newID[it.ex.ReplayOf]
		got := s.Store.Insert(it.ex)
		if it.orig != 0 {
			newID[it.orig] = got.ID
		}
		if res.FirstID == 0 {
			res.FirstID = got.ID
		}
		res.LastID = got.ID
		res.Imported++
		if flusher != nil && (i+1)%importFlushEvery == 0 {
			flusher.Flush()
		}
	}
	writeJSON(w, http.StatusOK, res)
}

// capBodies applies the body cap to an imported exchange. What is kept is
// copied: a short slice of the decoded body would keep all of it in the
// store.
func (s *Server) capBodies(ex *capture.Exchange) {
	s.capMessages(ex)
	if s.BodyCap <= 0 {
		return
	}
	if int64(len(ex.ReqBody)) > s.BodyCap {
		ex.ReqBody, ex.ReqTruncated = bytes.Clone(ex.ReqBody[:s.BodyCap]), true
	}
	if int64(len(ex.RespBody)) > s.BodyCap {
		ex.RespBody, ex.RespTruncated = bytes.Clone(ex.RespBody[:s.BodyCap]), true
	}
}

// capMessages applies the proxy's message caps to an imported WebSocket:
// at most MessageCap messages, BodyCap bytes of data over all of them.
func (s *Server) capMessages(ex *capture.Exchange) {
	count := s.MessageCap
	if count <= 0 {
		count = capture.DefaultMaxMessages
	}
	if len(ex.Messages) > count {
		ex.Messages, ex.MessagesTruncated = slices.Clone(ex.Messages[:count]), true
	}
	if s.BodyCap <= 0 {
		return
	}
	room := s.BodyCap
	for i := range ex.Messages {
		m := &ex.Messages[i]
		if int64(len(m.Data)) > room {
			m.Data, m.Truncated, ex.MessagesTruncated = bytes.Clone(m.Data[:room]), true, true
			if len(m.Data) == 0 {
				m.Data = nil
			}
		}
		room -= int64(len(m.Data))
	}
}
