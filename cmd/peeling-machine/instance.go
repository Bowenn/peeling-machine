package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/bowen/peeling-machine/internal/api"
	"github.com/bowen/peeling-machine/internal/breakpoint"
	"github.com/bowen/peeling-machine/internal/ca"
	"github.com/bowen/peeling-machine/internal/capture"
	"github.com/bowen/peeling-machine/internal/config"
	"github.com/bowen/peeling-machine/internal/decode"
	"github.com/bowen/peeling-machine/internal/i18n"
	"github.com/bowen/peeling-machine/internal/proxy"
	"github.com/bowen/peeling-machine/internal/proxyenv"
	"github.com/bowen/peeling-machine/internal/rewrite"
	"github.com/bowen/peeling-machine/internal/transport"
)

// headlessOpts are the options run and record add to the proxy's flags
// (docs/ci.md).
type headlessOpts struct {
	// harPath: write a HAR file of the captures when the instance stops.
	harPath string
	// addrFile: write the bound addresses there (JSON) once listening;
	// "-" prints them as one JSON line on stdout (run only).
	addrFile string
	// ephemeralCA: a new CA in a temporary directory, removed on exit.
	ephemeralCA bool
	// noAPI: no API port (record only).
	noAPI bool
	// summary: counts by status to stderr when the instance stops.
	summary bool

	// stderr gets the warnings and the summary (default os.Stderr).
	stderr io.Writer
	// upstream replaces the upstream the flags describe (tests: an origin
	// with its own certificate). It is still wrapped by GuardSelf.
	upstream transport.RoundTripper
}

// proxyFlags defines the flags of a proxy instance (run and record).
func proxyFlags(fs *flag.FlagSet, cfg *config.Config) {
	fs.StringVar(&cfg.ProxyAddr, "proxy-addr", cfg.ProxyAddr, "proxy listen address: HTTP proxy and SOCKS5 on one port (port 0: a free port)")
	fs.StringVar(&cfg.APIAddr, "api-addr", cfg.APIAddr, "API + SSE listen address (port 0: a free port)")
	fs.StringVar(&cfg.CADir, "ca-dir", cfg.CADir, "directory for root CA material")
	fs.IntVar(&cfg.BufferSize, "buffer-size", cfg.BufferSize, "capture ring size (--store=ring)")
	fs.StringVar(&cfg.Store, "store", cfg.Store, "where captures live: ring (in memory, the newest --buffer-size) or sqlite (--store-path, kept across restarts)")
	fs.StringVar(&cfg.StorePath, "store-path", cfg.StorePath, "SQLite capture database for --store=sqlite (default captures.db in --ca-dir). It holds decrypted traffic")
	fs.IntVar(&cfg.StoreMaxRows, "store-max-rows", cfg.StoreMaxRows, "--store=sqlite: keep at most this many exchanges, dropping the oldest (0: no limit)")
	fs.DurationVar(&cfg.StoreMaxAge, "store-max-age", cfg.StoreMaxAge, "--store=sqlite: drop exchanges older than this (0: keep forever)")
	fs.Int64Var(&cfg.BodyCap, "body-cap", cfg.BodyCap, "per-body byte cap for captures (also the byte cap of a stream's messages)")
	fs.IntVar(&cfg.MessageCap, "message-cap", cfg.MessageCap, "messages kept per stream exchange (WebSocket, TCP, UDP)")
	fs.StringVar(&cfg.UpstreamHTTP, "upstream-http", cfg.UpstreamHTTP, "chain through an HTTP upstream proxy, e.g. http://user:pass@host:8080")
	fs.StringVar(&cfg.UpstreamSOCKS5, "upstream-socks5", cfg.UpstreamSOCKS5, "chain through a SOCKS5 proxy, e.g. host:1080 or socks5://user:pass@host:1080")
	fs.StringVar(&cfg.ProxiesConfig, "proxies-config", cfg.ProxiesConfig, "JSON rules file for per-host upstream dispatch (see docs/proxies.md); overrides --upstream-http/--upstream-socks5")
	fs.StringVar(&cfg.Protocols, "protocols", cfg.Protocols, "JSON protocol decoders file for raw TCP streams, hot-reloaded and saved by PUT /api/protocols (see docs/protocols.md); created on first save. Empty keeps decoders in memory only")
	fs.StringVar(&cfg.Locales, "locales", cfg.Locales, "folder of language files that add or correct the GUI's and the pairing pages' languages, reloaded when they change (see docs/i18n.md; peeling-machine locales template|check|list). Default: locales in --ca-dir, if it exists")
	fs.StringVar(&cfg.Rewrites, "rewrites", cfg.Rewrites, "JSON rewrite rules file, hot-reloaded and saved by the GUI / PUT /api/rewrites (see docs/rewrites.md); created on first save. Empty keeps rules in memory only")
	fs.StringVar(&cfg.TLSPassthrough, "tls-passthrough", cfg.TLSPassthrough, "comma-separated host globs whose TLS is tunneled without decryption (apps that pin certificates), e.g. '*.apple.com,pinned.example.com'")
	fs.StringVar(&cfg.TLSPassthroughFile, "tls-passthrough-file", cfg.TLSPassthroughFile, "file of host globs to tunnel without decryption, one per line ('#' comments), reloaded when it changes; adds to --tls-passthrough")
	fs.DurationVar(&cfg.HoldTimeout, "hold-timeout", cfg.HoldTimeout, "default time a breakpoint hold waits before it is released as-is (rules can set their own)")
	fs.DurationVar(&cfg.KeepAliveTimeout, "keepalive-timeout", cfg.KeepAliveTimeout, "close an HTTP connection (plain, or an intercepted / plain-HTTP tunnel) after this long without a new request (0: never)")
	fs.DurationVar(&cfg.StreamIdleTimeout, "stream-idle-timeout", cfg.StreamIdleTimeout, "close a raw TCP, TLS passthrough or WebSocket / upgraded connection after this long with no bytes either way (0: never)")
	fs.IntVar(&cfg.MaxUDPAssociations, "max-udp-associations", cfg.MaxUDPAssociations, "concurrent SOCKS5 UDP associations; more are refused (0: no limit)")
}

