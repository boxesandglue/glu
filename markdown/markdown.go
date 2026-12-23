package markdown

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	htmlpkg "html"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"text/template"
	"time"

	"github.com/boxesandglue/boxesandglue/backend/document"
	"github.com/boxesandglue/boxesandglue/frontend"
	"github.com/boxesandglue/htmlbag"
	attributes "github.com/mdigger/goldmark-attributes"
	"github.com/speedata/go-lua"
	"github.com/yuin/goldmark"
	highlighting "github.com/yuin/goldmark-highlighting/v2"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	goldmarkhtml "github.com/yuin/goldmark/renderer/html"

	"github.com/boxesandglue/glu/internal/errkind"
	luacommon "github.com/boxesandglue/glu/lua/common"
	luafrontend "github.com/boxesandglue/glu/lua/frontend"
	"github.com/boxesandglue/glu/markdown/mathext"
	"github.com/boxesandglue/glu/markdown/mdext"
)

// preTrailingNL matches a trailing newline (possibly inside a chroma
// whitespace span) just before the closing </code></pre> sequence.
var preTrailingNL = regexp.MustCompile(`(?:<span[^>]*>)?\n((?:</span>)*</code></pre>)`)

// chromaLine is how chroma opens each line of a code block. The flex layout
// keeps long lines apart in a browser, htmlbag has no use for it and would
// warn about CSS nobody wrote.
const chromaLine = `<span style="display:flex;">`

// readAuxFile reads a previously written aux file. If the file does not exist
// it returns an empty map and no error.
func readAuxFile(auxPath string) (map[string]any, error) {
	data, err := os.ReadFile(auxPath)
	if err != nil {
		if os.IsNotExist(err) {
			return make(map[string]any), nil
		}
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", auxPath, err)
	}
	if m == nil {
		m = make(map[string]any)
	}
	return m, nil
}

// fireCallback fires a lifecycle callback if the registry is available.
func fireCallback(event string) error {
	if cr := luafrontend.GetRegistry(); cr != nil {
		return cr.Fire(event, nil)
	}
	return nil
}

// callbackError returns the failure of a callback that ran inside a hook of
// the typesetting, as an error of the run.
func callbackError() error {
	if cr := luafrontend.GetRegistry(); cr != nil {
		if err := cr.TakeError(); err != nil {
			return fmt.Errorf("%w: %s", errkind.Lua, err.Error())
		}
	}
	return nil
}

// setAuxGlobal sets the _aux Lua global from the aux map and also sets
// _toc to _aux._headings for backward compatibility.
func setAuxGlobal(l *lua.State, data map[string]any) {
	luacommon.PushAny(l, any(data))
	l.SetGlobal("_aux")

	// Backward compat: _toc = _aux._headings
	l.Global("_aux")
	l.Field(-1, "_headings")
	l.SetGlobal("_toc")
	l.Pop(1) // pop _aux
}

// userLuaKey marks in the registry of a pass's Lua state that user code
// ran in it: the companion file, a {lua} block or an inline expression.
const userLuaKey = "glu.markdown.userlua"

func markUserLua(l *lua.State) {
	l.PushBoolean(true)
	l.SetField(lua.RegistryIndex, userLuaKey)
}

func ranUserLua(l *lua.State) bool {
	l.Field(lua.RegistryIndex, userLuaKey)
	defer l.Pop(1)
	return l.ToBoolean(-1)
}

// needsAnotherPass reports whether the next pass can come out different
// from this one. User Lua may have read anything in _aux, so after it any
// change of the aux data counts. Without it the pass read only what
// htmlbag looked up: the page count for counter(pages) and the anchors of
// target-counter() and target-text(). A document that uses neither is
// done after one pass, also when it had no aux file yet.
func needsAnotherPass(oldAux, curAux map[string]any, reads htmlbag.PreviousPassReads, userLua bool) bool {
	if userLua {
		return !sameJSON(oldAux, curAux)
	}
	if reads.Pages && !sameJSON(oldAux["_pages"], curAux["_pages"]) {
		return true
	}
	oldAnchors, _ := oldAux["_anchors"].(map[string]any)
	curAnchors, _ := curAux["_anchors"].(map[string]any)
	for id := range reads.Anchors {
		if !sameJSON(oldAnchors[id], curAnchors[id]) {
			return true
		}
	}
	return false
}

// sameJSON compares two aux values as they are written to the aux file,
// so that the float64 numbers read back from it equal the ints of the
// pass that wrote them.
func sameJSON(a, b any) bool {
	ab, errA := json.Marshal(a)
	bb, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(ab, bb)
}

// readAuxGlobal reads the _aux Lua global back into a Go map.
func readAuxGlobal(l *lua.State) map[string]any {
	l.Global("_aux")
	defer l.Pop(1)
	if l.IsTable(-1) {
		if m, ok := luacommon.LuaToGo(l, -1).(map[string]any); ok {
			return m
		}
	}
	return make(map[string]any)
}

// Result holds post-run statistics from ProcessFile / ProcessHTMLFile.
// Callers wanting a manifest pre-allocate one and pass it via
// Options.Result; the markdown package populates it at the end of
// each pass (the final pass overwrites earlier values).
type Result struct {
	Pages    int                    `json:"pages"`
	Passes   int                    `json:"passes"`
	Headings []htmlbag.HeadingEntry `json:"headings"`
}

