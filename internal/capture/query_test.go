package capture

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"
	"unicode"
)

// queryFixture is testdata/query_cases.json, which web/src/filterQuery.test.ts
// runs too.
type queryFixture struct {
	Now       time.Time `json:"now"`
	Exchanges []struct {
		ID          uint64 `json:"id"`
		Kind        string `json:"kind"`
		Method      string `json:"method"`
		Host        string `json:"host"`
		Path        string `json:"path"`
		Status      int    `json:"status"`
		State       string `json:"state"`
		ContentType string `json:"content_type"`
		Body        bool   `json:"body"`
		Error       string `json:"error"`
		AgeS        int    `json:"age_s"`
	} `json:"exchanges"`
	Cases []struct {
		Q      string   `json:"q"`
		IDs    []uint64 `json:"ids"`
		Error  bool     `json:"error"`
		Server *Filter  `json:"server"`
	} `json:"cases"`
}

func TestQuerySharedCases(t *testing.T) {
	b, err := os.ReadFile("testdata/query_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx queryFixture
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	var exs []*Exchange
	for _, e := range fx.Exchanges {
		ex := &Exchange{ID: e.ID, Kind: e.Kind, Method: e.Method, Host: e.Host, Path: e.Path, Status: e.Status, State: e.State,
			Error: e.Error, StartedAt: fx.Now.Add(-time.Duration(e.AgeS) * time.Second)}
		if e.ContentType != "" {
			ex.RespHeaders = Header{{"Content-Type", e.ContentType}}
		}
		if e.Body {
			ex.RespBody = []byte("x")
		}
		exs = append(exs, ex)
	}
	for _, c := range fx.Cases {
		m, err := Filter{Query: c.Q}.Compile(fx.Now)
		if c.Error {
			if err == nil {
				t.Errorf("%q: want a parse error", c.Q)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", c.Q, err)
			continue
		}
		got := []uint64{}
		for _, ex := range exs {
			if m.Match(ex) {
				got = append(got, ex.ID)
			}
		}
		want := slices.Clone(c.IDs)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%q: got %v, want %v", c.Q, got, want)
		}
		// What the GUI sends as fields (toServerFilter) must mean the same.
		if c.Server != nil {
			m, err := c.Server.Compile(fx.Now)
			if err != nil {
				t.Errorf("%q: server filter %+v: %v", c.Q, *c.Server, err)
				continue
			}
			got := []uint64{}
			for _, ex := range exs {
				if m.Match(ex) {
					got = append(got, ex.ID)
				}
			}
			if !slices.Equal(got, want) {
				t.Errorf("%q: server filter %+v: got %v, want %v", c.Q, *c.Server, got, want)
			}
		}
	}
}

func TestQueryCombinesWithFields(t *testing.T) {
	ex := &Exchange{Method: "GET", Host: "api.example.com", Path: "/v1/users", Status: 404, State: StateDone}
	for _, c := range []struct {
		f    Filter
		want bool
	}{
		{Filter{Query: "status:4xx", Host: "api.example.com"}, true},
		{Filter{Query: "status:4xx", Host: "other.dev"}, false},
		{Filter{Query: "host:other.dev", Host: "api.example.com"}, false},
		{Filter{Query: "users", Method: "POST"}, false},
	} {
		m, err := c.f.Compile(time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if got := m.Match(ex); got != c.want {
			t.Errorf("%+v: got %v, want %v", c.f, got, c.want)
		}
	}
}

func TestStatusListJSON(t *testing.T) {
	for in, want := range map[string]StatusList{`{"status":404}`: "404", `{"status":"404,5xx"}`: "404,5xx", `{}`: ""} {
		var f Filter
		if err := json.Unmarshal([]byte(in), &f); err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if f.Status != want {
			t.Errorf("%s: got %q, want %q", in, f.Status, want)
		}
	}
	var f Filter
	if err := json.Unmarshal([]byte(`{"status":true}`), &f); err == nil {
		t.Error("status:true: want an error")
	}
}

func TestFilterValuesRoundTrip(t *testing.T) {
	f := Filter{Kind: "ws,tcp", Host: "*.x.dev", Method: "GET", Status: "404,5xx", StatusMin: 100, StatusMax: 599, PathContains: "/a",
		ContentType: "json", State: "live,done", HasBody: true, ErroredOnly: true, Since: "2026-12-12T21:00:00Z",
		Until: "2026-12-13T21:00:00Z", LastSeconds: 30, Query: "users is:error"}
	got, err := ParseFilter(f.Values())
	if err != nil {
		t.Fatal(err)
	}
	if got != f {
		t.Fatalf("round trip:\n got %+v\nwant %+v", got, f)
	}
	if _, err := ParseFilter(map[string][]string{"has_body": {"maybe"}}); err == nil {
		t.Error("has_body=maybe: want an error")
	}
}

// The query's whitespace is spelled out (the GUI has the same list); it must
// stay unicode.IsSpace.
func TestQuerySpace(t *testing.T) {
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if isQuerySpace(r) != unicode.IsSpace(r) {
			t.Errorf("U+%04X: isQuerySpace %v, unicode.IsSpace %v", r, isQuerySpace(r), unicode.IsSpace(r))
		}
	}
}
