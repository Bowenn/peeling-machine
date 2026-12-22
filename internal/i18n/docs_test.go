package i18n_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"unicode"
)

// The translated README and user guide (C8 in
// docs/superpowers/plans/2026-12-21-i18n-delivery.md): every English doc has a
// translation per language, each translation starts with a marker naming its
// English source and a notice, keeps the English heading levels and code
// blocks, and every relative link and #anchor resolves. Whether a translation
// is current (its marker hash) is reported by internal/i18n/cmd/i18n-status,
// not checked here.

type docLang struct{ code, name string }

// English first; the order of the language bar.
var docLanguages = []docLang{
	{"en", "English"},
	{"zh-CN", "简体中文"},
	{"ja", "日本語"},
	{"ko", "한국어"},
	{"es", "Español"},
}

func TestTranslatedDocs(t *testing.T) {
	root := os.DirFS("../..")
	if _, err := fs.Stat(root, "docs/guide/en/README.md"); err != nil {
		t.Fatalf("repo root not found from internal/i18n: %v", err)
	}
	for _, p := range checkDocs(root, docLanguages) {
		t.Error(p)
	}
}

var (
	markerRe = regexp.MustCompile(`^<!-- i18n-source: (\S+) sha256:([0-9a-f]{12}) -->$`)
	linkRe   = regexp.MustCompile(`!?\[[^\]]*\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)
	schemeRe = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)
	codeRe   = regexp.MustCompile("`+[^`]*`+")
)

// doc is a markdown file split into what the checks look at.
type doc struct {
	path     string
	lines    []string
	inCode   []bool     // line is inside a fenced block (fence lines included)
	blocks   [][]string // fenced blocks, fences included, lines trimmed
	headings []heading
}

type heading struct {
	level int
	text  string
}

func parseDoc(p string, data []byte) *doc {
	d := &doc{path: p, lines: strings.Split(string(data), "\n")}
	d.inCode = make([]bool, len(d.lines))
	fence := ""
	var block []string
	for i, line := range d.lines {
		trimmed := strings.TrimSpace(line)
		if fence == "" {
			if f := fenceOf(trimmed); f != "" {
				fence, block = f, []string{trimmed}
				d.inCode[i] = true
				continue
			}
			if level, text, ok := atxHeading(line); ok {
				d.headings = append(d.headings, heading{level, text})
			}
			continue
		}
		d.inCode[i] = true
		block = append(block, trimmed)
		if strings.HasPrefix(trimmed, fence) && strings.Trim(trimmed, fence[:1]) == "" {
			d.blocks = append(d.blocks, block)
			fence = ""
		}
	}
	return d
}

func fenceOf(trimmed string) string {
	for _, c := range []string{"`", "~"} {
		n := len(trimmed) - len(strings.TrimLeft(trimmed, c))
		if n >= 3 {
			return strings.Repeat(c, n)
		}
	}
	return ""
}

func atxHeading(line string) (int, string, bool) {
	n := len(line) - len(strings.TrimLeft(line, "#"))
	if n < 1 || n > 6 || len(line) == n || line[n] != ' ' {
		return 0, "", false
	}
	return n, strings.TrimSpace(strings.TrimRight(strings.TrimSpace(line[n:]), "#")), true
}

// githubSlug is the anchor GitHub gives a heading (github-slugger): lower
// case, letters / marks / numbers / '-' / '_' kept, a space becomes '-',
// everything else dropped. Markdown emphasis and code markers are text-level
// only and dropped first.
func githubSlug(text string) string {
	text = strings.NewReplacer("`", "", "*", "").Replace(text)
	var b strings.Builder
	for _, r := range strings.ToLower(text) {
		switch {
		case r == ' ':
			b.WriteRune('-')
		case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r):
			b.WriteRune(r)
		}
	}
	return b.String()
}

// anchors are the ids of every heading, with GitHub's -1, -2 for repeats.
func (d *doc) anchors() map[string]bool {
	seen := map[string]int{}
	out := map[string]bool{}
	for _, h := range d.headings {
		s := githubSlug(h.text)
		id := s
		if n := seen[s]; n > 0 {
			id = fmt.Sprintf("%s-%d", s, n)
		}
		seen[s]++
		out[id] = true
	}
	return out
}

func (d *doc) levels() []int {
	var out []int
	for _, h := range d.headings {
		if h.level == 2 || h.level == 3 {
			out = append(out, h.level)
		}
	}
	return out
}

type link struct {
	line   int
	target string // repo path, "" for the same file
	anchor string
}

// links lists the relative links outside code, resolved against the repo.
func (d *doc) links() []link {
	var out []link
	for i, line := range d.lines {
		if d.inCode[i] {
			continue
		}
		for _, m := range linkRe.FindAllStringSubmatch(codeRe.ReplaceAllString(line, ""), -1) {
			raw := m[1]
			if schemeRe.MatchString(raw) || strings.HasPrefix(raw, "//") {
				continue
			}
			p, anchor, _ := strings.Cut(raw, "#")
			if u, err := url.PathUnescape(p); err == nil {
				p = u
			}
			if u, err := url.PathUnescape(anchor); err == nil {
				anchor = u
			}
			l := link{line: i + 1, anchor: anchor}
			if p != "" {
				l.target = path.Join(path.Dir(d.path), p)
			}
			out = append(out, l)
		}
	}
	return out
}

func sha12(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])[:12]
}

