package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bowen/peeling-machine/internal/i18n"
)

// outsideSet is the built-in languages plus a folder holding vi.json
// (setup.heading = heading, toolbar.clear) and ja.json (one override).
func outsideSet(t *testing.T, heading string) *i18n.Set {
	t.Helper()
	b, err := os.ReadFile("../i18n/locales/en.json")
	if err != nil {
		t.Fatal(err)
	}
	en, err := i18n.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(c *i18n.Catalog) {
		c.Source = map[string]string{}
		for k := range c.GUI {
			c.Source["gui."+k] = i18n.Hash(en.GUI[k])
		}
		for k := range c.Pages {
			c.Source["pages."+k] = i18n.Hash(en.Pages[k])
		}
		data, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, c.Meta.Code+".json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(&i18n.Catalog{
		Meta:  i18n.Meta{Code: "vi", Name: "Tiếng Việt", EnglishName: "Vietnamese"},
		GUI:   map[string]i18n.Value{"toolbar.clear": {Text: "Xóa"}},
		Pages: map[string]i18n.Value{"setup.heading": {Text: heading}},
	})
	write(&i18n.Catalog{
		Meta: i18n.Meta{Code: "ja", Name: "日本語", EnglishName: "Japanese"},
		GUI:  map[string]i18n.Value{"toolbar.clear": {Text: "全部消す"}},
	})
	set, err := i18n.FromDir(dir, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(set.Stop)
	return set
}

func getLocaleJSON(t *testing.T, url string, v any) int {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK && v != nil {
		if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
			t.Fatal(err)
		}
	}
	return resp.StatusCode
}

func TestLocalesList(t *testing.T) {
	s, ts := newAPI(t)
	s.Locales = outsideSet(t, "Thiết lập thiết bị này")
	var body struct {
		Locales []i18n.Language `json:"locales"`
	}
	if code := getLocaleJSON(t, ts.URL+"/api/locales", &body); code != 200 {
		t.Fatalf("status %d", code)
	}
	if len(body.Locales) != 6 || body.Locales[0].Code != "en" {
		t.Fatalf("locales %+v", body.Locales)
	}
	byCode := map[string]i18n.Language{}
	for _, l := range body.Locales {
		byCode[l.Code] = l
	}
	if vi := byCode["vi"]; vi.Builtin || !vi.UserProvided || vi.Name != "Tiếng Việt" || vi.EnglishName != "Vietnamese" || vi.Completeness <= 0 || vi.Completeness >= 1 {
		t.Errorf("vi = %+v", vi)
	}
	if ja := byCode["ja"]; !ja.Builtin || !ja.UserProvided {
		t.Errorf("ja = %+v", ja)
	}
	if ko := byCode["ko"]; !ko.Builtin || ko.UserProvided {
		t.Errorf("ko = %+v", ko)
	}
	if en := byCode["en"]; en.Completeness != 1 || en.UserProvided {
		t.Errorf("en = %+v", en)
	}

	// The raw JSON uses the documented names.
	resp, err := http.Get(ts.URL + "/api/locales")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	for _, name := range []string{`"code"`, `"name"`, `"english_name"`, `"builtin"`, `"user_provided"`, `"completeness"`} {
		if !strings.Contains(string(raw), name) {
			t.Errorf("no %s in %s", name, raw[:200])
		}
	}
}

func TestLocaleCatalog(t *testing.T) {
	s, ts := newAPI(t)
	s.Locales = outsideSet(t, "Thiết lập thiết bị này")
	var vi struct {
		Code string                `json:"code"`
		GUI  map[string]i18n.Value `json:"gui"`
	}
	if code := getLocaleJSON(t, ts.URL+"/api/locales/vi", &vi); code != 200 {
		t.Fatalf("status %d", code)
	}
	en := i18n.Builtin().GUI("en")
	if vi.Code != "vi" || len(vi.GUI) != len(en) || vi.GUI["toolbar.clear"].Text != "Xóa" {
		t.Errorf("vi: code %q, %d keys (English %d), clear %q", vi.Code, len(vi.GUI), len(en), vi.GUI["toolbar.clear"].Text)
	}
	if vi.GUI["toolbar.download-ca"].Text != en["toolbar.download-ca"].Text {
		t.Error("untranslated key isn't English")
	}
	var ja struct {
		GUI map[string]i18n.Value `json:"gui"`
	}
	getLocaleJSON(t, ts.URL+"/api/locales/ja", &ja)
	if ja.GUI["toolbar.clear"].Text != "全部消す" {
		t.Errorf("ja override: %q", ja.GUI["toolbar.clear"].Text)
	}
	if got, want := ja.GUI["toolbar.download-ca"].Text, i18n.Builtin().GUI("ja")["toolbar.download-ca"].Text; got != want {
		t.Errorf("ja keeps the built-in text: %q, want %q", got, want)
	}
}

