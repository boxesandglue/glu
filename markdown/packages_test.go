package markdown

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	luafrontend "github.com/boxesandglue/glu/lua/frontend"
	"github.com/speedata/go-lua"

	"github.com/boxesandglue/glu/internal/errkind"
)

func TestResolvePackages(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"doc/packages/offer/offer.css":   "",
		"lib/packages/offer/offer.css":   "",
		"lib/packages/letter/letter.lua": "",
		"lib/packages/fonts/fonts.css":   "",
	})
	doc := filepath.Join(root, "doc")
	lib := filepath.Join(root, "lib")

	pkgs, err := ResolvePackages([]string{"letter", "offer", "letter", "fonts"}, doc, []string{lib})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, pkg := range pkgs {
		got = append(got, pkg.Dir)
	}
	want := []string{filepath.Join(lib, "packages", "letter"), filepath.Join(doc, "packages", "offer"), filepath.Join(lib, "packages", "fonts")}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("ResolvePackages dirs = %q; want %q (order kept, duplicate dropped, document first)", got, want)
	}

	for _, name := range []string{"", ".", "..", "../lib/offer", "a/b", `a\b`} {
		if _, err := ResolvePackages([]string{name}, doc, []string{lib}); !errors.Is(err, errkind.Usage) {
			t.Errorf("ResolvePackages(%q): want a usage error, got %v", name, err)
		}
	}

	_, err = ResolvePackages([]string{"missing"}, doc, []string{lib})
	if !errors.Is(err, errkind.IO) || !strings.Contains(err.Error(), doc) || !strings.Contains(err.Error(), lib) {
		t.Errorf("missing package: want an IO error naming %s and %s, got %v", doc, lib, err)
	}
}

// Package names are case-sensitive on every file system. On a
// case-insensitive one (macOS, Windows) "Offer" would otherwise find
// offer/ as a package of its own, loaded a second time.
func TestResolvePackagesCase(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"lib/packages/offer/offer.css":   "",
		"lib/packages/letter/Letter.lua": "",
	})
	lib := filepath.Join(root, "lib")

	_, err := ResolvePackages([]string{"offer", "Offer"}, root, []string{lib})
	if !errors.Is(err, errkind.IO) || !strings.Contains(err.Error(), "package Offer not found") || !strings.Contains(err.Error(), filepath.Join(lib, "packages", "offer")) {
		t.Errorf("want an IO error for Offer that points to offer/, got %v", err)
	}
	if _, err := ResolvePackages([]string{"letter"}, root, []string{lib}); !errors.Is(err, errkind.IO) {
		t.Errorf("letter/Letter.lua is no package letter, got %v", err)
	}
}

// Bundles are search path entries in miniature: bundles/<name>/ with
// packages/ of their own. The entry's packages/ comes first and hides
// a bundle's package, and two bundles of one entry must not both have
// a package.
func TestResolvePackagesBundles(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"lib/packages/override/override.css":                "",
		"lib/bundles/koma/packages/scrbrief/scrbrief.lua":   "",
		"lib/bundles/koma/packages/override/override.css":   "",
		"lib/bundles/koma/packages/shared/shared.css":       "",
		"lib/bundles/other/packages/shared/shared.css":      "",
		"lib/bundles/other/templates/x/x.md":                "",
		"lib2/bundles/later/packages/scrbrief/scrbrief.css": "",
	})
	lib := filepath.Join(root, "lib")
	path := []string{lib, filepath.Join(root, "lib2")}

	pkgs, err := ResolvePackages([]string{"scrbrief", "override"}, root, path)
	if err != nil {
		t.Fatal(err)
	}
	if pkgs[0].Bundle != "koma" || pkgs[0].Dir != filepath.Join(lib, "bundles", "koma", "packages", "scrbrief") {
		t.Errorf("scrbrief = %+v; want the one of bundle koma", pkgs[0])
	}
	if pkgs[1].Bundle != "" || pkgs[1].Dir != filepath.Join(lib, "packages", "override") {
		t.Errorf("override = %+v; want the one of the entry's packages/", pkgs[1])
	}

	_, err = ResolvePackages([]string{"shared"}, root, path)
	if !errors.Is(err, errkind.IO) || !strings.Contains(err.Error(), "more than one bundle") ||
		!strings.Contains(err.Error(), filepath.Join(lib, "bundles", "koma", "packages", "shared")) ||
		!strings.Contains(err.Error(), filepath.Join(lib, "bundles", "other", "packages", "shared")) {
		t.Errorf("want an IO error naming both bundles, got %v", err)
	}

	_, err = ResolvePackages([]string{"missing"}, root, path)
	if err == nil || !strings.Contains(err.Error(), filepath.Join(lib, "bundles", "koma", "packages")) {
		t.Errorf("not-found error does not list the bundles: %v", err)
	}
}