// headlessFlags defines the options shared by run and record.
func headlessFlags(fs *flag.FlagSet, o *headlessOpts) {
	fs.StringVar(&o.harPath, "har", o.harPath, "write the captured HTTP and WebSocket exchanges to this HAR file on exit (0600 on Unix; on Windows it inherits the folder's permissions; tcp / udp are left out)")
	fs.StringVar(&o.addrFile, "addr-file", o.addrFile, "once listening, write the bound addresses and CA paths to this file as JSON (removed on exit); useful with port 0")
	fs.BoolVar(&o.ephemeralCA, "ephemeral-ca", o.ephemeralCA, "use a new CA (and API token) in a temporary directory, removed on exit, instead of --ca-dir")
	fs.BoolVar(&o.summary, "summary", o.summary, "print counts by status to stderr on exit")
}

// instance is a running proxy + API, as run and record start it.
type instance struct {
	cfg    config.Config
	opts   headlessOpts
	logger *slog.Logger

	ca    *ca.CA
	store capture.Store
	proxy *proxy.Server
	api   *api.Server // nil with noAPI

	proxyLn, apiLn net.Listener
	addrs          proxyenv.Addrs
	token          string

	// closers run last first when the instance stops (or fails to start).
	closers []func()
}

// startInstance opens everything an instance needs, listening already,
// but serves nothing yet (serve). The listeners are bound first so that
// free ports (port 0) are known to the self-guard, the API's Host check
// and the address file.
func startInstance(cfg config.Config, o headlessOpts, logger *slog.Logger) (in *instance, err error) {
	if cfg.BodyCap < 0 {
		return nil, errors.New("--body-cap must not be negative")
	}
	switch {
	case cfg.KeepAliveTimeout < 0:
		return nil, errors.New("--keepalive-timeout must not be negative")
	case cfg.StreamIdleTimeout < 0:
		return nil, errors.New("--stream-idle-timeout must not be negative")
	case cfg.MaxUDPAssociations < 0:
		return nil, errors.New("--max-udp-associations must not be negative")
	}
	if o.stderr == nil {
		o.stderr = os.Stderr
	}
	in = &instance{cfg: cfg, opts: o, logger: logger}
	defer func() {
		if err != nil {
			in.close()
			in = nil
		}
	}()

	// Ephemeral CA directories of instances that were killed outright.
	sweepEphemeral(os.TempDir(), logger)
	if o.ephemeralCA {
		if cfg.Store == "sqlite" && cfg.StorePath == "" {
			return in, errors.New("--ephemeral-ca removes its directory on exit, and with it the default --store-path: give --store-path to keep the database")
		}
		dir, release, err := makeEphemeralDir("")
		if err != nil {
			return in, fmt.Errorf("ephemeral ca: %w", err)
		}
		// Closers run last first: the owner file is unlocked and closed
		// (Windows can't delete an open file) before the removal.
		in.closers = append(in.closers, func() {
			if err := os.RemoveAll(dir); err != nil {
				logger.Warn("removing the ephemeral CA", "dir", dir, "err", err)
			}
		}, release)
		in.cfg.CADir = dir
	}

	if in.ca, err = ca.LoadOrCreate(in.cfg.CADir); err != nil {
		return in, fmt.Errorf("ca: %w", err)
	}
	if in.token, err = api.LoadOrCreateToken(in.cfg.CADir); err != nil {
		return in, fmt.Errorf("api token: %w", err)
	}

	if in.proxyLn, err = net.Listen("tcp", in.cfg.ProxyAddr); err != nil {
		return in, fmt.Errorf("proxy: %w", err)
	}
	in.cfg.ProxyAddr = in.proxyLn.Addr().String()
	if !o.noAPI {
		if in.apiLn, err = net.Listen("tcp", in.cfg.APIAddr); err != nil {
			return in, fmt.Errorf("api: %w", err)
		}
		in.cfg.APIAddr = in.apiLn.Addr().String()
	} else {
		in.cfg.APIAddr = ""
	}

	upstream, upstreamKind, err := o.upstream, "given", error(nil)
	if upstream == nil {
		if upstream, upstreamKind, err = buildUpstream(in.cfg, logger); err != nil {
			return in, fmt.Errorf("upstream: %w", err)
		}
	}
	// Never forward to our own listeners: the API trusts loopback peers with
	// the GUI cookie, and proxied requests arrive from loopback.
	upstream = transport.GuardSelf(upstream, in.cfg.APIAddr, in.cfg.ProxyAddr)

	store, storeDesc, err := openStore(in.cfg, logger)
	if err != nil {
		return in, fmt.Errorf("store: %w", err)
	}
	in.store = store
	in.closers = append(in.closers, func() {
		if err := store.Close(); err != nil {
			logger.Error("closing the capture store", "err", err)
		}
	})

	in.proxy = proxy.New(in.cfg.ProxyAddr, in.ca, store, upstream, in.cfg.BodyCap, logger)
	in.proxy.MessageCap = in.cfg.MessageCap
	in.proxy.KeepAliveTimeout = in.cfg.KeepAliveTimeout
	in.proxy.StreamIdleTimeout = in.cfg.StreamIdleTimeout
	in.proxy.MaxUDPAssociations = in.cfg.MaxUDPAssociations
	holds := breakpoint.NewManager(in.cfg.HoldTimeout)
	in.proxy.Breakpoints = holds
	rewrites := rewrite.NewManager()
	if p := strings.TrimSpace(in.cfg.Rewrites); p != "" {
		if rewrites, err = rewrite.FromFile(p, 0, logger); err != nil {
			return in, fmt.Errorf("rewrites: %w", err)
		}
		in.closers = append(in.closers, rewrites.Stop)
	}
	in.proxy.Rewrites = rewrites
	protocols := decode.NewManager()
	if p := strings.TrimSpace(in.cfg.Protocols); p != "" {
		if protocols, err = decode.FromFile(p, 0, logger); err != nil {
			return in, fmt.Errorf("protocols: %w", err)
		}
		in.closers = append(in.closers, protocols.Stop)
	}
	passthrough, err := openPassthrough(in.cfg, logger)
	if err != nil {
		return in, fmt.Errorf("tls passthrough: %w", err)
	}
	in.closers = append(in.closers, passthrough.Stop)
	in.proxy.Passthrough = passthrough

	var locales *i18n.Set
	if !o.noAPI {
		if locales, err = openLocales(in.cfg, logger); err != nil {
			return in, err
		}
		in.closers = append(in.closers, locales.Stop)
	}

	if !o.noAPI {
		in.api = api.New(in.cfg.APIAddr, store, in.ca)
		in.api.Locales = locales
		in.api.Token = in.token
		in.api.ProxyAddr = in.cfg.ProxyAddr
		in.api.BodyCap = in.cfg.BodyCap
		in.api.MessageCap = in.cfg.MessageCap
		in.api.Replayer = in.proxy
		in.api.Breakpoints = holds
		in.api.Rewrites = rewrites
		in.api.Protocols = protocols
	}

	bd, err := proxyenv.WriteBundle(in.cfg.CADir, in.ca.CertPEM, os.Environ())
	if err != nil {
		return in, fmt.Errorf("ca bundle: %w", err)
	}
	bundle := bd.Path
	if bd.Base == "" {
		msg := "no system root certificates found: " + bundle + " holds only the proxy's CA, so SSL_CERT_FILE and the like trust nothing else"
		if bd.StoreErr != nil {
			msg += " (certificate store: " + bd.StoreErr.Error() + ")"
		}
		logger.Warn(msg)
	}
	in.addrs = proxyenv.NewAddrs(in.cfg.ProxyAddr, in.cfg.APIAddr, in.cfg.CADir, in.ca.CertPath(), bundle, api.TokenPath(in.cfg.CADir))

	warnNonLoopback(o.stderr, in.cfg, in.token)
	attrs := []any{"proxy", in.cfg.ProxyAddr + " (http, socks5)"}
	if in.api != nil {
		attrs = append(attrs, "api", in.cfg.APIAddr, "gui", in.addrs.APIURL+"/", "token", api.TokenPath(in.cfg.CADir))
	} else {
		attrs = append(attrs, "api", "off")
	}
	if locales != nil {
		attrs = append(attrs, "locales", localesDesc(locales))
	}
	attrs = append(attrs, "ca", in.ca.CertPath(), "upstream", upstreamKind,
		"rewrites", rewritesDesc(rewrites), "protocols", protocolsDesc(protocols), "store", storeDesc, "tls_passthrough", passthroughDesc(in.cfg, passthrough))
	if o.harPath != "" {
		attrs = append(attrs, "har", o.harPath)
	}
	logger.Info("peeling-machine starting", attrs...)
	return in, nil
}

