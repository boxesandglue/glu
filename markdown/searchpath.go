package markdown

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/boxesandglue/glu/internal/errkind"
)

// SearchPathEnv is the environment variable that holds glu's search
// path: a list of directories in the operating system's path list
// syntax (colon-separated on Unix, semicolon-separated on Windows),
// like TEXINPUTS for TeX.
const SearchPathEnv = "GLUPATH"

// ParseSearchPath splits a search path value into directories. Empty
// entries are dropped and relative entries are made absolute against
// the current working directory, so the result does not depend on a
// later change of directory. Directories that do not exist are kept;
// the caller decides whether to warn about them.
func ParseSearchPath(value string) []string {
	var dirs []string
	for _, entry := range filepath.SplitList(value) {
		if entry == "" {
			continue
		}
		if abs, err := filepath.Abs(entry); err == nil {
			entry = abs
		}
		dirs = append(dirs, entry)
	}
	return dirs
}

// ResolveSourceFile finds a file that a document refers to, such as
// the front-matter css: entry or an attachment. An absolute path is
// returned unchanged. A relative path is looked up first in baseDir
// (the document's directory; "" means the current working directory),
// then in each directory of searchPath in order. The first regular file
// found wins, so a file next to the document overrides one of the same
// name in the search path.
//
// If no candidate exists, the error (wrapping errkind.IO) names every
// directory that was searched.
func ResolveSourceFile(baseDir string, searchPath []string, p string) (string, error) {
	if filepath.IsAbs(p) {
		return p, nil
	}
	dirs := make([]string, 0, len(searchPath)+1)
	dirs = append(dirs, baseDir)
	dirs = append(dirs, searchPath...)
	for i, dir := range dirs {
		candidate := resolveSourcePath(dir, p)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			if i > 0 {
				slog.Debug("Found file in search path", "file", p, "path", candidate)
			}
			return candidate, nil
		}
	}
	searched := make([]string, len(dirs))
	for i, dir := range dirs {
		if dir == "" {
			dir = "."
		}
		searched[i] = dir
	}
	return "", fmt.Errorf("%w: %s not found (searched %s)", errkind.IO, p, strings.Join(searched, ", "))
}
