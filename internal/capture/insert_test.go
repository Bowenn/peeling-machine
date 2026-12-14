package capture

import (
	"path/filepath"
	"testing"
	"time"
)

func TestSuiteInsert(t *testing.T) {
	forEachStore(t, func(t *testing.T, newStore newStoreFunc) {
		s := newStore(t, 0)
		events, cancel := s.SubscribeEvents()
		defer cancel()
		finished, cancelFin := s.Subscribe()
		defer cancelFin()

		live := s.Begin("https", fakeReq("GET", "https://a.example/live"))
		s.SetReqBody(live, nil, 1<<20)
		recvEvent(t, events) // started

		started := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
		got := s.Insert(&Exchange{
			ID: 999, StartedAt: started, DurationMS: 42, Scheme: "https", Method: "POST",
			Host: "imported.example", Path: "/x?y=1", ReqBody: []byte("req"),
			Status: 201, RespHeaders: Header{{"Content-Type", "application/json"}}, RespBody: []byte(`{}`),
			State: StatePending, ReplayOf: 3,
		})
		if got.ID != live.ID+1 {
			t.Fatalf("id = %d, want fresh id %d", got.ID, live.ID+1)
		}
		if !got.Imported || got.State != StateDone || got.Rev != 1 || got.DurationMS != 42 {
			t.Fatalf("inserted snapshot: %+v", got)
		}
		if ev := recvEvent(t, events); ev.Kind != EventFinished || ev.Exchange.ID != got.ID {
			t.Fatalf("event = %v %d", ev.Kind, ev.Exchange.ID)
		}
		select {
		case ex := <-finished:
			if ex.ID != got.ID {
				t.Fatalf("Subscribe got %d", ex.ID)
			}
		case <-time.After(time.Second):
			t.Fatal("Subscribe got nothing")
		}

		check := func(stage string) {
			t.Helper()
			ex, ok := s.Get(got.ID)
			if !ok || !ex.Imported || ex.Host != "imported.example" || string(ex.RespBody) != "{}" || !ex.StartedAt.Equal(started) {
				t.Fatalf("%s: Get = %+v %v", stage, ex, ok)
			}
			p, err := s.Search(Query{Filter: Filter{Host: "imported.example", Status: "201"}})
			if err != nil || p.Total != 1 || p.Exchanges[0].ID != got.ID {
				t.Fatalf("%s: search = %+v %v", stage, p, err)
			}
		}
		check("before settle")
		settle(s)
		check("after settle")

		// A live exchange begun after the insert gets the next id.
		next := s.Begin("http", fakeReq("GET", "http://a.example/next"))
		if next.ID != got.ID+1 {
			t.Fatalf("next id = %d, want %d", next.ID, got.ID+1)
		}
	})
}

func TestSQLiteInsertSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "captures.db")
	s, err := OpenSQLite(path, SQLiteOptions{})
	if err != nil {
		t.Fatal(err)
	}
	id := s.Insert(&Exchange{StartedAt: time.Now().UTC(), Scheme: "http", Method: "GET", Host: "h", Path: "/", Status: 200}).ID
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s2 := openTestSQLite(t, path, SQLiteOptions{})
	ex, ok := s2.Get(id)
	if !ok || !ex.Imported || ex.State != StateDone {
		t.Fatalf("after restart: %+v %v", ex, ok)
	}
}