// Options controls the Markdown processing pipeline.
type Options struct {
	Template      bool   // apply Go template expansion before processing
	CSSFile       string // additional CSS file to load
	DebugMarkdown bool   // print expanded Markdown to stdout instead of generating PDF
	DebugHTML     bool   // print generated HTML to stdout instead of generating PDF
	// Format selects a PDF conformance level. "PDF/UA" enables the
	// accessibility tagging pipeline (StructTreeRoot, MarkInfo, role-mapped
	// element tree, XMP pdfuaid:part 1). Empty means a plain PDF.
	Format string
	// Lang is the BCP47 language tag written to the PDF catalog (/Lang) and
	// used as the document-wide hyphenation default. Required for PDF/UA.
	Lang string
	// Title becomes the document /Title (catalog + XMP dc:title). PDF/UA
	// also auto-enables /DisplayDocTitle so PDF readers show the title in
	// the window chrome instead of the filename.
	Title string
	// OutputPath is the resolved PDF output path. If empty, falls back
	// to <input>.pdf alongside the input file.
	OutputPath string
	// BaseDir is the directory that relative paths in the document
	// (stylesheets, images, attachments, packages) refer to. If empty, it
	// is the directory of the input file.
	BaseDir string
	// MaxPasses caps the auto-rerun loop used to converge the aux file
	// (forward references like total page count). Values <1 are treated
	// as 1 (single pass, no rerun).
	MaxPasses int
	// SetupLua is called once per pass on a fresh lua.State to register
	// modules. May be nil for callers that have already initialised the
	// state (e.g. ProcessHTMLString from the htmlbag bridge — that path
	// reuses the caller's state and ignores SetupLua entirely).
	SetupLua func(l *lua.State)
	// ScriptArgs becomes arg[1..n] in the Lua state. arg[0] is the
	// input filename, arg[-1] is the interpreter (os.Args[0]).
	ScriptArgs []string
	// Result, if non-nil, is populated with end-of-pass statistics.
	// The final pass's data wins. Nil disables collection.
	Result *Result
	// SourceDateEpoch, when non-zero, overrides the PDF CreationDate.
	// Combined with baseline-pdf's already-deterministic /ID (MD5 of
	// xref content) this yields byte-stable PDFs across runs with the
	// same input — the SOURCE_DATE_EPOCH reproducible-builds protocol.
	SourceDateEpoch time.Time
	// Trace lists debug overlay switches, comma- or space-separated
	// (the --trace CLI flag): boxmodel, dests, hboxes, hyperlinks, linegrid.
	// Combined (union) with the frontmatter trace: key, so an ad-hoc
	// CLI trace does not require editing the document.
	Trace string
	// SearchPath lists directories in which the files a document refers
	// to by a relative path (css:, attachments:) are looked up after the
	// document's own directory, in order. The CLI fills it from $GLUPATH
	// (see ParseSearchPath). Nil means document-relative lookup only.
	SearchPath []string
	// Use lists packages to load in addition to the use: front-matter
	// key, comma- or space-separated (the --use CLI flag). In HTML mode
	// it is the only source of packages.
	Use string
	// GluVersion is the version of the running glu, compared with the
	// glu: key of a bundle's glu-bundle.yaml: a package from a bundle
	// that needs a newer glu gets a warning. Empty means unknown, no
	// warning.
	GluVersion string
}

// resolveOutput chooses the actual PDF output path: opts.OutputPath if
// set, otherwise <input-without-ext>.pdf. If OutputPath has no
// extension, .pdf is appended.
func resolveOutput(input, opt string) string {
	if opt == "" {
		ext := filepath.Ext(input)
		return input[0:len(input)-len(ext)] + ".pdf"
	}
	if filepath.Ext(opt) == "" {
		return opt + ".pdf"
	}
	return opt
}

// documentDir is the absolute path of the directory the relative paths of the
// document refer to, the one of its file unless the caller names another.
func documentDir(filename string, opts Options) (string, error) {
	if opts.BaseDir != "" {
		return filepath.Abs(opts.BaseDir)
	}
	return filepath.Abs(filepath.Dir(filename))
}

// auxPathFor returns the aux JSON path derived from the PDF output path.
func auxPathFor(outputPath string) string {
	ext := filepath.Ext(outputPath)
	return outputPath[0:len(outputPath)-len(ext)] + "-aux.json"
}

// hashAuxBytes returns a short hex hash of marshalled aux data. Used
// for oscillation detection in the multi-pass loop.
func hashAuxBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

// pushArgTable populates Lua `arg` PUC-Rio style: arg[-1]=interpreter,
// arg[0]=script, arg[1..n]=positional args.
func pushArgTable(l *lua.State, scriptName string, scriptArgs []string) {
	l.NewTable()
	l.PushString(os.Args[0])
	l.RawSetInt(-2, -1)
	l.PushString(scriptName)
	l.RawSetInt(-2, 0)
	for i, a := range scriptArgs {
		l.PushString(a)
		l.RawSetInt(-2, i+1)
	}
	l.SetGlobal("arg")
}

// newPassState creates a fresh lua.State, registers modules via the
// caller's SetupLua hook, and seeds the arg table.
func newPassState(opts Options, scriptName string) *lua.State {
	l := lua.NewState()
	if opts.SetupLua != nil {
		opts.SetupLua(l)
	}
	openMarkdownModule(l)
	pushArgTable(l, scriptName, opts.ScriptArgs)
	return l
}

