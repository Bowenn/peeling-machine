package api

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bowen/peeling-machine/internal/capture"
)

func getJSON(t *testing.T, url string, v any) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("GET %s: %d", url, resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		t.Fatal(err)
	}
}

func TestGetExchangeDecode(t *testing.T) {
	s, ts := newAPI(t)
	plain := []byte(`{"compressed":true}`)
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	zw.Write(plain)
	zw.Close()

	ex := s.Store.Begin("http", httptest.NewRequest("GET", "http://example.com/z", nil))
	h := http.Header{}
	h.Set("Content-Encoding", "gzip")
	s.Store.SetResponse(ex, &http.Response{StatusCode: 200, Header: h}, gz.Bytes(), 1<<20)
	s.Store.Finish(ex)
	plainEx := s.Store.Begin("http", httptest.NewRequest("GET", "http://example.com/p", nil))
	s.Store.SetResponse(plainEx, &http.Response{StatusCode: 200, Header: http.Header{}}, plain, 1<<20)
	s.Store.Finish(plainEx)

	type detail struct {
		RespBody    []byte               `json:"resp_body"`
		ReqDecoded  *capture.DecodedBody `json:"req_decoded"`
		RespDecoded *capture.DecodedBody `json:"resp_decoded"`
	}

	// Without the flag the payload is unchanged: raw capture, no decoded field.
	var raw detail
	getJSON(t, fmt.Sprintf("%s/api/exchanges/%d", ts.URL, ex.ID), &raw)
	if raw.RespDecoded != nil || !bytes.Equal(raw.RespBody, gz.Bytes()) {
		t.Fatalf("unflagged detail changed: %+v", raw)
	}

	var dec detail
	getJSON(t, fmt.Sprintf("%s/api/exchanges/%d?decode=1", ts.URL, ex.ID), &dec)
	if dec.RespDecoded == nil || dec.RespDecoded.Encoding != "gzip" || !bytes.Equal(dec.RespDecoded.Body, plain) {
		t.Fatalf("decoded: %+v", dec.RespDecoded)
	}
	if !bytes.Equal(dec.RespBody, gz.Bytes()) {
		t.Fatal("resp_body must stay the raw capture when decoding")
	}
	if dec.ReqDecoded != nil {
		t.Fatalf("request had no body, want no req_decoded: %+v", dec.ReqDecoded)
	}

	// No Content-Encoding: nothing to decode, no field.
	var none detail
	getJSON(t, fmt.Sprintf("%s/api/exchanges/%d?decode=1", ts.URL, plainEx.ID), &none)
	if none.RespDecoded != nil {
		t.Fatalf("identity body got resp_decoded: %+v", none.RespDecoded)
	}
}
