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
			hint := ""
			if other := entryFold(searched, name); other != "" {
				hint = fmt.Sprintf("; package names are case-sensitive, there is %s", other)
			}
			return nil, fmt.Errorf("%w: use: package %s not found (searched %s for %s/%s.css or %s/%s.lua%s)",
				errkind.IO, name, strings.Join(searched, ", "), name, name, name, name, hint)
		}
	}
	return pkgs, nil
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
// The package directory goes in front of package.path for the
// package's own modules, unless package.path is empty (--safe clears
// it and require() then only returns preloaded modules).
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
		prependPackageDir(l, pkg.Dir)
		if err := lua.LoadFile(l, pkg.Lua, "t"); err != nil {
			return fmt.Errorf("%w: package %s: %s", errkind.Lua, pkg.Name, err.Error())
		}
		pushPackageEnv(l)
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

// pushPackageEnv pushes a new, empty environment for a package chunk
// whose metatable reads missing names from the global table.
func pushPackageEnv(l *lua.State) {
	l.NewTable()
	l.NewTable()
	l.PushGlobalTable()
	l.SetField(-2, "__index")
	l.SetMetaTable(-2)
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
