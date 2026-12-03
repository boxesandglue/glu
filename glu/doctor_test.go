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
	for _, name := range []string{"pkgs/offer/offer.css", "pkgs/offer/offer.lua", "pkgs/letter/template/letter.md", "empty/readme.txt", "file"} {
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
		"[OK]   " + filepath.Join(root, "pkgs") + ", packages: offer (css+lua), templates: letter",
		"[OK]   " + filepath.Join(root, "empty") + " (no packages or templates)",
		"[WARN] " + filepath.Join(root, "missing") + " does not exist",
		"[WARN] " + filepath.Join(root, "file") + " is not a directory",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("doctor output lacks %q:\n%s", want, got)
		}
	}
	if d.oks != 2 || d.warns != 2 || d.fails != 0 {
		t.Errorf("counts ok=%d warn=%d fail=%d; want 2/2/0", d.oks, d.warns, d.fails)
	}

	out.Reset()
	d = &doctor{out: &out}
	d.checkSearchPath("")
	if !strings.Contains(out.String(), "not set") {
		t.Errorf("unset search path: %q", out.String())
	}
}