// Review Focus 1: {code} names a loaded language, never a file.
func TestLocaleUnknown(t *testing.T) {
	s, ts := newAPI(t)
	s.Locales = outsideSet(t, "x")
	for _, p := range []string{"fr", "vi.json", "VI", "..%2F..%2Fetc%2Fpasswd", "..%2Fen", "%2E%2E"} {
		resp, err := http.Get(ts.URL + "/api/locales/" + p)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: status %d", p, resp.StatusCode)
		}
		if strings.Contains(string(body), "root:") || strings.Contains(string(body), "Toolbar") {
			t.Errorf("%s: body %q", p, body)
		}
	}
}

func TestLocalesNeedToken(t *testing.T) {
	s, ts := newTokenAPI(t)
	s.Locales = outsideSet(t, "x")
	for _, p := range []string{"/api/locales", "/api/locales/vi"} {
		req, _ := http.NewRequest("GET", ts.URL+p, nil)
		if resp := do(t, nil, req); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s without token: %d", p, resp.StatusCode)
		}
		req, _ = http.NewRequest("GET", ts.URL+p, nil)
		req.Header.Set("Authorization", "Bearer "+testToken)
		if resp := do(t, nil, req); resp.StatusCode != http.StatusOK {
			t.Errorf("%s with token: %d", p, resp.StatusCode)
		}
	}
	for p := range publicAPIPaths {
		if strings.HasPrefix(p, "/api/locales") {
			t.Errorf("%s is public", p)
		}
	}
}

func TestLocalesDefaultSet(t *testing.T) {
	_, ts := newAPI(t)
	var body struct {
		Locales []i18n.Language `json:"locales"`
	}
	getLocaleJSON(t, ts.URL+"/api/locales", &body)
	if len(body.Locales) != 5 {
		t.Fatalf("%d locales", len(body.Locales))
	}
	for _, l := range body.Locales {
		if !l.Builtin || l.UserProvided {
			t.Errorf("%+v", l)
		}
	}
	if code := getLocaleJSON(t, ts.URL+"/api/locales/ja", nil); code != 200 {
		t.Errorf("ja: %d", code)
	}
}

func TestSetupOutsideLanguage(t *testing.T) {
	s := newPairAPI(t, "0.0.0.0:9090", "0.0.0.0:8080", fakeIfaces)
	s.Locales = outsideSet(t, "Thiết lập thiết bị này")
	body := serve(t, s, pairReq{path: "/setup?lang=vi", remote: lanPeer, host: "192.168.1.5:9090"}).Body.String()
	if !strings.Contains(body, `<html lang="vi">`) || !strings.Contains(body, "<h1>Thiết lập thiết bị này</h1>") {
		t.Errorf("/setup?lang=vi is not Vietnamese:\n%.600s", body)
	}
	if !strings.Contains(body, `hreflang="vi"`) && !strings.Contains(body, `<strong lang="vi">`) {
		t.Error("vi missing from the language switch")
	}
	body = serve(t, s, pairReq{path: "/setup", remote: lanPeer, host: "192.168.1.5:9090", header: map[string]string{"Accept-Language": "vi-VN,vi;q=0.9"}}).Body.String()
	if !strings.Contains(body, `<html lang="vi">`) {
		t.Error("Accept-Language vi-VN didn't pick vi")
	}

	// Review Focus 3: a value with markup is shown as text.
	s.Locales = outsideSet(t, "<script>alert(1)</script>")
	body = serve(t, s, pairReq{path: "/setup?lang=vi", remote: lanPeer, host: "192.168.1.5:9090"}).Body.String()
	if strings.Contains(body, "<script>alert") || !strings.Contains(body, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Errorf("markup not escaped:\n%.600s", body)
	}
}
