package api

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// TokenFileName is the API token's file name inside the CA directory
// (~/.peeling-machine/api-token by default).
const TokenFileName = "api-token"

// sessionCookieMaxAge keeps a phone's cookie across browser restarts while
// this process runs (the session secret dies with the process). Loopback
// browsers get the cookie re-set on every page load anyway.
const sessionCookieMaxAge = 30 * 24 * 60 * 60

// TokenPath returns where the API token lives for a given CA directory.
func TokenPath(dir string) string { return filepath.Join(dir, TokenFileName) }

// LoadOrCreateToken reads the API token from dir, generating a random one
// (32 bytes, hex) on first use. The file is created with mode 0600.
func LoadOrCreateToken(dir string) (string, error) {
	return loadOrCreateToken(dir, true)
}

func loadOrCreateToken(dir string, retry bool) (string, error) {
	p := TokenPath(dir)
	if b, err := os.ReadFile(p); err == nil {
		tok := strings.TrimSpace(string(b))
		if len(tok) < 32 {
			return "", fmt.Errorf("api token in %s is too short; delete the file to regenerate it", p)
		}
		// Keep the token and its directory private even when an older
		// version (or the user) left them open.
		if err := tighten(p, 0o600); err != nil {
			return "", err
		}
		if err := tighten(dir, 0o700); err != nil {
			return "", err
		}
		return tok, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(raw)
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) && retry {
		// Another process created it between our read and create.
		return loadOrCreateToken(dir, false)
	}
	if err != nil {
		return "", err
	}
	if _, err := f.WriteString(tok + "\n"); err != nil {
		f.Close()
		return "", err
	}
	return tok, f.Close()
}

// tighten sets mode on path when group or others have any access to it.
func tighten(path string, mode os.FileMode) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	if st.Mode().Perm()&0o077 != 0 {
		return os.Chmod(path, mode)
	}
	return nil
}

// publicAPIPaths answer without a token: the CA download (so
// `curl --cacert` flows keep working) and the liveness probe.
var publicAPIPaths = map[string]bool{
	"/api/ca":     true,
	"/api/health": true,
}

// publicPagePaths are pages outside /api that other devices may open
// without a token: /setup, the phone's side of pairing (pair.go), which
// shows only what /api/ca and the open proxy port already give away.
var publicPagePaths = map[string]bool{
	"/setup": true,
}

// guard wraps every request on the API port:
//
//  1. The Host header must be a loopback name, an IP literal, or the host of
//     the configured API address. This blocks DNS rebinding: a rebound
//     attacker page sends its own domain name as Host.
//  2. /api/* (except publicAPIPaths and CORS preflights) needs
//     `Authorization: Bearer <token>` or the GUI session cookie.
//  3. A top-level navigation to a GUI page from a loopback client sets the
//     session cookie, so the embedded GUI works with no pasting. Non-loopback
//     clients (a phone after the LAN opt-in) must first open
//     `/?token=<token>`, which swaps the token for the same cookie.
//     Hashed assets and publicPagePaths (/setup) are served to anyone.
//
// The cookie never carries the token: its value is a random per-process
// secret (see sessionSecret), so whoever picks it up (any local process can
// fetch / from loopback) gets a session that ends with this process, not the
// long-lived token from the 0600 token file.
//
// An empty s.Token disables steps 2 and 3; main always sets one.
func (s *Server) guard(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.hostAllowed(r.Host) {
			http.Error(w, "forbidden: Host header not allowed", http.StatusForbidden)
			return
		}
		if s.Token == "" {
			h.ServeHTTP(w, r)
			return
		}

		p := r.URL.Path
		if p == "/api" || strings.HasPrefix(p, "/api/") {
			if r.Method == http.MethodOptions || publicAPIPaths[p] || s.authorized(r, true) {
				h.ServeHTTP(w, r)
				return
			}
			w.Header().Set("WWW-Authenticate", `Bearer realm="peeling-machine"`)
			http.Error(w, "unauthorized: send Authorization: Bearer <token> (see `peeling-machine api token`)", http.StatusUnauthorized)
			return
		}

		// GUI paths. Hashed assets are public build output.
		if strings.HasPrefix(p, "/assets/") || publicPagePaths[p] {
			h.ServeHTTP(w, r)
			return
		}
		if q := r.URL.Query(); q.Has("token") {
			if !s.tokenEqual(q.Get("token")) {
				s.tokenRequired(w, r, "token.invalid")
				return
			}
			s.setSessionCookie(w, r)
			q.Del("token")
			// Same path, token dropped. "//host" or "/\\host" would be
			// read by browsers as another origin, so those go to "/".
			target := p
			if strings.HasPrefix(target, "//") || strings.HasPrefix(target, "/\\") {
				target = "/"
			}
			u := url.URL{Path: target, RawQuery: q.Encode()}
			http.Redirect(w, r, u.String(), http.StatusSeeOther)
			return
		}
		if isLoopbackRemote(r) {
			if isTopLevelNavigation(r) {
				s.setSessionCookie(w, r)
			}
		} else if !s.authorized(r, false) {
			s.tokenRequired(w, r, "")
			return
		}
		h.ServeHTTP(w, r)
	})
}

