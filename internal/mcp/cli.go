package mcp

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
)

// Environment overrides, shared with the Vite dev proxy (web/vite.config.ts).
const (
	EnvAPIURL   = "PEELING_MACHINE_API_URL"
	EnvCADir    = "PEELING_MACHINE_CA_DIR"
	EnvAPIToken = "PEELING_MACHINE_API_TOKEN"
)

// Main is `peeling-machine mcp [flags]`. defaultCADir is where the main
// command keeps the CA and the API token; tokenFile is the token's name in
// it. Logs go to stderr: stdout carries the MCP protocol.
func Main(args []string, defaultCADir, tokenFile string, stderr io.Writer) error {
	fs := flag.NewFlagSet("peeling-machine mcp", flag.ContinueOnError)
	fs.SetOutput(stderr)
	apiURL := fs.String("api-url", envOr(EnvAPIURL, "http://127.0.0.1:9090"), "URL of the running Peeling Machine API (env "+EnvAPIURL+")")
	caDir := fs.String("ca-dir", envOr(EnvCADir, defaultCADir), "directory holding the API token file, as given to the running instance (env "+EnvCADir+"; env "+EnvAPIToken+" overrides the file)")
	allowWrite := fs.Bool("mcp-allow-write", false, "also serve the tools that act on traffic: replay and resend requests, add / change / delete breakpoints, release or abort held exchanges, replace rewrite rules (an agent can then send requests and change the user's traffic)")
	showSecrets := fs.Bool("mcp-show-secrets", false, "show sensitive header values (Authorization, Cookie, Set-Cookie, …) to the agent instead of redacting them")
	var extra listFlag
	fs.Var(&extra, "mcp-redact-header", "extra header name to redact; repeat or comma-separate (defaults: "+strings.Join(DefaultRedactHeaders, ", ")+")")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: peeling-machine mcp [flags]\n\nServes MCP tools on stdio (read-only unless --mcp-allow-write) for the Peeling Machine instance at --api-url.\nRegister it with an MCP client, e.g.: claude mcp add peeling-machine -- peeling-machine mcp\n\nFlags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}

	token := TokenFile(filepath.Join(*caDir, tokenFile))
	if t := strings.TrimSpace(os.Getenv(EnvAPIToken)); t != "" {
		token = StaticToken(t)
	}
	client, err := NewClient(*apiURL, token)
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelInfo})).With("component", "mcp")
	var red *Redactor
	if *showSecrets {
		logger.Warn("--mcp-show-secrets: the agent sees Authorization, Cookie and other secret header values")
	} else {
		red = NewRedactor(extra)
	}

	if *allowWrite {
		logger.Warn("--mcp-allow-write: the agent can send requests through the proxy and change breakpoints, held exchanges and rewrite rules")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err = Run(ctx, Options{Client: client, Redactor: red, Logger: logger, AllowWrite: *allowWrite})
	if ctx.Err() != nil {
		return nil
	}
	return err
}

func envOr(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

type listFlag []string

func (l *listFlag) String() string { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error {
	*l = append(*l, splitList(v)...)
	return nil
}
