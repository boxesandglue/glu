package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/boxesandglue/glu/internal/errkind"
	"github.com/boxesandglue/glu/markdown"
)

// writeFiles creates the files below root, with their content.
func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func fixClock(t *testing.T, year int, month time.Month, day int) {
	t.Helper()
	old := initNow
	initNow = func() time.Time { return time.Date(year, month, day, 10, 0, 0, 0, time.Local) }
	t.Cleanup(func() { initNow = old })
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestInitBuiltin(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "doc")
	if err := runInit([]string{"bare", dir}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "index.md")); err != nil {
		t.Errorf("bare template: %s", err)
	}
}

// The template name comes first; the old form 'glu init DIR' now names
// an unknown template and says how to call init.
func TestInitOldGrammar(t *testing.T) {
	err := runInit([]string{"mydoc"}, nil)
	if !errors.Is(err, errkind.Usage) {
		t.Fatalf("err = %v, want a usage error", err)
	}
	for _, want := range []string{`unknown template "mydoc"`, "glu init [TEMPLATE] [DIR]", "bare, pdfua, report"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
}

func TestInitSearchPathTemplate(t *testing.T) {
	fixClock(t, 2026, time.March, 4)
	gp := t.TempDir()
	writeFiles(t, gp, map[string]string{
		"templates/angebot/angebot.md.tmpl": "---\ntitle: Angebot\ndatum: {{ date \"de\" }}\n---\n",
		"templates/angebot/notes.lua":       "local t = {{1, 2}}\n",
		"templates/angebot/.DS_Store":       "",
		// The same name as a built-in template: the search path wins.
		"templates/report/index.md": "# My report\n",
	})
	dir := filepath.Join(t.TempDir(), "out")
	if err := runInit([]string{"angebot", dir}, []string{gp}); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dir, "angebot.md")); !strings.Contains(got, "datum: 4. März 2026\n") {
		t.Errorf("angebot.md not expanded:\n%s", got)
	}
	if got := readFile(t, filepath.Join(dir, "notes.lua")); got != "local t = {{1, 2}}\n" {
		t.Errorf("notes.lua changed: %q", got)
	}
	for _, name := range []string{"angebot.md.tmpl", ".DS_Store"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			t.Errorf("%s was copied", name)
		}
	}

	dir = filepath.Join(t.TempDir(), "report")
	if err := runInit([]string{"report", dir}, []string{gp}); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dir, "index.md")); got != "# My report\n" {
		t.Errorf("built-in report not overridden: %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "style.css")); err == nil {
		t.Error("style.css of the built-in report was copied")
	}
}

// A bundle brings templates of its own; the entry's templates/ comes
// first, and two bundles with the same template are an error.
func TestInitBundleTemplate(t *testing.T) {
	gp := t.TempDir()
	writeFiles(t, gp, map[string]string{
		"bundles/briefe/templates/rechnung/rechnung.md": "bundle",
		"bundles/briefe/templates/notiz/notiz.md":       "bundle",
		"templates/notiz/notiz.md":                      "entry",
		"bundles/a/templates/twice/x.md":                "a",
		"bundles/b/templates/twice/x.md":                "b",
	})
	for name, want := range map[string]string{"rechnung": "bundle", "notiz": "entry"} {
		dir := filepath.Join(t.TempDir(), name)
		if err := runInit([]string{name, dir}, []string{gp}); err != nil {
			t.Fatal(err)
		}
		if got := readFile(t, filepath.Join(dir, name+".md")); got != want {
			t.Errorf("%s: got %q, want the one of the %s", name, got, want)
		}
	}
	_, err := findTemplate("twice", []string{gp})
	if !errors.Is(err, errkind.IO) || !strings.Contains(err.Error(), "more than one bundle") {
		t.Errorf("want an IO error for a template in two bundles, got %v", err)
	}
	var rechnung, twice []listItem
	for _, it := range listTemplates([]string{gp}) {
		switch it.name {
		case "rechnung":
			rechnung = append(rechnung, it)
		case "twice":
			twice = append(twice, it)
		}
	}
	if len(rechnung) != 1 || rechnung[0].dir != filepath.Join(gp, "bundles", "briefe", "templates", "rechnung") || rechnung[0].bundle != "briefe" {
		t.Errorf("list lacks the bundle template: %+v", rechnung)
	}
	if len(twice) != 2 || !twice[0].ambiguous || !twice[1].ambiguous {
		t.Errorf("the template in two bundles is not marked: %+v", twice)
	}
}

// An existing file stops init before anything is written.
func TestInitNoOverwrite(t *testing.T) {
	gp := t.TempDir()
	writeFiles(t, gp, map[string]string{
		"templates/letter/a.md":  "a",
		"templates/letter/b.css": "b",
	})
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"b.css": "mine"})
	err := runInit([]string{"letter", dir}, []string{gp})
	if !errors.Is(err, errkind.IO) {
		t.Fatalf("err = %v, want an IO error", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a.md")); err == nil {
		t.Error("a.md was written although b.css exists")
	}
	if got := readFile(t, filepath.Join(dir, "b.css")); got != "mine" {
		t.Errorf("b.css overwritten: %q", got)
	}
}