// serve serves both ports and then writes the address file (the listeners
// are bound, so a client may connect as soon as it reads the file). Errors
// of either server arrive on the channel.
func (in *instance) serve(stdout io.Writer) (<-chan error, error) {
	errCh := make(chan error, 2)
	go func() {
		if err := in.proxy.Serve(in.proxyLn); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("proxy: %w", err)
		}
	}()
	if in.api != nil {
		go func() {
			if err := in.api.Serve(in.apiLn); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- fmt.Errorf("api: %w", err)
			}
		}()
	}
	switch in.opts.addrFile {
	case "":
	case "-":
		if _, err := stdout.Write(in.addrs.JSON()); err != nil {
			return errCh, fmt.Errorf("addresses: %w", err)
		}
	default:
		path := in.opts.addrFile
		if err := proxyenv.WriteAddrFile(path, in.addrs); err != nil {
			return errCh, fmt.Errorf("addr file: %w", err)
		}
		in.closers = append(in.closers, func() { _ = os.Remove(path) })
	}
	return errCh, nil
}

// stop shuts the servers down (in-flight exchanges finish or are recorded
// as cut), writes the HAR and the summary, then closes the store and
// removes what the instance created. It returns the HAR's error.
func (in *instance) stop() error { return in.stopWithin(defaultShutdownBudget) }

