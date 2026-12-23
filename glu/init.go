package main

import (
	"bytes"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"text/template"
	"time"

	"github.com/boxesandglue/glu/internal/errkind"
	"github.com/boxesandglue/glu/markdown"
)

//go:embed templates/*
var templatesFS embed.FS

// defaultTemplate is the template of a bare 'glu init'.
const defaultTemplate = "report"

// templateSuffix marks a template file that runs through text/template
// when it is copied; the suffix is dropped from the file name. Other
// files are copied byte for byte, so Lua or CSS with "{{" in it stays
// as it is.
const templateSuffix = ".tmpl"

// initNow is the clock of the date function, replaced in tests.
var initNow = time.Now

// projectTemplate is a template that glu init can copy: one of the
// search path, a directory templates/<name>/ of a search path entry
// or of one of its bundles, or one built into glu.
type projectTemplate struct {
	Name      string
	FS        fs.FS  // the files of the template, rooted at the template
	Origin    string // the template directory, or "built-in"
	BundleDir string // the bundle the template comes from, if any
}

// runInit handles `glu init` arguments. Pure positional grammar
// because the top-level optionparser would intercept any --foo
// flag (notably --template, which already means Go text/template
// expansion in Markdown mode).
//
//	glu init                       → "report" in the current directory
//	glu init <template>            → <template> in the current directory
//	glu init <template> <dir>      → <template> in <dir>
//
// Templates are looked up in the directories of searchPath ($GLUPATH)
// first, in order, then among the built-in ones, so a template of the
// search path overrides a built-in one of the same name.
//
// 'glu list templates' shows the templates (glu/list.go).
func runInit(args []string, searchPath []string) error {
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			return fmt.Errorf("%w: 'glu init' takes positional arguments only ('glu init [TEMPLATE] [DIR]'). Got flag %q", errkind.Usage, a)
		}
	}
	if len(args) > 2 {
		return fmt.Errorf("%w: 'glu init' takes at most two arguments (template, dir), got %d", errkind.Usage, len(args))
	}
	name, target := defaultTemplate, "."
	if len(args) >= 1 {
		name = args[0]
	}
	if len(args) == 2 {
		target = args[1]
	}
	tpl, err := findTemplate(name, searchPath)
	if err != nil {
		return err
	}
	if info, _, err := markdown.ReadBundleInfo(tpl.BundleDir); err == nil && markdown.NeedsNewerGlu(info, Version) {
		fmt.Fprintf(os.Stderr, "Warning: the template comes from %s, which needs glu %s; this is glu %s\n",
			tpl.BundleDir, info.Glu, Version)
	}
	written, err := scaffold(target, tpl)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stdout, "Created glu project (%s template) in %s:\n", tpl.Name, target)
	for _, w := range written {
		fmt.Fprintf(os.Stdout, "  %s\n", filepath.Join(target, w))
	}
	if doc := mainDocument(written); doc != "" {
		hint := "glu " + doc
		if target != "." {
			hint = fmt.Sprintf("cd %s && glu %s", target, doc)
		}
		fmt.Fprintf(os.Stdout, "\nNext: %s\n", hint)
	}
	return nil
}

