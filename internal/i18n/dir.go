package i18n

// Languages from outside the binary: a folder of catalog files (--locales,
// default <ca-dir>/locales/), one <code>.json per language in the shape of
// the built-in ones. A file for a built-in code overrides that language key
// by key; any other code adds a language. The folder is listed on every
// poll; each file has its own filewatch.Watcher, so a broken edit keeps the
// file's last good version and is warned about once per version, and a
// file that goes away takes its language with it. Problems are logged
// (stderr), never shown in the GUI. The folder is only ever read.

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/language"

	"github.com/bowen/peeling-machine/internal/filewatch"
)

// FromDir is the built-in languages plus the language files in dir,
// reloaded when they change (every filewatch.DefaultInterval) until Stop.
// A missing dir is warned about (once while it stays missing) and picked
// up when it appears. Only a dir that exists and isn't a folder is an
// error: a broken file is logged and left out.
func FromDir(dir string, log *slog.Logger) (*Set, error) {
	return fromDir(dir, dirOptions{interval: filewatch.DefaultInterval, log: log})
}

// FromDefaultDir is FromDir for the default folder, which needn't exist:
// it is silent while the folder is missing.
func FromDefaultDir(dir string, log *slog.Logger) (*Set, error) {
	return fromDir(dir, dirOptions{interval: filewatch.DefaultInterval, optional: true, log: log})
}

type dirOptions struct {
	interval time.Duration // poll period; 0 runs no loop (tests call Check)
	optional bool          // a missing folder is normal (the default one)
	log      *slog.Logger
}

// dirWatch keeps a Set in step with a folder.
type dirWatch struct {
	dir  string
	opt  dirOptions
	set  *Set
	base *setState // the built-in languages, shared read-only

	mu      sync.Mutex // serializes checks; guards the fields below
	files   map[string]*dirFile
	missing bool // the folder couldn't be listed at the last check

	stopOnce sync.Once
	stop     chan struct{}
}

// dirFile is one language file of the folder.
type dirFile struct {
	name string
	w    *filewatch.Watcher
	// cat is the file's last good version, validated; nil when it never
	// loaded or is ignored (en.json).
	cat *Catalog
	// dupWarned: this version was reported as a second file for a code
	// another file already provides.
	dupWarned bool
}

func fromDir(dir string, o dirOptions) (*Set, error) {
	if o.log == nil {
		o.log = slog.Default()
	}
	if info, err := os.Stat(dir); err == nil && !info.IsDir() {
		return nil, fmt.Errorf("locales: %s is not a folder", dir)
	}
	base := Builtin().state.Load()
	s := &Set{}
	s.state.Store(base)
	d := &dirWatch{dir: dir, opt: o, set: s, base: base, files: map[string]*dirFile{}, stop: make(chan struct{})}
	s.dir = d
	d.check()
	if o.interval > 0 {
		go d.run()
	}
	return s, nil
}

func (d *dirWatch) run() {
	t := time.NewTicker(d.opt.interval)
	defer t.Stop()
	for {
		select {
		case <-d.stop:
			return
		case <-t.C:
			d.check()
		}
	}
}

func (d *dirWatch) stopLoop() { d.stopOnce.Do(func() { close(d.stop) }) }

// check lists the folder, loads the files that changed, forgets the ones
// that are gone, and swaps a new state into the Set when anything did.
func (d *dirWatch) check() {
	d.mu.Lock()
	defer d.mu.Unlock()
	names, err := d.list()
	if err != nil {
		if !d.missing && !(d.opt.optional && errors.Is(err, fs.ErrNotExist)) {
			d.opt.log.Warn("language folder unreadable, outside languages left out", "dir", d.dir, "err", err)
		}
		d.missing = true
		names = nil
	} else {
		d.missing = false
	}
	changed := false
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		seen[name] = true
		f := d.files[name]
		if f == nil {
			f = &dirFile{name: name}
			path := filepath.Join(d.dir, name)
			f.w = filewatch.New(path, "language file", 0, d.opt.log, func() error { return d.load(f, path) })
			d.files[name] = f
		}
		before := f.cat
		f.w.Check()
		if f.cat != before {
			changed = true
		}
	}
	for name, f := range d.files {
		if seen[name] {
			continue
		}
		delete(d.files, name)
		if f.cat != nil {
			changed = true
			d.opt.log.Info("language file removed", "path", filepath.Join(d.dir, name))
		}
	}
	if changed {
		d.rebuild()
	}
}