// require() in a package finds the package's own modules first and
// runs them in the package's environment (glu#15): modules of the same
// name in two packages stay apart, a module may share its name with a
// package, a.b maps to a/b.lua, and the document does not see the
// modules.
func TestPackageModules(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"lib/packages/a/a.lua": `local util = require("util")
local b = require("b")
local header = require("parts.header")
assert(util == require("util"), "module loaded twice")
return { who = util.name, b = b.name, header = header.text, set = module_global }
`,
		"lib/packages/a/util.lua":         `module_global = "set by a/util.lua" return { name = "a" }`,
		"lib/packages/a/b.lua":            `return { name = "module b of package a" }`,
		"lib/packages/a/parts/header.lua": `local name, file = ... return { text = name .. " " .. file:match("parts.header.lua$") }`,
		"lib/packages/b/b.lua":            `return { name = "package b", who = require("util").name }`,
		"lib/packages/b/util.lua":         `return { name = "b" }`,
		"lib/packages/c/c.lua":            `require("nothere")`,
		"doc/doc.md":                      "---\nuse: b, a\n---\n\nx\n",
		"doc/doc.lua": `assert(a.who == "a" and b.who == "b", "util: " .. tostring(a.who) .. ", " .. tostring(b.who))
assert(a.b == "module b of package a", "module b: " .. tostring(a.b))
assert(require("b").name == "package b")
assert(a.header == "parts.header parts/header.lua", "header: " .. tostring(a.header))
assert(a.set == "set by a/util.lua" and module_global == nil, "module global")
assert(not pcall(require, "util"), "the document reaches a package module")
`,
	})
	if _, err := renderDoc(t, root, "doc.md", Options{}); err != nil {
		t.Fatal(err)
	}

	writeFiles(t, root, map[string]string{"doc/doc.md": "---\nuse: c\n---\n\nx\n", "doc/doc.lua": ""})
	_, err := renderDoc(t, root, "doc.md", Options{})
	if err == nil || !strings.Contains(err.Error(), "module 'nothere' not found") || !strings.Contains(err.Error(), "no module nothere in package c") {
		t.Errorf("want a not-found error naming the package, got %v", err)
	}
}

// renderDoc renders root/doc/<name> with the given options (lib is the
// search path) and returns the PDF.
func renderDoc(t *testing.T, root, name string, opts Options) ([]byte, error) {
	t.Helper()
	return renderDocSetup(t, root, name, opts, func(l *lua.State) {
		lua.OpenLibraries(l)
		luafrontend.Open(l)
	})
}

// renderDocSetup is renderDoc with setup as Options.SetupLua.
func renderDocSetup(t *testing.T, root, name string, opts Options, setup func(*lua.State)) ([]byte, error) {
	t.Helper()
	opts.OutputPath = filepath.Join(root, "doc.pdf")
	opts.MaxPasses = 3
	opts.SearchPath = []string{filepath.Join(root, "lib")}
	opts.SetupLua = setup
	input := filepath.Join(root, "doc", name)
	var err error
	if filepath.Ext(name) == ".md" {
		err = ProcessFile(input, opts)
	} else {
		err = ProcessHTMLFile(input, opts)
	}
	if err != nil {
		return nil, err
	}
	return os.ReadFile(opts.OutputPath)
}

// The package stylesheet comes before everything of the document:
// papersize and css: override it. The page size shows up uncompressed
// in /MediaBox.
func TestPackageCSSOrder(t *testing.T) {
	pkgCSS := map[string]string{
		"lib/packages/offer/offer.css": "@import \"size.css\";\n",
		"lib/packages/offer/size.css":  "@page { size: 100pt 200pt; margin: 10pt; }\n",
		"doc/own.css":                  "@page { size: 150pt 250pt; margin: 10pt; }\n",
	}
	for _, tc := range []struct{ name, doc, want string }{
		{"package alone", "---\nuse: offer\n---\n\nx\n", "/MediaBox [0 0 100 200]"},
		{"papersize wins", "---\nuse: offer\npapersize: 300pt 400pt\n---\n\nx\n", "/MediaBox [0 0 300 400]"},
		{"css: wins", "---\nuse: [offer]\ncss: own.css\n---\n\nx\n", "/MediaBox [0 0 150 250]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeFiles(t, root, pkgCSS)
			writeFiles(t, root, map[string]string{"doc/doc.md": tc.doc})
			pdf, err := renderDoc(t, root, "doc.md", Options{})
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(pdf, []byte(tc.want)) {
				t.Errorf("want %s", tc.want)
			}
		})
	}
}

// In HTML mode the --use flag (Options.Use) is the source of packages.
func TestPackageFromUseOption(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"lib/packages/offer/offer.css": "@page { size: 100pt 200pt; margin: 10pt; }\n",
		"doc/doc.html":                 "<!DOCTYPE html><html><body><p>x</p></body></html>",
	})
	pdf, err := renderDoc(t, root, "doc.html", Options{Use: "offer"})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(pdf, []byte("/MediaBox [0 0 100 200]")) {
		t.Errorf("the page does not have the size from the package")
	}
}

