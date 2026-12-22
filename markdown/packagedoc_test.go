package markdown

import (
	"path/filepath"
	"testing"
)

func TestLuaDocComment(t *testing.T) {
	for _, c := range []struct{ src, summary, body string }{
		{"--- Coffee rings.\n---\n--- Long text\n---   indented\nlocal M = {}\n", "Coffee rings.", "Long text\n  indented"},
		{"#!/usr/bin/env glu\n\n\n--- After a shebang.\nreturn {}", "After a shebang.", ""},
		{"\uFEFF--- With a BOM.\r\n---\r\n--- Body.\r\n", "With a BOM.", "Body."},
		{"---\n--- Summary after an empty line.\n---\n---\n--- Body.\n---\n", "Summary after an empty line.", "Body."},
		{"-- A plain comment.\n--- Not at the top.\n", "", ""},
		{"local x = 1\n--- Too late.\n", "", ""},
	} {
		s, b := SplitDoc(luaDocComment(c.src))
		if s != c.summary || b != c.body {
			t.Errorf("Lua %q: got %q / %q, want %q / %q", c.src, s, b, c.summary, c.body)
		}
	}
}

func TestCSSDocComment(t *testing.T) {
	for _, c := range []struct{ src, summary, body string }{
		{"/** Cut-out letters.\n *\n * Long text\n *   indented\n */\n.a {}", "Cut-out letters.", "Long text\n  indented"},
		{"\n/** Cut-out letters.\n\n    Long text\n      indented\n*/", "Cut-out letters.", "Long text\n  indented"},
		{"/**\n   Summary on the next line.\n\n   Body.\n*/", "Summary on the next line.", "Body."},
		{"/** One line. */", "One line.", ""},
		{"/**/ .a {}", "", ""},
		{"/* A plain comment. */", "", ""},
		{".a {} /** Too late. */", "", ""},
		{"/** Never closed.", "", ""},
	} {
		s, b := SplitDoc(cssDocComment(c.src))
		if s != c.summary || b != c.body {
			t.Errorf("CSS %q: got %q / %q, want %q / %q", c.src, s, b, c.summary, c.body)
		}
	}
}

// The Lua doc comment wins; without one the CSS one counts.
func TestPackageDoc(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"packages/both/both.lua": "--- From Lua.\n",
		"packages/both/both.css": "/** From CSS. */",
		"packages/css/css.lua":   "-- no doc comment\n",
		"packages/css/css.css":   "/** From CSS.\n\n    More. */",
		"packages/none/none.lua": "return {}\n",
	})
	for name, want := range map[string][2]string{
		"both": {"From Lua.", ""},
		"css":  {"From CSS.", "More."},
		"none": {"", ""},
	} {
		pkg, ok := packageIn(filepath.Join(root, PackagesDir), name)
		if !ok {
			t.Fatalf("package %s not found", name)
		}
		if s, b := PackageDoc(pkg); s != want[0] || b != want[1] {
			t.Errorf("PackageDoc(%s) = %q / %q, want %q / %q", name, s, b, want[0], want[1])
		}
	}
}