// stopWithin is stop with the servers' shutdown budget (shorter when
// Windows is closing the console).
func (in *instance) stopWithin(budget time.Duration) error {
	servers := []interface {
		Shutdown(ctx context.Context) error
	}{in.proxy}
	if in.api != nil {
		servers = append(servers, in.api)
	}
	shutdown(budget, servers...)
	// Serve may never have run on a listener (a startup error); closing a
	// served one again is harmless.
	in.proxyLn.Close()
	if in.apiLn != nil {
		in.apiLn.Close()
	}

	var harErr error
	var st api.HARStats
	if in.opts.harPath != "" {
		st, harErr = writeHARFile(in.opts.harPath, in.store)
		if harErr != nil {
			in.logger.Error("writing the HAR file", "path", in.opts.harPath, "err", harErr)
		}
	}
	if in.opts.summary {
		line := summarize(in.store)
		if in.opts.harPath != "" && harErr == nil {
			line += fmt.Sprintf("; HAR %s (%s)", in.opts.harPath, plural(st.Entries, "entry", "entries"))
		}
		fmt.Fprintln(in.opts.stderr, "peeling-machine: "+line)
	}
	in.close()
	return harErr
}

// close runs the closers, last first.
func (in *instance) close() {
	if in.proxyLn != nil {
		in.proxyLn.Close()
	}
	if in.apiLn != nil {
		in.apiLn.Close()
	}
	for i := len(in.closers) - 1; i >= 0; i-- {
		in.closers[i]()
	}
	in.closers = nil
}

