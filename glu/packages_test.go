package main

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/boxesandglue/glu/markdown"
)

// writeTree creates files below root, making directories as needed.
func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		writeModule(t, root, name, content)
	}
}

// Under --safe the package Lua still runs, in the same sandbox as the
// companion file: no io, and require(name) reaches the package through
// package.loaded although the file searchers are gone. The package
// loads its own modules all the same (glu#15).
func TestPackageLuaInSafeMode(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"lib/packages/offer/offer.lua": `assert(io == nil, "io in --safe mode") return { value = require("value").v }`,
		"lib/packages/offer/value.lua": `return { v = "offer" }`,
		"doc/doc.md":                   "---\nuse: offer\n---\n\nx\n",
		"doc/doc.lua":                  `assert(require("offer").value == "offer")`,
	})
	err := markdown.ProcessFile(filepath.Join(root, "doc", "doc.md"), markdown.Options{
		OutputPath: filepath.Join(root, "doc.pdf"),
		MaxPasses:  3,
		SearchPath: []string{filepath.Join(root, "lib")},
		SetupLua:   makeSetupLua(true, nil),
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestWatchPathsIncludePackages(t *testing.T) {
	root := t.TempDir()
	lib := filepath.Join(root, "lib")
	writeTree(t, root, map[string]string{
		"lib/packages/offer/offer.css":   "",
		"lib/packages/offer/offer.lua":   "",
		"lib/packages/letter/letter.css": "",
		"lib/shared.css":                 "",
		"doc/doc.md":                     "---\ncss: shared.css\nuse: offer\n---\n\nx\n",
	})
	input := filepath.Join(root, "doc", "doc.md")
	got := watchPaths(input, "", "letter, missing", []string{lib})
	for _, want := range []string{
		input,
		filepath.Join(lib, "shared.css"),
		filepath.Join(lib, "packages", "offer", "offer.css"),
		filepath.Join(lib, "packages", "offer", "offer.lua"),
		filepath.Join(lib, "packages", "letter", "letter.css"),
	} {
		if !slices.Contains(got, want) {
			t.Errorf("watchPaths lacks %s: %q", want, got)
		}
	}
	// The missing package is left out without taking the others along.
	if len(got) != 5 {
		t.Errorf("watchPaths = %q; want 5 files", got)
	}
}