// ProcessFile reads a Markdown file and produces a PDF.
// ProcessFile reads a Markdown file and produces a PDF. The Lua state
// is owned by this function: a fresh state is created for each pass
// via opts.SetupLua so that {lua} blocks and the companion script
// always see a clean environment. Auto-rerun for aux convergence is
// driven by opts.MaxPasses; oscillation is detected by hashing the
// written aux content.
func ProcessFile(filename string, opts Options) error {
	data, err := os.ReadFile(filename)
	if err != nil {
		return fmt.Errorf("%w: reading %s: %s", errkind.IO, filename, err.Error())
	}
	source := string(data)

	if opts.Template {
		tmpl, err := template.New(filepath.Base(filename)).Parse(source)
		if err != nil {
			return fmt.Errorf("%w: template parse: %s", errkind.IO, err.Error())
		}
		var buf bytes.Buffer
		if err := tmpl.Execute(&buf, nil); err != nil {
			return fmt.Errorf("%w: template execute: %s", errkind.IO, err.Error())
		}
		source = buf.String()
	}

	fm, originalBody := ExtractFrontmatter(source)
	slog.Debug("Frontmatter", "title", fm.Title, "author", fm.Author, "papersize", fm.Papersize, "css", fm.CSS)

	outputFilename := resolveOutput(filename, opts.OutputPath)
	auxPath := auxPathFor(outputFilename)

	// Debug shortcuts (single pass, no PDF). Both still need a live
	// Lua state because {lua} blocks must run before the body is
	// emitted to stdout.
	sourceDir, err := documentDir(filename, opts)
	if err != nil {
		return fmt.Errorf("%w: resolving source dir: %s", errkind.IO, err.Error())
	}
	warnPackageBundles(fm, sourceDir, opts)

	if opts.DebugMarkdown || opts.DebugHTML {
		l := newPassState(opts, filename)
		return runMarkdownDebug(l, filename, sourceDir, originalBody, fm, auxPath, opts)
	}

	maxPasses := opts.MaxPasses
	if maxPasses < 1 {
		maxPasses = 1
	}
	seen := map[string]int{}
	for pass := 1; pass <= maxPasses; pass++ {
		if opts.Result != nil {
			opts.Result.Passes = pass
		}
		l := newPassState(opts, filename)
		changed, hash, err := runMarkdownPass(l, filename, sourceDir, originalBody, fm, outputFilename, auxPath, opts)
		if err != nil {
			return err
		}
		if !changed {
			return nil
		}
		if prev, ok := seen[hash]; ok {
			slog.Warn("Aux oscillates between states — giving up", "first_pass", prev, "this_pass", pass, "hash", hash)
			return fmt.Errorf("aux oscillates: %w", errkind.AuxNotConverged)
		}
		seen[hash] = pass
		if pass < maxPasses {
			slog.Info("Aux changed, re-running", "pass", pass, "max_passes", maxPasses)
		}
	}
	slog.Warn("Aux did not converge after max passes", "max_passes", maxPasses)
	return fmt.Errorf("aux file did not converge after %d passes: %w", maxPasses, errkind.AuxNotConverged)
}

// runMarkdownDebug runs the Markdown pipeline far enough to satisfy
// --markdown / --html debug flags, then returns without writing a PDF.
func runMarkdownDebug(l *lua.State, filename, sourceDir, body string, fm Frontmatter, auxPath string, opts Options) error {
	luacommon.PushAny(l, any(fm.Extra))
	l.SetGlobal("_frontmatter")

	pkgs, err := DocumentPackages(fm, sourceDir, opts)
	if err != nil {
		return err
	}
	if err := loadPackagesLua(l, pkgs); err != nil {
		return err
	}
	if err := loadCompanionLua(l, filename); err != nil {
		return err
	}
	if err := fireCallback("document_start"); err != nil {
		return fmt.Errorf("%w: document_start callback: %s", errkind.Lua, err.Error())
	}
	earlyAux, err := readAuxFile(auxPath)
	if err != nil {
		return fmt.Errorf("%w: reading aux file: %s", errkind.IO, err.Error())
	}
	setAuxGlobal(l, earlyAux)
	if err := fireCallback("content_ready"); err != nil {
		return fmt.Errorf("%w: content_ready callback: %s", errkind.Lua, err.Error())
	}
	body, err = extractAndRunLuaBlocks(l, body)
	if err != nil {
		return fmt.Errorf("%w: %s", errkind.Lua, err.Error())
	}
	body, err = expandInlineExpressions(l, body)
	if err != nil {
		return fmt.Errorf("%w: %s", errkind.Lua, err.Error())
	}
	if opts.DebugMarkdown {
		fmt.Print(body)
		return nil
	}
	htmlStr, err := markdownToHTML(body, fm, l)
	if err != nil {
		return err
	}
	fmt.Print(htmlStr)
	return nil
}

// runMarkdownPass executes a single pass of the Markdown pipeline on
// the supplied (fresh) state. Returns whether the aux file changed
// vs. the previous run, a short hash of the new aux for oscillation
// detection, and any error.
func runMarkdownPass(l *lua.State, filename, sourceDir, body string, fm Frontmatter, outputFilename, auxPath string, opts Options) (bool, string, error) {
	luacommon.PushAny(l, any(fm.Extra))
	l.SetGlobal("_frontmatter")

	pkgs, err := DocumentPackages(fm, sourceDir, opts)
	if err != nil {
		return false, "", err
	}
	if err := loadPackagesLua(l, pkgs); err != nil {
		return false, "", err
	}
	if err := loadCompanionLua(l, filename); err != nil {
		return false, "", err
	}
	if err := fireCallback("document_start"); err != nil {
		return false, "", fmt.Errorf("%w: document_start callback: %s", errkind.Lua, err.Error())
	}
	oldAux, err := readAuxFile(auxPath)
	if err != nil {
		return false, "", fmt.Errorf("%w: reading aux file: %s", errkind.IO, err.Error())
	}
	setAuxGlobal(l, oldAux)
	if err := fireCallback("content_ready"); err != nil {
		return false, "", fmt.Errorf("%w: content_ready callback: %s", errkind.Lua, err.Error())
	}
	body, err = extractAndRunLuaBlocks(l, body)
	if err != nil {
		return false, "", fmt.Errorf("%w: %s", errkind.Lua, err.Error())
	}
	body, err = expandInlineExpressions(l, body)
	if err != nil {
		return false, "", fmt.Errorf("%w: %s", errkind.Lua, err.Error())
	}
	htmlStr, err := markdownToHTML(body, fm, l)
	if err != nil {
		return false, "", err
	}
	return renderHTMLToPDF(l, htmlStr, sourceDir, outputFilename, auxPath, fm, opts, markdownOutlineCSS+markdownFootnoteCSS, oldAux, pkgs)
}