// hostAllowed is the DNS-rebinding check. IP literals are always accepted:
// rebinding needs a domain name the attacker controls, and phones on the LAN
// reach the API by IP.
func (s *Server) hostAllowed(hostHeader string) bool {
	h := normalizeHost(hostHeader)
	if h == "" {
		return false
	}
	if h == "localhost" || net.ParseIP(h) != nil {
		return true
	}
	if cfg, _, err := net.SplitHostPort(s.Addr); err == nil {
		if c := normalizeHost(cfg); c != "" && c == h {
			return true
		}
	}
	return false
}

func normalizeHost(hostport string) string {
	h := hostport
	if hh, _, err := net.SplitHostPort(hostport); err == nil {
		h = hh
	}
	h = strings.TrimSuffix(strings.Trim(h, "[]"), ".")
	return strings.ToLower(h)
}

// authorized accepts a bearer token, or the GUI session cookie. For API calls
// (csrf=true) the cookie only counts on a same-origin request: cookies are
// scoped by site, not port, so SameSite=Strict still sends ours with a
// request from a page on another localhost port. Browsers can't forge the
// Authorization header cross-origin, so bearer requests need no such check.
func (s *Server) authorized(r *http.Request, csrf bool) bool {
	if v := r.Header.Get("Authorization"); v != "" {
		scheme, tok, ok := strings.Cut(v, " ")
		return ok && strings.EqualFold(scheme, "Bearer") && s.tokenEqual(strings.TrimSpace(tok))
	}
	if c, err := r.Cookie(sessionCookieName(r)); err == nil {
		return s.sessionEqual(c.Value) && (!csrf || sameOriginRequest(r))
	}
	return false
}

// sameOriginRequest rejects requests a browser marks as coming from another
// origin: Sec-Fetch-Site other than same-origin/none, or an Origin header
// whose host:port differs from Host. Clients that send neither (older
// browsers on same-origin GETs, curl) pass.
func sameOriginRequest(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "same-origin", "none":
	default:
		return false
	}
	if o := r.Header.Get("Origin"); o != "" {
		u, err := url.Parse(o)
		if err != nil || !strings.EqualFold(u.Host, r.Host) {
			return false
		}
	}
	return true
}

func (s *Server) tokenEqual(got string) bool {
	return got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(s.Token)) == 1
}

func (s *Server) sessionEqual(got string) bool {
	return got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(s.sessionSecret())) == 1
}

// sessionSecret is the GUI cookie's value: 32 random bytes, hex, made once
// per process and never written to disk. A restart signs every browser out;
// loopback browsers get a fresh cookie on their next page load, other
// devices open the token link again.
func (s *Server) sessionSecret() string {
	s.sessionOnce.Do(func() {
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			panic("api: no randomness for the session secret: " + err.Error())
		}
		s.session = hex.EncodeToString(raw)
	})
	return s.session
}

