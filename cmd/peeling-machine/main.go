// peeling-machine is a local HTTP/HTTPS debugging proxy.
//
// Usage:
//
//	peeling-machine [run] [flags]    # run proxy + API
//	peeling-machine record [flags] -- command [args...]
//	                                 # run a command through the proxy (docs/ci.md)
//	peeling-machine env [flags]      # print the proxy and CA variables
//	peeling-machine ca export        # print root CA cert path
//	peeling-machine api token        # print the API token
//	peeling-machine api url          # print the GUI link with the token
//	peeling-machine mcp [flags]      # MCP server on stdio (docs/mcp.md)
//	peeling-machine locales template|check|list
//	                                 # language files for --locales (docs/i18n.md)
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/bowen/peeling-machine/internal/api"
	"github.com/bowen/peeling-machine/internal/ca"
	"github.com/bowen/peeling-machine/internal/capture"
	"github.com/bowen/peeling-machine/internal/config"
	"github.com/bowen/peeling-machine/internal/decode"
	"github.com/bowen/peeling-machine/internal/mcp"
	"github.com/bowen/peeling-machine/internal/proxy"
	"github.com/bowen/peeling-machine/internal/proxyenv"
	"github.com/bowen/peeling-machine/internal/rewrite"
	"github.com/bowen/peeling-machine/internal/transport"
)

func main() {
	if len(os.Args) > 1 && isVersionArg(os.Args[1]) {
		os.Exit(runVersion(os.Args[2:], os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "record" {
		os.Exit(runRecord(os.Args[2:], osRecordIO()))
	}
	if len(os.Args) > 1 && os.Args[1] == "locales" {
		os.Exit(runLocales(os.Args[2:], os.Stdout, os.Stderr))
	}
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
		case "env":
			return runEnv(args[1:], os.Stdout)
		case "run":
			args = args[1:]
		}
	}

	cfg, err := config.Default()
	if err != nil {
		return err
	}
	var opts headlessOpts
	var exitOnStdinClose bool
	fs := flag.NewFlagSet("peeling-machine", flag.ExitOnError)
	proxyFlags(fs, &cfg)
	headlessFlags(fs, &opts)
	fs.BoolVar(&exitOnStdinClose, "exit-on-stdin-close", false, "stop cleanly, as on SIGTERM, when standard input reaches end of file: a parent process can stop the instance on Windows by closing the pipe")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		// Without this, `peeling-machine foo --api-addr x` would silently
		// ignore every flag after the stray word.
		return fmt.Errorf("unexpected argument %q (subcommands: run, record, env, ca export, api token, api url, mcp, locales)", fs.Arg(0))
	}
	if err := checkEphemeral(fs, opts); err != nil {
		return err
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	in, err := startInstance(cfg, opts, logger)
	if err != nil {
		return err
	}
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	var stdinCh <-chan struct{} // nil: never
	if exitOnStdinClose {
		stdinCh = stdinClosed(os.Stdin)
	}

	budget := defaultShutdownBudget
	errCh, err := in.serve(os.Stdout)
	if err == nil {
		select {
		case err = <-errCh:
		case sig := <-sigCh:
			budget = shutdownBudget(runtime.GOOS, sig)
			logger.Info("shutting down", "signal", sig.String())
		case <-stdinCh:
			logger.Info("shutting down: standard input closed")
		}
	}
	return errors.Join(err, in.stopWithin(budget))
}

// checkEphemeral refuses --ephemeral-ca next to an explicit --ca-dir.
func checkEphemeral(fs *flag.FlagSet, o headlessOpts) error {
	if !o.ephemeralCA {
		return nil
	}
	var err error
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "ca-dir" {
			err = errors.New("--ephemeral-ca and --ca-dir exclude each other")
		}
	})
	return err
}

// shutdown stops the servers in parallel, each with its own budget, and
// returns once all have stopped, so the store (closed after this) never
// closes under a server still recording.
func shutdown(budget time.Duration, servers ...interface{ Shutdown(context.Context) error }) {
	var wg sync.WaitGroup
	for _, srv := range servers {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), budget)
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
func warnNonLoopback(w io.Writer, cfg config.Config, token string) {
	if !config.IsLoopbackAddr(cfg.ProxyAddr) {
		fmt.Fprintf(w, "WARN: proxy listening on %s, beyond loopback. Anyone who can reach it can use it as an open HTTP / SOCKS5 proxy, and their traffic is captured.\n", cfg.ProxyAddr)
	}
	if cfg.APIAddr != "" && !config.IsLoopbackAddr(cfg.APIAddr) {
		fmt.Fprintf(w, "WARN: API listening on %s, beyond loopback. It serves decrypted traffic; other devices need the API token.\n", cfg.APIAddr)
		// No token in it: safe for logs. /pair is free from this machine.
		fmt.Fprintf(w, "      to pair a phone, open on this machine: http://%s/pair\n", displayAddr(cfg.APIAddr))
		if !isTerminal(w) {
			// A log file, `docker logs` or a CI log would keep the token.
			fmt.Fprintf(w, "      for a link with the token: peeling-machine api url --ca-dir %s --api-addr <this machine's address>:<port>\n", cfg.CADir)
			return
		}
		for _, u := range lanGUIURLs(cfg.APIAddr, token) {
			fmt.Fprintf(w, "      open on another device: %s\n", u)
		}
	}
}

// isTerminal reports whether w is a terminal, where the token links of
// warnNonLoopback are shown to the person who started the proxy and kept
// nowhere.
func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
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
func displayAddr(addr string) string { return proxyenv.DialAddr(addr) }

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

// runMCP serves the MCP tools on stdio against a running instance
// (internal/mcp, docs/mcp.md): the read tools always, the write tools only
// with --mcp-allow-write.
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