// mdExtensionDefaults maps the user-facing Markdown extension names
// (pandoc spelling, selected via the "extensions" frontmatter key) to
// their default state. Purely additive syntax that cannot occur in
// existing documents is on by default; anything that changes the
// rendering of plain text (smart) or the identifier set of headings
// (auto_identifiers, and with it the PDF destinations) is opt-in.
var mdExtensionDefaults = map[string]bool{
	"fenced_divs":      true,
	"bracketed_spans":  true,
	"footnotes":        true,
	"definition_lists": true,
	"table_captions":   true,
	"smart":            false,
	"auto_identifiers": false,
	"tex_math_dollars": false,
	"superscript":      false,
	"subscript":        false,
}

// resolveExtensions merges the frontmatter "extensions" list into the
// default set. A leading "-" disables an extension, an optional leading
// "+" enables one (pandoc style); unknown names are an error. The legacy
// `math: true` key is an alias for tex_math_dollars.
func resolveExtensions(fm Frontmatter) (map[string]bool, error) {
	enabled := maps.Clone(mdExtensionDefaults)
	if fm.Math {
		enabled["tex_math_dollars"] = true
	}
	for _, name := range fm.Extensions {
		state := true
		switch {
		case strings.HasPrefix(name, "-"):
			state = false
			name = name[1:]
		case strings.HasPrefix(name, "+"):
			name = name[1:]
		}
		if _, ok := enabled[name]; !ok {
			known := make([]string, 0, len(mdExtensionDefaults))
			for k := range mdExtensionDefaults {
				known = append(known, k)
			}
			sort.Strings(known)
			return nil, fmt.Errorf("unknown markdown extension %q (available: %s)", name, strings.Join(known, ", "))
		}
		enabled[name] = state
	}
	return enabled, nil
}

// newTypographer builds the Typographer ("smart") extension. German
// documents (lang: de*) get German quotation marks; every other language
// keeps goldmark's English defaults. The apostrophe stays U+2019 either
// way ("geht's").
func newTypographer(langTag string) goldmark.Extender {
	if langTag == "de" || strings.HasPrefix(langTag, "de-") || strings.HasPrefix(langTag, "de_") {
		return extension.NewTypographer(
			extension.WithTypographicSubstitutions(extension.TypographicSubstitutions{
				extension.LeftSingleQuote:  []byte("‚"),
				extension.RightSingleQuote: []byte("‘"),
				extension.LeftDoubleQuote:  []byte("„"),
				extension.RightDoubleQuote: []byte("“"),
			}),
		)
	}
	return extension.NewTypographer()
}

// markdownToHTML converts body to HTML via goldmark. Highlight style
// comes from front matter (highlight-style key), defaulting to github.
// The optional Markdown extensions are switched through the frontmatter
// "extensions" key (see mdExtensionDefaults for names and defaults).
func markdownToHTML(body string, fm Frontmatter, l *lua.State) (string, error) {
	highlightStyle := "github"
	if s, ok := fm.Extra["highlight-style"].(string); ok {
		highlightStyle = s
	}
	exts, err := resolveExtensions(fm)
	if err != nil {
		return "", fmt.Errorf("%w: frontmatter extensions: %s", errkind.Typeset, err.Error())
	}
	front, err := frontmatterEntities(fm)
	if err != nil {
		return "", fmt.Errorf("%w: %s", errkind.Typeset, err.Error())
	}
	// The document's own entities, from the frontmatter and from
	// glu.markdown.entity in Lua, l nil for none of the latter.
	entities := &entityResolver{l: l, front: front}
	extensions := []goldmark.Extender{
		extension.Table,
		extension.Strikethrough,
		extension.Linkify,
		// Block attributes in kramdown style: a {.class #id key=value}
		// line directly after a block (no blank line in between)
		// attaches to that block, e.g.
		//   A paragraph.
		//   {.initial}
		// becomes <p class="initial">. Works for every block type;
		// inline spans are covered by bracketed_spans below. ATX
		// headings keep their suffix syntax via parser.WithAttribute
		// below.
		attributes.Extension,
		&entityExtension{r: entities},
		highlighting.NewHighlighting(
			highlighting.WithStyle(highlightStyle),
		),
	}
	if exts["fenced_divs"] {
		extensions = append(extensions, mdext.FencedDivs)
	}
	if exts["bracketed_spans"] {
		extensions = append(extensions, mdext.BracketedSpans)
	}
	if exts["footnotes"] {
		extensions = append(extensions, extension.Footnote)
		switch fm.Footnotes {
		case "", "page":
			extensions = append(extensions, mdext.PageFootnotes())
		case "end":
		default:
			return "", fmt.Errorf("%w: frontmatter footnotes: %q is neither page nor end", errkind.Typeset, fm.Footnotes)
		}
	}
	if exts["definition_lists"] {
		extensions = append(extensions, extension.DefinitionList)
	}
	if exts["table_captions"] {
		extensions = append(extensions, mdext.TableCaptions)
	}
	if exts["smart"] {
		extensions = append(extensions, newTypographer(fm.Lang))
	}
	if exts["superscript"] {
		extensions = append(extensions, mdext.Superscripts)
	}
	if exts["subscript"] {
		extensions = append(extensions, mdext.Subscripts)
	}
	// Dollar-math parsing ($…$ inline, $$…$$ display → MathML) stays
	// off by default so a document that uses $ as a currency sign is
	// never reinterpreted. `math: true` is the legacy spelling of
	// `extensions: tex_math_dollars`.
	if exts["tex_math_dollars"] {
		extensions = append(extensions, mathext.Math)
	}
	// WithAttribute lets a {.class #id key=value} suffix on ATX
	// headings turn into HTML attributes, e.g. "# Title {.right}"
	// → <h1 class="right">. Despite the goldmark docs saying
	// "block elements", v1.7.16 implements this for headings
	// only; every other block type is covered by the
	// attributes.Extension above (attribute line after the
	// block).
	parserOptions := []parser.Option{parser.WithAttribute()}
	if exts["auto_identifiers"] {
		parserOptions = append(parserOptions, parser.WithAutoHeadingID())
	}
	gm := goldmark.New(
		goldmark.WithExtensions(extensions...),
		goldmark.WithParserOptions(parserOptions...),
		goldmark.WithRendererOptions(
			goldmarkhtml.WithUnsafe(),
		),
	)
	var convertOptions []parser.ParseOption
	if exts["auto_identifiers"] {
		// Swap in the pandoc-style generator so non-ASCII headings keep
		// their letters ("Über uns" → "über-uns", not "ber-uns").
		convertOptions = append(convertOptions,
			parser.WithContext(parser.NewContext(parser.WithIDs(mdext.NewPandocIDs()))))
	}
	var htmlBuf bytes.Buffer
	if err := gm.Convert([]byte(body), &htmlBuf, convertOptions...); err != nil {
		return "", fmt.Errorf("%w: goldmark convert: %s", errkind.Typeset, err.Error())
	}
	if entities.err != nil {
		return "", fmt.Errorf("%w: %s", errkind.Lua, entities.err.Error())
	}
	// Strip trailing newline inside <pre><code> blocks (chroma and
	// goldmark both add one).
	htmlStr := preTrailingNL.ReplaceAllString(htmlBuf.String(), "$1")
	htmlStr = strings.ReplaceAll(htmlStr, chromaLine, "<span>")
	slog.Debug("HTML generated", "length", len(htmlStr))
	return htmlStr, nil
}

