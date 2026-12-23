package markdown

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/speedata/go-lua"

	"github.com/boxesandglue/glu/internal/errkind"
)

// ResolvePackages finds the packages a document uses (the use:
// front-matter key and the --use flag), in the order given, without
// duplicates. Each name is looked up like a file: first in packages/
// next to the document (baseDir), then in each directory of searchPath,
// where packages/ comes before the bundles (FindInEntry). The first
// match wins, so a local package overrides one of the same name in the
// search path, and one of an entry's own packages/ a bundle's.
//
// A name must be a plain directory name; one with a path separator or
// "." / ".." is a usage error. A package found nowhere is an IO error
// that names every directory that was searched (a *PackageNotFoundError),
// as is one found in two bundles of the same search path entry.
func ResolvePackages(names []string, baseDir string, searchPath []string) ([]Package, error) {
	if baseDir == "" {
		baseDir = "."
	}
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
		pkg, found, err := findPackage(name, baseDir, searchPath)
		if err != nil {
			return nil, err
		}
		if found {
			pkgs = append(pkgs, pkg)
			slog.Debug("Package found", "name", name, "dir", pkg.Dir, "bundle", pkg.Bundle)
			continue
		}
		searched := []string{filepath.Join(baseDir, PackagesDir)}
		for _, entry := range searchPath {
			searched = append(searched, filepath.Join(entry, PackagesDir))
			for _, b := range Bundles(entry) {
				searched = append(searched, filepath.Join(b.Dir, PackagesDir))
			}
		}
		hint := ""
		if other := entryFold(searched, name); other != "" {
			hint = fmt.Sprintf("; package names are case-sensitive, there is %s", other)
		}
		return nil, &PackageNotFoundError{Name: name, err: fmt.Errorf("%w: use: package %s not found (searched %s for %s/%s.css or %s/%s.lua%s)",
			errkind.IO, name, strings.Join(searched, ", "), name, name, name, name, hint)}
	}
	return pkgs, nil
}

// PackageNotFoundError is the error of ResolvePackages for a package
// found nowhere, an errkind.IO error. Name lets the caller add a hint,
// such as glu pointing to a template of that name.
type PackageNotFoundError struct {
	Name string
	err  error
}

func (e *PackageNotFoundError) Error() string { return e.err.Error() }
func (e *PackageNotFoundError) Unwrap() error { return e.err }

// findPackage looks name up in baseDir/packages/, then in each entry
// of searchPath.
func findPackage(name, baseDir string, searchPath []string) (Package, bool, error) {
	if pkg, ok := packageIn(filepath.Join(baseDir, PackagesDir), name); ok {
		return pkg, true, nil
	}
	for _, entry := range searchPath {
		var pkg Package
		accept := func(dir string) bool {
			p, ok := packageIn(filepath.Dir(dir), name)
			if ok {
				pkg = p
			}
			return ok
		}
		root, ok, err := FindInEntry(entry, PackagesDir, name, accept)
		if err != nil {
			return Package{}, false, err
		}
		if ok {
			if root.Bundle != "" {
				pkg.Bundle, pkg.BundleDir = root.Bundle, root.Dir
			}
			return pkg, true, nil
		}
	}
	return Package{}, false, nil
}

