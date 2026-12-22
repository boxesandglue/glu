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

// writeFiles creates files (path relative to root → content), making
// directories as needed.
func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestParseSearchPath(t *testing.T) {
	sep := string(filepath.ListSeparator)
	abs := t.TempDir()
	got := ParseSearchPath(abs + sep + sep + "rel" + sep)
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{abs, filepath.Join(wd, "rel")}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("ParseSearchPath = %q; want %q", got, want)
	}
	if got := ParseSearchPath(""); got != nil {
		t.Errorf("ParseSearchPath(\"\") = %q; want nil", got)
	}
}

func TestResolveSourceFile(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"doc/local.css":     "",
		"doc/both.css":      "",
		"one/both.css":      "",
		"one/first.css":     "",
		"two/first.css":     "",
		"two/only-two.css":  "",
		"one/dir.css/x.css": "", // a directory named like the file
		"two/dir.css":       "",
	})
	doc := filepath.Join(root, "doc")
	one := filepath.Join(root, "one")
	two := filepath.Join(root, "two")
	sp := []string{one, two}

	tests := []struct {
		name, p, want string
	}{
		{"document directory", "local.css", filepath.Join(doc, "local.css")},
		{"document wins over search path", "both.css", filepath.Join(doc, "both.css")},
		{"first search path entry wins", "first.css", filepath.Join(one, "first.css")},
		{"later search path entry", "only-two.css", filepath.Join(two, "only-two.css")},
		{"directories are skipped", "dir.css", filepath.Join(two, "dir.css")},
		{"absolute passes through", filepath.Join(root, "abs.css"), filepath.Join(root, "abs.css")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ResolveSourceFile(doc, sp, tt.p)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("ResolveSourceFile(%q) = %q; want %q", tt.p, got, tt.want)
			}
		})
	}

	t.Run("not found names every directory", func(t *testing.T) {
		_, err := ResolveSourceFile(doc, sp, "missing.css")
		if !errors.Is(err, errkind.IO) {
			t.Fatalf("expected errkind.IO, got %v", err)
		}
		for _, dir := range []string{doc, one, two} {
			if !strings.Contains(err.Error(), dir) {
				t.Errorf("error %q does not name %s", err, dir)
			}
		}
	})
}

func TestApplyAttachmentsFromSearchPath(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"lib/terms.txt": "terms"})
	fe := newTestFrontend(t)
	err := applyAttachments(fe, filepath.Join(root, "doc"), []string{filepath.Join(root, "lib")},
		[]AttachmentSpec{{File: "terms.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(fe.Doc.Attachments) != 1 || string(fe.Doc.Attachments[0].Data) != "terms" {
		t.Errorf("attachment from the search path missing: %+v", fe.Doc.Attachments)
	}
}

// renderMarkdownWithSearchPath renders root/doc/doc.md with the given
// search path (relative to root) and returns the PDF.
func renderMarkdownWithSearchPath(t *testing.T, root string, searchPath ...string) ([]byte, error) {
	t.Helper()
	var sp []string
	for _, dir := range searchPath {
		sp = append(sp, filepath.Join(root, dir))
	}
	output := filepath.Join(root, "doc.pdf")
	err := ProcessFile(filepath.Join(root, "doc", "doc.md"), Options{
		OutputPath: output,
		MaxPasses:  3,
		SearchPath: sp,
		SetupLua: func(l *lua.State) {
			lua.OpenLibraries(l)
			luafrontend.Open(l)
		},
	})
	if err != nil {
		return nil, err
	}
	return os.ReadFile(output)
}

// The css: entry of the front matter is found in the search path, and
// the stylesheet's own @import resolves next to the stylesheet, not next
// to the document. The page size shows up uncompressed in /MediaBox.
func TestFrontmatterCSSFromSearchPath(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"doc/doc.md":    "---\ncss: style.css\n---\n\nx\n",
		"one/style.css": "@import \"base.css\";\n",
		"one/base.css":  "@page { size: 100pt 200pt; margin: 10pt; }\n",
		"two/style.css": "@page { size: 300pt 400pt; margin: 10pt; }\n",
	})
	pdf, err := renderMarkdownWithSearchPath(t, root, "one", "two")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(pdf, []byte("/MediaBox [0 0 100 200]")) {
		t.Errorf("the page does not have the size from one/base.css")
	}

	// A stylesheet next to the document overrides the search path.
	writeFiles(t, root, map[string]string{"doc/style.css": "@page { size: 150pt 250pt; margin: 10pt; }\n"})
	pdf, err = renderMarkdownWithSearchPath(t, root, "one", "two")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(pdf, []byte("/MediaBox [0 0 150 250]")) {
		t.Errorf("the page does not have the size from doc/style.css")
	}
}

func TestFrontmatterCSSNotFound(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"doc/doc.md": "---\ncss: style.css\n---\n\nx\n"})
	_, err := renderMarkdownWithSearchPath(t, root, "one")
	if !errors.Is(err, errkind.IO) {
		t.Fatalf("expected errkind.IO, got %v", err)
	}
	if !strings.Contains(err.Error(), "style.css not found") || !strings.Contains(err.Error(), filepath.Join(root, "one")) {
		t.Errorf("error does not say where it looked: %v", err)
	}
}

func TestListPackages(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"packages/offer/offer.css":     "",
		"packages/offer/offer.lua":     "",
		"packages/offer/logo.pdf":      "",
		"packages/letter/letter.lua":   "",
		"packages/misc/other.css":      "", // no misc.css or misc.lua: not a package
		"packages/loose.css":           "", // a file, not a package directory
		"packages/broken/broken.css/x": "", // broken.css is a directory
		"stray/stray.css":              "", // outside packages/: not a package
	})
	pkgs := ListPackages(Root{Dir: root})
	if len(pkgs) != 2 {
		t.Fatalf("ListPackages = %+v; want letter and offer", pkgs)
	}
	dir := filepath.Join(root, "packages")
	letter, offer := pkgs[0], pkgs[1]
	if letter.Name != "letter" || letter.CSS != "" || letter.Lua != filepath.Join(dir, "letter", "letter.lua") {
		t.Errorf("letter = %+v", letter)
	}
	if offer.Name != "offer" || offer.Dir != filepath.Join(dir, "offer") ||
		offer.CSS != filepath.Join(dir, "offer", "offer.css") || offer.Lua != filepath.Join(dir, "offer", "offer.lua") {
		t.Errorf("offer = %+v", offer)
	}
	if got := ListPackages(Root{Dir: filepath.Join(root, "missing")}); got != nil {
		t.Errorf("ListPackages of a missing directory = %+v; want nil", got)
	}
	if got := ListPackages(Root{Dir: root, Bundle: "koma"}); len(got) != 2 || got[0].Bundle != "koma" {
		t.Errorf("ListPackages of a bundle does not set Bundle: %+v", got)
	}
}