// loadCompanionLua loads <stem>.lua next to the input file if it
// exists. Skipped silently when no companion is present.
func loadCompanionLua(l *lua.State, filename string) error {
	luaFile := strings.TrimSuffix(filename, filepath.Ext(filename)) + ".lua"
	if _, err := os.Stat(luaFile); err != nil {
		return nil
	}
	slog.Info("Loading companion Lua file", "file", luaFile)
	markUserLua(l)
	if err := lua.DoFile(l, luaFile); err != nil {
		return fmt.Errorf("%w: companion lua file %s: %s", errkind.Lua, luaFile, err.Error())
	}
	return nil
}

// ProcessHTMLFile reads an HTML file and produces a PDF, driving the
// same multi-pass aux convergence loop as ProcessFile. Unlike Markdown
// mode no default CSS is applied — styling comes from <link>, <style>,
// inline styles, or the --css flag.
func ProcessHTMLFile(filename string, opts Options) error {
	data, err := os.ReadFile(filename)
	if err != nil {
		return fmt.Errorf("%w: reading %s: %s", errkind.IO, filename, err.Error())
	}
	htmlStr := string(data)
	outputFilename := resolveOutput(filename, opts.OutputPath)
	auxPath := auxPathFor(outputFilename)
	baseDir, err := documentDir(filename, opts)
	if err != nil {
		return fmt.Errorf("%w: resolving base dir: %s", errkind.IO, err.Error())
	}
	warnPackageBundles(Frontmatter{}, baseDir, opts)

	maxPasses := opts.MaxPasses
	if maxPasses < 1 {
		maxPasses = 1
	}
	seen := map[string]int{}
	for pass := 1; pass <= maxPasses; pass++ {
		if opts.Result != nil {
			opts.Result.Passes = pass
		}
		l := newPassState(opts, filename)
		changed, hash, err := runHTMLPass(l, htmlStr, baseDir, outputFilename, auxPath, filename, opts)
		if err != nil {
			return err
		}
		if !changed {
			return nil
		}
		if prev, ok := seen[hash]; ok {
			slog.Warn("Aux oscillates between states — giving up", "first_pass", prev, "this_pass", pass, "hash", hash)
			return fmt.Errorf("aux oscillates: %w", errkind.AuxNotConverged)
		}
		seen[hash] = pass
		if pass < maxPasses {
			slog.Info("Aux changed, re-running", "pass", pass, "max_passes", maxPasses)
		}
	}
	slog.Warn("Aux did not converge after max passes", "max_passes", maxPasses)
	return fmt.Errorf("aux file did not converge after %d passes: %w", maxPasses, errkind.AuxNotConverged)
}

// ResolveFrontmatterCSS resolves a front-matter css: reference without
// a search path and without checking that the file exists. Relative
// paths resolve against the document's directory, like <link href> in
// HTML, url() inside a stylesheet, and the attachments: front-matter
// list; absolute paths pass through unchanged (glu#3). The render path
// and glu --watch use ResolveSourceFile, which also searches $GLUPATH.
func ResolveFrontmatterCSS(baseDir, cssPath string) string {
	return resolveSourcePath(baseDir, cssPath)
}

