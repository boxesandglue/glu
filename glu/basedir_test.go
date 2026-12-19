package main_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const redSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><rect width="10" height="10" fill="red"/></svg>`

// writeTree writes files, by path below dir.
func writeTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// Images and stylesheets are looked up in the directory of the document and
// not in the working directory.
func TestRelativePathsReferToTheDocument(t *testing.T) {
	documents := map[string]string{
		"in.html": `<link rel="stylesheet" href="css/s.css"><p><img src="img/a.svg"></p>`,
		"in.md":   "---\ncss: css/s.css\n---\n\n![a](img/a.svg)\n",
	}
	used := map[string]string{"img/a.svg": redSVG, "css/s.css": "p { color: red }"}
	for name, content := range documents {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeTree(t, dir, used)
			writeTree(t, dir, map[string]string{name: content})
			r := newStdoutRun(t, "", "-q", "-o", "-", filepath.Join(dir, name))
			if code := r.run(t); code != 0 {
				t.Errorf("files next to the document: exit %d\n%s", code, r.stderr.String())
			}
		})
		t.Run(name+", image in the working directory", func(t *testing.T) {
			dir := t.TempDir()
			writeTree(t, dir, map[string]string{name: content, "css/s.css": "p { color: red }"})
			r := newStdoutRun(t, "", "-q", "-o", "-", filepath.Join(dir, name))
			writeTree(t, r.cwd, used)
			if code := r.run(t); code != 5 {
				t.Errorf("exit %d, want 5", code)
			}
			if want := filepath.Join(filepath.Base(dir), "img", "a.svg"); !strings.Contains(r.stderr.String(), want) {
				t.Errorf("the message does not name the path: %s", r.stderr.String())
			}
		})
		t.Run(name+" from stdin", func(t *testing.T) {
			format := strings.TrimPrefix(filepath.Ext(name), ".")
			r := newStdoutRun(t, content, "-q", "--input-format", format, "-o", "-", "-")
			writeTree(t, r.cwd, used)
			if code := r.run(t); code != 0 {
				t.Errorf("files in the working directory: exit %d\n%s", code, r.stderr.String())
			}
		})
	}
}
