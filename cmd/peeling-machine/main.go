// peeling-machine is a local HTTP/HTTPS debugging proxy.
//
// Usage:
//
//	peeling-machine [run] [flags]    # run proxy + API
//	peeling-machine ca export        # print root CA cert path
//	peeling-machine api token        # print the API token
//	peeling-machine api url          # print the GUI link with the token
//	peeling-machine mcp [flags]      # MCP server on stdio (docs/mcp.md)
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/bowen/peeling-machine/internal/api"
	"github.com/bowen/peeling-machine/internal/breakpoint"
	"github.com/bowen/peeling-machine/internal/ca"
	"github.com/bowen/peeling-machine/internal/capture"
	"github.com/bowen/peeling-machine/internal/config"
	"github.com/bowen/peeling-machine/internal/decode"
	"github.com/bowen/peeling-machine/internal/mcp"
	"github.com/bowen/peeling-machine/internal/proxy"
	"github.com/bowen/peeling-machine/internal/rewrite"
	"github.com/bowen/peeling-machine/internal/transport"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "ca":
			return runCA(args[1:])
		case "api":
			return runAPI(args[1:])
		case "mcp":
			return runMCP(args[1:])
		case "run":
			args = args[1:]
		}
	}

	cfg, err := config.Default()
	if err != nil {
		return err
	}

	fs := flag.NewFlagSet("peeling-machine", flag.ExitOnError)
	fs.StringVar(&cfg.ProxyAddr, "proxy-addr", cfg.ProxyAddr, "proxy listen address: HTTP proxy and SOCKS5 on one port")
	fs.StringVar(&cfg.APIAddr, "api-addr", cfg.APIAddr, "API + SSE listen address")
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
	fs.StringVar(&cfg.Rewrites, "rewrites", cfg.Rewrites, "JSON rewrite rules file, hot-reloaded and saved by the GUI / PUT /api/rewrites (see docs/rewrites.md); created on first save. Empty keeps rules in memory only")
	fs.StringVar(&cfg.TLSPassthrough, "tls-passthrough", cfg.TLSPassthrough, "comma-separated host globs whose TLS is tunneled without decryption (apps that pin certificates), e.g. '*.apple.com,pinned.example.com'")
	fs.StringVar(&cfg.TLSPassthroughFile, "tls-passthrough-file", cfg.TLSPassthroughFile, "file of host globs to tunnel without decryption, one per line ('#' comments), reloaded when it changes; adds to --tls-passthrough")
	fs.DurationVar(&cfg.HoldTimeout, "hold-timeout", cfg.HoldTimeout, "default time a breakpoint hold waits before it is released as-is (rules can set their own)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		// Without this, `peeling-machine foo --api-addr x` would silently
		// ignore every flag after the stray word.
		return fmt.Errorf("unexpected argument %q (subcommands: run, ca export, api token, api url, mcp)", fs.Arg(0))
	}
	if cfg.BodyCap < 0 {
		return errors.New("--body-cap must not be negative")
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	rootCA, err := ca.LoadOrCreate(cfg.CADir)
	if err != nil {
		return fmt.Errorf("ca: %w", err)
	}

	upstream, upstreamKind, err := buildUpstream(cfg, logger)
	if err != nil {
		return fmt.Errorf("upstream: %w", err)
	}
	// Never forward to our own listeners: the API trusts loopback peers with
	// the GUI cookie, and proxied requests arrive from loopback.
	upstream = transport.GuardSelf(upstream, cfg.APIAddr, cfg.ProxyAddr)

	token, err := api.LoadOrCreateToken(cfg.CADir)
	if err != nil {
		return fmt.Errorf("api token: %w", err)
	}

	store, storeDesc, err := openStore(cfg, logger)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	defer func() {
		if err := store.Close(); err != nil {
			logger.Error("closing the capture store", "err", err)
		}
	}()
	proxySrv := proxy.New(cfg.ProxyAddr, rootCA, store, upstream, cfg.BodyCap, logger)
	proxySrv.MessageCap = cfg.MessageCap
	apiSrv := api.New(cfg.APIAddr, store, rootCA)
	apiSrv.Token = token
	apiSrv.BodyCap = cfg.BodyCap
	apiSrv.MessageCap = cfg.MessageCap
	apiSrv.Replayer = proxySrv
	holds := breakpoint.NewManager(cfg.HoldTimeout)
	proxySrv.Breakpoints = holds
	apiSrv.Breakpoints = holds
	rewrites := rewrite.NewManager()
	if p := strings.TrimSpace(cfg.Rewrites); p != "" {
		if rewrites, err = rewrite.FromFile(p, 0, logger); err != nil {
			return fmt.Errorf("rewrites: %w", err)
		}
		defer rewrites.Stop()
	}
	proxySrv.Rewrites = rewrites
	apiSrv.Rewrites = rewrites
	protocols := decode.NewManager()
	if p := strings.TrimSpace(cfg.Protocols); p != "" {
		if protocols, err = decode.FromFile(p, 0, logger); err != nil {
			return fmt.Errorf("protocols: %w", err)
		}
		defer protocols.Stop()
	}
	apiSrv.Protocols = protocols
	passthrough, err := openPassthrough(cfg, logger)
	if err != nil {
		return fmt.Errorf("tls passthrough: %w", err)
	}
	defer passthrough.Stop()
	proxySrv.Passthrough = passthrough

	warnNonLoopback(cfg, token)
	logger.Info("peeling-machine starting",
		"proxy", cfg.ProxyAddr+" (http, socks5)", "api", cfg.APIAddr, "gui", "http://"+displayAddr(cfg.APIAddr)+"/",
		"ca", rootCA.CertPath(), "token", api.TokenPath(cfg.CADir), "upstream", upstreamKind,
		"rewrites", rewritesDesc(rewrites), "protocols", protocolsDesc(protocols), "store", storeDesc, "tls_passthrough", passthroughDesc(cfg, passthrough))

	errCh := make(chan error, 2)
	go func() {
		if err := proxySrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("proxy: %w", err)
		}
	}()
	go func() {
		if err := apiSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("api: %w", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-errCh:
		return err
	case <-sigCh:
		logger.Info("shutting down")
	}

	shutdown(proxySrv, apiSrv)
	return nil
}