// The package Lua runs before the companion file, gets (name, dir) as
// ..., can require its own modules, and its result is both the global
// of the package's name and what require(name) returns. A package
// without a result is loaded as true. The checks run in the companion
// file: a failing assert fails the render.
func TestPackageLua(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "lib", "packages", "offer")
	writeFiles(t, root, map[string]string{
		"lib/packages/offer/offer.lua": `local name, dir = ...
local helper = require("helper")
return { name = name, dir = dir, greet = helper.greet, customer = _frontmatter.offer.customer }
`,
		"lib/packages/offer/helper.lua": `return { greet = function(n) return "Offer for " .. n end }`,
		"lib/packages/plain/plain.lua":  `local x = 1`,
		"doc/doc.md":                    "---\nuse: offer, plain\noffer:\n  customer: ACME\n---\n\n{= offer.greet(\"Inline\") =}\n",
		"doc/doc.lua": `assert(offer, "package global missing in the companion file")
assert(offer == require("offer"), "global and require differ")
assert(offer.name == "offer", "name: " .. tostring(offer.name))
assert(offer.dir == ` + luaQuote(dir) + `, "dir: " .. tostring(offer.dir))
assert(offer.greet(offer.customer) == "Offer for ACME", "options from _frontmatter")
assert(plain == true and require("plain") == true, "package without result")
`,
	})
	if _, err := renderDoc(t, root, "doc.md", Options{}); err != nil {
		t.Fatal(err)
	}
}

// Package code runs with an _ENV of its own (glu#14): assignments
// without local stay in the package, two packages can use the same
// global name without overwriting each other, and package functions
// still read the globals live, including ones the document sets later.
func TestPackageLuaIsolated(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"lib/packages/a/a.lua": `local M = {}
function M.hello() return "a" end
hello = M.hello
function helper() return "a helper" end
M.helper = function() return helper() end
M.late = function() return doc_value end
return M
`,
		"lib/packages/b/b.lua": `local M = {}
hello = M.hello -- left over, nil
return M
`,
		"doc/doc.md": "---\nuse: a, b\n---\n\n{= a.hello() =}\n",
		"doc/doc.lua": `assert(hello == nil, "hello leaked into the globals")
assert(helper == nil, "helper leaked into the globals")
assert(a.helper() == "a helper", "package global inside the package")
doc_value = "set by the document"
assert(a.late() == "set by the document", "late global not visible to the package")
assert(type(string.format) == "function" and type(b) == "table")
`,
	})
	if _, err := renderDoc(t, root, "doc.md", Options{}); err != nil {
		t.Fatal(err)
	}
}

// The name of a package with a Lua part becomes a global, so it must
// be a Lua identifier and must not replace a global or a preloaded
// module. A stylesheet-only package has no such restriction.
func TestPackageLuaName(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{"my-pkg", "must be a Lua identifier"},
		{"end", "must be a Lua identifier"},
		{"string", "already taken"},
		{"preloaded", "already taken"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeFiles(t, root, map[string]string{
				"lib/packages/" + tc.name + "/" + tc.name + ".lua": `return {}`,
				"doc/doc.md": "---\nuse: " + tc.name + "\n---\n\nx\n",
			})
			_, err := renderDocSetup(t, root, "doc.md", Options{}, func(l *lua.State) {
				lua.OpenLibraries(l)
				luafrontend.Open(l)
				l.Field(lua.RegistryIndex, "_LOADED")
				l.NewTable()
				l.SetField(-2, "preloaded")
				l.Pop(1)
			})
			if !errors.Is(err, errkind.Usage) || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "package "+tc.name) {
				t.Errorf("want a usage error %q naming the package, got %v", tc.want, err)
			}
		})
	}

	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"lib/packages/my-styles/my-styles.css": "@page { size: 100pt 200pt; margin: 10pt; }\n",
		"doc/doc.md":                           "---\nuse: my-styles\n---\n\nx\n",
	})
	if _, err := renderDoc(t, root, "doc.md", Options{}); err != nil {
		t.Errorf("stylesheet-only package with a dash: %v", err)
	}
}

// luaQuote returns s as a Lua long string literal.
func luaQuote(s string) string {
	return "[==[" + s + "]==]"
}

func TestPackageLuaError(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"lib/packages/offer/offer.lua": `error("broken package")`,
		"doc/doc.md":                   "---\nuse: offer\n---\n\nx\n",
	})
	_, err := renderDoc(t, root, "doc.md", Options{})
	if !errors.Is(err, errkind.Lua) || !strings.Contains(err.Error(), "package offer") || !strings.Contains(err.Error(), "broken package") {
		t.Errorf("want a Lua error naming the package, got %v", err)
	}
}

func TestPackageNotFound(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"doc/doc.md": "---\nuse: offer\n---\n\nx\n"})
	_, err := renderDoc(t, root, "doc.md", Options{})
	if !errors.Is(err, errkind.IO) || !strings.Contains(err.Error(), "package offer not found") {
		t.Errorf("want an IO error for the missing package, got %v", err)
	}
}
