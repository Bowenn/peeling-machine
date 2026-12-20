package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/bowen/peeling-machine/internal/api"
	"github.com/bowen/peeling-machine/internal/ca"
	"github.com/bowen/peeling-machine/internal/config"
	"github.com/bowen/peeling-machine/internal/proxyenv"
)

// runEnv prints the variables that send a shell's programs through a
// running instance and make them trust its CA (docs/ci.md):
//
//	eval "$(peeling-machine env)"
//	peeling-machine env --addr-file pm.json --shell dotenv >> "$GITHUB_ENV"
//
// The instance is found through its address file, or else through
// --proxy-addr / --api-addr / --ca-dir (the defaults of `run`). The API
// token is printed only with --with-token.
func runEnv(args []string, stdout io.Writer) error {
	cfg, err := config.Default()
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("peeling-machine env", flag.ContinueOnError)
	shell := fs.String("shell", defaultShell(), "output format: "+strings.Join(proxyenv.Shells, ", ")+" (sh also suits bash and zsh)")
	addrFile := fs.String("addr-file", "", "the instance's address file (run / record --addr-file); else --proxy-addr, --api-addr and --ca-dir describe it")
	fs.StringVar(&cfg.ProxyAddr, "proxy-addr", cfg.ProxyAddr, "the instance's proxy address")
	fs.StringVar(&cfg.APIAddr, "api-addr", cfg.APIAddr, "the instance's API address")
	fs.StringVar(&cfg.CADir, "ca-dir", cfg.CADir, "the instance's CA directory")
	proxyLoopback := fs.Bool("proxy-loopback", false, "send loopback traffic through the proxy too (by default localhost, 127.0.0.1 and ::1 go in NO_PROXY)")
	withToken := fs.Bool("with-token", false, "also print PEELING_MACHINE_API_TOKEN, the API token: anyone who has it can read the captured traffic")
	unset := fs.Bool("unset", false, "print what removes the variables instead")
	noCheck := fs.Bool("no-check", false, "print the variables even when nothing listens on the proxy address")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}

	if *unset {
		out, err := proxyenv.Format(*shell, proxyenv.UnsetVars(), true)
		if err != nil {
			return err
		}
		_, err = io.WriteString(stdout, out)
		return err
	}

	var a proxyenv.Addrs
	if *addrFile != "" {
		var clash error
		fs.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "proxy-addr", "api-addr", "ca-dir":
				clash = fmt.Errorf("--addr-file names the instance; --%s cannot be used with it", f.Name)
			}
		})
		if clash != nil {
			return clash
		}
		if a, err = proxyenv.ReadAddrFile(*addrFile); err != nil {
			return err
		}
	} else {
		cert := ca.CertFile(cfg.CADir)
		if _, err := os.Stat(cert); err != nil {
			return fmt.Errorf("no CA in %s: start peeling-machine first, or give --addr-file (%w)", cfg.CADir, err)
		}
		bundle := filepath.Join(cfg.CADir, proxyenv.BundleName)
		if _, err := os.Stat(bundle); err != nil {
			bundle = "" // an older instance: the variables use the CA alone
		}
		a = proxyenv.NewAddrs(cfg.ProxyAddr, cfg.APIAddr, cfg.CADir, cert, bundle, api.TokenPath(cfg.CADir))
	}

	if !*noCheck {
		c, err := net.DialTimeout("tcp", proxyenv.DialAddr(a.Proxy), time.Second)
		if err != nil {
			return fmt.Errorf("nothing listens on the proxy address %s: start peeling-machine first, or pass --no-check", a.Proxy)
		}
		c.Close()
	}

	opts := proxyenv.Options{ProxyLoopback: *proxyLoopback}
	if *withToken {
		if a.TokenFile == "" {
			return errors.New("--with-token: the instance has no API")
		}
		b, err := os.ReadFile(a.TokenFile)
		if err != nil {
			return fmt.Errorf("--with-token: %w", err)
		}
		opts.Token = strings.TrimSpace(string(b))
	}
	out, err := proxyenv.Format(*shell, proxyenv.Vars(a, os.Environ(), opts), false)
	if err != nil {
		return err
	}
	_, err = io.WriteString(stdout, out)
	return err
}

// defaultShell guesses the output format from the user's shell.
func defaultShell() string {
	if runtime.GOOS == "windows" {
		return "powershell"
	}
	if filepath.Base(os.Getenv("SHELL")) == "fish" {
		return "fish"
	}
	return "sh"
}
