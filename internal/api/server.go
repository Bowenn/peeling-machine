// Package api exposes the capture store to the GUI over HTTP: JSON endpoints
// plus a Server-Sent Events stream of new exchanges. Lives on its own port
// (default 127.0.0.1:9090) so the proxy port only speaks proxy protocol.
// Access control (Host allowlist, API token) lives in auth.go.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bowen/peeling-machine/internal/breakpoint"
	"github.com/bowen/peeling-machine/internal/ca"
	"github.com/bowen/peeling-machine/internal/capture"
	"github.com/bowen/peeling-machine/internal/decode"
	"github.com/bowen/peeling-machine/internal/i18n"
	"github.com/bowen/peeling-machine/internal/rewrite"
	"github.com/bowen/peeling-machine/web"
)

type Server struct {
	Addr  string
	Store capture.Store
	CA    *ca.CA
	// Token is required on /api/* (see auth.go). Empty disables the token
	// check; main always sets it from LoadOrCreateToken.
	Token string
	// Breakpoints backs /api/breakpoints and /api/held; nil makes them 503.
	Breakpoints *breakpoint.Manager
	// Replayer backs the replay endpoints; nil makes them answer 503.
	Replayer Replayer
	// Rewrites backs /api/rewrites; nil makes it 503.
	Rewrites *rewrite.Manager
	// Protocols backs /api/protocols and decodes tcp exchanges on
	// GET /api/exchanges/{id}?decode=1; nil makes /api/protocols 503 and
	// decodes nothing.
	Protocols *decode.Manager
	// BodyCap caps each body of an imported HAR entry, like the proxy's
	// --body-cap caps captures; 0 keeps imported bodies whole.
	BodyCap int64
	// MessageCap caps the messages of an imported WebSocket, like the
	// proxy's --message-cap; 0 means capture.DefaultMaxMessages.
	MessageCap int
	// ProxyAddr is the proxy's listen address, for the pairing pages
	// (/pair, /setup): the address a phone enters and whether the proxy is
	// on the LAN at all.
	ProxyAddr string
	// Locales are the languages of the pairing and token pages and of
	// /api/locales (the GUI's outside languages); nil means
	// i18n.Builtin(). i18n.FromDir adds the --locales folder.
	Locales *i18n.Set

	// lanAddrs lists this machine's interface addresses for /pair; nil
	// means interfaceAddrs. Tests set it before serving.
	lanAddrs func() ([]LANAddr, error)

	// mu guards http and stopping: ListenAndServe and Shutdown run on
	// different goroutines, and a signal may arrive before serving starts.
	mu       sync.Mutex
	http     *http.Server
	stopping chan struct{} // closed by Shutdown; ends open streams

	// session is the GUI cookie's value; see sessionSecret in auth.go.
	sessionOnce sync.Once
	session     string
}

