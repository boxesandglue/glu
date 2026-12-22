package markdown

import (
	"os"
	"strings"
)

// PackageDoc returns the documentation of pkg, taken from the doc
// comment at the top of <name>.lua, else from the one at the top of
// <name>.css. summary is the comment's first line, body the rest,
// without the blank lines around it. Both are "" when the package has
// no doc comment.
//
// In Lua the doc comment is the run of lines starting with "---" at
// the top of the file, as for LDoc and the Lua language server; it
// ends at the first line that does not start with "---". In CSS it is
// a comment starting with "/**" at the top of the file. Blank lines
// before it are allowed, other comments or code are not.
func PackageDoc(pkg Package) (summary, body string) {
	if pkg.Lua != "" {
		if data, err := os.ReadFile(pkg.Lua); err == nil {
			if doc := luaDocComment(string(data)); doc != "" {
				return SplitDoc(doc)
			}
		}
	}
	if pkg.CSS != "" {
		if data, err := os.ReadFile(pkg.CSS); err == nil {
			if doc := cssDocComment(string(data)); doc != "" {
				return SplitDoc(doc)
			}
		}
	}
	return "", ""
}

// docLines splits src into lines without a byte order mark and
// carriage returns.
func docLines(src string) []string {
	src = strings.TrimPrefix(src, "\uFEFF")
	src = strings.ReplaceAll(src, "\r\n", "\n")
	return strings.Split(src, "\n")
}

// luaDocComment returns the text of the "---" lines at the top of src
// (after an optional #! line and blank lines), without the dashes and
// the one space after them.
func luaDocComment(src string) string {
	lines := docLines(src)
	i := 0
	if len(lines) > 0 && strings.HasPrefix(lines[0], "#!") {
		i++
	}
	for i < len(lines) && strings.TrimSpace(lines[i]) == "" {
		i++
	}
	var doc []string
	for ; i < len(lines); i++ {
		line := strings.TrimLeft(lines[i], " \t")
		text, ok := strings.CutPrefix(line, "---")
		if !ok {
			break
		}
		doc = append(doc, strings.TrimPrefix(text, " "))
	}
	return strings.Join(doc, "\n")
}

// cssDocComment returns the text of the /** comment at the top of src
// (after blank lines). The lines lose a leading " * " (JSDoc style)
// when every non-blank line after the first has one, else the
// indentation they share.
func cssDocComment(src string) string {
	s := strings.TrimLeft(strings.TrimPrefix(src, "\uFEFF"), " \t\r\n")
	rest, ok := strings.CutPrefix(s, "/**")
	if !ok || strings.HasPrefix(rest, "/") { // "/**/" is an empty comment
		return ""
	}
	end := strings.Index(rest, "*/")
	if end < 0 {
		return ""
	}
	lines := docLines(rest[:end])
	first, more := strings.TrimSpace(lines[0]), lines[1:]
	starred := true
	for _, l := range more {
		if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "*") {
			starred = false
			break
		}
	}
	if starred {
		for i, l := range more {
			t := strings.TrimPrefix(strings.TrimLeft(l, " \t"), "*")
			more[i] = strings.TrimPrefix(t, " ")
		}
	} else {
		more = Dedent(more)
	}
	return strings.Join(append([]string{first}, more...), "\n")
}

// Dedent removes the leading whitespace that all non-blank lines
// share.
func Dedent(lines []string) []string {
	prefix := ""
	set := false
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		indent := l[:len(l)-len(strings.TrimLeft(l, " \t"))]
		if !set {
			prefix, set = indent, true
			continue
		}
		for !strings.HasPrefix(indent, prefix) {
			prefix = prefix[:len(prefix)-1]
		}
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = strings.TrimPrefix(l, prefix)
	}
	return out
}

// SplitDoc splits a doc comment into its first non-blank line and the
// rest, both without surrounding blank lines and trailing spaces.
func SplitDoc(doc string) (summary, body string) {
	lines := strings.Split(doc, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t")
	}
	for len(lines) > 0 && lines[0] == "" {
		lines = lines[1:]
	}
	if len(lines) == 0 {
		return "", ""
	}
	summary, lines = strings.TrimSpace(lines[0]), lines[1:]
	for len(lines) > 0 && lines[0] == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return summary, strings.Join(lines, "\n")
}
