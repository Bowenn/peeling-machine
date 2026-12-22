package api

import (
	"html"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/bowen/peeling-machine/internal/i18n"
)

// langSet is the built-in English catalog plus a small Japanese and Korean
// one, so these tests don't depend on the shipped translations.
func langSet(t *testing.T) *i18n.Set {
	t.Helper()
	b, err := os.ReadFile("../i18n/locales/en.json")
	if err != nil {
		t.Fatal(err)
	}
	en, err := i18n.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	ja := &i18n.Catalog{
		Meta: i18n.Meta{Code: "ja", Name: "日本語", EnglishName: "Japanese"},
		Pages: map[string]i18n.Value{
			"setup.title":   {Text: "Peeling Machine: このデバイスを設定"},
			"setup.heading": {Text: "このデバイスを設定"},
			"pair.heading":  {Text: "スマートフォンをペアリング"},
			"token.heading": {Text: "トークンが必要です"},
		},
	}
	ko := &i18n.Catalog{
		Meta:  i18n.Meta{Code: "ko", Name: "한국어", EnglishName: "Korean"},
		Pages: map[string]i18n.Value{"setup.heading": {Text: "이 기기 설정"}},
	}
	s, err := i18n.NewSet(en, ja, ko)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func newLangAPI(t *testing.T, apiAddr, proxyAddr string) *Server {
	s := newPairAPI(t, apiAddr, proxyAddr, fakeIfaces)
	s.Locales = langSet(t)
	return s
}

func hasVaryAcceptLanguage(h []string) bool {
	for _, v := range h {
		for _, part := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(part), "Accept-Language") {
				return true
			}
		}
	}
	return false
}

func TestPairLangQuery(t *testing.T) {
	s := newLangAPI(t, "0.0.0.0:9090", "0.0.0.0:8080")
	for _, req := range []pairReq{
		{path: "/setup?lang=ja", remote: lanPeer, host: "192.168.1.5:9090"},
		{path: "/pair?lang=ja"}, // loopback: no token needed
	} {
		path := req.path
		w := serve(t, s, req)
		body := w.Body.String()
		if !strings.Contains(body, `<html lang="ja">`) {
			t.Errorf("%s: no <html lang=\"ja\">", path)
		}
		if !hasVaryAcceptLanguage(w.Header().Values("Vary")) {
			t.Errorf("%s: Vary %q", path, w.Header().Values("Vary"))
		}
	}
	body := serve(t, s, pairReq{path: "/setup?lang=ja", remote: lanPeer, host: "192.168.1.5:9090"}).Body.String()
	if !strings.Contains(body, "<h1>このデバイスを設定</h1>") || !strings.Contains(body, "<title>Peeling Machine: このデバイスを設定</title>") {
		t.Error("/setup?lang=ja is not Japanese")
	}
	// Keys the language lacks fall back to English.
	if !strings.Contains(body, "Certificate Trust Settings") {
		t.Error("English fallback missing")
	}
}

func TestPairLangAcceptLanguage(t *testing.T) {
	s := newLangAPI(t, "0.0.0.0:9090", "0.0.0.0:8080")
	body := serve(t, s, pairReq{path: "/setup", remote: lanPeer, host: "192.168.1.5:9090", header: map[string]string{"Accept-Language": "ja-JP,ja;q=0.9,en;q=0.8"}}).Body.String()
	if !strings.Contains(body, `<html lang="ja">`) {
		t.Error("Accept-Language ja-JP not used")
	}
	body = serve(t, s, pairReq{path: "/setup", remote: lanPeer, host: "192.168.1.5:9090"}).Body.String()
	if !strings.Contains(body, `<html lang="en">`) || !strings.Contains(body, "<h1>Set up this device</h1>") {
		t.Error("no Accept-Language: not English")
	}
	// ?lang= wins over the header.
	body = serve(t, s, pairReq{path: "/setup?lang=ko", remote: lanPeer, host: "192.168.1.5:9090", header: map[string]string{"Accept-Language": "ja"}}).Body.String()
	if !strings.Contains(body, `<html lang="ko">`) {
		t.Error("?lang=ko did not win over Accept-Language: ja")
	}
}

// TestPairLangHostile is Review Focus 1: a ?lang= that isn't a language is
// ignored and never echoed, on the public page and the others.
func TestPairLangHostile(t *testing.T) {
	s := newLangAPI(t, "0.0.0.0:9090", "0.0.0.0:8080")
	long := strings.Repeat("ja-", 5<<10/3)
	for _, raw := range []string{"<script>alert(1)</script>", "../../etc/passwd", long, `ja"><b>x`, "ja%0d%0aX-Evil: 1"} {
		for _, accept := range []string{"", "ja"} {
			want := "en"
			if accept != "" {
				want = "ja"
			}
			for _, path := range []string{"/setup", "/pair"} {
				q := url.Values{"lang": {raw}}.Encode()
				req := pairReq{path: path + "?" + q, header: map[string]string{"Accept-Language": accept}}
				if path == "/setup" {
					req.remote, req.host = lanPeer, "192.168.1.5:9090"
				}
				w := serve(t, s, req)
				body := w.Body.String()
				short := raw
				if len(short) > 12 {
					short = short[:12]
				}
				if !strings.Contains(body, `<html lang="`+want+`">`) {
					t.Errorf("%s lang=%q accept=%q: not rendered in %s", path, short, accept, want)
				}
				for _, form := range []string{raw, html.EscapeString(raw), url.QueryEscape(raw), q} {
					if len(form) >= 4 && strings.Contains(body, form) {
						t.Errorf("%s: body echoes %q", path, short)
					}
					for k, vs := range w.Header() {
						for _, v := range vs {
							if len(form) >= 4 && strings.Contains(v, form) {
								t.Errorf("%s: header %s echoes %q", path, k, short)
							}
						}
					}
				}
			}
		}
	}
}

