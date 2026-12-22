package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDoctorSearchPath(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"pkgs/packages/offer/offer.css", "pkgs/packages/offer/offer.lua", "pkgs/templates/letter/letter.md",
		"pkgs/bundles/koma/packages/scrbrief/scrbrief.css", "pkgs/bundles/koma/templates/brief/brief.md", "pkgs/bundles/empty/readme.txt",
		"empty/readme.txt", "file"} {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sep := string(filepath.ListSeparator)
	value := strings.Join([]string{
		filepath.Join(root, "pkgs"),
		filepath.Join(root, "empty"),
		filepath.Join(root, "missing"),
		filepath.Join(root, "file"),
	}, sep)

	var out bytes.Buffer
	d := &doctor{out: &out}
	d.checkSearchPath(value)
	got := out.String()
	for _, want := range []string{
		"[OK]   " + filepath.Join(root, "pkgs") + ", packages: offer (css+lua), templates: letter, bundles: empty, koma",
		"[OK]   " + filepath.Join(root, "pkgs", "bundles", "koma") + ", packages: scrbrief (css), templates: brief",
		"[WARN] " + filepath.Join(root, "pkgs", "bundles", "empty") + " is a bundle without packages or templates",
		"[OK]   " + filepath.Join(root, "empty") + " (no packages, templates or bundles)",
		"[WARN] " + filepath.Join(root, "missing") + " does not exist",
		"[WARN] " + filepath.Join(root, "file") + " is not a directory",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("doctor output lacks %q:\n%s", want, got)
		}
	}
	if d.oks != 3 || d.warns != 3 || d.fails != 0 {
		t.Errorf("counts ok=%d warn=%d fail=%d; want 3/3/0", d.oks, d.warns, d.fails)
	}

	out.Reset()
	d = &doctor{out: &out}
	d.checkSearchPath("")
	if !strings.Contains(out.String(), "not set") {
		t.Errorf("unset search path: %q", out.String())
	}
}