// shutdown stops the servers in parallel, each with its own 5 s budget, and
// returns once all have stopped, so the store (closed after this) never
// closes under a server still recording.
func shutdown(servers ...interface{ Shutdown(context.Context) error }) {
	var wg sync.WaitGroup
	for _, srv := range servers {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = srv.Shutdown(ctx)
		})
	}
	wg.Wait()
}

// openStore builds the capture store --store asks for, and says what it is
// for the startup line.
func openStore(cfg config.Config, logger *slog.Logger) (capture.Store, string, error) {
	switch cfg.Store {
	case "", "ring":
		return capture.NewRingStore(cfg.BufferSize), fmt.Sprintf("ring (%d exchanges, in memory)", cfg.BufferSize), nil
	case "sqlite":
		if cfg.StoreMaxRows < 0 || cfg.StoreMaxAge < 0 {
			return nil, "", errors.New("--store-max-rows and --store-max-age must not be negative")
		}
		s, err := capture.OpenSQLite(cfg.StoreFile(), capture.SQLiteOptions{
			MaxRows: cfg.StoreMaxRows,
			MaxAge:  cfg.StoreMaxAge,
			Logger:  logger,
		})
		if err != nil {
			return nil, "", err
		}
		limits := []string{}
		if cfg.StoreMaxRows > 0 {
			limits = append(limits, fmt.Sprintf("max %d rows", cfg.StoreMaxRows))
		}
		if cfg.StoreMaxAge > 0 {
			limits = append(limits, "max age "+cfg.StoreMaxAge.String())
		}
		if len(limits) == 0 {
			limits = append(limits, "no retention limit")
		}
		return s, fmt.Sprintf("sqlite %s (%s)", s.Path(), strings.Join(limits, ", ")), nil
	}
	return nil, "", fmt.Errorf("--store must be ring or sqlite, not %q", cfg.Store)
}