func New(addr string, store capture.Store, c *ca.CA) *Server {
	return &Server{Addr: addr, Store: store, CA: c}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/exchanges", s.listExchanges)
	mux.HandleFunc("DELETE /api/exchanges", s.clearExchanges)
	mux.HandleFunc("GET /api/exchanges/{id}", s.getExchange)
	mux.HandleFunc("GET /api/export.har", s.exportHAR)
	mux.HandleFunc("POST /api/import.har", s.importHAR)
	mux.HandleFunc("POST /api/exchanges/{id}/replay", s.replayExchange)
	mux.HandleFunc("POST /api/replay", s.replayAdHoc)
	mux.HandleFunc("GET /api/breakpoints", s.listBreakpoints)
	mux.HandleFunc("POST /api/breakpoints", s.addBreakpoint)
	mux.HandleFunc("DELETE /api/breakpoints", s.clearBreakpoints)
	mux.HandleFunc("PUT /api/breakpoints/{id}", s.updateBreakpoint)
	mux.HandleFunc("DELETE /api/breakpoints/{id}", s.deleteBreakpoint)
	mux.HandleFunc("GET /api/held", s.listHeld)
	mux.HandleFunc("POST /api/held/release", s.releaseHeldInOrder)
	mux.HandleFunc("GET /api/held/{id}", s.getHeld)
	mux.HandleFunc("POST /api/held/{id}/release", s.releaseHeld)
	mux.HandleFunc("POST /api/held/{id}/abort", s.abortHeld)
	mux.HandleFunc("GET /api/rewrites", s.getRewrites)
	mux.HandleFunc("PUT /api/rewrites", s.putRewrites)
	mux.HandleFunc("GET /api/protocols", s.getProtocols)
	mux.HandleFunc("PUT /api/protocols", s.putProtocols)
	mux.HandleFunc("GET /api/locales", s.getLocales)
	mux.HandleFunc("GET /api/locales/{code}", s.getLocale)
	mux.HandleFunc("GET /api/stream", s.streamExchanges)
	mux.HandleFunc("GET /api/ca", s.downloadCA)
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	// Phone pairing (pair.go): server-rendered, so they work without the SPA.
	mux.HandleFunc("GET /pair", s.pairPage)
	mux.HandleFunc("GET /setup", s.setupPage)
	// Everything not under /api/ is the embedded React SPA.
	mux.Handle("/", spaHandler(web.DistFS()))
	return s.guard(withCORS(mux))
}

// ListenAndServe serves the API on Addr until Shutdown; after Shutdown
// (even one that came first) it returns http.ErrServerClosed.
func (s *Server) ListenAndServe() error {
	return s.server().ListenAndServe()
}

// Serve is ListenAndServe on a listener the caller opened (a free port:
// Addr should then name ln's address, for the Host allowlist).
func (s *Server) Serve(ln net.Listener) error {
	return s.server().Serve(ln)
}

func (s *Server) server() *http.Server {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.http == nil {
		s.http = &http.Server{Addr: s.Addr, Handler: s.Handler()}
		if s.stopped() {
			s.http.Close() // serving then returns ErrServerClosed
		}
	}
	return s.http
}

// Shutdown stops the server gracefully. Open /api/stream responses never
// finish on their own, so they are ended first; otherwise a GUI tab would
// hold Shutdown until ctx expires.
func (s *Server) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	if !s.stopped() {
		close(s.stopChanLocked())
	}
	if s.http == nil {
		// Not serving yet: ListenAndServe will see stopping and not start.
		s.mu.Unlock()
		return nil
	}
	srv := s.http
	s.mu.Unlock()
	return srv.Shutdown(ctx)
}

// stopChan is closed when Shutdown starts.
func (s *Server) stopChan() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopChanLocked()
}

func (s *Server) stopChanLocked() chan struct{} {
	if s.stopping == nil {
		s.stopping = make(chan struct{})
	}
	return s.stopping
}

// stopped reports whether Shutdown has started; s.mu is held.
func (s *Server) stopped() bool {
	select {
	case <-s.stopChanLocked():
		return true
	default:
		return false
	}
}