// runHTMLPass executes one HTML→PDF pass on the supplied state. If
// companionLuaFilename is non-empty, its sibling <stem>.lua is loaded
// before firing document_start. ProcessHTMLString passes "" to skip
// companion loading entirely.
func runHTMLPass(l *lua.State, htmlStr, baseDir, outputFilename, auxPath, companionLuaFilename string, opts Options) (bool, string, error) {
	pkgs, err := DocumentPackages(Frontmatter{}, baseDir, opts)
	if err != nil {
		return false, "", err
	}
	if err := loadPackagesLua(l, pkgs); err != nil {
		return false, "", err
	}
	if companionLuaFilename != "" {
		if err := loadCompanionLua(l, companionLuaFilename); err != nil {
			return false, "", err
		}
	}
	if err := fireCallback("document_start"); err != nil {
		return false, "", fmt.Errorf("%w: document_start callback: %s", errkind.Lua, err.Error())
	}
	oldAux, err := readAuxFile(auxPath)
	if err != nil {
		return false, "", fmt.Errorf("%w: reading aux file: %s", errkind.IO, err.Error())
	}
	setAuxGlobal(l, oldAux)
	if err := fireCallback("content_ready"); err != nil {
		return false, "", fmt.Errorf("%w: content_ready callback: %s", errkind.Lua, err.Error())
	}
	// HTML mode metadata comes from opts (Title/Lang/Format), not from
	// front matter; build a synthetic Frontmatter so renderHTMLToPDF
	// can use one signature for both paths. When the caller gave no title,
	// fall back to the document's <title> element — the natural source for
	// an HTML document's name and required for PDF/UA (dc:title in XMP).
	title := opts.Title
	if title == "" {
		title = extractHTMLTitle(htmlStr)
	}
	// The --format flag wins; otherwise let the HTML declare its own
	// conformance level via <meta name="pdf-format" content="…">, so a
	// self-contained document renders correctly with a bare `glu file.html`.
	format := opts.Format
	if format == "" {
		format = extractHTMLMeta(htmlStr, "pdf-format")
	}
	// The language of the document comes from the document too, unless the
	// caller set it. Without it the catalog claims the default language,
	// and a screen reader reads German text with English pronunciation.
	language := opts.Lang
	if language == "" {
		language = extractHTMLLang(htmlStr)
	}
	fm := Frontmatter{
		Title:  title,
		Author: extractHTMLMeta(htmlStr, "author"),
		Lang:   language,
		Format: format,
	}
	return renderHTMLToPDF(l, htmlStr, baseDir, outputFilename, auxPath, fm, opts, "", oldAux, pkgs)
}

// titleElementRE captures the text content of the first <title> element,
// case-insensitively and across newlines.
var titleElementRE = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

// extractHTMLTitle returns the trimmed text of the document's <title>
// element, or "" if there is none. Inner markup is stripped and HTML
// entities are decoded so the result is plain text suitable for the PDF
// document title.
func extractHTMLTitle(htmlStr string) string {
	m := titleElementRE.FindStringSubmatch(htmlStr)
	if m == nil {
		return ""
	}
	inner := stripTagsRE.ReplaceAllString(m[1], "")
	return strings.TrimSpace(htmlpkg.UnescapeString(inner))
}

// stripTagsRE removes any nested element tags from captured title content.
var stripTagsRE = regexp.MustCompile(`<[^>]*>`)

// Matching <meta> elements with arbitrary attribute order: scan each meta
// tag, keep the one with the name, then pull its content. A single ordered
// regex would miss content-before-name authoring.
var (
	metaTagRE     = regexp.MustCompile(`(?is)<meta\b[^>]*>`)
	metaNameRE    = regexp.MustCompile(`(?is)\bname\s*=\s*["']([^"']*)["']`)
	metaContentRE = regexp.MustCompile(`(?is)\bcontent\s*=\s*["']([^"']*)["']`)
)

// extractHTMLMeta returns the content of the first <meta> element with the
// given name, or "" if there is none. This is how an HTML document declares
// what a Markdown document has in its frontmatter: "pdf-format" is the
// conformance level, so a standalone document needs no CLI flag, and "author"
// the author of the PDF.
func extractHTMLMeta(htmlStr, name string) string {
	for _, tag := range metaTagRE.FindAllString(htmlStr, -1) {
		n := metaNameRE.FindStringSubmatch(tag)
		if n == nil || !strings.EqualFold(n[1], name) {
			continue
		}
		if m := metaContentRE.FindStringSubmatch(tag); m != nil {
			return strings.TrimSpace(htmlpkg.UnescapeString(m[1]))
		}
	}
	return ""
}

// Matching the opening <html> and <body> tags with their language. lang wins
// over xml:lang, as in HTML. The attribute value is quoted or a bare word.
var (
	rootTagRE = regexp.MustCompile(`(?is)<(?:html|body)(?:\s[^>]*)?>`)
	langAttrs = []*regexp.Regexp{
		regexp.MustCompile(`(?is)\slang\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`),
		regexp.MustCompile(`(?is)\sxml:lang\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`),
	}
)

// extractHTMLLang returns the language of the document as declared on the
// <html> element, or on <body> if <html> has none. It returns "" without a
// declaration. A lang further down holds for that element only.
func extractHTMLLang(htmlStr string) string {
	for _, tag := range rootTagRE.FindAllString(htmlStr, 2) {
		for _, attr := range langAttrs {
			m := attr.FindStringSubmatch(tag)
			if m == nil {
				continue
			}
			if v := strings.TrimSpace(htmlpkg.UnescapeString(m[1] + m[2] + m[3])); v != "" {
				return v
			}
		}
	}
	return ""
}

// ProcessHTMLString takes an HTML payload (already in memory), the
// directory to resolve relative CSS @import / <link> and image paths against,
// and an output PDF filename, and runs the same pipeline as
// ProcessHTMLFile but using the caller-supplied Lua state. Single-
// pass — embedders that need aux convergence drive the loop
// themselves (typically: htmlbag Lua bridge from a user script).
func ProcessHTMLString(l *lua.State, htmlStr, baseDir, outputFilename string, opts Options) error {
	// The caller is a user script, which can read _aux.
	markUserLua(l)
	auxPath := auxPathFor(outputFilename)
	changed, _, err := runHTMLPass(l, htmlStr, baseDir, outputFilename, auxPath, "", opts)
	if err != nil {
		return err
	}
	if changed {
		slog.Info("Aux data changed — rerun to update cross-references")
	}
	return nil
}