// validTemplateName reports whether name is a plain directory name.
func validTemplateName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\`)
}

// templateIn returns the template called name in root (a search path
// entry or a bundle): root/templates/name/ must be a directory.
func templateIn(root markdown.Root, name string) (projectTemplate, bool) {
	dir := filepath.Join(root.Dir, markdown.TemplatesDir, name)
	if !isDir(dir) {
		return projectTemplate{}, false
	}
	tpl := projectTemplate{Name: name, FS: os.DirFS(dir), Origin: dir}
	if root.Bundle != "" {
		tpl.BundleDir = root.Dir
	}
	return tpl, true
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// templatesIn returns the names of the templates of root, the
// directories below root/templates/, sorted.
func templatesIn(root markdown.Root) []string {
	entries, err := os.ReadDir(filepath.Join(root.Dir, markdown.TemplatesDir))
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if !validTemplateName(e.Name()) {
			continue
		}
		if _, ok := templateIn(root, e.Name()); ok {
			names = append(names, e.Name())
		}
	}
	return names
}

// templateInEntry looks name up in the search path entry: its own
// templates/ first, then those of its bundles (markdown.FindInEntry).
func templateInEntry(entry, name string) (projectTemplate, bool, error) {
	root, ok, err := markdown.FindInEntry(entry, markdown.TemplatesDir, name, isDir)
	if err != nil || !ok {
		return projectTemplate{}, false, err
	}
	tpl, ok := templateIn(root, name)
	return tpl, ok, nil
}

// builtinTemplate returns the built-in template called name.
func builtinTemplate(name string) (projectTemplate, bool) {
	if info, err := fs.Stat(templatesFS, "templates/"+name); err != nil || !info.IsDir() {
		return projectTemplate{}, false
	}
	sub, err := fs.Sub(templatesFS, "templates/"+name)
	if err != nil {
		return projectTemplate{}, false
	}
	return projectTemplate{Name: name, FS: sub, Origin: "built-in"}, true
}

func builtinTemplateNames() []string {
	entries, err := fs.ReadDir(templatesFS, "templates")
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	return names
}

// allTemplates returns every template glu init can find, one per
// name: the first of the search path, else the built-in one. Sorted
// by name.
func allTemplates(searchPath []string) []projectTemplate {
	byName := map[string]projectTemplate{}
	for _, entry := range searchPath {
		roots := append([]markdown.Root{{Dir: entry}}, markdown.Bundles(entry)...)
		for _, root := range roots {
			for _, name := range templatesIn(root) {
				if _, seen := byName[name]; !seen {
					tpl, _ := templateIn(root, name)
					byName[name] = tpl
				}
			}
		}
	}
	for _, name := range builtinTemplateNames() {
		if _, seen := byName[name]; !seen {
			tpl, _ := builtinTemplate(name)
			byName[name] = tpl
		}
	}
	all := make([]projectTemplate, 0, len(byName))
	for _, tpl := range byName {
		all = append(all, tpl)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Name < all[j].Name })
	return all
}

// findTemplate looks name up in the search path, then among the
// built-in templates.
func findTemplate(name string, searchPath []string) (projectTemplate, error) {
	if !validTemplateName(name) {
		return projectTemplate{}, fmt.Errorf("%w: %q is not a template name", errkind.Usage, name)
	}
	for _, entry := range searchPath {
		tpl, ok, err := templateInEntry(entry, name)
		if err != nil {
			return projectTemplate{}, err
		}
		if ok {
			return tpl, nil
		}
	}
	if tpl, ok := builtinTemplate(name); ok {
		return tpl, nil
	}
	if pkgs, err := markdown.ResolvePackages([]string{name}, ".", searchPath); err == nil && len(pkgs) == 1 {
		return projectTemplate{}, fmt.Errorf("%w: %s is a package, not a template (%s); load it into a document with 'use: %s'",
			errkind.Usage, name, pkgs[0].Dir, name)
	}
	var names []string
	for _, tpl := range allTemplates(searchPath) {
		names = append(names, tpl.Name)
	}
	return projectTemplate{}, fmt.Errorf("%w: unknown template %q (usage: glu init [TEMPLATE] [DIR]). Available: %s",
		errkind.Usage, name, strings.Join(names, ", "))
}

// templateDoc returns the description of a template: the doc comment
// at the top of its main document, if that is a .tmpl file, else the
// document's first H1, else its title: key. summary is the first line
// of the comment, body the rest; without a comment body is "".
//
// The doc comment is a text/template comment, {{/* ... */}} or with
// trim markers {{- /* ... */ -}}, as the first thing in the file. It is
// removed when glu init expands the file, so it does not end up in the
// new document; with -}} the line break after it goes too, and the
// front matter stays on the first line.
func templateDoc(fsys fs.FS) (summary, body string) {
	var files []string
	if entries, err := fs.ReadDir(fsys, "."); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				files = append(files, e.Name())
			}
		}
	}
	doc := mainDocument(files)
	if doc == "" {
		return "", ""
	}
	data, err := fs.ReadFile(fsys, doc)
	if err != nil {
		if data, err = fs.ReadFile(fsys, doc+templateSuffix); err != nil {
			return "", ""
		}
		if comment, ok := templateComment(string(data)); ok {
			if summary, body = markdown.SplitDoc(comment); summary != "" {
				return summary, body
			}
		}
	}
	s := strings.TrimLeft(string(data), " \t\r\n")
	title := ""
	if strings.HasPrefix(s, "---") {
		if i := strings.Index(s[3:], "\n---"); i >= 0 {
			for _, line := range strings.Split(s[3:3+i], "\n") {
				if v, ok := strings.CutPrefix(line, "title:"); ok {
					title = strings.Trim(strings.TrimSpace(v), `"'`)
				}
			}
			s = s[3+i+4:]
		}
	}
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "# ") {
			return strings.TrimSpace(line[2:]), ""
		}
	}
	return title, ""
}