// A broken template file stops init before anything is written.
func TestInitTemplateError(t *testing.T) {
	gp := t.TempDir()
	writeFiles(t, gp, map[string]string{
		"templates/x/a.md":      "a",
		"templates/x/b.md.tmpl": "{{ date \"klingon\" }}",
	})
	dir := filepath.Join(t.TempDir(), "out")
	err := runInit([]string{"x", dir}, []string{gp})
	if !errors.Is(err, errkind.Usage) || !strings.Contains(err.Error(), "unknown date style") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("target directory created although the template failed")
	}
}

func TestInitTemplateNames(t *testing.T) {
	for _, name := range []string{"../x", "a/b", "."} {
		if _, err := findTemplate(name, nil); !errors.Is(err, errkind.Usage) {
			t.Errorf("findTemplate(%q) = %v, want a usage error", name, err)
		}
	}
}

func TestFormatDate(t *testing.T) {
	d := time.Date(2026, time.December, 3, 0, 0, 0, 0, time.UTC)
	for style, want := range map[string]string{
		"de":         "3. Dezember 2026",
		"en":         "December 3, 2026",
		"iso":        "2026-12-03",
		"02.01.2006": "03.12.2026",
	} {
		if got, err := formatDate(d, style); err != nil || got != want {
			t.Errorf("formatDate(%q) = %q, %v; want %q", style, got, err, want)
		}
	}
	if _, err := formatDate(d, "german"); err == nil {
		t.Error("unknown style accepted")
	}
}

// "list" is an ordinary template name since glu list took over the
// listing.
func TestInitTemplateCalledList(t *testing.T) {
	gp := t.TempDir()
	writeFiles(t, gp, map[string]string{"templates/list/list.md": "a list"})
	dir := filepath.Join(t.TempDir(), "out")
	if err := runInit([]string{"list", dir}, []string{gp}); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dir, "list.md")); got != "a list" {
		t.Errorf("list.md = %q", got)
	}
}

// glu init with the name of a package says so.
func TestInitPackageName(t *testing.T) {
	gp := t.TempDir()
	writeFiles(t, gp, map[string]string{"packages/texlogo/texlogo.css": ""})
	_, err := findTemplate("texlogo", []string{gp})
	if !errors.Is(err, errkind.Usage) || !strings.Contains(err.Error(), "is a package, not a template") ||
		!strings.Contains(err.Error(), "'use: texlogo'") {
		t.Errorf("err = %v", err)
	}
}

// A template describes itself with a text/template comment at the top
// of its main document, if that is a .tmpl file; else the first H1 or
// the title: key count. A description: key no longer does.
func TestTemplateDoc(t *testing.T) {
	for _, c := range []struct{ file, doc, summary, body string }{
		{"x.md.tmpl", "{{/* Offer on letter paper.\n\n   Needs the package letterhead.\n     Indented. */ -}}\n---\ntitle: Angebot\n---\n\n# A-001\n",
			"Offer on letter paper.", "Needs the package letterhead.\n  Indented."},
		{"x.md.tmpl", "{{- /*\nSummary on the next line.\n*/ -}}\n# A-001\n", "Summary on the next line.", ""},
		{"x.md.tmpl", "{{/* One line. */}}\n# A-001\n", "One line.", ""},
		{"x.md", "{{/* Copied as it is, so no doc comment. */}}\n# A-001\n", "A-001", ""},
		{"x.md.tmpl", "\n{{/* Not at the top. */}}\n# A-001\n", "A-001", ""},
		{"x.md.tmpl", "---\ntitle: Angebot\ndescription: ignored\n---\n\n# A-001\n", "A-001", ""},
		{"x.md", "---\ntitle: Angebot\nattachments:\n  - file: a.xml\n---\n\nText\n", "Angebot", ""},
		{"x.md", "# Hello\n", "Hello", ""},
	} {
		gp := t.TempDir()
		writeFiles(t, gp, map[string]string{"templates/x/" + c.file: c.doc})
		tpl, ok := templateIn(markdown.Root{Dir: gp}, "x")
		if !ok {
			t.Fatal("template x not found")
		}
		if s, b := templateDoc(tpl.FS); s != c.summary || b != c.body {
			t.Errorf("templateDoc(%q) = %q / %q, want %q / %q", c.doc, s, b, c.summary, c.body)
		}
	}
}

// The doc comment does not end up in the new document, and the front
// matter stays on the first line.
func TestInitDropsTemplateDoc(t *testing.T) {
	gp := t.TempDir()
	writeFiles(t, gp, map[string]string{
		"templates/offer/offer.md.tmpl": "{{/* Offer.\n\n   More. */ -}}\n---\ntitle: Offer\n---\n",
	})
	dir := filepath.Join(t.TempDir(), "out")
	if err := runInit([]string{"offer", dir}, []string{gp}); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dir, "offer.md")); got != "---\ntitle: Offer\n---\n" {
		t.Errorf("offer.md = %q", got)
	}
}

func TestMainDocument(t *testing.T) {
	for _, c := range []struct {
		files []string
		want  string
	}{
		{[]string{"style.css", "index.md"}, "index.md"},
		{[]string{"angebot.md.tmpl", "x.lua"}, "angebot.md"},
		{[]string{"a.md", "b.md"}, ""},
		{[]string{filepath.Join("sub", "a.md")}, ""},
	} {
		if got := mainDocument(c.files); got != c.want {
			t.Errorf("mainDocument(%v) = %q, want %q", c.files, got, c.want)
		}
	}
}