// list is the folder's language files: regular *.json files whose name
// doesn't start with a dot (editor and atomic-write leftovers do).
func (d *dirWatch) list() ([]string, error) {
	entries, err := os.ReadDir(d.dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".json") {
			continue
		}
		info, err := os.Stat(filepath.Join(d.dir, name)) // follows a symlink
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		names = append(names, name)
	}
	return names, nil
}

// load reads one file (the watcher calls it when the file changed). An
// error keeps the file's previous version; the watcher warns once.
func (d *dirWatch) load(f *dirFile, path string) error {
	data, err := readLimited(path)
	if err != nil {
		return err
	}
	c, err := Parse(data)
	if err != nil {
		return err
	}
	if want := strings.TrimSuffix(f.name, ".json"); c.Meta.Code != want {
		return fmt.Errorf("meta.code %q differs from the file name %q", c.Meta.Code, want)
	}
	if strings.EqualFold(c.Meta.Code, "en") {
		f.cat, f.dupWarned = nil, false
		d.opt.log.Warn("language file ignored: English is the source and built into the binary", "path", path)
		return nil
	}
	kept, problems, err := Validate(c, d.base.en)
	if err != nil {
		return err
	}
	stale := 0
	for _, p := range problems {
		if p.Reason == ReasonStale {
			stale++
			continue
		}
		d.opt.log.Warn("language file: key left out", "path", path, "key", p.Key, "reason", p.Reason)
	}
	if stale > 0 {
		d.opt.log.Info("language file: keys translated from other English text (check with `peeling-machine locales check`)", "path", path, "stale", stale)
	}
	kept.Source = nil // not needed once validated
	f.cat, f.dupWarned = kept, false
	return nil
}

// readLimited reads a file, at most one byte past MaxFileSize (Parse
// refuses that).
func readLimited(path string) ([]byte, error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	return io.ReadAll(io.LimitReader(fh, MaxFileSize+1))
}

// rebuild swaps in the built-in languages with the outside ones applied, in
// file name order.
func (d *dirWatch) rebuild() {
	langs := make(map[string]*entry, len(d.base.langs)+len(d.files))
	for code, e := range d.base.langs {
		langs[code] = e
	}
	names := make([]string, 0, len(d.files))
	for name := range d.files {
		names = append(names, name)
	}
	sort.Strings(names)
	owner := map[string]string{} // code → the file providing it
	for _, name := range names {
		f := d.files[name]
		if f.cat == nil {
			continue
		}
		code := canonicalCode(f.cat.Meta.Code)
		if first, dup := owner[code]; dup {
			if !f.dupWarned {
				f.dupWarned = true
				d.opt.log.Warn("language file ignored: another file already provides this language", "path", filepath.Join(d.dir, name), "code", code, "used", first)
			}
			continue
		}
		owner[code] = name
		if b, ok := d.base.langs[code]; ok {
			langs[code] = &entry{cat: overlay(b.cat, f.cat), tag: b.tag, builtin: true, userProvided: true}
			continue
		}
		cat := *f.cat
		cat.Meta.Code = code
		langs[code] = &entry{cat: &cat, tag: language.Make(code), userProvided: true}
	}
	d.set.state.Store(newState(langs))
}

// overlay is base with over's keys laid on top; base's meta stays.
func overlay(base, over *Catalog) *Catalog {
	out := &Catalog{Meta: base.Meta, GUI: make(map[string]Value, len(base.GUI)), Pages: make(map[string]Value, len(base.Pages))}
	for k, v := range base.GUI {
		out.GUI[k] = v
	}
	for k, v := range over.GUI {
		out.GUI[k] = v
	}
	for k, v := range base.Pages {
		out.Pages[k] = v
	}
	for k, v := range over.Pages {
		out.Pages[k] = v
	}
	return out
}
