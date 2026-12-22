package main

import (
	"bytes"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
)

func fakeBuildInfo(mainVersion string, settings map[string]string) func() (*debug.BuildInfo, bool) {
	return func() (*debug.BuildInfo, bool) {
		bi := &debug.BuildInfo{Main: debug.Module{Path: "github.com/bowen/peeling-machine", Version: mainVersion}}
		for k, v := range settings {
			bi.Settings = append(bi.Settings, debug.BuildSetting{Key: k, Value: v})
		}
		return bi, true
	}
}

func TestResolveBuildStamped(t *testing.T) {
	read := fakeBuildInfo("(devel)", map[string]string{"vcs.revision": "other", "vcs.time": "2000-01-01T00:00:00Z"})
	got := resolveBuild("0.1.0", "abc", "2026-12-21T10:00:00Z", read)
	want := buildInfo{Version: "0.1.0", Commit: "abc", Date: "2026-12-21T10:00:00Z"}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestResolveBuildFallsBackToBuildInfo(t *testing.T) {
	read := fakeBuildInfo("(devel)", map[string]string{
		"vcs.revision": "deadbeef",
		"vcs.time":     "2026-12-20T09:00:00Z",
		"vcs.modified": "true",
	})
	got := resolveBuild("", "", "", read)
	want := buildInfo{Version: "(devel)", Commit: "deadbeef-dirty", Date: "2026-12-20T09:00:00Z"}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}

	read = fakeBuildInfo("v0.1.0", map[string]string{"vcs.revision": "deadbeef", "vcs.modified": "false"})
	got = resolveBuild("", "", "", read)
	want = buildInfo{Version: "v0.1.0", Commit: "deadbeef", Date: "unknown"}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestResolveBuildDefaults(t *testing.T) {
	want := buildInfo{Version: "dev", Commit: "unknown", Date: "unknown"}
	if got := resolveBuild("", "", "", func() (*debug.BuildInfo, bool) { return nil, false }); got != want {
		t.Fatalf("no build info: got %+v, want %+v", got, want)
	}
	if got := resolveBuild("", "", "", fakeBuildInfo("", nil)); got != want {
		t.Fatalf("empty build info: got %+v, want %+v", got, want)
	}
}

func TestRunVersionOutput(t *testing.T) {
	oldV, oldC, oldD := version, commit, date
	t.Cleanup(func() { version, commit, date = oldV, oldC, oldD })
	version, commit, date = "0.1.0", "abc", "2026-12-21T10:00:00Z"

	var out, errb bytes.Buffer
	if code := runVersion(nil, &out, &errb); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errb.String())
	}
	want := "peeling-machine 0.1.0\n" +
		"commit  abc\n" +
		"built   2026-12-21T10:00:00Z\n" +
		"go      " + runtime.Version() + " " + runtime.GOOS + "/" + runtime.GOARCH + "\n"
	if out.String() != want {
		t.Fatalf("got\n%s\nwant\n%s", out.String(), want)
	}
	if errb.Len() != 0 {
		t.Fatalf("unexpected stderr %q", errb.String())
	}
}

func TestRunVersionRefusesArgs(t *testing.T) {
	var out, errb bytes.Buffer
	if code := runVersion([]string{"x"}, &out, &errb); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	if !strings.Contains(errb.String(), `"x"`) {
		t.Fatalf("stderr %q doesn't name the argument", errb.String())
	}
	if out.Len() != 0 {
		t.Fatalf("unexpected stdout %q", out.String())
	}

	out.Reset()
	errb.Reset()
	if code := runVersion([]string{"-h"}, &out, &errb); code != 0 {
		t.Fatalf("-h: exit %d, want 0", code)
	}
	if !strings.Contains(out.String()+errb.String(), "peeling-machine version") {
		t.Fatalf("-h prints no usage: %q %q", out.String(), errb.String())
	}
}

func TestIsVersionArg(t *testing.T) {
	for s, want := range map[string]bool{
		"version": true, "--version": true, "-version": true,
		"run": false, "-v": false, "": false, "versions": false,
	} {
		if got := isVersionArg(s); got != want {
			t.Errorf("isVersionArg(%q) = %v, want %v", s, got, want)
		}
	}
}