// openPassthrough builds the TLS passthrough list from its flags.
func openPassthrough(cfg config.Config, logger *slog.Logger) (*proxy.Passthrough, error) {
	globs := strings.Split(cfg.TLSPassthrough, ",")
	if p := strings.TrimSpace(cfg.TLSPassthroughFile); p != "" {
		return proxy.PassthroughFromFile(p, globs, 0, logger)
	}
	return proxy.NewPassthrough(globs)
}

// passthroughDesc summarizes the passthrough list for the startup line.
func passthroughDesc(cfg config.Config, p *proxy.Passthrough) string {
	n := len(p.Globs())
	if f := strings.TrimSpace(cfg.TLSPassthroughFile); f != "" {
		return fmt.Sprintf("%d hosts (+ %s)", n, f)
	}
	if n == 0 {
		return "none"
	}
	return strings.Join(p.Globs(), ",")
}

// rewritesDesc says where rewrite rules come from, for the startup line.
func rewritesDesc(m *rewrite.Manager) string {
	rules, _ := m.Rules()
	where := "memory"
	if m.Path() != "" {
		where = m.Path()
	}
	return fmt.Sprintf("%s (%d rules)", where, len(rules))
}

// protocolsDesc says where protocol decoders come from, for the startup line.
func protocolsDesc(m *decode.Manager) string {
	ps, _ := m.Protocols()
	where := "memory"
	if m.Path() != "" {
		where = m.Path()
	}
	return fmt.Sprintf("%s (%d protocols)", where, len(ps))
}

// warnNonLoopback prints a WARN: banner for every listener bound beyond
// loopback. That is an explicit opt-in (for phones or other machines on the
// LAN), and the user should know what it exposes.
func warnNonLoopback(cfg config.Config, token string) {
	if !config.IsLoopbackAddr(cfg.ProxyAddr) {
		fmt.Fprintf(os.Stderr, "WARN: proxy listening on %s, beyond loopback. Anyone who can reach it can use it as an open HTTP / SOCKS5 proxy, and their traffic is captured.\n", cfg.ProxyAddr)
	}
	if !config.IsLoopbackAddr(cfg.APIAddr) {
		fmt.Fprintf(os.Stderr, "WARN: API listening on %s, beyond loopback. It serves decrypted traffic; other devices need the API token.\n", cfg.APIAddr)
		for _, u := range lanGUIURLs(cfg.APIAddr, token) {
			fmt.Fprintf(os.Stderr, "      open on another device: %s\n", u)
		}
	}
}

// lanGUIURLs builds token links for a non-loopback API address. For a
// wildcard bind it lists each non-loopback IPv4 address of this machine.
func lanGUIURLs(apiAddr, token string) []string {
	host, port, err := net.SplitHostPort(apiAddr)
	if err != nil {
		return nil
	}
	var hosts []string
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		addrs, _ := net.InterfaceAddrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() && !n.IP.IsLinkLocalUnicast() {
				hosts = append(hosts, n.IP.String())
			}
		}
	} else {
		hosts = []string{host}
	}
	out := make([]string, 0, len(hosts))
	for _, h := range hosts {
		out = append(out, "http://"+net.JoinHostPort(h, port)+"/?token="+token)
	}
	return out
}

