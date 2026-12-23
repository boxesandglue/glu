package markdown

import (
	"bytes"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadBundleInfo(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"full/" + BundleFile: "name: ransomnote\nversion: 1.0.0\nsummary: Cut out.\n" +
			"authors: [A, B]\nlicense: MIT\nkeywords: [fun]\nglu: 0.0.68\nexample: templates/x\n" +
			"repository: https://example.com/glu-pkg-ransomnote\nfuture: ignored\n",
		"empty/" + BundleFile:   "\n",
		"broken/" + BundleFile:  "name: [\n",
		"badglu/" + BundleFile:  "glu: latest\n",
		"badtype/" + BundleFile: "authors: Someone\n",
	})

	info, found, err := ReadBundleInfo(filepath.Join(root, "full"))
	if err != nil || !found {
		t.Fatalf("full: found=%v err=%v", found, err)
	}
	if info.Name != "ransomnote" || info.Version != "1.0.0" || info.Summary != "Cut out." ||
		strings.Join(info.Authors, ",") != "A,B" || info.License != "MIT" ||
		strings.Join(info.Keywords, ",") != "fun" || info.Glu != "0.0.68" || info.Example != "templates/x" ||
		info.Repository != "https://example.com/glu-pkg-ransomnote" {
		t.Errorf("full: %+v", info)
	}

	if _, found, err := ReadBundleInfo(filepath.Join(root, "missing")); found || err != nil {
		t.Errorf("missing: found=%v err=%v; want not found, no error", found, err)
	}
	if info, found, err := ReadBundleInfo(filepath.Join(root, "empty")); !found || err != nil || info.Name != "" {
		t.Errorf("empty: %+v found=%v err=%v", info, found, err)
	}
	for _, name := range []string{"broken", "badglu", "badtype"} {
		_, found, err := ReadBundleInfo(filepath.Join(root, name))
		if !found || err == nil || !strings.Contains(err.Error(), filepath.Join(root, name, BundleFile)) {
			t.Errorf("%s: found=%v err=%v; want an error naming the file", name, found, err)
		}
	}
}

func TestNeedsNewerGlu(t *testing.T) {
	for _, tc := range []struct {
		need, running string
		want          bool
	}{
		{"0.0.68", "v0.0.68", false},
		{"0.0.68", "v0.0.67", true},
		{"0.0.68", "v0.0.67-12-gabc1234", true},
		{"0.0.68", "v0.0.68-3-gabc1234", false},
		{"0.1.0", "v0.0.99", true},
		{"v1.2.3", "1.10.0", false},
		{"0.0.68", "914a66f9", false}, // mono repo build: version unknown
		{"0.0.68", "", false},
		{"", "v0.0.1", false},
		{"0.0.068", "v0.0.1", false}, // not a version
	} {
		if got := NeedsNewerGlu(BundleInfo{Glu: tc.need}, tc.running); got != tc.want {
			t.Errorf("NeedsNewerGlu(%q, running %q) = %v; want %v", tc.need, tc.running, got, tc.want)
		}
	}
}

// A package from a bundle knows the bundle's directory, one from an
// entry's own packages/ does not.
func TestPackageBundleDir(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"gp/bundles/koma/packages/scrbrief/scrbrief.css": "",
		"gp/packages/own/own.css":                        "",
	})
	gp := filepath.Join(root, "gp")
	pkgs, err := ResolvePackages([]string{"scrbrief", "own"}, root, []string{gp})
	if err != nil {
		t.Fatal(err)
	}
	if pkgs[0].BundleDir != filepath.Join(gp, "bundles", "koma") || pkgs[1].BundleDir != "" {
		t.Errorf("BundleDir = %q, %q", pkgs[0].BundleDir, pkgs[1].BundleDir)
	}
	listed := ListPackages(Root{Dir: filepath.Join(gp, "bundles", "koma"), Bundle: "koma"})
	if len(listed) != 1 || listed[0].BundleDir != filepath.Join(gp, "bundles", "koma") {
		t.Errorf("ListPackages: %+v", listed)
	}
}

// A document using a package from a bundle that needs a newer glu
// gets one warning, however many passes and runs there are.
func TestWarnPackageBundles(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"gp/bundles/new/" + BundleFile:            "glu: 9.0.0\n",
		"gp/bundles/new/packages/fancy/fancy.css": "",
		"gp/bundles/old/" + BundleFile:            "glu: 0.0.1\n",
		"gp/bundles/old/packages/plain/plain.css": "",
	})
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	opts := Options{SearchPath: []string{filepath.Join(root, "gp")}, GluVersion: "v0.0.68"}
	fm := Frontmatter{Use: []string{"fancy", "plain"}}
	warnPackageBundles(fm, root, opts)
	warnPackageBundles(fm, root, opts)

	got := buf.String()
	if n := strings.Count(got, "needs a newer glu"); n != 1 {
		t.Errorf("want one warning, got %d:\n%s", n, got)
	}
	if !strings.Contains(got, "package fancy") || !strings.Contains(got, "needs=9.0.0") || strings.Contains(got, "plain") {
		t.Errorf("warning:\n%s", got)
	}
}
