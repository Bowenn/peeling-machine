// Command i18n-status lists the translated READMEs and user-guide pages whose
// English source changed since they were translated: the hash in a
// translation's <!-- i18n-source: <path> sha256:<12 hex> --> marker no longer
// matches the English file's bytes. It also lists missing translations and
// translations without a marker. It is informational and always exits 0; the
// check PRs must pass is TestTranslatedDocs in internal/i18n.
//
//	go run ./internal/i18n/cmd/i18n-status [-root <repo>]
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
)

// languages are the translated docs' codes (English is the source).
var languages = []string{"zh-CN", "ja", "ko", "es"}

var markerRe = regexp.MustCompile(`(?m)^<!-- i18n-source: (\S+) sha256:([0-9a-f]{12}) -->$`)

type entry struct {
	Path    string // the translation
	Source  string // its English file
	Marker  string // the hash in its marker
	Current string // the English file's hash now
	Problem string // "stale", "missing" or "no marker"
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("i18n-status", flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("root", "", "repository root (default: the nearest parent directory holding go.mod)")
	if err := flags.Parse(args); err != nil {
		return 0
	}
	dir := *root
	if dir == "" {
		var err error
		if dir, err = findRoot(); err != nil {
			fmt.Fprintln(stderr, "i18n-status:", err)
			return 0
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "README.md")); err != nil {
		fmt.Fprintln(stderr, "i18n-status: no README.md in", dir)
		return 0
	}
	fsys := os.DirFS(dir)
	entries := report(fsys, languages)
	for _, e := range entries {
		switch e.Problem {
		case "stale":
			fmt.Fprintf(stdout, "stale    %s  (marker %s, %s now %s)\n", e.Path, e.Marker, e.Source, e.Current)
		case "missing":
			fmt.Fprintf(stdout, "missing  %s  (translation of %s)\n", e.Path, e.Source)
		default:
			fmt.Fprintf(stdout, "%-8s %s\n", e.Problem, e.Path)
		}
	}
	total := len(englishDocs(fsys)) * len(languages)
	if len(entries) == 0 {
		fmt.Fprintf(stdout, "all %d translations current\n", total)
	} else {
		fmt.Fprintf(stdout, "%d translated files, %d need updating\n", total, len(entries))
	}
	return 0
}

func findRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no go.mod above the working directory; pass -root")
		}
		dir = parent
	}
}

// englishDocs: README.md and the English user guide.
func englishDocs(fsys fs.FS) []string {
	guide, _ := fs.Glob(fsys, "docs/guide/en/*.md")
	return append([]string{"README.md"}, guide...)
}

func translationPath(en, code string) string {
	if en == "README.md" {
		return "README." + code + ".md"
	}
	return "docs/guide/" + code + "/" + path.Base(en)
}

func hash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])[:12]
}

// report lists every translation that needs attention, in language order.
func report(fsys fs.FS, codes []string) []entry {
	var out []entry
	for _, code := range codes {
		for _, en := range englishDocs(fsys) {
			src, err := fs.ReadFile(fsys, en)
			if err != nil {
				continue
			}
			e := entry{Path: translationPath(en, code), Source: en, Current: hash(src)}
			data, err := fs.ReadFile(fsys, e.Path)
			if err != nil {
				e.Problem = "missing"
				out = append(out, e)
				continue
			}
			m := markerRe.FindStringSubmatch(string(data))
			if m == nil || m[1] != en {
				e.Problem = "no marker"
				out = append(out, e)
				continue
			}
			if e.Marker = m[2]; e.Marker != e.Current {
				e.Problem = "stale"
				out = append(out, e)
			}
		}
	}
	return out
}
