package markdown

import (
	"fmt"
	"regexp"

	"github.com/speedata/go-lua"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// entitiesKey is the registry key of the table of entities a pass's Lua
// code defined with glu.markdown.entity: name to string or function.
const entitiesKey = "glu.markdown.entities"

// entityName is the name of an entity as CommonMark spells it between & and
// ;, a letter and up to 31 letters or digits.
var entityName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{0,31}$`)

// entityRef matches an entity at the start of a line: &name;.
var entityRef = regexp.MustCompile(`^&([A-Za-z][A-Za-z0-9]{0,31});`)

// openMarkdownModule registers the glu.markdown module for require().
func openMarkdownModule(l *lua.State) {
	lua.Require(l, "glu.markdown", func(l *lua.State) int {
		lua.NewLibrary(l, []lua.RegistryFunction{
			{Name: "entity", Function: luaEntity},
		})
		l.PushString("glu.markdown (1 function)")
		l.SetField(-2, "_description")
		return 1
	}, false)
	l.Pop(1)
}

// luaEntity is glu.markdown.entity(name, value): &name; in the Markdown text
// becomes value, a string of HTML or a function that returns one. A later
// definition of the same name replaces the earlier one.
func luaEntity(l *lua.State) int {
	name := lua.CheckString(l, 1)
	if !entityName.MatchString(name) {
		lua.ArgumentError(l, 1, fmt.Sprintf("%q is no entity name: a letter, then letters or digits", name))
	}
	if !l.IsString(2) && !l.IsFunction(2) {
		lua.ArgumentError(l, 2, "string or function expected")
	}
	l.Field(lua.RegistryIndex, entitiesKey)
	if l.IsNil(-1) {
		l.Pop(1)
		l.NewTable()
		l.PushValue(-1)
		l.SetField(lua.RegistryIndex, entitiesKey)
	}
	l.PushValue(2)
	l.SetField(-2, name)
	l.Pop(1)
	return 0
}

// frontmatterEntities reads the entities key of the frontmatter, a mapping
// of names to strings.
func frontmatterEntities(fm Frontmatter) (map[string]string, error) {
	raw, ok := fm.Extra["entities"]
	if !ok || raw == nil {
		return nil, nil
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("frontmatter entities: a mapping of names to text expected")
	}
	out := make(map[string]string, len(m))
	for name, v := range m {
		if !entityName.MatchString(name) {
			return nil, fmt.Errorf("frontmatter entities: %q is no entity name: a letter, then letters or digits", name)
		}
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("frontmatter entities: the value of %s is no text", name)
		}
		out[name] = s
	}
	return out, nil
}

// entityResolver looks up the entities a document defines, in its
// frontmatter and with glu.markdown.entity. The frontmatter wins: it belongs
// to the document, Lua may come from a package.
type entityResolver struct {
	l     *lua.State
	front map[string]string
	err   error
}

// resolve returns the HTML of entity name and whether the document defines
// it. A function is called with the name for every use; an error it raises
// is kept in r.err and the entity left as written.
func (r *entityResolver) resolve(name string) (string, bool) {
	if s, ok := r.front[name]; ok {
		return s, true
	}
	if r.l == nil || r.err != nil {
		return "", false
	}
	l := r.l
	top := l.Top()
	defer l.SetTop(top)
	l.Field(lua.RegistryIndex, entitiesKey)
	if !l.IsTable(-1) {
		return "", false
	}
	l.Field(-1, name)
	switch {
	case l.IsNil(-1):
		return "", false
	case l.IsFunction(-1):
		markUserLua(l)
		l.PushString(name)
		if err := l.ProtectedCall(1, 1, 0); err != nil {
			r.err = fmt.Errorf("entity &%s;: %s", name, err.Error())
			return "", false
		}
	}
	s, ok := l.ToString(-1)
	if !ok {
		r.err = fmt.Errorf("entity &%s;: the function returned no text", name)
		return "", false
	}
	return s, true
}

// entityParser turns &name; into the HTML the document defines for it.
// Entities it does not define are left to goldmark, which resolves the HTML
// ones as text. It does not see code spans and code blocks, so &name; stays
// as written there.
type entityParser struct {
	r *entityResolver
}

func (p *entityParser) Trigger() []byte { return []byte{'&'} }

func (p *entityParser) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	line, _ := block.PeekLine()
	m := entityRef.FindSubmatch(line)
	if m == nil {
		return nil
	}
	html, ok := p.r.resolve(string(m[1]))
	if !ok {
		return nil
	}
	block.Advance(len(m[0]))
	s := ast.NewString([]byte(html))
	// A code string is written as it is, so the value is HTML.
	s.SetCode(true)
	return s
}

type entityExtension struct {
	r *entityResolver
}

func (e *entityExtension) Extend(m goldmark.Markdown) {
	m.Parser().AddOptions(parser.WithInlineParsers(
		util.Prioritized(&entityParser{r: e.r}, 100),
	))
}