// applyTraces enables the debug overlays requested via the frontmatter
// trace: key or the --trace CLI flag. The switch names mirror the
// attributes of xts' <Trace> element where the underlying feature lives
// in htmlbag or the backend: boxmodel (CSS box model overlay), hboxes
// (line metrics: height/depth tints, baseline), hyperlinks (frames
// around link areas), dests (marks at PDF destinations), linegrid
// (numbered lines on the baselines of a flow). The xts-only
// switches (grid, gridallocation, objects, hyphenation) are grid-layout
// features without an HTML pipeline equivalent.
func applyTraces(fe *frontend.Document, cb *htmlbag.CSSBuilder, names []string) {
	for _, name := range names {
		switch strings.ToLower(name) {
		case "boxmodel":
			cb.TraceBoxModel = true
		case "linegrid":
			cb.TraceLineGrid = true
		case "hboxes":
			fe.Doc.SetVTrace(document.VTraceHBoxes)
		case "hyperlinks":
			fe.Doc.SetVTrace(document.VTraceHyperlinks)
		case "dests":
			fe.Doc.SetVTrace(document.VTraceDest)
		default:
			slog.Warn("Unknown trace switch", "value", name, "known", "boxmodel, dests, hboxes, hyperlinks, linegrid")
		}
	}
}

