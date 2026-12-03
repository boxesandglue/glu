package markdown

import (
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/speedata/go-lua"

	"github.com/boxesandglue/glu/internal/errkind"
)

// ResolvePackages finds the packages a document uses (the use:
// front-matter key and the --use flag), in the order given, without
// duplicates. Each name is looked up like a file: first next to the
// document (baseDir), then in each directory of searchPath, so a local
// package overrides one of the same name in the search path.
//
// A name must be a plain directory name; one with a path separator or
// "." / ".." is a usage error. A package found nowhere is an IO error
// that names every directory that was searched.
func ResolvePackages(names []string, baseDir string, searchPath []string) ([]Package, error) {
	seen := make(map[string]bool, len(names))
	var pkgs []Package
	for _, name := range names {
		if seen[name] {
			continue
		}
		seen[name] = true
		if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
			return nil, fmt.Errorf("%w: use: %q is not a package name", errkind.Usage, name)
		}
		dirs := make([]string, 0, len(searchPath)+1)
		dirs = append(dirs, baseDir)
		dirs = append(dirs, searchPath...)
		found := false
		for _, dir := range dirs {
			lookIn := dir
			if lookIn == "" {
				lookIn = "."
			}
			if pkg, ok := packageIn(lookIn, name); ok {
				pkgs = append(pkgs, pkg)
				slog.Debug("Package found", "name", name, "dir", pkg.Dir)
				found = true
				break
			}
		}
		if !found {
			searched := make([]string, len(dirs))
			for i, dir := range dirs {
				if dir == "" {
					dir = "."
				}
				searched[i] = dir
			}
			return nil, fmt.Errorf("%w: use: package %s not found (searched %s for %s/%s.css or %s/%s.lua)",
				errkind.IO, name, strings.Join(searched, ", "), name, name, name, name)
		}
	}
	return pkgs, nil
}

// PackageNames returns the package names of a document: the use:
// entries of the front matter, then those of use (the --use flag,
// comma- or space-separated). Duplicates stay; ResolvePackages drops
// them.
func PackageNames(fm Frontmatter, use string) []string {
	return append(append([]string{}, fm.Use...), splitExtensionNames(use)...)
}

// DocumentPackages resolves the packages of a document: the use:
// entries of the front matter first, then those of opts.Use (the --use
// flag). glu --watch uses it to watch the same files a pass loads.
func DocumentPackages(fm Frontmatter, baseDir string, opts Options) ([]Package, error) {
	names := PackageNames(fm, opts.Use)
	if len(names) == 0 {
		return nil, nil
	}
	return ResolvePackages(names, baseDir, opts.SearchPath)
}

// loadPackagesLua runs the Lua part of each package, in order, before
// the companion file, the way require() runs a module: the chunk gets
// the package name and directory as ... and its result is stored in
// package.loaded[name] (true if it returns nothing), so the companion
// file and {lua} blocks can require(name) to reach it. The package
// directory goes in front of package.path for the package's own
// modules, unless package.path is empty (--safe clears it and require()
// then only returns preloaded modules).
func loadPackagesLua(l *lua.State, pkgs []Package) error {
	for _, pkg := range pkgs {
		if pkg.Lua == "" {
			continue
		}
		slog.Info("Loading package Lua file", "package", pkg.Name, "file", pkg.Lua)
		markUserLua(l)
		prependPackageDir(l, pkg.Dir)
		if err := lua.LoadFile(l, pkg.Lua, "t"); err != nil {
			return fmt.Errorf("%w: package %s: %s", errkind.Lua, pkg.Name, err.Error())
		}
		l.PushString(pkg.Name)
		l.PushString(pkg.Dir)
		if err := l.ProtectedCall(2, 1, 0); err != nil {
			return fmt.Errorf("%w: package %s: %s", errkind.Lua, pkg.Name, err.Error())
		}
		if l.IsNil(-1) {
			l.Pop(1)
			l.PushBoolean(true)
		}
		l.Field(lua.RegistryIndex, "_LOADED")
		l.PushValue(-2)
		l.SetField(-2, pkg.Name)
		l.Pop(2) // _LOADED, result
	}
	return nil
}

// prependPackageDir puts dir/?.lua in front of a non-empty package.path.
func prependPackageDir(l *lua.State, dir string) {
	l.Global("package")
	defer l.Pop(1)
	if !l.IsTable(-1) {
		return
	}
	l.Field(-1, "path")
	cur, _ := l.ToString(-1)
	l.Pop(1)
	if cur == "" {
		return
	}
	l.PushString(filepath.Join(dir, "?.lua") + ";" + cur)
	l.SetField(-2, "path")
}
