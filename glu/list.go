package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sort"
	"strings"

	"github.com/boxesandglue/glu/internal/errkind"
	"github.com/boxesandglue/glu/markdown"
)

// The two kinds of things glu list shows.
const (
	kindTemplate = "template"
	kindPackage  = "package"
)

// listItem is a template or package as glu list and glu help show it.
// Several items can have the same name: the first one in search order
// is the one glu init or use: takes, the others are hidden by it.
type listItem struct {
	kind   string
	name   string
	dir    string // "" for a built-in template
	bundle string
	// bundleDir is the directory of the bundle, "" if the item does not
	// come from one.
	bundleDir string
	summary   string
	body      string   // the rest of the doc comment
	files     []string // the entries of dir, directories with a trailing /
	// hiddenBy is the directory of the item that is taken instead.
	hiddenBy string
	// ambiguous: in more than one bundle of one search path entry and
	// not in the entry itself, so glu init and use: fail.
	ambiguous bool
}

// place returns the directory of the item, or "built-in".
func (it listItem) place() string {
	if it.dir == "" {
		return "built-in"
	}
	return it.dir
}

// group is what glu looks at in one step of the search: a root (a
// search path entry or the document's directory) and the bundles that
// it hides.
type group struct {
	own     *markdown.Root
	bundles []markdown.Root
}

// collect walks the groups in search order, finds the items of each
// root and marks the hidden and ambiguous ones, the way FindInEntry
// and findPackage decide; last come the items of last (the built-in
// templates). The result is sorted by name, items of one name in
// search order.
func collect(groups []group, found func(markdown.Root) []listItem, last []listItem) []listItem {
	var items []listItem
	winner := map[string]string{}
	take := func(it listItem) {
		if w, ok := winner[it.name]; ok {
			it.hiddenBy = w
		} else {
			winner[it.name] = it.place()
		}
		items = append(items, it)
	}
	for _, g := range groups {
		if g.own != nil {
			for _, it := range found(*g.own) {
				take(it)
			}
		}
		var fromBundles []listItem
		for _, b := range g.bundles {
			fromBundles = append(fromBundles, found(b)...)
		}
		count := map[string]int{}
		for _, it := range fromBundles {
			count[it.name]++
		}
		for _, it := range fromBundles {
			if _, ok := winner[it.name]; !ok && count[it.name] > 1 {
				it.ambiguous = true
				items = append(items, it)
				continue
			}
			take(it)
		}
		// An ambiguous name stops the search: later groups are hidden.
		for _, it := range fromBundles {
			if _, ok := winner[it.name]; !ok && count[it.name] > 1 {
				winner[it.name] = it.place()
			}
		}
	}
	for _, it := range last {
		take(it)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].name < items[j].name })
	return items
}

// listTemplates returns the templates glu init can find: those of the
// search path, then the built-in ones.
func listTemplates(searchPath []string) []listItem {
	var groups []group
	for _, entry := range searchPath {
		groups = append(groups, group{own: &markdown.Root{Dir: entry}, bundles: markdown.Bundles(entry)})
	}
	// The built-in templates come last, like in findTemplate.
	var builtin []listItem
	for _, name := range builtinTemplateNames() {
		tpl, _ := builtinTemplate(name)
		builtin = append(builtin, templateItem(tpl, ""))
	}
	return collect(groups, func(root markdown.Root) []listItem {
		var items []listItem
		for _, name := range templatesIn(root) {
			tpl, _ := templateIn(root, name)
			items = append(items, templateItem(tpl, root.Bundle))
		}
		return items
	}, builtin)
}

func templateItem(tpl projectTemplate, bundle string) listItem {
	it := listItem{kind: kindTemplate, name: tpl.Name, bundle: bundle, bundleDir: tpl.BundleDir}
	it.summary, it.body = templateDoc(tpl.FS)
	if tpl.Origin != "built-in" {
		it.dir = tpl.Origin
	}
	if entries, err := fs.ReadDir(tpl.FS, "."); err == nil {
		it.files = fileNames(entries)
	}
	return it
}

