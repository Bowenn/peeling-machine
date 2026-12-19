package capture

import (
	"log/slog"
	"slices"
)

// RingStore keeps the newest exchanges in a fixed-size in-memory ring,
// in flight or finished: an exchange enters it when it starts and the
// oldest one is evicted when it is full. Nothing survives a restart.
type RingStore struct {
	core

	// Guarded by core.mu.
	capacity int
	ring     []*Exchange
	next     int
	count    int
	byID     map[uint64]*Exchange
}

var _ Store = (*RingStore)(nil)

// NewRingStore returns a ring holding at most capacity exchanges.
func NewRingStore(capacity int) *RingStore {
	if capacity < 1 {
		capacity = 1
	}
	s := &RingStore{
		capacity: capacity,
		ring:     make([]*Exchange, capacity),
		byID:     make(map[uint64]*Exchange, capacity),
	}
	s.core.init(s, slog.Default())
	return s
}

// publishedLocked puts ex in the ring, evicting the oldest entry when full.
// An exchange evicted while still in flight is not re-inserted by Finish.
func (s *RingStore) publishedLocked(ex *Exchange) {
	if old := s.ring[s.next]; old != nil {
		delete(s.byID, old.ID)
	}
	s.ring[s.next] = ex
	s.byID[ex.ID] = ex
	s.next = (s.next + 1) % s.capacity
	if s.count < s.capacity {
		s.count++
	}
}

func (s *RingStore) finishedLocked(*Exchange) {}

// List returns up to limit newest Exchanges, newest first.
func (s *RingStore) List(limit int) []*Exchange {
	p, _ := s.Search(Query{Limit: limit})
	return p.Exchanges
}

// Search filters the ring in memory, with the same semantics SQLiteStore
// has, so clients need not know which store is on.
func (s *RingStore) Search(q Query) (Page, error) {
	m, err := q.compile()
	if err != nil {
		return Page{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	hits := make([]*Exchange, 0, s.count)
	for _, ex := range s.byID {
		if q.inRange(ex.ID) && m.Match(ex) {
			hits = append(hits, ex)
		}
	}
	return pageOf(hits, q), nil
}

// pageOf sorts live hits newest first and snapshots the page. Callers hold
// core.mu.
func pageOf(hits []*Exchange, q Query) Page {
	slices.SortFunc(hits, func(a, b *Exchange) int {
		switch {
		case a.ID > b.ID:
			return -1
		case a.ID < b.ID:
			return 1
		}
		return 0
	})
	p := Page{Total: len(hits)}
	if q.Limit > 0 && len(hits) > q.Limit {
		hits = hits[:q.Limit]
	}
	p.Exchanges = make([]*Exchange, len(hits))
	for i, ex := range hits {
		p.Exchanges[i] = snapshotFor(ex, q)
	}
	return p
}

func snapshotFor(ex *Exchange, q Query) *Exchange {
	c := snapshot(ex)
	if q.NoBodies {
		stripBodies(c)
	}
	return c
}

// stripBodies turns a snapshot into a body-less one (see BodiesOmitted).
// Messages go with the bodies; Stream keeps their counts.
func stripBodies(ex *Exchange) {
	ex.ReqSize, ex.RespSize, ex.BodiesOmitted = len(ex.ReqBody), len(ex.RespBody), true
	ex.ReqBody, ex.RespBody, ex.RespTiming, ex.Messages = nil, nil, nil, nil
}

func (s *RingStore) Get(id uint64) (*Exchange, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ex, ok := s.byID[id]
	if !ok {
		return nil, false
	}
	return snapshot(ex), true
}

func (s *RingStore) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.ring)
	s.byID = make(map[uint64]*Exchange)
	s.next = 0
	s.count = 0
	return nil
}

// Close does nothing: a ring has no background work.
func (s *RingStore) Close() error { return nil }
