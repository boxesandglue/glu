package markdown

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

// BundleFile is the file in the top directory of a bundle that
// describes it: name, version, license, the glu version it needs.
const BundleFile = "glu-bundle.yaml"

// BundleInfo is the content of a bundle's glu-bundle.yaml. Every field
// is optional; keys glu does not know are ignored, so a bundle written
// for a newer glu still loads.
type BundleInfo struct {
	// Name is the name of the bundle. The directory of a bundle can
	// have any name (a git clone keeps the name of the repository).
	Name string `yaml:"name"`
	// Version is the bundle's own version, such as 1.2.0.
	Version string `yaml:"version"`
	// Summary is one line on what the bundle is for.
	Summary string   `yaml:"summary"`
	Authors []string `yaml:"authors"`
	// License is an SPDX identifier, such as MIT.
	License  string   `yaml:"license"`
	Keywords []string `yaml:"keywords"`
	// Glu is the oldest glu release the bundle works with, such as
	// 0.0.68.
	Glu string `yaml:"glu"`
	// Example is the template or directory a preview of the bundle is
	// made from.
	Example string `yaml:"example"`
	// Repository is where the bundle lives, such as
	// https://github.com/boxesandglue/glu-pkg-ransomnote: its source,
	// releases and issues. It is information for people; a fork that
	// keeps the original's value still loads.
	Repository string `yaml:"repository"`
}

// ReadBundleInfo reads glu-bundle.yaml from the bundle directory dir.
// found is false when there is no such file. A file that is not valid
// YAML, has a value of the wrong type or a glu: value that is not a
// version is an error.
func ReadBundleInfo(dir string) (info BundleInfo, found bool, err error) {
	path := filepath.Join(dir, BundleFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return BundleInfo{}, false, nil
	}
	if err != nil {
		return BundleInfo{}, true, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return BundleInfo{}, true, nil
	}
	if err := yaml.Unmarshal(data, &info); err != nil {
		return BundleInfo{}, true, fmt.Errorf("%s: %s", path, strings.TrimPrefix(err.Error(), "yaml: "))
	}
	if info.Glu != "" {
		if _, ok := parseVersion(info.Glu); !ok {
			return BundleInfo{}, true, fmt.Errorf("%s: glu: %q is not a version such as 0.0.68", path, info.Glu)
		}
	}
	return info, true, nil
}

// NeedsNewerGlu reports whether the bundle needs a newer glu than the
// one running, whose version is running ("v0.0.68", or "v0.0.68-5-g1a2b3c"
// for a build after that tag). It is false when either version is not
// known: a build from the mono repository has a commit hash as its
// version, a plain go build none.
func NeedsNewerGlu(info BundleInfo, running string) bool {
	need, ok := parseVersion(info.Glu)
	if !ok {
		return false
	}
	have, ok := parseVersion(running)
	if !ok {
		return false
	}
	return compareVersions(have, need) < 0
}

// parseVersion reads a version of the form 1.2.3, with an optional v in
// front and anything after a "-" (git describe adds -<n>-g<hash>)
// ignored: a build after a tag counts as that release.
func parseVersion(s string) ([3]int, bool) {
	var v [3]int
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	s, _, _ = strings.Cut(s, "-")
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || p != strconv.Itoa(n) {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

func compareVersions(a, b [3]int) int {
	for i := range a {
		if a[i] != b[i] {
			if a[i] < b[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

// warnedBundles holds the bundle directories WarnBundle has warned
// about, so that the passes of a run and the rebuilds of glu --watch
// warn once.
var warnedBundles sync.Map

// WarnBundle logs a warning, once per bundle directory and process,
// when the glu-bundle.yaml of the bundle in dir cannot be read or the
// bundle needs a newer glu than running. what is the package or
// template that comes from the bundle, for the message.
func WarnBundle(dir, what, running string) {
	if dir == "" {
		return
	}
	if _, done := warnedBundles.LoadOrStore(dir, true); done {
		return
	}
	info, found, err := ReadBundleInfo(dir)
	switch {
	case err != nil:
		slog.Warn("Cannot read the bundle description", "bundle", dir, "error", err.Error())
	case found && NeedsNewerGlu(info, running):
		slog.Warn("The bundle needs a newer glu", "bundle", dir, "from", what, "needs", info.Glu, "running", running)
	}
}

// warnPackageBundles calls WarnBundle for the bundles of the packages
// a document uses. A package that is not found is left to the pass,
// which reports it as an error.
func warnPackageBundles(fm Frontmatter, baseDir string, opts Options) {
	pkgs, err := DocumentPackages(fm, baseDir, opts)
	if err != nil {
		return
	}
	for _, pkg := range pkgs {
		WarnBundle(pkg.BundleDir, "package "+pkg.Name, opts.GluVersion)
	}
}