// listExchanges is the listing and the server-side search: the filter
// fields are capture.Filter's (the MCP tools' and the GUI's filter model),
// before_id / after_id page by id, and total counts every match.
func (s *Server) listExchanges(w http.ResponseWriter, r *http.Request) {
	query, err := searchQuery(r.URL.Query(), 100)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	page, err := s.Store.Search(query)
	if err != nil {
		http.Error(w, "search: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if page.Exchanges == nil {
		page.Exchanges = []*capture.Exchange{}
	}
	out := map[string]any{
		"exchanges": page.Exchanges,
		"total":     page.Total,
	}
	if k := storeKind(s.Store); k != "" {
		out["store"] = k
	}
	writeJSON(w, http.StatusOK, out)
}

// storeKind names the capture store for clients: "ring" keeps only the
// newest exchanges in memory, "sqlite" the saved history (--store).
func storeKind(st capture.Store) string {
	switch st.(type) {
	case *capture.RingStore:
		return "ring"
	case *capture.SQLiteStore:
		return "sqlite"
	}
	return ""
}

// searchQuery reads the search parameters shared by GET /api/exchanges and
// GET /api/export.har: capture.Filter's fields, before_id / after_id,
// limit (defaultLimit when absent) and bodies. The error is a bad value.
func searchQuery(q url.Values, defaultLimit int) (capture.Query, error) {
	query := capture.Query{Limit: defaultLimit}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return capture.Query{}, fmt.Errorf("limit: want an integer")
		}
		query.Limit = n
	}
	for _, c := range []struct {
		name string
		dst  *uint64
	}{{"before_id", &query.BeforeID}, {"after_id", &query.AfterID}} {
		if v := q.Get(c.name); v != "" {
			n, err := strconv.ParseUint(v, 10, 64)
			if err != nil {
				return capture.Query{}, fmt.Errorf("%s: want a non-negative integer", c.name)
			}
			*c.dst = n
		}
	}
	if v := q.Get("bodies"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return capture.Query{}, fmt.Errorf("bodies: want true or false")
		}
		query.NoBodies = !b
	}
	f, err := capture.ParseFilter(q)
	if err != nil {
		return capture.Query{}, err
	}
	query.Filter = f
	query.Now = time.Now()
	if _, err := f.Compile(query.Now); err != nil {
		return capture.Query{}, err
	}
	return query, nil
}

func (s *Server) clearExchanges(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.Clear(); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) getExchange(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	ex, ok := s.Store.Get(id)
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if wantDecode(r) {
		writeJSON(w, http.StatusOK, s.withDecoded(ex))
		return
	}
	writeJSON(w, http.StatusOK, ex)
}

// downloadCA serves the root CA as PEM. application/x-x509-ca-cert is the
// type iOS Safari offers to install as a profile (and Firefox to import);
// Android installs the downloaded .crt from its settings. PEM is accepted by
// both, and by curl --cacert.
func (s *Server) downloadCA(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/x-x509-ca-cert")
	w.Header().Set("Content-Disposition", `attachment; filename="peeling-machine-ca.crt"`)
	_, _ = w.Write(s.CA.CertPEM)
}

func (s *Server) streamExchanges(w http.ResponseWriter, r *http.Request) {
	if wantLive(r) {
		s.streamLive(w, r)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	// Subscribe before the headers go out: once the client sees them it may
	// expect anything published from then on, so nothing may fall in between.
	ch, cancel := s.Store.Subscribe()
	defer cancel()
	stop := s.stopChan()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-stop:
			return
		case ex, ok := <-ch:
			if !ok {
				return
			}
			b, err := json.Marshal(ex)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "event: exchange\ndata: %s\n\n", b)
			flusher.Flush()
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// withCORS lets pages on a loopback origin (any port) call the API with a
// bearer token. Credentials (the GUI cookie) are never allowed cross-origin;
// the GUI is same-origin, and the Vite dev server proxies /api.
func withCORS(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if isLocalOrigin(origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// spaHandler serves files from the embedded GUI FS. Unknown paths fall back
// to index.html so client-side routes (if any) still load. /assets/* keeps
// its 404 behavior — hashed asset names should never be rewritten.
func spaHandler(fsys fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(fsys))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := strings.TrimPrefix(r.URL.Path, "/")
		if clean == "" {
			fileServer.ServeHTTP(w, r)
			return
		}
		if _, err := fs.Stat(fsys, clean); err != nil {
			if errors.Is(err, fs.ErrNotExist) && !strings.HasPrefix(clean, "assets/") {
				r2 := r.Clone(r.Context())
				r2.URL.Path = "/"
				fileServer.ServeHTTP(w, r2)
				return
			}
		}
		fileServer.ServeHTTP(w, r)
	})
}

// isLocalOrigin accepts http(s) origins whose host is exactly localhost,
// 127.0.0.1 or [::1], on any port. A prefix check would also accept
// http://localhost.evil.com.
func isLocalOrigin(origin string) bool {
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") ||
		u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}
