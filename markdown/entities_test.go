package markdown

import (
	"errors"
	"strings"
	"testing"

	"github.com/boxesandglue/glu/internal/errkind"
	"github.com/speedata/go-lua"
)

// entityState is a Lua state with glu.markdown that has run code.
func entityState(t *testing.T, code string) *lua.State {
	t.Helper()
	l := lua.NewState()
	lua.OpenLibraries(l)
	openMarkdownModule(l)
	if err := lua.DoString(l, code); err != nil {
		t.Fatal(err)
	}
	return l
}

func TestEntities(t *testing.T) {
	l := entityState(t, `
		local md = require("glu.markdown")
		md.entity("thinspace", "&#x202F;")
		md.entity("thinsp", "&#x202F;")
		md.entity("TeX", '<span class="tex">TeX</span>')
		md.entity("shout", function(name) return string.upper(name) end)
	`)
	fm, body := ExtractFrontmatter("---\nentities:\n  nnbsp: \"\\u202F\"\n  shout: frontmatter\n---\n" +
		"u.&thinspace;a. u.&nnbsp;a. z.&thinsp;B. &TeX; &shout; &nbsp;&amp; &unknown;\n\n" +
		"`&thinspace;`\n\n    &thinspace;\n")
	got, err := markdownToHTML(body, fm, l)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"u.&#x202F;a.",                            // from Lua, HTML as written
		"u.\u202Fa.",                              // from the frontmatter
		"z.&#x202F;B.",                            // an HTML entity name redefined
		`<span class="tex">TeX</span>`,            // HTML
		"frontmatter",                             // the frontmatter wins over Lua
		"\u00a0&amp; &amp;unknown;",               // HTML entities and unknown names as before
		"<code>&amp;thinspace;</code>",            // a code span keeps it
		"<pre><code>&amp;thinspace;</code></pre>", // a code block as well
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
}

// A function is called for every use with the entity's name.
func TestEntityFunction(t *testing.T) {
	l := entityState(t, `
		n = 0
		require("glu.markdown").entity("count", function(name) n = n + 1; return name .. n end)
	`)
	got, err := markdownToHTML("&count; &count;\n", Frontmatter{}, l)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "count1 count2") {
		t.Errorf("got %q, want count1 count2", got)
	}
	if !ranUserLua(l) {
		t.Error("calling an entity function does not count as user Lua")
	}
}

func TestEntityErrors(t *testing.T) {
	l := entityState(t, `require("glu.markdown").entity("bad", function() error("boom") end)`)
	_, err := markdownToHTML("&bad;\n", Frontmatter{}, l)
	if err == nil || !errors.Is(err, errkind.Lua) || !strings.Contains(err.Error(), "boom") {
		t.Errorf("function error: got %v, want a Lua error with boom", err)
	}

	l = entityState(t, `require("glu.markdown").entity("none", function() return nil end)`)
	if _, err := markdownToHTML("&none;\n", Frontmatter{}, l); err == nil {
		t.Error("function without result: no error")
	}

	for _, code := range []string{
		`require("glu.markdown").entity("thin space", "x")`,
		`require("glu.markdown").entity("1x", "x")`,
		`require("glu.markdown").entity("x", {})`,
	} {
		l := lua.NewState()
		lua.OpenLibraries(l)
		openMarkdownModule(l)
		if err := lua.DoString(l, code); err == nil {
			t.Errorf("%s: no error", code)
		}
	}

	for _, yaml := range []string{"entities: [a, b]", "entities:\n  a b: x", "entities:\n  x: [1]"} {
		fm, _ := ExtractFrontmatter("---\n" + yaml + "\n---\nbody\n")
		if _, err := markdownToHTML("body\n", fm, nil); err == nil {
			t.Errorf("%q: no error", yaml)
		}
	}
}