// listPackages returns the packages use: can find from baseDir: those
// in baseDir/packages/, then those of the search path.
func listPackages(baseDir string, searchPath []string) []listItem {
	groups := []group{{own: &markdown.Root{Dir: baseDir}}}
	for _, entry := range searchPath {
		groups = append(groups, group{own: &markdown.Root{Dir: entry}, bundles: markdown.Bundles(entry)})
	}
	return collect(groups, func(root markdown.Root) []listItem {
		var items []listItem
		for _, pkg := range markdown.ListPackages(root) {
			it := listItem{kind: kindPackage, name: pkg.Name, dir: pkg.Dir, bundle: pkg.Bundle, bundleDir: pkg.BundleDir}
			it.summary, it.body = markdown.PackageDoc(pkg)
			if entries, err := os.ReadDir(pkg.Dir); err == nil {
				it.files = fileNames(entries)
			}
			items = append(items, it)
		}
		return items
	}, nil)
}

// fileNames returns the names of entries without hidden files, with a
// trailing / for directories.
func fileNames(entries []fs.DirEntry) []string {
	var names []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if e.IsDir() {
			names = append(names, e.Name()+"/")
		} else {
			names = append(names, e.Name())
		}
	}
	return names
}

// runList prints the templates and packages, or with "templates" or
// "packages" only those.
func runList(w io.Writer, args []string, baseDir string, searchPath []string) error {
	showTemplates, showPackages := true, true
	switch {
	case len(args) == 0:
	case len(args) == 1 && args[0] == "templates":
		showPackages = false
	case len(args) == 1 && args[0] == "packages":
		showTemplates = false
	default:
		return fmt.Errorf("%w: usage: glu list [templates|packages], got %q", errkind.Usage, strings.Join(args, " "))
	}
	var templates, packages []listItem
	if showTemplates {
		templates = listTemplates(searchPath)
	}
	if showPackages {
		packages = listPackages(baseDir, searchPath)
	}
	// One name column for both sections.
	width := 12
	for _, it := range append(append([]listItem{}, templates...), packages...) {
		width = max(width, len(it.name))
	}
	if showTemplates {
		fmt.Fprintln(w, "Templates, start a document with: glu init NAME")
		printItems(w, templates, width)
	}
	if showTemplates && showPackages {
		fmt.Fprintln(w)
	}
	if showPackages {
		fmt.Fprintln(w, "Packages, load them into a document with: use: NAME")
		printItems(w, packages, width)
	}
	fmt.Fprintln(w, "\nDetails: glu help NAME")
	switch {
	case showTemplates && showPackages:
		fmt.Fprintln(w, "Your own: templates/<name>/ and packages/<name>/ in $GLUPATH or its bundles,")
		fmt.Fprintln(w, "packages also in packages/<name>/ next to the document. See 'glu --help'.")
	case showTemplates:
		fmt.Fprintln(w, "Your own: templates/<name>/ in $GLUPATH or its bundles. See 'glu --help'.")
	default:
		fmt.Fprintln(w, "Your own: packages/<name>/ next to the document, in $GLUPATH or its bundles. See 'glu --help'.")
	}
	return nil
}

// printItems prints one line per item: name, summary and directory,
// or for a hidden item what hides it. The name column is width wide.
func printItems(w io.Writer, items []listItem, width int) {
	if len(items) == 0 {
		fmt.Fprintln(w, "  none")
		return
	}
	for _, it := range items {
		place := shortPath(it.place())
		var text string
		switch {
		case it.ambiguous:
			text = fmt.Sprintf("in more than one bundle, %s fails (%s)", useVerb(it), place)
		case it.hiddenBy != "":
			text = fmt.Sprintf("hidden by %s (%s)", shortPath(it.hiddenBy), place)
		case it.summary != "":
			text = fmt.Sprintf("%s (%s)", it.summary, place)
		default:
			text = "(" + place + ")"
		}
		fmt.Fprintf(w, "  %-*s %s\n", width, it.name, text)
	}
}

// shortPath writes the home directory at the start of p as ~.
func shortPath(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	if rest, ok := strings.CutPrefix(p, home); ok && (rest == "" || os.IsPathSeparator(rest[0])) {
		return "~" + rest
	}
	return p
}

// useVerb returns how a document gets the item.
func useVerb(it listItem) string {
	if it.kind == kindTemplate {
		return "glu init " + it.name
	}
	return "use: " + it.name
}