// sessionCookieName includes the port: cookies are not port-scoped, so two
// instances on one machine would otherwise overwrite each other's cookie.
func sessionCookieName(r *http.Request) string {
	if _, port, err := net.SplitHostPort(r.Host); err == nil && port != "" {
		return "pm_session_" + port
	}
	return "pm_session"
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName(r),
		Value:    s.sessionSecret(),
		Path:     "/",
		MaxAge:   sessionCookieMaxAge,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
}

// isTopLevelNavigation reports whether the browser marks r as the user
// opening a page: Sec-Fetch-Mode "navigate" and Sec-Fetch-Dest "document".
// A fetch, iframe, image or script load from some other page gets no cookie.
// A header the client did not send (curl, older browsers) is not held
// against it, so those still work.
func isTopLevelNavigation(r *http.Request) bool {
	if m := r.Header.Get("Sec-Fetch-Mode"); m != "" && m != "navigate" {
		return false
	}
	if d := r.Header.Get("Sec-Fetch-Dest"); d != "" && d != "document" {
		return false
	}
	return true
}

func isLoopbackRemote(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// tokenFormTargets are the pages the token form may send the token back
// to, so the swap lands there; any other path gets "/".
var tokenFormTargets = map[string]bool{"/": true, "/pair": true}

// tokenRequired is shown to non-loopback browsers that have no cookie yet.
// It's plain server-rendered HTML so it works without the GUI bundle, in
// the request's language (pagelang.go); msgKey names a catalog message to
// show above the form, or is empty. The form submits to the page that was
// asked for when it is one of tokenFormTargets (/pair), else to /, and
// carries the language when ?lang= chose it.
func (s *Server) tokenRequired(w http.ResponseWriter, r *http.Request, msgKey string) {
	// A fixed list, never the request path: browsers drop tabs and line
	// breaks from URLs, so a reflected "/%09/evil.example" would become
	// "//evil.example" and send the pasted token to another host.
	action := "/"
	if tokenFormTargets[r.URL.Path] {
		action = r.URL.Path
	}
	d := struct {
		L      pageLang
		Msg    string
		Action string
	}{L: s.pageLang(r, action, "token.title"), Action: action}
	if msgKey != "" {
		d.Msg = d.L.T(msgKey)
	}
	var buf bytes.Buffer
	if err := tokenTmpl.Execute(&buf, d); err != nil {
		http.Error(w, "render: "+err.Error(), http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Add("Vary", "Accept-Language")
	// The pasted token may only go to this origin.
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write(buf.Bytes())
}

var tokenTmpl = template.Must(template.New("token").Funcs(pageFuncs).Parse(langSwitch + `<!doctype html>
<html lang="{{.L.Code}}"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.L.Title}}</title>
<style>body{font:16px system-ui,sans-serif;max-width:32rem;margin:3rem auto;padding:0 1rem}
code{background:#8882;padding:0 .3em}input{width:100%;font:inherit;padding:.4em;box-sizing:border-box}
button{margin-top:.6em;font:inherit;padding:.4em 1em}.err{color:#c33}
.langs{margin-top:2.5rem;font-size:.9rem;display:flex;flex-wrap:wrap;gap:.3rem .9rem}</style></head>
<body><h1>{{.L.T "token.heading"}}</h1>{{if .Msg}}<p class="err">{{.Msg}}</p>{{end}}
<p>{{.L.F "token.body" "url" (code "peeling-machine api url") "token" (code "peeling-machine api token")}}</p>
<form method="get" action="{{.Action}}"><input name="token" type="password" autocomplete="off" aria-label="{{.L.T "token.input"}}" autofocus>
{{if .L.Chosen}}<input type="hidden" name="lang" value="{{.L.Code}}">{{end}}
<button type="submit">{{.L.T "token.continue"}}</button></form>
{{template "langs" .L}}</body></html>
`))
