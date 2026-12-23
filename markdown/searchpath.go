package markdown

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/boxesandglue/glu/internal/errkind"
)

// SearchPathEnv is the environment variable that holds glu's search
// path: a list of directories in the operating system's path list
// syntax (colon-separated on Unix, semicolon-separated on Windows),
// like TEXINPUTS for TeX.
const SearchPathEnv = "GLUPATH"

// ParseSearchPath splits a search path value into directories. Empty
// entries are dropped and relative entries are made absolute against
// the current working directory, so the result does not depend on a
// later change of directory. Directories that do not exist are kept;
// the caller decides whether to warn about them.
func ParseSearchPath(value string) []string {
	var dirs []string
	for _, entry := range filepath.SplitList(value) {
		if entry == "" {
			continue
		}
		if abs, err := filepath.Abs(entry); err == nil {
			entry = abs
		}
		dirs = append(dirs, entry)
	}
	return dirs
}

// ResolveSourceFile finds a file that a document refers to, such as
// the front-matter css: entry or an attachment. An absolute path is
// returned unchanged. A relative path is looked up first in baseDir
// (the document's directory; "" means the current working directory),
// then in each directory of searchPath in order. The first regular file
// found wins, so a file next to the document overrides one of the same
// name in the search path.
//
// If no candidate exists, the error (wrapping errkind.IO) names every
// directory that was searched.
func ResolveSourceFile(baseDir string, searchPath []string, p string) (string, error) {
	if filepath.IsAbs(p) {
		return p, nil
	}
	dirs := make([]string, 0, len(searchPath)+1)
	dirs = append(dirs, baseDir)
	dirs = append(dirs, searchPath...)
	for i, dir := range dirs {
		candidate := resolveSourcePath(dir, p)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			if i > 0 {
				slog.Debug("Found file in search path", "file", p, "path", candidate)
			}
			return candidate, nil
		}
	}
	searched := make([]string, len(dirs))
	for i, dir := range dirs {
		if dir == "" {
			dir = "."
		}
		searched[i] = dir
	}
	return "", fmt.Errorf("%w: %s not found (searched %s)", errkind.IO, p, strings.Join(searched, ", "))
}

// The subdirectories of a search path entry, of the document's
// directory and of a bundle (glu#14): packages/<name>/ for use:,
// templates/<name>/ for glu init, bundles/<name>/ for a bundle, which
// is laid out like a search path entry itself.
const (
	PackagesDir  = "packages"
	TemplatesDir = "templates"
	BundlesDir   = "bundles"
)

// Root is a directory that can hold packages/ and templates/: a search
// path entry or one of its bundles.
type Root struct {
	Dir    string
	Bundle string // the bundle's name, "" for the search path entry
}

// Bundles returns the bundles of the search path entry, the
// directories below entry/bundles/, sorted by name.
func Bundles(entry string) []Root {
	dir := filepath.Join(entry, BundlesDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var roots []Root
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			roots = append(roots, Root{Dir: p, Bundle: e.Name()})
		}
	}
	return roots
}

// FindInEntry looks for kind/name (kind is PackagesDir or
// TemplatesDir) in the search path entry: first in the entry itself,
// which hides the bundles, then in its bundles. accept decides whether
// the directory found is one, and name must match the directory entry
// exactly. Two bundles of one entry with the same name are an error
// naming both, since neither has a reason to win.
func FindInEntry(entry, kind, name string, accept func(dir string) bool) (Root, bool, error) {
	at := func(root Root) bool {
		dir := filepath.Join(root.Dir, kind)
		return hasEntry(dir, name) && accept(filepath.Join(dir, name))
	}
	if own := (Root{Dir: entry}); at(own) {
		return own, true, nil
	}
	var found []Root
	for _, b := range Bundles(entry) {
		if at(b) {
			found = append(found, b)
		}
	}
	switch len(found) {
	case 0:
		return Root{}, false, nil
	case 1:
		return found[0], true, nil
	}
	dirs := make([]string, len(found))
	for i, b := range found {
		dirs[i] = filepath.Join(b.Dir, kind, name)
	}
	return Root{}, false, fmt.Errorf("%w: %s/%s is in more than one bundle of %s: %s; remove one or copy the one to use to %s",
		errkind.IO, kind, name, entry, strings.Join(dirs, ", "), filepath.Join(entry, kind))
}

// Package is a glu package: a directory packages/<name>/ that holds
// <name>.css, <name>.lua or both. CSS and Lua are absolute paths, or ""
// when the package does not have that part. Bundle names the bundle
// the package comes from, if any, and BundleDir is its directory.
type Package struct {
	Name      string
	Dir       string
	CSS       string
	Lua       string
	Bundle    string
	BundleDir string
}

// packageIn returns the package called name in the packages directory
// dir, if dir/name/ holds name.css or name.lua as a regular file. The
// names must match the directory entries exactly: on a
// case-insensitive file system "TeXlogo" would otherwise find texlogo/
// as a second package of its own (loaded twice, and as two globals),
// and fail on other systems.
func packageIn(dir, name string) (Package, bool) {
	pkg := Package{Name: name, Dir: filepath.Join(dir, name)}
	if info, err := os.Stat(pkg.Dir); err != nil || !info.IsDir() || !hasEntry(dir, name) {
		return Package{}, false
	}
	entries, _ := os.ReadDir(pkg.Dir)
	isFile := func(base string) (string, bool) {
		p := filepath.Join(pkg.Dir, base)
		info, err := os.Stat(p)
		return p, err == nil && !info.IsDir() && slices.ContainsFunc(entries, func(e os.DirEntry) bool { return e.Name() == base })
	}
	if p, ok := isFile(name + ".css"); ok {
		pkg.CSS = p
	}
	if p, ok := isFile(name + ".lua"); ok {
		pkg.Lua = p
	}
	if pkg.CSS == "" && pkg.Lua == "" {
		return Package{}, false
	}
	return pkg, true
}

// hasEntry reports whether dir has an entry spelled exactly name.
func hasEntry(dir, name string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(entries, func(e os.DirEntry) bool { return e.Name() == name })
}

// ListPackages returns the packages of root (a search path entry or a
// bundle), the directories below root/packages/, sorted by name
// (os.ReadDir sorts). A directory that cannot be read has no packages.
func ListPackages(root Root) []Package {
	dir := filepath.Join(root.Dir, PackagesDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var pkgs []Package
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if pkg, ok := packageIn(dir, e.Name()); ok {
			if root.Bundle != "" {
				pkg.Bundle, pkg.BundleDir = root.Bundle, root.Dir
			}
			pkgs = append(pkgs, pkg)
		}
	}
	return pkgs
}