// runHelp prints what glu knows about the template or package called
// name: where it is, its files and its documentation.
func runHelp(w io.Writer, name, baseDir string, searchPath []string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("%w: %q is not a template or package name", errkind.Usage, name)
	}
	all := append(listTemplates(searchPath), listPackages(baseDir, searchPath)...)
	var found, other []listItem
	for _, it := range all {
		if it.name == name {
			found = append(found, it)
		} else if strings.EqualFold(it.name, name) {
			other = append(other, it)
		}
	}
	if len(found) == 0 {
		hint := ""
		if len(other) > 0 {
			hint = fmt.Sprintf("; names are case-sensitive, there is the %s %s", other[0].kind, other[0].name)
		}
		return fmt.Errorf("%w: no template or package called %s%s; 'glu list' shows all", errkind.Usage, name, hint)
	}
	printed := false
	for _, kind := range []string{kindTemplate, kindPackage} {
		var items []listItem
		for _, it := range found {
			if it.kind == kind {
				items = append(items, it)
			}
		}
		if len(items) == 0 {
			continue
		}
		if printed {
			fmt.Fprintln(w)
		}
		printHelp(w, items)
		printed = true
	}
	return nil
}

// printHelp prints the first of items, the one glu takes, and lists
// the others of the same name.
func printHelp(w io.Writer, items []listItem) {
	it := items[0]
	fmt.Fprintf(w, "%s %s (%s)\n", strings.ToUpper(it.kind[:1])+it.kind[1:], it.name, useVerb(it))
	fmt.Fprintf(w, "  Directory: %s\n", it.place())
	if it.bundle != "" {
		fmt.Fprintf(w, "  Bundle:    %s\n", bundleLine(it.bundle, it.bundleDir))
		if info, _, err := markdown.ReadBundleInfo(it.bundleDir); err == nil && info.Repository != "" {
			fmt.Fprintf(w, "  Source:    %s\n", info.Repository)
		}
		if note := bundleWarning(it.bundleDir); note != "" {
			fmt.Fprintf(w, "  Warning:   %s\n", note)
		}
	}
	if len(it.files) > 0 {
		fmt.Fprintf(w, "  Files:     %s\n", strings.Join(it.files, ", "))
	}
	for _, o := range items[1:] {
		if o.ambiguous {
			fmt.Fprintf(w, "  Conflict:  also in %s, %s fails\n", o.place(), useVerb(o))
		} else {
			fmt.Fprintf(w, "  Hidden:    %s\n", o.place())
		}
	}
	fmt.Fprintln(w)
	switch {
	case it.summary == "" && it.kind == kindPackage:
		fmt.Fprintf(w, "No documentation. Start %s.lua with --- lines, or %s.css with a /** comment.\n", it.name, it.name)
	case it.summary == "":
		fmt.Fprintln(w, "No description. Name the main document *.tmpl and start it with a {{/* ... */ -}} comment.")
	default:
		fmt.Fprintln(w, it.summary)
	}
	if it.body != "" {
		fmt.Fprintln(w)
		fmt.Fprintln(w, it.body)
	}
}

// bundleLine describes the bundle called name in dir: its name and
// what its glu-bundle.yaml says about version, license and glu.
func bundleLine(name, dir string) string {
	info, found, err := markdown.ReadBundleInfo(dir)
	if err != nil || !found {
		return name
	}
	var parts []string
	if info.Version != "" {
		parts = append(parts, "version "+info.Version)
	}
	if info.License != "" {
		parts = append(parts, "license "+info.License)
	}
	if info.Glu != "" {
		parts = append(parts, "glu "+info.Glu+" or newer")
	}
	if len(parts) == 0 {
		return name
	}
	return name + ", " + strings.Join(parts, ", ")
}

// bundleWarning returns what is wrong with the bundle in dir: its
// glu-bundle.yaml cannot be read, or it needs a newer glu than this
// one. "" if nothing is.
func bundleWarning(dir string) string {
	info, _, err := markdown.ReadBundleInfo(dir)
	switch {
	case err != nil:
		return err.Error()
	case markdown.NeedsNewerGlu(info, Version):
		return fmt.Sprintf("needs glu %s, this is glu %s", info.Glu, Version)
	}
	return ""
}

// withKindHint adds a hint to the error of a package found nowhere
// when there is a template of that name: the document probably wanted
// glu init. Other errors are returned unchanged.
func withKindHint(err error, searchPath []string) error {
	var nf *markdown.PackageNotFoundError
	if !errors.As(err, &nf) {
		return err
	}
	for _, it := range listTemplates(searchPath) {
		if it.name == nf.Name {
			return fmt.Errorf("%w; there is a template %s (%s): start a document from it with 'glu init %s'",
				err, nf.Name, it.place(), nf.Name)
		}
	}
	return err
}
