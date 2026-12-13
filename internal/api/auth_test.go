package api

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bowen/peeling-machine/internal/ca"
	"github.com/bowen/peeling-machine/internal/capture"
)

const testToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// newTokenAPI is newAPI with the token check switched on.
func newTokenAPI(t *testing.T) (*Server, *httptest.Server) {
	t.Helper()
	c, err := ca.LoadOrCreate(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := New("127.0.0.1:9090", capture.NewStore(100), c)
	s.Token = testToken
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return s, ts
}

func do(t *testing.T, c *http.Client, req *http.Request) *http.Response {
	t.Helper()
	if c == nil {
		c = http.DefaultClient
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func TestIsLocalOrigin(t *testing.T) {
	cases := map[string]bool{
		"http://localhost:5173":             true,
		"http://localhost":                  true,
		"https://localhost:8443":            true,
		"http://127.0.0.1:9090":             true,
		"http://[::1]:3000":                 true,
		"http://LOCALHOST:5173":             true,
		"":                                  false,
		"null":                              false,
		"http://localhost.evil.com":         false,
		"http://localhost.evil.com:5173":    false,
		"http://127.0.0.1.nip.io":           false,
		"http://localhost@evil.com":         false,
		"http://evil.com":                   false,
		"ftp://localhost":                   false,
		"file://localhost":                  false,
		"http://localhost:5173/some/path":   false,
		"http://192.168.1.5:5173":           false,
		"chrome-extension://abcdefghijklmn": false,
	}
	for in, want := range cases {
		if got := isLocalOrigin(in); got != want {
			t.Errorf("isLocalOrigin(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestCORSRejectsLookalikeOrigin(t *testing.T) {
	_, ts := newAPI(t)
	req, _ := http.NewRequest("OPTIONS", ts.URL+"/api/exchanges", nil)
	req.Header.Set("Origin", "http://localhost.evil.com")
	resp := do(t, nil, req)
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("lookalike origin got ACAO %q", got)
	}
}

func TestHostAllowlist(t *testing.T) {
	_, ts := newAPI(t)
	cases := []struct {
		host string
		ok   bool
	}{
		{"localhost:9090", true},
		{"LOCALHOST:9090", true},
		{"localhost", true},
		{"127.0.0.1:9090", true},
		{"[::1]:9090", true},
		{"192.168.1.5:9090", true}, // phones on the LAN use the IP
		{"evil.com", false},
		{"evil.com:9090", false},
		{"localhost.evil.com:9090", false},
		{"rebind.127.0.0.1.nip.io:9090", false},
	}
	for _, path := range []string{"/", "/api/health", "/api/ca", "/api/exchanges"} {
		for _, c := range cases {
			req, _ := http.NewRequest("GET", ts.URL+path, nil)
			req.Host = c.host
			resp := do(t, nil, req)
			if forbidden := resp.StatusCode == http.StatusForbidden; forbidden == c.ok {
				t.Errorf("GET %s Host=%q: status %d, want allowed=%v", path, c.host, resp.StatusCode, c.ok)
			}
		}
	}
}

func TestHostAllowlistIncludesConfiguredHost(t *testing.T) {
	s := &Server{Addr: "mybox.local:9090"}
	if !s.hostAllowed("mybox.local:9090") || !s.hostAllowed("MyBox.local.") {
		t.Fatal("configured API host should be allowed")
	}
	if s.hostAllowed("other.local:9090") {
		t.Fatal("unrelated host allowed")
	}
	if (&Server{Addr: ":9090"}).hostAllowed("evil.com") {
		t.Fatal("empty configured host must not allow everything")
	}
}

func TestTokenRequiredOnAPI(t *testing.T) {
	_, ts := newTokenAPI(t)
	get := func(path, auth string) int {
		req, _ := http.NewRequest("GET", ts.URL+path, nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		return do(t, nil, req).StatusCode
	}
	if got := get("/api/exchanges", ""); got != http.StatusUnauthorized {
		t.Fatalf("no token: %d", got)
	}
	if got := get("/api/exchanges", "Bearer wrong"); got != http.StatusUnauthorized {
		t.Fatalf("wrong token: %d", got)
	}
	if got := get("/api/exchanges", "Basic "+testToken); got != http.StatusUnauthorized {
		t.Fatalf("wrong scheme: %d", got)
	}
	if got := get("/api/exchanges", "Bearer "+testToken); got != http.StatusOK {
		t.Fatalf("good token: %d", got)
	}
	if got := get("/api/exchanges", "bearer "+testToken); got != http.StatusOK {
		t.Fatalf("lowercase scheme: %d", got)
	}
	if got := get("/api/exchanges/1", ""); got != http.StatusUnauthorized {
		t.Fatalf("detail without token: %d", got)
	}
	if got := get("/api/stream", ""); got != http.StatusUnauthorized {
		t.Fatalf("stream without token: %d", got)
	}
	for _, p := range []string{"/api/ca", "/api/health"} {
		if got := get(p, ""); got != http.StatusOK {
			t.Fatalf("%s should be public, got %d", p, got)
		}
	}

	req, _ := http.NewRequest("DELETE", ts.URL+"/api/exchanges", nil)
	if got := do(t, nil, req).StatusCode; got != http.StatusUnauthorized {
		t.Fatalf("DELETE without token: %d", got)
	}

	// CORS preflights never carry credentials, so they must pass.
	req, _ = http.NewRequest("OPTIONS", ts.URL+"/api/exchanges", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	resp := do(t, nil, req)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("preflight: %d", resp.StatusCode)
	}
	if !strings.Contains(resp.Header.Get("Access-Control-Allow-Headers"), "Authorization") {
		t.Fatalf("preflight must allow the Authorization header")
	}
}

// TestGUICookieLoopback: loading the GUI from loopback sets the token cookie,
// and the browser's later /api calls (including SSE) succeed with it alone.
func TestGUICookieLoopback(t *testing.T) {
	_, ts := newTokenAPI(t)
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	req, _ := http.NewRequest("GET", ts.URL+"/", nil)
	resp := do(t, client, req)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GUI page: %d", resp.StatusCode)
	}
	var cookie *http.Cookie
	for _, c := range resp.Cookies() {
		if strings.HasPrefix(c.Name, "pm_token_") {
			cookie = c
		}
	}
	if cookie == nil {
		t.Fatalf("no token cookie set; got %v", resp.Cookies())
	}
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" || cookie.Value != testToken {
		t.Fatalf("cookie attributes: %+v", cookie)
	}

	for _, p := range []string{"/api/exchanges", "/api/stream"} {
		req, _ := http.NewRequest("GET", ts.URL+p, nil)
		if got := do(t, client, req).StatusCode; got != http.StatusOK {
			t.Fatalf("%s with cookie: %d", p, got)
		}
	}
}

// TestGUINonLoopback covers a phone on the LAN: no cookie until it opens
// /?token=…, which sets the cookie and redirects the token out of the URL.
func TestGUINonLoopback(t *testing.T) {
	s, _ := newTokenAPI(t)
	h := s.Handler()
	serve := func(target string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "http://192.168.1.5:9090"+target, nil)
		req.RemoteAddr = "192.168.1.20:51234"
		if cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	rec := serve("/", nil)
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "Token required") {
		t.Fatalf("no cookie: %d %q", rec.Code, rec.Body.String())
	}
	if len(rec.Result().Cookies()) != 0 {
		t.Fatal("non-loopback client must not get the cookie for free")
	}

	rec = serve("/?token=nope", nil)
	if rec.Code != http.StatusUnauthorized || len(rec.Result().Cookies()) != 0 {
		t.Fatalf("bad token: %d cookies=%v", rec.Code, rec.Result().Cookies())
	}

	rec = serve("/?token="+testToken, nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("good token: %d Location=%q", rec.Code, rec.Header().Get("Location"))
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "pm_token_9090" {
		t.Fatalf("cookie after token link: %v", cookies)
	}

	// The redirect must stay on this origin.
	for _, evil := range []string{"//evil.com", "/%5Cevil.com"} {
		rec = serve(evil+"?token="+testToken, nil)
		if loc := rec.Header().Get("Location"); loc != "/" {
			t.Fatalf("redirect for %s: Location=%q, want /", evil, loc)
		}
	}
	rec = serve("/deep/route?x=1&token="+testToken, nil)
	if loc := rec.Header().Get("Location"); loc != "/deep/route?x=1" {
		t.Fatalf("redirect should keep path and other params: %q", loc)
	}

	if rec = serve("/", cookies[0]); rec.Code != http.StatusOK {
		t.Fatalf("with cookie: %d", rec.Code)
	}
	if rec = serve("/api/exchanges", cookies[0]); rec.Code != http.StatusOK {
		t.Fatalf("api with cookie: %d", rec.Code)
	}
	// Hashed assets are public build output; they must not be gated.
	if rec = serve("/assets/missing.js", nil); rec.Code == http.StatusUnauthorized {
		t.Fatal("assets should not require the token")
	}
}

func TestLoadOrCreateToken(t *testing.T) {
	dir := t.TempDir()
	tok, err := LoadOrCreateToken(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(tok) != 64 {
		t.Fatalf("token length %d", len(tok))
	}
	info, err := os.Stat(TokenPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("token file mode %v, want 0600", perm)
	}
	again, err := LoadOrCreateToken(dir)
	if err != nil || again != tok {
		t.Fatalf("reload: %q %v, want %q", again, err, tok)
	}

	// A dangling symlink must fail, not recurse forever.
	linkDir := t.TempDir()
	if err := os.Symlink(filepath.Join(linkDir, "missing"), TokenPath(linkDir)); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOrCreateToken(linkDir); err == nil {
		t.Fatal("dangling symlink should be an error")
	}

	if err := os.WriteFile(TokenPath(dir), []byte("short\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOrCreateToken(dir); err == nil {
		t.Fatal("short token should be rejected")
	}
}

// TestCookieRejectedCrossOrigin: a page on another localhost port is
// "same-site", so the browser sends our SameSite=Strict cookie with its
// requests. The API must not accept the cookie unless the request is
// same-origin; the bearer header still works from anywhere.
func TestCookieRejectedCrossOrigin(t *testing.T) {
	_, ts := newTokenAPI(t)
	host := strings.TrimPrefix(ts.URL, "http://")
	_, port, _ := strings.Cut(host, ":")
	cookie := &http.Cookie{Name: "pm_token_" + port, Value: testToken}

	cases := []struct {
		name    string
		headers map[string]string
		want    int
	}{
		{"plain same-origin GET", nil, http.StatusOK},
		{"fetch same-origin", map[string]string{"Sec-Fetch-Site": "same-origin"}, http.StatusOK},
		{"own Origin", map[string]string{"Origin": "http://" + host}, http.StatusOK},
		{"other localhost port", map[string]string{"Origin": "http://localhost:3000"}, http.StatusUnauthorized},
		{"same-site by fetch metadata", map[string]string{"Sec-Fetch-Site": "same-site"}, http.StatusUnauthorized},
		{"cross-site", map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example"}, http.StatusUnauthorized},
		{"opaque origin", map[string]string{"Origin": "null"}, http.StatusUnauthorized},
	}
	for _, c := range cases {
		req, _ := http.NewRequest("DELETE", ts.URL+"/api/exchanges", nil)
		req.AddCookie(cookie)
		for k, v := range c.headers {
			req.Header.Set(k, v)
		}
		got := do(t, nil, req).StatusCode
		if c.want == http.StatusOK && got != http.StatusNoContent || c.want != http.StatusOK && got != c.want {
			t.Errorf("%s: status %d, want %d", c.name, got, c.want)
		}
	}

	req, _ := http.NewRequest("DELETE", ts.URL+"/api/exchanges", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	req.Header.Set("Authorization", "Bearer "+testToken)
	if got := do(t, nil, req).StatusCode; got != http.StatusNoContent {
		t.Fatalf("bearer from another origin: %d", got)
	}
}
