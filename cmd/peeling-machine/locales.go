package main

// `peeling-machine locales …`: make, check and list language files for the
// --locales folder (docs/i18n.md). Output is English, like every command.

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"github.com/bowen/peeling-machine/internal/config"
	"github.com/bowen/peeling-machine/internal/i18n"
)

const localesUsage = `usage:
  peeling-machine locales template <code> [--from <built-in code>]   print a language file to fill in
  peeling-machine locales check <file>                                check a language file
  peeling-machine locales list [--locales DIR] [--ca-dir DIR]         list the languages a server would offer`

// runLocales runs a locales subcommand and returns the exit code: 0, 1
// for a file that fails `check` (or can't be read), 2 for bad usage.
func runLocales(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, localesUsage)
		return 2
	}
	switch args[0] {
	case "template":
		return localesTemplate(args[1:], stdout, stderr)
	case "check":
		return localesCheck(args[1:], stdout, stderr)
	case "list":
		return localesList(args[1:], stdout, stderr)
	case "-h", "--help", "help":
		fmt.Fprintln(stdout, localesUsage)
		return 0
	}
	fmt.Fprintf(stderr, "unknown locales subcommand %q\n%s\n", args[0], localesUsage)
	return 2
}

// parseInterspersed parses fs's flags wherever they are among args and
// returns the other arguments, so `template vi --from ja` works.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return pos, nil
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

func newLocalesFlags(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet("peeling-machine locales "+name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

// builtinCodes are the built-in translations (English excluded).
func builtinCodes() []string {
	var out []string
	for _, l := range i18n.Builtin().Languages() {
		if l.Code != "en" {
			out = append(out, l.Code)
		}
	}
	return out
}

func localesTemplate(args []string, stdout, stderr io.Writer) int {
	fs := newLocalesFlags("template", stderr)
	from := fs.String("from", "", "start from this built-in translation ("+strings.Join(builtinCodes(), ", ")+") instead of English")
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil || len(pos) != 1 {
		fmt.Fprintln(stderr, "usage: peeling-machine locales template <code> [--from <built-in code>]")
		return 2
	}
	code := pos[0]
	tag, err := language.Parse(code)
	if err != nil || len(code) > 35 {
		fmt.Fprintf(stderr, "%q is not a BCP 47 language tag (like vi, pt-BR or zh-TW)\n", code)
		return 2
	}
	if strings.EqualFold(code, "en") {
		fmt.Fprintln(stderr, "English is the source of every translation and built into the binary; pick another code")
		return 2
	}
	set := i18n.Builtin()
	en := set.Catalog("en")
	var src *i18n.Catalog
	if *from != "" {
		if *from != "en" {
			src = set.Catalog(*from)
		}
		if src == nil {
			fmt.Fprintf(stderr, "--from %q is not a built-in translation; built-in: %s\n", *from, strings.Join(builtinCodes(), ", "))
			return 2
		}
	}

	c := i18n.Catalog{
		Meta:   i18n.Meta{Code: code, Name: display.Self.Name(tag), EnglishName: display.English.Languages().Name(tag)},
		GUI:    map[string]i18n.Value{},
		Pages:  map[string]i18n.Value{},
		Source: map[string]string{},
	}
	if src != nil {
		srcBase, _ := set.Tag(*from).Base()
		if base, _ := tag.Base(); base == srcBase {
			c.Meta.Name, c.Meta.EnglishName = src.Meta.Name, src.Meta.EnglishName
		}
	}
	if c.Meta.Name == "" {
		c.Meta.Name = code
	}
	if c.Meta.EnglishName == "" {
		c.Meta.EnglishName = code
	}
	fill := func(section string, english, out map[string]i18n.Value, translated map[string]i18n.Value) {
		for k, v := range english {
			out[k] = v
			if t, ok := translated[k]; ok {
				out[k] = t
			}
			c.Source[section+"."+k] = i18n.Hash(v)
		}
	}
	var srcGUI, srcPages map[string]i18n.Value
	if src != nil {
		srcGUI, srcPages = src.GUI, src.Pages
	}
	fill("gui", en.GUI, c.GUI, srcGUI)
	fill("pages", en.Pages, c.Pages, srcPages)

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(c); err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	_, _ = stdout.Write(buf.Bytes())
	return 0
}

func localesCheck(args []string, stdout, stderr io.Writer) int {
	fs := newLocalesFlags("check", stderr)
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil || len(pos) != 1 {
		fmt.Fprintln(stderr, "usage: peeling-machine locales check <file>")
		return 2
	}
	path := pos[0]
	fail := func(format string, a ...any) int {
		fmt.Fprintf(stdout, "%s: "+format+"\n", append([]any{path}, a...)...)
		return 1
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fail("%v", err)
	}
	c, err := i18n.Parse(data)
	if err != nil {
		return fail("%v", err)
	}
	if name := strings.TrimSuffix(filepath.Base(path), ".json"); c.Meta.Code != name {
		return fail("meta.code %q differs from the file name %q: the server ignores the file (name it %s.json)", c.Meta.Code, name, c.Meta.Code)
	}
	if strings.EqualFold(c.Meta.Code, "en") {
		return fail("English is the source and built into the binary: the server ignores en.json")
	}
	set := i18n.Builtin()
	en := set.Catalog("en")
	kept, problems, err := i18n.Validate(c, en)
	if err != nil {
		return fail("%v", err)
	}

	total := len(en.GUI) + len(en.Pages)
	fmt.Fprintf(stdout, "%s: %s (%s), %s\n", path, c.Meta.Code, c.Meta.EnglishName, c.Meta.Name)
	builtin := set.Catalog(c.Meta.Code)
	if builtin != nil {
		fmt.Fprintf(stdout, "overrides the built-in %s key by key: keys this file leaves out keep the built-in text\n", builtin.Meta.Name)
	}
	// The completeness the server reports: for a built-in code, of the
	// built-in language with this file laid over it.
	merged := kept
	if builtin != nil {
		merged = builtin
		for k, v := range kept.GUI {
			merged.GUI[k] = v
		}
		for k, v := range kept.Pages {
			merged.Pages[k] = v
		}
	}
	done := i18n.Completeness(merged, en)
	fmt.Fprintf(stdout, "translated %d%% (%d of %d keys; a value equal to English counts as untranslated), %d keys kept\n",
		i18n.Percent(done), int(math.Round(done*float64(total))), total, len(kept.GUI)+len(kept.Pages))

	var missing, stale, dropped []string
	same := 0
	collect := func(section string, english, file, keptVals map[string]i18n.Value) {
		for k, v := range english {
			if _, ok := file[k]; !ok {
				missing = append(missing, section+"."+k)
				continue
			}
			if kv, ok := keptVals[k]; ok && sameValue(kv, v) {
				same++
			}
		}
	}
	collect("gui", en.GUI, c.GUI, kept.GUI)
	collect("pages", en.Pages, c.Pages, kept.Pages)
	for _, p := range problems {
		if p.Reason == i18n.ReasonStale {
			stale = append(stale, p.Key)
		} else {
			dropped = append(dropped, p.Key+": "+p.Reason)
		}
	}
	sort.Strings(missing)
	if builtin == nil {
		section(stdout, "missing", "English is shown instead", missing)
	} else {
		fmt.Fprintf(stdout, "not overridden: %d keys\n", len(missing))
	}
	section(stdout, "stale", "translated from other English text: re-translate, then update source", stale)
	section(stdout, "dropped", "the server leaves these out", dropped)
	if builtin == nil && same > 0 {
		fmt.Fprintf(stdout, "same as English: %d keys (untranslated, or terms that stay English)\n", same)
	}
	if len(dropped) > 0 {
		return 1
	}
	return 0
}

// section prints "name (n) — note:" and the items, or nothing when there
// are none.
func section(w io.Writer, name, note string, items []string) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(w, "%s (%d) — %s:\n", name, len(items), note)
	for _, it := range items {
		fmt.Fprintf(w, "  %s\n", it)
	}
}

func sameValue(a, b i18n.Value) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}

