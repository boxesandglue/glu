package main

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boxesandglue/glu/internal/errkind"
	"github.com/boxesandglue/glu/markdown"
)

// listFixture builds a document directory and two search path entries:
// texlogo next to the document hides the one in gp1; x is in two
// bundles of gp1 (use: fails) and hides the one in gp2; gp1's report
// template hides the built-in one.
func listFixture(t *testing.T) (doc, gp1, gp2 string) {
	doc, gp1, gp2 = t.TempDir(), t.TempDir(), t.TempDir()
	writeFiles(t, doc, map[string]string{
		"packages/texlogo/texlogo.lua": "--- TeX logos, local copy.\n\nreturn {}\n",
	})
	writeFiles(t, gp1, map[string]string{
		"packages/texlogo/texlogo.lua":   "--- TeX logos.\n---\n--- Long text.\nreturn {}\n",
		"packages/texlogo/texlogo.css":   "/** CSS part. */\n",
		"packages/texlogo/example.md":    "x",
		"bundles/a/packages/x/x.css":     "",
		"bundles/b/packages/x/x.css":     "",
		"templates/report/index.md.tmpl": "{{/* My report */ -}}\n---\ntitle: x\n---\n",
		"templates/texlogo/texlogo.md":   "# Using the logos\n",
		"bundles/a/templates/memo/m.md":  "# Memo\n",
	})
	writeFiles(t, gp2, map[string]string{
		"packages/x/x.lua": "--- The x in gp2.\n",
	})
	return doc, gp1, gp2
}

func TestListPackagesHidden(t *testing.T) {
	doc, gp1, gp2 := listFixture(t)
	var got []string
	for _, it := range listPackages(doc, []string{gp1, gp2}) {
		got = append(got, fmt.Sprintf("%s|%s|%s|%s|%v", it.name, it.dir, it.summary, it.hiddenBy, it.ambiguous))
	}
	want := []string{
		"texlogo|" + filepath.Join(doc, "packages", "texlogo") + "|TeX logos, local copy.||false",
		"texlogo|" + filepath.Join(gp1, "packages", "texlogo") + "|TeX logos.|" + filepath.Join(doc, "packages", "texlogo") + "|false",
		"x|" + filepath.Join(gp1, "bundles", "a", "packages", "x") + "|||true",
		"x|" + filepath.Join(gp1, "bundles", "b", "packages", "x") + "|||true",
		"x|" + filepath.Join(gp2, "packages", "x") + "|The x in gp2.|" + filepath.Join(gp1, "bundles", "a", "packages", "x") + "|false",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("listPackages:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestListTemplatesBuiltinHidden(t *testing.T) {
	_, gp1, _ := listFixture(t)
	var report []listItem
	for _, it := range listTemplates([]string{gp1}) {
		if it.name == "report" {
			report = append(report, it)
		}
	}
	if len(report) != 2 || report[0].summary != "My report" || report[1].place() != "built-in" ||
		report[1].hiddenBy != filepath.Join(gp1, "templates", "report") {
		t.Errorf("report templates: %+v", report)
	}
}

func TestRunList(t *testing.T) {
	doc, gp1, gp2 := listFixture(t)
	var out bytes.Buffer
	if err := runList(&out, nil, doc, []string{gp1, gp2}); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{
		"Templates, start a document with: glu init NAME\n",
		"  memo         Memo (" + filepath.Join(gp1, "bundles", "a", "templates", "memo") + ")\n",
		"  report       hidden by " + filepath.Join(gp1, "templates", "report") + " (built-in)\n",
		"Packages, load them into a document with: use: NAME\n",
		"  texlogo      TeX logos, local copy. (" + filepath.Join(doc, "packages", "texlogo") + ")\n",
		"  x            in more than one bundle, use: x fails (",
		"Details: glu help NAME\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("glu list lacks %q:\n%s", want, got)
		}
	}

	out.Reset()
	if err := runList(&out, []string{"packages"}, doc, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "Templates") || !strings.Contains(out.String(), "texlogo") {
		t.Errorf("glu list packages:\n%s", out.String())
	}
	out.Reset()
	if err := runList(&out, []string{"templates"}, doc, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "Packages") || !strings.Contains(out.String(), "  bare") {
		t.Errorf("glu list templates:\n%s", out.String())
	}

	for _, args := range [][]string{{"package"}, {"packages", "templates"}} {
		if err := runList(&out, args, doc, nil); !errors.Is(err, errkind.Usage) {
			t.Errorf("glu list %v: err = %v, want a usage error", args, err)
		}
	}
}

func TestRunHelp(t *testing.T) {
	doc, gp1, gp2 := listFixture(t)
	sp := []string{gp1, gp2}
	var out bytes.Buffer
	if err := runHelp(&out, "texlogo", doc, sp); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{
		"Template texlogo (glu init texlogo)\n",
		"Using the logos\n",
		"\nPackage texlogo (use: texlogo)\n",
		"  Directory: " + filepath.Join(doc, "packages", "texlogo") + "\n",
		"  Hidden:    " + filepath.Join(gp1, "packages", "texlogo") + "\n",
		"TeX logos, local copy.\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("glu help texlogo lacks %q:\n%s", want, got)
		}
	}

	// Without the local copy: the summary, the long text and the files.
	out.Reset()
	if err := runHelp(&out, "texlogo", t.TempDir(), sp); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"  Files:     example.md, texlogo.css, texlogo.lua\n", "\nTeX logos.\n\nLong text.\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("glu help texlogo lacks %q:\n%s", want, out.String())
		}
	}

	out.Reset()
	if err := runHelp(&out, "x", doc, sp); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "  Conflict:  also in "+filepath.Join(gp1, "bundles", "b", "packages", "x")+", use: x fails\n") ||
		!strings.Contains(out.String(), "No documentation. Start x.lua with --- lines, or x.css with a /** comment.") {
		t.Errorf("glu help x:\n%s", out.String())
	}

	if err := runHelp(&out, "nothing", doc, sp); !errors.Is(err, errkind.Usage) {
		t.Errorf("unknown name: err = %v", err)
	}
	if err := runHelp(&out, "TeXlogo", doc, sp); !errors.Is(err, errkind.Usage) || !strings.Contains(err.Error(), "there is the template texlogo") {
		t.Errorf("other spelling: err = %v", err)
	}
	if err := runHelp(&out, "../x", doc, sp); !errors.Is(err, errkind.Usage) {
		t.Errorf("path as name: err = %v", err)
	}
}