// translationPath is where lang's translation of the English doc en lives.
func translationPath(en, code string) string {
	if en == "README.md" {
		return "README." + code + ".md"
	}
	return "docs/guide/" + code + "/" + path.Base(en)
}

// hasBar: the root READMEs and the guide index pages carry the language bar.
func hasBar(p string) bool {
	return !strings.Contains(p, "/") || path.Base(p) == "README.md"
}

func languageBar(p, current string, langs []docLang) string {
	parts := make([]string, len(langs))
	for i, l := range langs {
		switch {
		case l.code == current:
			parts[i] = l.name
		case !strings.Contains(p, "/") && l.code == "en":
			parts[i] = "[" + l.name + "](README.md)"
		case !strings.Contains(p, "/"):
			parts[i] = "[" + l.name + "](README." + l.code + ".md)"
		default:
			parts[i] = "[" + l.name + "](../" + l.code + "/README.md)"
		}
	}
	return strings.Join(parts, " | ")
}

// checkDocs returns every problem as "path: message". langs[0] is English.
func checkDocs(root fs.FS, langs []docLang) []string {
	var problems []string
	add := func(p, format string, args ...any) {
		problems = append(problems, p+": "+fmt.Sprintf(format, args...))
	}
	docs := map[string]*doc{}
	load := func(p string) *doc {
		if d, ok := docs[p]; ok {
			return d
		}
		data, err := fs.ReadFile(root, p)
		if err != nil {
			docs[p] = nil
			return nil
		}
		docs[p] = parseDoc(p, data)
		return docs[p]
	}

	english := []string{"README.md"}
	guide, _ := fs.Glob(root, "docs/guide/en/*.md")
	english = append(english, guide...)
	var all []string // every doc whose links are checked

	for _, en := range english {
		src := load(en)
		if src == nil {
			add(en, "cannot read")
			continue
		}
		all = append(all, en)
		if hasBar(en) {
			checkBar(src, "en", langs, add)
		}
		raw, _ := fs.ReadFile(root, en)
		for _, l := range langs[1:] {
			tp := translationPath(en, l.code)
			tr := load(tp)
			if tr == nil {
				add(tp, "missing translation of %s", en)
				continue
			}
			all = append(all, tp)
			checkTranslation(src, tr, l.code, sha12(raw), langs, add)
		}
	}

	for _, l := range langs[1:] {
		files, _ := fs.Glob(root, "docs/guide/"+l.code+"/*.md")
		for _, f := range files {
			if !slices.Contains(english, "docs/guide/en/"+path.Base(f)) {
				add(f, "no English source (docs/guide/en/%s)", path.Base(f))
			}
		}
	}

	for _, p := range all {
		d := docs[p]
		for _, l := range d.links() {
			target := p
			if l.target != "" {
				target = l.target
				if _, err := fs.Stat(root, target); err != nil {
					add(p, "line %d: link to %s: no such file", l.line, target)
					continue
				}
			}
			if l.anchor == "" {
				continue
			}
			td := load(target)
			if td == nil || !strings.HasSuffix(target, ".md") {
				add(p, "line %d: link #%s into %s, which is not a markdown file", l.line, l.anchor, target)
				continue
			}
			if !td.anchors()[l.anchor] {
				add(p, "line %d: link to %s#%s: no such heading", l.line, target, l.anchor)
			}
		}
	}
	slices.Sort(problems)
	return problems
}