// renderHTMLToPDF is the shared core for both Markdown and HTML
// paths. The caller has already loaded the companion Lua file, fired
// document_start / content_ready, and (for Markdown) run any {lua}
// blocks. Both paths share the built-in default stylesheet
// (defaultcss.go) plus front-matter papersize / css; the document's
// own <style>/<link> layers on top and the page is initialised
// lazily so inline @page rules take effect. extraCSS is loaded
// between the default stylesheet and the author layers; the Markdown
// path passes markdownOutlineCSS and markdownFootnoteCSS, the HTML path
// passes "".
func renderHTMLToPDF(l *lua.State, htmlStr, baseDir, outputFilename, auxPath string, fm Frontmatter, opts Options, extraCSS string, oldAux map[string]any, pkgs []Package) (changed bool, hash string, err error) {
	fe, err := frontend.New(outputFilename)
	if err != nil {
		return false, "", fmt.Errorf("%w: creating document: %s", errkind.Typeset, err.Error())
	}
	// frontend.New creates the file, so a failed run would leave the start
	// of a PDF behind. A file at the output path means the run went through.
	defer func() {
		if err != nil {
			os.Remove(outputFilename)
		}
	}()
	if !opts.SourceDateEpoch.IsZero() {
		// Override the library-level SOURCE_DATE_EPOCH default
		// (boxesandglue/frontend.New reads the env directly) with the
		// CLI flag --source-date-epoch or an explicit programmatic
		// caller value. SuppressInfo swaps the XMP DocumentID /
		// InstanceID UUIDs for stable hardcoded values; the InfoDict
		// CreationDate is written by the document Finish path from
		// Doc.CreationDate; the trailer /ID is an MD5 of the xref
		// byte content and falls out deterministically.
		t := opts.SourceDateEpoch.UTC()
		fe.Doc.CreationDate = t
		fe.Doc.SuppressInfo = true
	}
	if fm.Title != "" {
		fe.Doc.Title = fm.Title
	}
	if fm.Author != "" {
		fe.Doc.Author = fm.Author
	}
	// The --format CLI flag is a fallback: frontmatter (Markdown) and the
	// htmlbag.render options table (Lua) take precedence when they set a
	// format, but for plain HTML input — which has no frontmatter — the flag
	// is the only way to request a conformance level.
	if fm.Format == "" {
		fm.Format = opts.Format
	}
	if fm.Format != "" {
		// Frontmatter accepts a comma-separated list:
		//   format: PDF/A-3b, PDF/UA-1
		// composes both sub-conformances on the same document.
		f, err := document.ParseFormat(fm.Format)
		if err != nil {
			return false, "", fmt.Errorf("%w: frontmatter format: %s", errkind.Typeset, err.Error())
		}
		fe.Doc.Format = f
	}
	if err := applyAttachments(fe, baseDir, opts.SearchPath, fm.Attachments); err != nil {
		return false, "", fmt.Errorf("%w: applying attachments: %s", errkind.IO, err.Error())
	}
	if fm.Lang != "" {
		fe.Doc.DefaultLanguageTag = fm.Lang
		// Tags without a TeX pattern (Arabic/Hebrew/CJK/unknown)
		// resolve to a no-op hyphenator — safe to call unconditionally.
		if l, err := frontend.GetLanguage(fm.Lang); err == nil {
			fe.Doc.DefaultLanguage = l
		}
	}

	cssParser := htmlbag.NewCSSParserWithDefaults()
	if baseDir != "" {
		cssParser.PushDir(baseDir)
	}

	cb, err := htmlbag.New(fe, cssParser)
	if err != nil {
		return false, "", fmt.Errorf("%w: creating CSS builder: %s", errkind.Typeset, err.Error())
	}
	cb.ImageDir = baseDir
	applyTraces(fe, cb, append(splitExtensionNames(opts.Trace), fm.Trace...))
	// PDF bookmarks are emitted automatically by htmlbag. In Markdown mode
	// markdownOutlineCSS maps the heading levels with -bag-bookmark (h1 and
	// h2 share the top level); HTML mode keeps htmlbag's 1:1 nesting.
	if pages, ok := oldAux["_pages"].(float64); ok {
		cb.Counters["pages"] = int(pages)
	}
	if anchorsRaw, ok := oldAux["_anchors"].(map[string]any); ok {
		anchorPages := make(map[string]int, len(anchorsRaw))
		anchorTexts := make(map[string]string, len(anchorsRaw))
		anchorCounters := make(map[string]map[string][]int, len(anchorsRaw))
		for id, raw := range anchorsRaw {
			switch v := raw.(type) {
			case float64:
				// Legacy aux format: _anchors was just id → page.
				anchorPages[id] = int(v)
			case map[string]any:
				if p, ok := v["page"].(float64); ok {
					anchorPages[id] = int(p)
				}
				if t, ok := v["text"].(string); ok {
					anchorTexts[id] = t
				}
				if cs, ok := v["counters"].(map[string]any); ok {
					counters := make(map[string][]int, len(cs))
					for name, chainRaw := range cs {
						chain, ok := chainRaw.([]any)
						if !ok {
							continue
						}
						vals := make([]int, 0, len(chain))
						for _, cv := range chain {
							if f, ok := cv.(float64); ok {
								vals = append(vals, int(f))
							}
						}
						if len(vals) > 0 {
							counters[name] = vals
						}
					}
					if len(counters) > 0 {
						anchorCounters[id] = counters
					}
				}
			}
		}
		cb.SetAnchorPages(anchorPages)
		cb.SetAnchorTexts(anchorTexts)
		cb.SetAnchorCounters(anchorCounters)
	}

	// Install lifecycle callbacks. Must happen after CSSBuilder
	// creation so PageInfo is available to the pre_shipout hook.
	if cr := luafrontend.GetRegistry(); cr != nil {
		cr.SetCSSBuilder(cb)
		cr.InstallPreShipout(fe)
		cr.InstallPostElement()
		cr.InstallPageInit()
	}

	if err := cb.AddCSS(defaultCSS); err != nil {
		return false, "", fmt.Errorf("%w: adding default CSS: %s", errkind.Typeset, err.Error())
	}
	if extraCSS != "" {
		if err := cb.AddCSS(extraCSS); err != nil {
			return false, "", fmt.Errorf("%w: adding mode-specific CSS: %s", errkind.Typeset, err.Error())
		}
	}
	// Package stylesheets come before everything the document says
	// itself (papersize, css:, its own <style>), so the document can
	// override a package, and --css still comes last.
	for _, pkg := range pkgs {
		if pkg.CSS == "" {
			continue
		}
		if err := cb.ReadCSSFile(pkg.CSS); err != nil {
			return false, "", fmt.Errorf("%w: package %s: reading CSS file %s: %s", errkind.IO, pkg.Name, pkg.CSS, err.Error())
		}
	}
	if fm.Papersize != "" {
		pageSizeCSS := fmt.Sprintf("@page { size: %s; }", fm.Papersize)
		if err := cb.AddCSS(pageSizeCSS); err != nil {
			return false, "", fmt.Errorf("%w: applying papersize: %s", errkind.Typeset, err.Error())
		}
	}
	if fm.CSS != "" {
		cssPath, err := ResolveSourceFile(baseDir, opts.SearchPath, fm.CSS)
		if err != nil {
			return false, "", fmt.Errorf("css: %w", err)
		}
		if err := cb.ReadCSSFile(cssPath); err != nil {
			return false, "", fmt.Errorf("%w: reading CSS file %s: %s", errkind.IO, cssPath, err.Error())
		}
	}
	// --css comes after the stylesheets of the document, so it can change a
	// finished document: fm.CSS belongs to the document, the flag to the run.
	if opts.CSSFile != "" {
		if err := cb.ReadCSSFileAfterDocument(opts.CSSFile); err != nil {
			return false, "", fmt.Errorf("%w: reading CSS file %s: %s", errkind.IO, opts.CSSFile, err.Error())
		}
	}

	// No explicit InitPage here: HTMLToText parses the document's
	// <style>/<link> blocks, so @page rules from inline styles must be
	// known before the first page is created. The page is initialised
	// lazily (OutputPagesFromText, or a PageSize prime during the HTML
	// walk), with inline @page layering above the built-in default
	// stylesheet, front matter and --css. See glu#1.
	te, err := cb.HTMLToText(htmlStr)
	if err != nil {
		return false, "", fmt.Errorf("%w: HTML to text: %s", errkind.Typeset, err.Error())
	}
	if err := cb.OutputPagesFromText(te); err != nil {
		return false, "", fmt.Errorf("%w: outputting pages: %s", errkind.Typeset, err.Error())
	}
	if err := callbackError(); err != nil {
		return false, "", err
	}

	if err := fe.Finish(); err != nil {
		return false, "", fmt.Errorf("%w: finishing document: %s", errkind.Typeset, err.Error())
	}
	if err := callbackError(); err != nil {
		return false, "", err
	}
	if err := fireCallback("document_end"); err != nil {
		return false, "", fmt.Errorf("%w: document_end callback: %s", errkind.Lua, err.Error())
	}

	curAux := readAuxGlobal(l)
	curAux["_pages"] = len(fe.Doc.Pages)
	headings := make([]any, len(cb.Headings))
	for i, h := range cb.Headings {
		headings[i] = map[string]any{"level": h.Level, "text": h.Text, "page": h.Page}
	}
	curAux["_headings"] = headings
	anchors := make(map[string]any, len(cb.Anchors))
	for _, a := range cb.Anchors {
		if a.ID != "" && a.Page > 0 {
			entry := map[string]any{
				"page": a.Page,
				"text": a.Text,
			}
			if len(a.Counters) > 0 {
				entry["counters"] = a.Counters
			}
			anchors[a.ID] = entry
		}
	}
	curAux["_anchors"] = anchors

	curBytes, err := json.MarshalIndent(curAux, "", "  ")
	if err != nil {
		return false, "", fmt.Errorf("%w: marshalling aux: %s", errkind.IO, err.Error())
	}
	if err := os.WriteFile(auxPath, curBytes, 0644); err != nil {
		return false, "", fmt.Errorf("%w: writing aux file: %s", errkind.IO, err.Error())
	}
	changed = needsAnotherPass(oldAux, curAux, cb.PreviousPassReads(), ranUserLua(l))

	if opts.Result != nil {
		opts.Result.Pages = len(fe.Doc.Pages)
		opts.Result.Headings = append([]htmlbag.HeadingEntry(nil), cb.Headings...)
	}

	slog.Info("PDF written", "file", outputFilename, "pages", len(fe.Doc.Pages))
	return changed, hashAuxBytes(curBytes), nil
}