// templateComment returns the text of the text/template comment that
// starts src, with the lines after the first dedented.
func templateComment(src string) (string, bool) {
	src = strings.TrimPrefix(src, "\uFEFF")
	rest, ok := strings.CutPrefix(src, "{{/*")
	if !ok {
		if rest, ok = strings.CutPrefix(src, "{{- /*"); !ok {
			return "", false
		}
	}
	end := strings.Index(rest, "*/")
	if end < 0 {
		return "", false
	}
	if after := rest[end+2:]; !strings.HasPrefix(after, "}}") && !strings.HasPrefix(after, " -}}") {
		return "", false
	}
	lines := strings.Split(strings.ReplaceAll(rest[:end], "\r\n", "\n"), "\n")
	lines = append([]string{strings.TrimSpace(lines[0])}, markdown.Dedent(lines[1:])...)
	return strings.Join(lines, "\n"), true
}

// mainDocument picks the document to render from a list of file names
// (template files with or without their .tmpl suffix): index.md if
// present, else the only Markdown or HTML file at the top level.
func mainDocument(files []string) string {
	var docs []string
	for _, f := range files {
		f = strings.TrimSuffix(f, templateSuffix)
		if strings.ContainsAny(f, `/\`) {
			continue
		}
		switch strings.ToLower(path.Ext(f)) {
		case ".md", ".html":
			if f == "index.md" {
				return f
			}
			docs = append(docs, f)
		}
	}
	if len(docs) == 1 {
		return docs[0]
	}
	return ""
}

// germanMonths are the month names of the "de" date style; Go's time
// formatting knows English names only.
var germanMonths = [...]string{"Januar", "Februar", "März", "April", "Mai", "Juni",
	"Juli", "August", "September", "Oktober", "November", "Dezember"}

// formatDate renders t in a named style or a Go reference-time layout.
func formatDate(t time.Time, style string) (string, error) {
	switch style {
	case "de":
		return fmt.Sprintf("%d. %s %d", t.Day(), germanMonths[t.Month()-1], t.Year()), nil
	case "en":
		return t.Format("January 2, 2006"), nil
	case "iso":
		return t.Format("2006-01-02"), nil
	}
	if s := t.Format(style); s != style {
		return s, nil
	}
	return "", fmt.Errorf("unknown date style %q (de, en, iso or a Go layout such as \"02.01.2006\")", style)
}

// expandTemplate runs a .tmpl file through text/template.
func expandTemplate(name string, data []byte, now time.Time) ([]byte, error) {
	funcs := template.FuncMap{
		"date": func(style string) (string, error) { return formatDate(now, style) },
	}
	tmpl, err := template.New(name).Option("missingkey=error").Funcs(funcs).Parse(string(data))
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, nil); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// scaffold copies the template into dir and returns the written file
// names relative to dir. Files ending in .tmpl are expanded and lose
// the suffix. Nothing is written if a template file fails or any
// target file exists already. dir is created (with parents) if needed.
func scaffold(dir string, tpl projectTemplate) ([]string, error) {
	type outFile struct {
		rel  string
		data []byte
	}
	now := initNow()
	var files []outFile
	err := fs.WalkDir(tpl.FS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if d.Name() == ".DS_Store" {
			return nil // Finder metadata of the template directory
		}
		data, err := fs.ReadFile(tpl.FS, p)
		if err != nil {
			return fmt.Errorf("%w: reading template file %s: %s", errkind.IO, p, err.Error())
		}
		rel := p
		if strings.HasSuffix(p, templateSuffix) {
			rel = strings.TrimSuffix(p, templateSuffix)
			if data, err = expandTemplate(p, data, now); err != nil {
				return fmt.Errorf("%w: template %s: %s", errkind.Usage, p, err.Error())
			}
		}
		files = append(files, outFile{rel: rel, data: data})
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		dest := filepath.Join(dir, filepath.FromSlash(f.rel))
		if _, err := os.Stat(dest); err == nil {
			return nil, fmt.Errorf("%w: refusing to overwrite existing file %s", errkind.IO, dest)
		}
	}
	written := make([]string, 0, len(files))
	for _, f := range files {
		dest := filepath.Join(dir, filepath.FromSlash(f.rel))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return written, fmt.Errorf("%w: creating dir %s: %s", errkind.IO, filepath.Dir(dest), err.Error())
		}
		if err := os.WriteFile(dest, f.data, 0o644); err != nil {
			return written, fmt.Errorf("%w: writing %s: %s", errkind.IO, dest, err.Error())
		}
		written = append(written, filepath.FromSlash(f.rel))
	}
	return written, nil
}