// writeHARFile writes every HTTP and WebSocket exchange in store to path,
// through a temporary file renamed into place, so path never holds half a
// file. It is created 0600 (it holds decrypted traffic), and a missing
// directory 0700.
func writeHARFile(path string, store capture.Store) (api.HARStats, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return api.HARStats{}, err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*.tmp") // 0600
	if err != nil {
		return api.HARStats{}, err
	}
	defer os.Remove(f.Name()) // no-op after the rename
	st, err := api.WriteHAR(f, store, capture.Query{})
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return st, err
	}
	return st, os.Rename(f.Name(), path)
}

// summarize counts the captures by status class, failure and kind, for the
// summary line.
func summarize(store capture.Store) string {
	var total, failed, live int
	classes := map[int]int{}
	kinds := map[string]int{}
	before := uint64(0)
	for {
		page, err := store.Search(capture.Query{BeforeID: before, Limit: 1000, NoBodies: true})
		if err != nil {
			return "summary unavailable: " + err.Error()
		}
		for _, ex := range page.Exchanges {
			total++
			switch k := capture.KindOf(ex); {
			case k != capture.KindHTTP:
				kinds[k]++
			case ex.Error != "":
				failed++
			case ex.State != capture.StateDone:
				live++
			default:
				classes[ex.Status/100]++
			}
		}
		if len(page.Exchanges) < 1000 {
			break
		}
		before = page.Exchanges[len(page.Exchanges)-1].ID
	}
	parts := []string{}
	for c := 1; c <= 5; c++ {
		if classes[c] > 0 {
			parts = append(parts, fmt.Sprintf("%d %dxx", classes[c], c))
		}
	}
	if failed > 0 {
		parts = append(parts, fmt.Sprintf("%d failed", failed))
	}
	if live > 0 {
		parts = append(parts, fmt.Sprintf("%d unfinished", live))
	}
	for _, k := range []string{capture.KindWS, capture.KindTCP, capture.KindUDP} {
		if kinds[k] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", kinds[k], k))
		}
	}
	line := plural(total, "exchange", "exchanges")
	if len(parts) > 0 {
		line += " (" + strings.Join(parts, ", ") + ")"
	}
	return line
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// openLocales loads the languages of the GUI and the pairing pages: the
// built-in ones plus the --locales folder (or <ca-dir>/locales, which
// needn't exist), watched until the instance stops.
func openLocales(cfg config.Config, logger *slog.Logger) (*i18n.Set, error) {
	dir, explicit := cfg.LocalesDir()
	if explicit {
		return i18n.FromDir(dir, logger)
	}
	return i18n.FromDefaultDir(dir, logger)
}

// localesDesc says where outside languages come from, for the startup line.
func localesDesc(s *i18n.Set) string {
	var outside []string
	for _, l := range s.Languages() {
		if l.UserProvided {
			outside = append(outside, l.Code)
		}
	}
	if len(outside) == 0 {
		return s.Dir() + " (none)"
	}
	return s.Dir() + " (" + strings.Join(outside, ",") + ")"
}