// displayAddr turns a listen address into something a browser can open:
// a wildcard host becomes 127.0.0.1.
func displayAddr(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

// buildUpstream picks the RoundTripper based on flags. Precedence:
//  1. --proxies-config — per-host rules file, with a hot-reload watcher.
//  2. --upstream-http — single HTTP upstream for everything.
//  3. --upstream-socks5 — single SOCKS5 upstream for everything.
//  4. direct.
//
// Higher-priority flags win with a warning if lower-priority flags are also
// set, so the user notices that their config is being ignored.
func buildUpstream(cfg config.Config, logger *slog.Logger) (transport.RoundTripper, string, error) {
	rulesPath := strings.TrimSpace(cfg.ProxiesConfig)
	httpURL := strings.TrimSpace(cfg.UpstreamHTTP)
	socks5Addr := strings.TrimSpace(cfg.UpstreamSOCKS5)

	if rulesPath != "" {
		if httpURL != "" || socks5Addr != "" {
			logger.Warn("--proxies-config overrides --upstream-http/--upstream-socks5")
		}
		rt, err := transport.RulesFromFile(rulesPath, logger)
		if err != nil {
			return nil, "", err
		}
		return rt, "rules:" + rulesPath, nil
	}

	if httpURL != "" && socks5Addr != "" {
		logger.Warn("both --upstream-http and --upstream-socks5 set; using --upstream-http")
		socks5Addr = ""
	}
	switch {
	case httpURL != "":
		rt, err := transport.HTTP(httpURL)
		if err != nil {
			return nil, "", err
		}
		return rt, "http:" + redactUpstream(httpURL), nil
	case socks5Addr != "":
		rt, err := transport.SOCKS5(socks5Addr)
		if err != nil {
			return nil, "", err
		}
		return rt, "socks5:" + redactUpstream(socks5Addr), nil
	default:
		return transport.Direct(), "direct", nil
	}
}

// redactUpstream strips userinfo (credentials) from a proxy URL before it hits
// logs. Bare host:port inputs are returned unchanged.
func redactUpstream(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return s
	}
	u.User = nil
	return u.String()
}

func runCA(args []string) error {
	cfg, err := config.Default()
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("peeling-machine ca", flag.ExitOnError)
	fs.StringVar(&cfg.CADir, "ca-dir", cfg.CADir, "directory for root CA material")
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: peeling-machine ca export")
		os.Exit(2)
	}
	sub := args[0]
	_ = fs.Parse(args[1:])

	switch sub {
	case "export":
		rootCA, err := ca.LoadOrCreate(cfg.CADir)
		if err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "WARN: installing this CA lets peeling-machine decrypt TLS from anything that trusts it. Install only on devices you own, and uninstall when finished.")
		fmt.Println(rootCA.CertPath())
		return nil
	default:
		return fmt.Errorf("unknown ca subcommand %q", sub)
	}
}

// runAPI handles `api token` (print the token, creating it on first use) and
// `api url` (print the GUI link with the token, for another browser or a
// phone). Scripts and the MCP server read the token this way, or straight
// from <ca-dir>/api-token.
func runAPI(args []string) error {
	cfg, err := config.Default()
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("peeling-machine api", flag.ExitOnError)
	fs.StringVar(&cfg.CADir, "ca-dir", cfg.CADir, "directory for root CA material and the API token")
	fs.StringVar(&cfg.APIAddr, "api-addr", cfg.APIAddr, "API address, for `api url`")
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: peeling-machine api token|url [--ca-dir DIR] [--api-addr ADDR]")
		os.Exit(2)
	}
	sub := args[0]
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	token, err := api.LoadOrCreateToken(cfg.CADir)
	if err != nil {
		return err
	}
	switch sub {
	case "token":
		fmt.Println(token)
	case "url":
		fmt.Println("http://" + displayAddr(cfg.APIAddr) + "/?token=" + token)
	default:
		return fmt.Errorf("unknown api subcommand %q", sub)
	}
	return nil
}

// runMCP serves the read-only MCP tools on stdio against a running instance
// (internal/mcp, docs/mcp.md).
func runMCP(args []string) error {
	cfg, err := config.Default()
	if err != nil {
		return err
	}
	err = mcp.Main(args, cfg.CADir, api.TokenFileName, os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	return err
}