// entryFold returns the path of the first entry in dirs that equals
// name apart from case, or "".
func entryFold(dirs []string, name string) string {
	for _, dir := range dirs {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if e.Name() != name && strings.EqualFold(e.Name(), name) {
				return filepath.Join(dir, e.Name())
			}
		}
	}
	return ""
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
// the package name and directory as ... and its result (true if it
// returns nothing) is stored in package.loaded[name] and in the global
// name, so the companion file, {lua} blocks and inline expressions
// reach it as name or require(name).
//
// The chunk runs with an _ENV of its own that reads through to the
// globals, so an assignment without local stays inside the package and
// the result is the only thing a package exports (glu#14). The name
// must therefore be a Lua identifier and must not be taken: a global
// or a preloaded module of that name is a usage error, not something
// the package replaces.
//
// require() in the package finds the package's own modules first, in
// its directory (packageRequire), also under --safe, and runs them in
// the package's environment; package.path is not changed (glu#15).
func loadPackagesLua(l *lua.State, pkgs []Package) error {
	for _, pkg := range pkgs {
		if pkg.Lua == "" {
			continue
		}
		if err := checkPackageGlobal(l, pkg); err != nil {
			return err
		}
		slog.Info("Loading package Lua file", "package", pkg.Name, "file", pkg.Lua)
		markUserLua(l)
		if err := lua.LoadFile(l, pkg.Lua, "t"); err != nil {
			return fmt.Errorf("%w: package %s: %s", errkind.Lua, pkg.Name, err.Error())
		}
		pushPackageEnv(l, pkg)
		// The first upvalue of a main chunk is its _ENV.
		if _, ok := lua.SetUpValue(l, -2, 1); !ok {
			l.Pop(2) // env, chunk
			return fmt.Errorf("%w: package %s: cannot set the environment of %s", errkind.Lua, pkg.Name, pkg.Lua)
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
		l.Pop(1) // _LOADED
		l.SetGlobal(pkg.Name)
	}
	return nil
}

// pushPackageEnv pushes a new environment for a package chunk whose
// metatable reads missing names from the global table. It holds only
// the package's own require.
func pushPackageEnv(l *lua.State, pkg Package) {
	l.NewTable()
	l.NewTable()
	l.PushGlobalTable()
	l.SetField(-2, "__index")
	l.SetMetaTable(-2)
	l.PushValue(-1) // upvalue 1: the environment
	l.NewTable()    // upvalue 2: the modules loaded so far
	l.PushGoClosure(packageRequire(pkg), 2)
	l.SetField(-2, "require")
}

// packageRequire returns the require function of a package. A module
// name maps to a file in the package directory the way package.path
// does (a.b is a/b.lua or a/b/init.lua). Such a module runs in the
// package's environment, gets its name and file as ..., and is loaded
// once per package. Every other name, the package's own included, goes
// to the global require: glu modules, other packages, LUA_PATH and
// GLUPATH. Modules of different packages never meet, whatever their
// names, and the package directory does not need to be on package.path,
// so this works under --safe as well.
func packageRequire(pkg Package) lua.Function {
	return func(l *lua.State) int {
		name := lua.CheckString(l, 1)
		l.Field(lua.UpValueIndex(2), name)
		if !l.IsNil(-1) {
			return 1
		}
		l.Pop(1)
		file, ok := packageModule(pkg.Dir, name)
		if !ok || name == pkg.Name {
			l.Global("require")
			l.PushString(name)
			if err := l.ProtectedCall(1, 1, 0); err != nil {
				msg, _ := l.ToString(-1)
				if strings.Contains(msg, "module '"+name+"' not found") {
					msg += "\n\tno module " + name + " in package " + pkg.Name + " (" + pkg.Dir + ")"
				}
				l.Pop(1)
				lua.Errorf(l, "%s", msg)
			}
			return 1
		}
		if err := lua.LoadFile(l, file, "t"); err != nil {
			lua.Errorf(l, "error loading module '%s' from file '%s':\n\t%s", name, file, err.Error())
		}
		l.PushValue(lua.UpValueIndex(1))
		lua.SetUpValue(l, -2, 1)
		l.PushString(name)
		l.PushString(file)
		l.Call(2, 1)
		if l.IsNil(-1) {
			l.Pop(1)
			l.PushBoolean(true)
		}
		l.PushValue(-1)
		l.SetField(lua.UpValueIndex(2), name)
		return 1
	}
}

// packageModule returns the file of module name in the package
// directory dir: a.b is dir/a/b.lua or dir/a/b/init.lua.
func packageModule(dir, name string) (string, bool) {
	parts := strings.Split(name, ".")
	for _, part := range parts {
		if part == "" || strings.ContainsAny(part, `/\`) {
			return "", false
		}
	}
	rel := filepath.Join(parts...)
	for _, cand := range []string{rel + ".lua", filepath.Join(rel, "init.lua")} {
		p := filepath.Join(dir, cand)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, true
		}
	}
	return "", false
}

// checkPackageGlobal returns a usage error if the package's name cannot
// become a global: it is no Lua identifier, or a global or a preloaded
// module (string, os, hobby, …) of that name exists already.
func checkPackageGlobal(l *lua.State, pkg Package) error {
	if !isLuaIdentifier(pkg.Name) {
		return fmt.Errorf("%w: package %s (%s): the name of a package with a Lua part must be a Lua identifier (letters, digits and _, not starting with a digit, no keyword)",
			errkind.Usage, pkg.Name, pkg.Dir)
	}
	l.PushGlobalTable()
	l.Field(-1, pkg.Name)
	taken := !l.IsNil(-1)
	l.Pop(2)
	if !taken {
		l.Field(lua.RegistryIndex, "_LOADED")
		l.Field(-1, pkg.Name)
		taken = !l.IsNil(-1)
		l.Pop(2)
	}
	if taken {
		return fmt.Errorf("%w: package %s (%s): the name is already taken by a global or a module of glu or Lua; rename the package directory",
			errkind.Usage, pkg.Name, pkg.Dir)
	}
	return nil
}

// luaKeywords are the reserved words of Lua 5.2.
var luaKeywords = map[string]bool{
	"and": true, "break": true, "do": true, "else": true, "elseif": true,
	"end": true, "false": true, "for": true, "function": true, "goto": true,
	"if": true, "in": true, "local": true, "nil": true, "not": true,
	"or": true, "repeat": true, "return": true, "then": true, "true": true,
	"until": true, "while": true,
}

// isLuaIdentifier reports whether s is a Lua name: ASCII letters,
// digits and underscores, not starting with a digit, and no keyword.
func isLuaIdentifier(s string) bool {
	if s == "" || luaKeywords[s] {
		return false
	}
	for i, r := range s {
		switch {
		case r == '_', r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}