// A use: of a template name gets a hint to glu init; the error stays
// an IO error.
func TestWithKindHint(t *testing.T) {
	_, gp1, _ := listFixture(t)
	_, err := markdown.ResolvePackages([]string{"memo"}, t.TempDir(), []string{gp1})
	err = withKindHint(err, []string{gp1})
	if !errors.Is(err, errkind.IO) || !strings.Contains(err.Error(), "start a document from it with 'glu init memo'") {
		t.Errorf("err = %v", err)
	}
	_, err = markdown.ResolvePackages([]string{"nothing"}, t.TempDir(), []string{gp1})
	if got := withKindHint(err, []string{gp1}); got != err {
		t.Errorf("hint without a template: %v", got)
	}
}

// glu help shows what a bundle's glu-bundle.yaml says, and warns when
// the bundle needs a newer glu or its file is broken.
func TestRunHelpBundleInfo(t *testing.T) {
	gp := t.TempDir()
	writeFiles(t, gp, map[string]string{
		"bundles/cut/" + markdown.BundleFile:           "version: 1.2.0\nlicense: MIT\nglu: 0.0.70\nrepository: https://example.com/cut\n",
		"bundles/cut/packages/ransom/ransom.css":       "/** Cutouts. */\n",
		"bundles/cut/templates/ransom-letter/note.md":  "# Note\n",
		"bundles/broken/" + markdown.BundleFile:        "glu: soon\n",
		"bundles/broken/packages/brk/brk.css":          "",
		"bundles/plain/packages/plainpkg/plainpkg.css": "",
	})
	old := Version
	Version = "v0.0.68"
	t.Cleanup(func() { Version = old })

	var out bytes.Buffer
	if err := runHelp(&out, "ransom", t.TempDir(), []string{gp}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"  Bundle:    cut, version 1.2.0, license MIT, glu 0.0.70 or newer\n",
		"  Source:    https://example.com/cut\n",
		"  Warning:   needs glu 0.0.70, this is glu v0.0.68\n",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("help ransom lacks %q:\n%s", want, out.String())
		}
	}

	out.Reset()
	if err := runHelp(&out, "ransom-letter", t.TempDir(), []string{gp}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "  Bundle:    cut, version 1.2.0") {
		t.Errorf("help ransom-letter lacks the bundle line:\n%s", out.String())
	}

	out.Reset()
	if err := runHelp(&out, "brk", t.TempDir(), []string{gp}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "  Bundle:    broken\n") || !strings.Contains(out.String(), `glu: "soon" is not a version`) {
		t.Errorf("help brk:\n%s", out.String())
	}

	out.Reset()
	if err := runHelp(&out, "plainpkg", t.TempDir(), []string{gp}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "  Bundle:    plain\n") || strings.Contains(out.String(), "Warning") ||
		strings.Contains(out.String(), "Source:") {
		t.Errorf("help plainpkg:\n%s", out.String())
	}
}
