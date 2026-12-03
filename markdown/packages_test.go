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
		"doc/offer/offer.css":   "",
		"lib/offer/offer.css":   "",
		"lib/letter/letter.lua": "",
		"lib/fonts/fonts.css":   "",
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
	want := []string{filepath.Join(lib, "letter"), filepath.Join(doc, "offer"), filepath.Join(lib, "fonts")}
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

// renderDoc renders root/doc/<name> with the given options (lib is the
// search path) and returns the PDF.
func renderDoc(t *testing.T, root, name string, opts Options) ([]byte, error) {
	t.Helper()
	opts.OutputPath = filepath.Join(root, "doc.pdf")
	opts.MaxPasses = 3
	opts.SearchPath = []string{filepath.Join(root, "lib")}
	opts.SetupLua = func(l *lua.State) {
		lua.OpenLibraries(l)
		luafrontend.Open(l)
	}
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
		"lib/offer/offer.css": "@import \"size.css\";\n",
		"lib/offer/size.css":  "@page { size: 100pt 200pt; margin: 10pt; }\n",
		"doc/own.css":         "@page { size: 150pt 250pt; margin: 10pt; }\n",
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
		"lib/offer/offer.css": "@page { size: 100pt 200pt; margin: 10pt; }\n",
		"doc/doc.html":        "<!DOCTYPE html><html><body><p>x</p></body></html>",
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
// ..., can require its own modules, and its result is what require(name)
// returns. A package without a result is loaded as true. The checks run
// in the companion file: a failing assert fails the render.
func TestPackageLua(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "lib", "offer")
	writeFiles(t, root, map[string]string{
		"lib/offer/offer.lua": `local name, dir = ...
local helper = require("helper")
offer_loaded_before_companion = true
return { name = name, dir = dir, greet = helper.greet, customer = _frontmatter.offer.customer }
`,
		"lib/offer/helper.lua": `return { greet = function(n) return "Offer for " .. n end }`,
		"lib/plain/plain.lua":  `plain_ran = true`,
		"doc/doc.md":           "---\nuse: offer, plain\noffer:\n  customer: ACME\n---\n\nx\n",
		"doc/doc.lua": `assert(offer_loaded_before_companion, "package after companion")
local offer = require("offer")
assert(offer.name == "offer", "name: " .. tostring(offer.name))
assert(offer.dir == ` + luaQuote(dir) + `, "dir: " .. tostring(offer.dir))
assert(offer.greet(offer.customer) == "Offer for ACME", "options from _frontmatter")
assert(plain_ran and require("plain") == true, "package without result")
`,
	})
	if _, err := renderDoc(t, root, "doc.md", Options{}); err != nil {
		t.Fatal(err)
	}
}

// luaQuote returns s as a Lua long string literal.
func luaQuote(s string) string {
	return "[==[" + s + "]==]"
}

func TestPackageLuaError(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"lib/offer/offer.lua": `error("broken package")`,
		"doc/doc.md":          "---\nuse: offer\n---\n\nx\n",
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