func TestPairLangSwitch(t *testing.T) {
	s := newLangAPI(t, "0.0.0.0:9090", "0.0.0.0:8080")
	body := serve(t, s, pairReq{path: "/pair?ip=10.0.0.7&lang=ja"}).Body.String()
	for _, w := range []string{
		`href="/pair?ip=10.0.0.7&amp;lang=en"`,
		`href="/pair?ip=10.0.0.7&amp;lang=ko"`,
		`<strong lang="ja">日本語</strong>`,
		// The address picker keeps the language.
		`<a href="/pair?ip=192.168.1.5&amp;lang=ja">`,
	} {
		if !strings.Contains(body, w) {
			t.Errorf("missing %q", w)
		}
	}
	if strings.Contains(body, `href="/pair?ip=10.0.0.7&amp;lang=ja"`) {
		t.Error("a link to the current language")
	}
	// /setup's switch never carries the token or other pages' state.
	body = serve(t, s, pairReq{path: "/setup?lang=ko&token=abc", remote: lanPeer, host: "192.168.1.5:9090"}).Body.String()
	if !strings.Contains(body, `href="/setup?lang=ja"`) || strings.Contains(body, "token=abc") {
		t.Error("/setup switch links")
	}
}

func TestPairTokenRedirectKeepsLang(t *testing.T) {
	s := newLangAPI(t, "0.0.0.0:9090", "0.0.0.0:8080")
	w := serve(t, s, pairReq{path: "/pair?token=" + testToken + "&ip=10.0.0.7&lang=ko", remote: lanPeer, host: "192.168.1.5:9090"})
	if w.Code != 303 {
		t.Fatalf("status %d", w.Code)
	}
	loc, err := url.Parse(w.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	q := loc.Query()
	if loc.Path != "/pair" || q.Get("ip") != "10.0.0.7" || q.Get("lang") != "ko" || q.Has("token") {
		t.Errorf("Location %s", loc)
	}
}

func TestTokenPageLang(t *testing.T) {
	s := newLangAPI(t, "0.0.0.0:9090", "0.0.0.0:8080")
	w := serve(t, s, pairReq{path: "/pair?lang=ja&ip=10.0.0.7", remote: lanPeer, host: "192.168.1.5:9090"})
	body := w.Body.String()
	if w.Code != 401 || !strings.Contains(body, `<html lang="ja">`) || !strings.Contains(body, "<h1>トークンが必要です</h1>") {
		t.Errorf("token page not Japanese: %d %s", w.Code, body)
	}
	if !strings.Contains(body, `<input type="hidden" name="lang" value="ja">`) {
		t.Error("no hidden lang input")
	}
	if !hasVaryAcceptLanguage(w.Header().Values("Vary")) {
		t.Error("token page: no Vary: Accept-Language")
	}
	body = serve(t, s, pairReq{path: "/pair?lang=%3Cscript%3E", remote: lanPeer, host: "192.168.1.5:9090"}).Body.String()
	if strings.Contains(body, `name="lang"`) || strings.Contains(body, "script") {
		t.Error("hostile lang reached the token page")
	}
	body = serve(t, s, pairReq{path: "/", remote: lanPeer, host: "192.168.1.5:9090", header: map[string]string{"Accept-Language": "ja"}}).Body.String()
	if !strings.Contains(body, `<html lang="ja">`) || strings.Contains(body, `name="lang"`) {
		t.Error("token page from Accept-Language")
	}
	// A bad token is reported in the chosen language's page.
	w = serve(t, s, pairReq{path: "/pair?token=nope&lang=ja", remote: lanPeer, host: "192.168.1.5:9090"})
	if w.Code != 401 || !strings.Contains(w.Body.String(), `class="err"`) || !strings.Contains(w.Body.String(), `<html lang="ja">`) {
		t.Errorf("bad token page: %d", w.Code)
	}
}

// TestSetupBuiltinLanguages renders /setup with the shipped catalogs: each
// language's own title and <html lang>, nothing left as a raw key.
func TestSetupBuiltinLanguages(t *testing.T) {
	s := newPairAPI(t, "0.0.0.0:9090", "0.0.0.0:8080", fakeIfaces)
	set := i18n.Builtin()
	for _, l := range set.Languages() {
		body := serve(t, s, pairReq{path: "/setup?lang=" + l.Code, remote: lanPeer, host: "192.168.1.5:9090"}).Body.String()
		if !strings.Contains(body, `<html lang="`+l.Code+`">`) {
			t.Errorf("%s: no <html lang>", l.Code)
		}
		if title := set.Pages(l.Code).T("setup.title", nil); !strings.Contains(body, "<title>"+html.EscapeString(title)+"</title>") {
			t.Errorf("%s: title %q missing", l.Code, title)
		}
		if l.Code != "en" && set.Pages(l.Code).T("setup.heading", nil) == set.Pages("en").T("setup.heading", nil) {
			t.Errorf("%s: heading not translated", l.Code)
		}
		for _, raw := range []string{"setup.", "pair.", "{download}", "{flag}"} {
			if strings.Contains(body, ">"+raw) || strings.Contains(body, raw+"<") || (strings.HasPrefix(raw, "{") && strings.Contains(body, raw)) {
				t.Errorf("%s: raw %q on the page", l.Code, raw)
			}
		}
	}
	body := serve(t, s, pairReq{path: "/pair?lang=ja"}).Body.String()
	if !strings.Contains(body, `<html lang="ja">`) || strings.Contains(body, "{lead}") || strings.Contains(body, "{port}") {
		t.Error("/pair?lang=ja with the built-in catalogs")
	}
}