func localesList(args []string, stdout, stderr io.Writer) int {
	cfg, err := config.Default()
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	fs := newLocalesFlags("list", stderr)
	dir := fs.String("locales", "", "folder of language files (default <ca-dir>/locales)")
	fs.StringVar(&cfg.CADir, "ca-dir", cfg.CADir, "directory for root CA material, whose locales folder is the default")
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil || len(pos) != 0 {
		fmt.Fprintln(stderr, "usage: peeling-machine locales list [--locales DIR] [--ca-dir DIR]")
		return 2
	}
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	var set *i18n.Set
	if *dir != "" {
		set, err = i18n.FromDir(*dir, log)
	} else {
		set, err = i18n.FromDefaultDir(filepath.Join(cfg.CADir, "locales"), log)
	}
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	set.Stop()
	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	// The native name goes last: tabwriter counts runes, and CJK names are
	// twice as wide.
	fmt.Fprintln(tw, "CODE\tCOMPLETE\tFROM\tENGLISH NAME\tNAME")
	for _, l := range set.Languages() {
		from := "built-in"
		switch {
		case l.Builtin && l.UserProvided:
			from = "built-in + user-provided"
		case l.UserProvided:
			from = "user-provided"
		}
		fmt.Fprintf(tw, "%s\t%d%%\t%s\t%s\t%s\n", l.Code, i18n.Percent(l.Completeness), from, l.EnglishName, l.Name)
	}
	_ = tw.Flush()
	return 0
}