func checkBar(d *doc, code string, langs []docLang, add func(string, string, ...any)) {
	want := languageBar(d.path, code, langs)
	if len(d.lines) < 3 || d.lines[2] != want {
		got := ""
		if len(d.lines) >= 3 {
			got = d.lines[2]
		}
		add(d.path, "language bar on line 3 is %q, want %q", got, want)
	}
}

func checkTranslation(src, tr *doc, code, hash string, langs []docLang, add func(string, string, ...any)) {
	p := tr.path
	if !strings.HasPrefix(tr.lines[0], "# ") {
		add(p, "headings: line 1 is not a '# ' title")
	}
	start := 1 // the line after the title
	if hasBar(p) {
		checkBar(tr, code, langs, add)
		start = 3
	}

	// The marker: the first comment, and the first thing after the title / bar.
	first := -1
	for i, line := range tr.lines {
		if !tr.inCode[i] && strings.Contains(line, "<!--") {
			first = i
			break
		}
	}
	next := start
	for next < len(tr.lines) && strings.TrimSpace(tr.lines[next]) == "" {
		next++
	}
	var marker []string
	if first >= 0 {
		marker = markerRe.FindStringSubmatch(tr.lines[first])
	}
	noticeStart, noticeEnd := -1, -1
	switch {
	case marker == nil:
		add(p, "marker: the first comment must be <!-- i18n-source: %s sha256:<12 hex> -->", src.path)
	case marker[1] != src.path:
		add(p, "marker: names %s, want %s", marker[1], src.path)
	case first != next:
		add(p, "marker: on line %d, want line %d (right after the %s)", first+1, next+1, map[bool]string{true: "language bar", false: "title"}[hasBar(p)])
	default:
		noticeStart = first + 1
		noticeEnd = noticeStart
		for noticeEnd < len(tr.lines) && strings.HasPrefix(tr.lines[noticeEnd], ">") {
			noticeEnd++
		}
		checkNotice(src, tr, marker[2], noticeStart, noticeEnd, add)
	}

	if a, b := src.levels(), tr.levels(); !slices.Equal(a, b) {
		add(p, "headings: ##/### levels %v, English %v", b, a)
	}
	if len(src.blocks) != len(tr.blocks) {
		add(p, "code blocks: %d, English has %d", len(tr.blocks), len(src.blocks))
	} else {
		for i := range src.blocks {
			a, b := src.blocks[i], tr.blocks[i]
			for j := 0; j < max(len(a), len(b)); j++ {
				if j >= len(a) || j >= len(b) || a[j] != b[j] {
					add(p, "code blocks: block %d differs from English at its line %d (%q)", i+1, j+1, strings.Join(b[min(j, len(b)-1):min(j+1, len(b))], ""))
					break
				}
			}
		}
	}

	// Translations link their own language's guide, not the English one.
	for _, l := range tr.links() {
		i := l.line - 1
		if (hasBar(p) && i == 2) || (i >= noticeStart && i < noticeEnd) {
			continue
		}
		if strings.HasPrefix(l.target, "docs/guide/en/") {
			add(p, "line %d: links English guide %s; link docs/guide/%s/ instead", l.line, l.target, code)
		}
	}
	_ = hash // currency is i18n-status's job
}

func checkNotice(src, tr *doc, hash string, start, end int, add func(string, string, ...any)) {
	p := tr.path
	if start >= len(tr.lines) || tr.lines[start] != "> [!NOTE]" {
		add(p, "notice: the line after the marker must be '> [!NOTE]'")
		return
	}
	block := strings.Join(tr.lines[start:end], "\n")
	if !strings.Contains(block, "`"+hash+"`") {
		add(p, "notice: does not show the marker's hash `%s`", hash)
	}
	linked := false
	for _, l := range tr.links() {
		if l.line-1 >= start && l.line-1 < end && l.target == src.path {
			linked = true
		}
	}
	if !linked {
		add(p, "notice: does not link the English file %s", src.path)
	}
}

// ---- the checker itself, on fixtures ----

func TestGithubSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Trust the CA": "trust-the-ca",
		"macOS: `Error: -25294` when importing the CA": "macos-error--25294-when-importing-the-ca",
		`"Token required" on another device`:           "token-required-on-another-device",
		"`502` for `localhost:9090` through the proxy": "502-for-localhost9090-through-the-proxy",
		"信任 CA": "信任-ca",
		"「トークンが必要です」と表示される":                  "トークンが必要ですと表示される",
		"Reglas de reescritura y limitación": "reglas-de-reescritura-y-limitación",
		"CA 신뢰하기":                            "ca-신뢰하기",
		"Diff（对比）":                           "diff对比",
	} {
		if got := githubSlug(in); got != want {
			t.Errorf("githubSlug(%q) = %q, want %q", in, got, want)
		}
	}
}

func fixtureNotice(en, rel, hash string) string {
	return "<!-- i18n-source: " + en + " sha256:" + hash + " -->\n" +
		"> [!NOTE]\n" +
		"> 本文由 Claude 从英文翻译：[" + en + "](" + rel + ")（版本 `" + hash + "`）。\n"
}

func docsFixture() fstest.MapFS {
	langs := docLanguages[:2]
	enREADME := "# demo\n\n" + languageBar("README.md", "en", langs) + "\n\n" +
		"Intro, see the [guide](docs/guide/en/README.md).\n\n## Install\n\n```bash\ngo build\n```\n\nSee [Install](#install).\n"
	enIndex := "# Guide\n\n" + languageBar("docs/guide/en/README.md", "en", langs) + "\n\n" +
		"## Chapters\n\n1. [One](01-one.md)\n"
	enOne := "# One\n\nIntro, [api](../../api.md#auth).\n\n## Trust the CA\n\n### macOS\n\n" +
		"- Step:\n\n  ```bash\n  # add it\n  security add-trusted-cert\n  ```\n\nBack to [Chapters](README.md#chapters).\n"
	fsys := fstest.MapFS{
		"README.md":               {Data: []byte(enREADME)},
		"docs/api.md":             {Data: []byte("# API\n\n## Auth\n")},
		"docs/guide/en/README.md": {Data: []byte(enIndex)},
		"docs/guide/en/01-one.md": {Data: []byte(enOne)},
	}
	h := func(p string) string { return sha12(fsys[p].Data) }
	fsys["README.zh-CN.md"] = &fstest.MapFile{Data: []byte("# demo\n\n" + languageBar("README.zh-CN.md", "zh-CN", langs) + "\n\n" +
		fixtureNotice("README.md", "README.md", h("README.md")) +
		"\n简介，见[指南](docs/guide/zh-CN/README.md)。\n\n## 安装\n\n```bash\ngo build\n```\n\n见[安装](#安装)。\n")}
	fsys["docs/guide/zh-CN/README.md"] = &fstest.MapFile{Data: []byte("# 指南\n\n" + languageBar("docs/guide/zh-CN/README.md", "zh-CN", langs) + "\n\n" +
		fixtureNotice("docs/guide/en/README.md", "../en/README.md", h("docs/guide/en/README.md")) +
		"\n## 章节\n\n1. [一](01-one.md)\n")}
	fsys["docs/guide/zh-CN/01-one.md"] = &fstest.MapFile{Data: []byte("# 一\n\n" +
		fixtureNotice("docs/guide/en/01-one.md", "../en/01-one.md", h("docs/guide/en/01-one.md")) +
		"\n简介，[api](../../api.md#auth)。\n\n## 信任 CA\n\n### macOS\n\n" +
		"- 步骤：\n\n   ```bash\n   # add it\n   security add-trusted-cert\n   ```\n\n回到[章节](README.md#章节)。\n")}
	return fsys
}

