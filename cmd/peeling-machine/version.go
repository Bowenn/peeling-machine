package main

// peeling-machine version (also --version / -version): which build this is.
//
// Release builds (GoReleaser, .goreleaser.yaml) stamp the three variables
// below with
//
//	-ldflags "-X main.version=… -X main.commit=… -X main.date=…"
//
// Each one left empty falls back to what the Go toolchain recorded
// (runtime/debug.ReadBuildInfo): the module version (a pseudo-version
// from the checkout for a plain go build, "(devel)" without one, "v0.1.0"
// for go install …@v0.1.0), the VCS revision ("-dirty" with uncommitted
// changes) and its commit time. go run records no VCS state. Without any
// of it, "dev" / "unknown".

import (
	"flag"
	"fmt"
	"io"
	"runtime"
	"runtime/debug"
)

// Set at link time by -X; see above.
var (
	version string
	commit  string
	date    string
)

type buildInfo struct {
	Version, Commit, Date string
}

// resolveBuild fills each unstamped field from read (debug.ReadBuildInfo
// in production), then from the defaults.
func resolveBuild(v, c, d string, read func() (*debug.BuildInfo, bool)) buildInfo {
	var bi *debug.BuildInfo
	if read != nil {
		if info, ok := read(); ok {
			bi = info
		}
	}
	setting := func(key string) string {
		if bi == nil {
			return ""
		}
		for _, s := range bi.Settings {
			if s.Key == key {
				return s.Value
			}
		}
		return ""
	}
	if v == "" && bi != nil {
		v = bi.Main.Version
	}
	if c == "" {
		if c = setting("vcs.revision"); c != "" && setting("vcs.modified") == "true" {
			c += "-dirty"
		}
	}
	if d == "" {
		d = setting("vcs.time")
	}
	return buildInfo{
		Version: orDefault(v, "dev"),
		Commit:  orDefault(c, "unknown"),
		Date:    orDefault(d, "unknown"),
	}
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// isVersionArg reports whether the first argument asks for the version.
func isVersionArg(s string) bool {
	return s == "version" || s == "--version" || s == "-version"
}

// runVersion prints the build, one value per line, and returns the exit
// code.
func runVersion(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	fs.SetOutput(stdout)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "usage: peeling-machine version (or --version): print the version, commit, build date and Go version")
	}
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "error: version takes no arguments, got %q\n", fs.Arg(0))
		return 2
	}
	b := resolveBuild(version, commit, date, debug.ReadBuildInfo)
	fmt.Fprintf(stdout, "peeling-machine %s\ncommit  %s\nbuilt   %s\ngo      %s %s/%s\n",
		b.Version, b.Commit, b.Date, runtime.Version(), runtime.GOOS, runtime.GOARCH)
	return 0
}