func TestDocsCheckerCatchesProblems(t *testing.T) {
	langs := docLanguages[:2]
	if got := checkDocs(docsFixture(), langs); len(got) != 0 {
		t.Fatalf("valid fixture reported problems:\n%s", strings.Join(got, "\n"))
	}
	edit := func(fsys fstest.MapFS, p, old, new string) {
		s := string(fsys[p].Data)
		if !strings.Contains(s, old) {
			t.Fatalf("fixture %s has no %q", p, old)
		}
		fsys[p] = &fstest.MapFile{Data: []byte(strings.Replace(s, old, new, 1))}
	}
	const zhOne, zhREADME, zhIndex = "docs/guide/zh-CN/01-one.md", "README.zh-CN.md", "docs/guide/zh-CN/README.md"
	cases := []struct {
		name   string
		mutate func(fstest.MapFS)
		want   string
	}{
		{"missing translation", func(f fstest.MapFS) { delete(f, zhOne) }, zhOne + ": missing translation of docs/guide/en/01-one.md"},
		{"orphan", func(f fstest.MapFS) { f["docs/guide/zh-CN/99-old.md"] = &fstest.MapFile{Data: []byte("# x\n")} }, "99-old.md: no English source"},
		{"current language linked", func(f fstest.MapFS) {
			edit(f, zhREADME, "| 简体中文", "| [简体中文](README.zh-CN.md)")
		}, zhREADME + ": language bar"},
		{"English bar", func(f fstest.MapFS) { edit(f, "README.md", "English |", "English ·") }, "README.md: language bar"},
		{"index bar", func(f fstest.MapFS) { edit(f, zhIndex, "(../en/README.md) |", "(../../README.md) |") }, zhIndex + ": language bar"},
		{"marker names another file", func(f fstest.MapFS) {
			edit(f, zhOne, "i18n-source: docs/guide/en/01-one.md", "i18n-source: docs/guide/en/README.md")
		}, zhOne + ": marker: names"},
		{"marker missing", func(f fstest.MapFS) { edit(f, zhOne, "<!-- i18n-source", "<!-- source") }, zhOne + ": marker: the first comment"},
		{"marker not first", func(f fstest.MapFS) { edit(f, zhOne, "# 一\n\n", "# 一\n\n<!-- hi -->\n") }, zhOne + ": marker: the first comment"},
		{"marker late", func(f fstest.MapFS) { edit(f, zhOne, "# 一\n\n", "# 一\n\nText.\n\n") }, zhOne + ": marker: on line"},
		{"notice missing", func(f fstest.MapFS) { edit(f, zhOne, "> [!NOTE]\n", "") }, zhOne + ": notice: the line after"},
		{"notice hash", func(f fstest.MapFS) {
			s := string(f[zhOne].Data)
			i := strings.Index(s, "（版本 `")
			f[zhOne] = &fstest.MapFile{Data: []byte(s[:i] + "（版本 `000000000000`）。\n" + s[strings.Index(s[i:], "\n")+i+1:])}
		}, zhOne + ": notice: does not show"},
		{"notice link", func(f fstest.MapFS) { edit(f, zhOne, "(../en/01-one.md)", "(../en/README.md)") }, zhOne + ": notice: does not link"},
		{"heading level", func(f fstest.MapFS) { edit(f, zhOne, "### macOS", "## macOS") }, zhOne + ": headings"},
		{"heading added", func(f fstest.MapFS) { edit(f, zhOne, "回到", "### 额外\n\n回到") }, zhOne + ": headings"},
		{"code comment translated", func(f fstest.MapFS) { edit(f, zhOne, "# add it", "# 添加") }, zhOne + ": code blocks: block 1 differs"},
		{"code block dropped", func(f fstest.MapFS) { edit(f, zhREADME, "```bash\ngo build\n```\n", "") }, zhREADME + ": code blocks: 0"},
		{"anchor not re-pointed", func(f fstest.MapFS) { edit(f, zhOne, "README.md#章节", "README.md#chapters") }, zhOne + ": line 20: link to docs/guide/zh-CN/README.md#chapters: no such heading"},
		{"same-file anchor", func(f fstest.MapFS) { edit(f, zhREADME, "(#安装)", "(#install)") }, zhREADME + ": line 17: link to README.zh-CN.md#install"},
		{"developer doc anchor", func(f fstest.MapFS) { edit(f, zhOne, "api.md#auth", "api.md#认证") }, "no such heading"},
		{"missing file", func(f fstest.MapFS) { edit(f, zhIndex, "(01-one.md)", "(02-two.md)") }, zhIndex + ": line 11: link to docs/guide/zh-CN/02-two.md: no such file"},
		{"English link broken", func(f fstest.MapFS) { edit(f, "README.md", "(#install)", "(#setup)") }, "README.md: line 13: link to README.md#setup"},
		{"links English guide", func(f fstest.MapFS) {
			edit(f, zhREADME, "docs/guide/zh-CN/README.md", "docs/guide/en/README.md")
		}, zhREADME + ": line 9: links English guide"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fsys := docsFixture()
			c.mutate(fsys)
			got := checkDocs(fsys, langs)
			for _, p := range got {
				if strings.Contains(p, c.want) {
					return
				}
			}
			t.Errorf("want a problem containing %q, got:\n%s", c.want, strings.Join(got, "\n"))
		})
	}
}
