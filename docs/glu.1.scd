glu(1)

# NAME

glu - typesetting with boxes and glue

# SYNOPSIS

*glu* [_options_] _FILE_++
*glu* [_options_] *--input-format* _FMT_ *-o* _PDF_ *-*++
*glu* *doctor*++
*glu* *list* [*templates*|*packages*]++
*glu* *help* [_NAME_]++
*glu* *init* [_TEMPLATE_] [_DIR_]++
*glu* *completion* _bash_|_zsh_|_fish_

# DESCRIPTION

*glu* turns Markdown, HTML, or a Lua script into a PDF using the
boxesandglue typesetting library (a Go port of the TeX line breaking,
hyphenation, and font shaping algorithms). The CLI dispatches on the
input file's extension: *.md*, *.html*/*.htm*, or *.lua*.

Relative paths of images and stylesheets in a document refer to the
directory of the document, not to the working directory.

When invoked under a non-glu name via a symlink, *glu* runs the
adjacent _<basename>.lua_ script with all positional arguments
forwarded — see *MULTI-CALL BINARY*.

# OPTIONS

*-o*, *--output* _FILE_
	Write the PDF to _FILE_. The log file follows the same stem (so
	*-o /tmp/out.pdf* puts the log at */tmp/out.log* and the aux file
	at */tmp/out-aux.json*). Defaults to _<input>.pdf_ next to the input.

	*-* writes the PDF to stdout. Log messages and the output of
	*print()* in Lua then go to stderr, and there is no log file unless
	*--log-file* names one. The PDF and the aux file are kept in a
	temporary directory during the run, which is removed before the PDF
	is written, so *\_aux* starts empty every time. If the run fails,
	nothing is written, except with exit code 6, where the PDF of the
	last pass is. Incompatible with *--watch*, *--markdown*, *--html* and
	Lua input. For a file of that name, use *./-.pdf*.

*--max-passes* _N_
	Maximum aux convergence passes (default *3*). Set to *1* to disable
	auto-rerun. Oscillating aux content aborts with exit code 6 even if
	*N* hasn't been reached.

*--safe*
	Run Lua in a hardened sandbox: no *io*, *os*, *debug*, *load*,
	*dofile*, *loadfile*, no file-system searchers in *require()*.
	Defence-in-depth, not hermetic — see CAVEAT in safelua.go source.
	*GLUPATH* does not extend *package.path* in this mode; the Lua part
	of a package (see *PACKAGES*) still runs, inside the same sandbox.

*--log-file* _FILE_
	Override the log file path. Pass *-* to disable the log file
	entirely (console-only logging).

*--log-format* _text_|_json_
	Log output format. JSON emits one record per line (slog default
	shape), useful for CI ingestion. Default *text*.

*--loglevel* _LVL_
	*debug*, *info* (default), *warn*, or *error*.

*-q*, *--quiet*
	Suppress console output. Log file is still written unless
	*--log-file -* is also passed.

*--input-format* _md_|_html_|_lua_
	Required when reading from stdin (input *-*). Picks the pipeline
	used for the stdin payload; companion .lua files are *not* loaded
	for stdin input. Relative paths in the document are looked up in the
	working directory.

*--manifest* _FILE_
	Write a JSON sidecar with pages, passes, duration_ms, generated_at,
	and the list of headings. Schema is versioned (*schema_version*
	field) so consumers can pin.

*--template*
	Apply Go *text/template* expansion to the input before front-matter
	extraction. Markdown mode only.

*--css* _FILE_
	Additional CSS file loaded after defaultCSS and any front-matter
	CSS reference. Resolved against the process working directory
	(the front-matter *css:* reference, in contrast, resolves
	relative to the document, then in *GLUPATH*).

*--use* _LIST_
	Load the packages in _LIST_ (comma- or space-separated) after those
	of the front-matter *use:* key. The only way to load packages for
	HTML input; not allowed for a Lua script, which uses *require()*.
	See *PACKAGES*.

*--clean*
	Remove _<output>-aux.json_ before the first pass. Useful when an
	aux file from an earlier crashed run is poisoning the rerun loop.

*--markdown*
	Print the body after Lua-block expansion to stdout and exit (no
	PDF). Debug aid; Markdown mode only.

*--html*
	Print the goldmark-rendered HTML to stdout and exit (no PDF).
	Debug aid; Markdown mode only.

*--cpuprofile* _FILE_
	Write a Go pprof CPU profile to _FILE_.

*-w*, *--watch*
	Re-render the input whenever a watched file changes. The watch
	set is computed once at startup and contains: the input file,
	the companion _<stem>.lua_ (if present), the *--css* argument,
	the *css:* field from the Markdown frontmatter, and the CSS and Lua
	files of the packages from *use:* and *--use* (all looked up like
	the render path does it: next to the document, then in *GLUPATH*).
	Editing the frontmatter *css:* value to a different filename
	mid-session does not re-scan the watch set — restart *glu* in
	that case.

	Events are debounced (200 ms) and coalesced — bursts of editor
	saves collapse into a single rebuild. Errors during a rebuild
	are logged but never exit the loop. *Ctrl-C* exits.
	Incompatible with stdin input and with *--markdown* / *--html*
	debug modes, and with *-o -*.

*--as* _NAME_
	Override the multi-call name that is otherwise derived from the
	binary's basename. *--as glu* disables script dispatch (useful
	when running a renamed copy of the binary, e.g. _glu-nightly_);
	any other _NAME_ runs _NAME.lua_ as if the binary were invoked
	through a _NAME_ symlink. See *MULTI-CALL BINARY*.

*-v*, *--version*
	Print version and exit.

*-h*, *--help*
	Print help and exit.

# SUBCOMMANDS

*doctor*
	Print environment self-checks (build info, font directories,
	hyphenation patterns, optional external tools). Exit code is the
	number of FAILures; WARNings do not affect exit status.

*version*
	Same as *--version*.

*help* [_NAME_]
	Without _NAME_ the same as *--help*. With _NAME_, show the template
	or package _NAME_ as *glu init* and *use:* would find it from the
	current directory: its directory, its files, others of the same
	name that it hides, and its documentation (see *PACKAGES*). A name
	that is both a template and a package shows both.

*list* [*templates*|*packages*]
	List the templates and the packages, or only one of the two, with
	a one-line description and the directory. A template or package
	hidden by an earlier one of the same name is listed as such, one
	in two bundles of one *GLUPATH* directory as a conflict. Packages
	are looked up from the current directory, as for a document in it.

*init* [_TEMPLATE_] [_DIR_]
	Scaffold a new glu project from _TEMPLATE_ (default: *report*) in
	_DIR_ (default: current directory). Refuses to overwrite any
	existing file; then nothing is written. The built-in templates
	are *bare* (one _index.md_), *report* (_index.md_ + _style.css_),
	and *pdfua* (_index.md_ pre-configured for tagged-PDF/UA
	output).

	Your own templates live in *GLUPATH*: a directory
	_templates_/_name_/ in one of its entries or in one of their
	bundles (see *PACKAGES*) is the template _name_.
	The search path comes first, so it can override a built-in
	template. Files ending in _.tmpl_ run through Go text/template and
	lose the suffix; *{{ date "de" }}* inserts the current date as
	_3. Dezember 2026_, *"en"* as _December 3, 2026_, *"iso"* as
	_2026-12-03_, any other argument is a Go time layout such as
	*"02.01.2006"*. All other files are copied unchanged.

	*glu list templates* shows the templates. A template describes
	itself in a text/template comment at the very top of its main
	document, which must end in _.tmpl_ for that: the first line is
	the description *glu list* shows, the rest is what *glu help*
	adds. The comment disappears when the template is copied, and
	with *-}}* the line break after it too:

	```
	{{/* Offer on the company letterhead.

	   Needs the package letterhead. */ -}}
	---
	title: Offer
	```

	Without such a comment the description is the document's first
	level 1 heading, else its *title:* key.

*completion* _SHELL_
	Write a shell completion script to stdout. _SHELL_ is *bash*,
	*zsh*, or *fish*. Examples:

	```
	glu completion bash > /etc/bash_completion.d/glu
	glu completion zsh  > ~/.zfunc/_glu
	glu completion fish > ~/.config/fish/completions/glu.fish
	```

	Options that take a value (e.g. *-o*, *--css*) get file completion
	as a best-effort default since the parser has no knowledge of the
	value's semantics.

# FRONTMATTER

Markdown mode reads YAML front matter between two *---* lines:

[[ *key*
:[ *meaning*
|  title
:  document /Title
|  author
:  document /Author
|  css
:  extra CSS file path, resolved relative to the document, then in
   *GLUPATH*
|  use
:  packages to load, a list or a comma-separated string, see _PACKAGES_
|  papersize
:  e.g. *a4*, *letter*
|  format
:  *PDF/UA* enables tagged-PDF + StructTreeRoot pipeline
|  lang
:  BCP47 tag — /Lang + hyphenation default
|  highlight-style
:  chroma highlight name (default *github*)
|  extensions
:  Markdown extension list, see _MARKDOWN EXTENSIONS_
|  footnotes
:  *page* (default) sets each note at the foot of its page, *end*
   collects the notes at the end of the document
|  math
:  *true* is the legacy spelling of *extensions: tex_math_dollars*
|  attachments
:  list of files to embed, each with _file_ and optional _name_,
   _description_, _mimetype_, _afrelationship_ (default *Alternative*);
   _file_ resolves like *css*
|  entities
:  mapping of entity names to HTML: *thinspace: "&#x202F;"* makes
   *&thinspace;* in the text a narrow no-break space; Lua defines them
   with *require("glu.markdown").entity(name, value)*, value a string
   or a function; the frontmatter wins

# MARKDOWN EXTENSIONS

Optional Markdown syntax is switched through the *extensions:*
frontmatter key. It takes extension names (pandoc spelling) as a
comma-separated value or a YAML list; a leading *-* disables a
default-enabled extension:

```
extensions: smart, auto_identifiers, -footnotes
```

[[ *name*
:[ *default*
:< *meaning*
|  fenced_divs
:  on
:  *::: {.class lang=en}* ... *:::* wraps blocks in a div; a bare word
   is a class shorthand (*::: warning*). Closing fences close the
   innermost open div, so divs nest.
|  bracketed_spans
:  on
:  *[inline text]{.class lang=en}* becomes a span with attributes,
   e.g. for language changes or styling mid-paragraph.
|  footnotes
:  on
:  *[^1]* references with *[^1]: text* definitions; notes are set
   at the foot of the page, or at the end with *footnotes: end*.
|  definition_lists
:  on
:  a *: definition* line after a term paragraph builds dl/dt/dd.
|  table_captions
:  on
:  a paragraph starting with *Table:* or *:* directly after or before
   a pipe table becomes its caption, set above the table. Attributes
   on the caption paragraph go to the table.
|  smart
:  off
:  typographic quotes, dashes (*--*, *---*) and ellipsis. With
   *lang: de\** German quotation marks are used.
|  auto_identifiers
:  off
:  headings without an explicit *{#id}* get one derived from their
   text (pandoc algorithm, non-ASCII letters survive), enabling
   *[link](#section-title)* cross-references.
|  tex_math_dollars
:  off
:  *$...$* inline and *$$...$$* display math rendered via MathML.
|  superscript
:  off
:  *2^10^* becomes a superscript; no spaces between the carets.
|  subscript
:  off
:  *H~2~O* becomes a subscript; no spaces between the tildes,
   *~~text~~* stays strikethrough.

The defaults are chosen so that existing documents render unchanged:
default-on extensions use syntax that plain documents cannot contain,
while *smart*, *superscript* and *subscript* alter regular text and
*auto_identifiers* the identifier set, so they are opt-in.

A *lang=* attribute on a div (or any block element) switches the
hyphenation language for its content; in PDF/UA mode the switch is also
declared as _/Lang_ on the element's structure tag, so assistive
technology reads the section in the right language.

# COMPANION SCRIPTS

For input _foo.md_ or _foo.html_, *glu* loads _foo.lua_ before running
the pipeline. The companion script typically registers lifecycle
callbacks via *glu.frontend.add_callback*. Stdin inputs have no
companion script (the temp filename never matches).

# PACKAGES

A package combines styling and Lua for reuse across documents, like a
LaTeX package. It is a directory _packages/<name>/_ holding
_<name>.css_, _<name>.lua_ or both, plus whatever those files refer
to. *use: offer* (or *--use offer*) looks for _packages/offer/_ next to
the document, then in each *GLUPATH* directory in order; the first
match wins, so a local copy overrides a shared one. An unknown package
is an IO error that names every directory searched.

A *GLUPATH* directory holds _packages/_, _templates/_ (for *glu init*)
and _bundles/_. A bundle _bundles/<name>/_ has _packages/_ and
_templates/_ of its own and ships what belongs together, such as a
letterhead package with templates for offers and invoices.
Bundles are searched after the directory's own _packages/_ and
_templates/_; two bundles of one directory with the same package or
template are an IO error naming both.

A bundle describes itself in _glu-bundle.yaml_ at its top: *name*,
*version*, *summary*, *authors*, *license* (an SPDX identifier),
*glu* (the oldest glu release it works with, such as _0.0.68_),
*keywords*, *example* and *repository* (where the bundle lives).
Every key is optional, unknown keys are ignored. *glu help* shows
version, license, glu release and repository, *glu doctor* the
version. A bundle that needs a newer glu gets a warning
there, when a document loads one of its packages and when *glu init*
copies one of its templates. A glu without a release number (built
from source) does not compare.

The stylesheet loads after glu's default CSS and before everything of
the document (*papersize*, *css:*, the document's own styles), so the
document overrides the package; *--css* still comes last. *@import*
and *url()* inside it resolve next to the stylesheet.

The Lua file runs before the companion script, like a module that
*require()* loads: it receives the package name and directory as
*...*, and its return value becomes the global *offer* and
*package.loaded["offer"]*, so the document reaches it as
*{= offer.title() =}* or *require("offer")*.
The file runs with an environment of its own: globals assigned without
*local* stay inside the package, the return value is all it exports.
A document that wants short names sets them itself, for example
*title = offer.title* in the companion script. The name of a package
with a Lua file must be a Lua identifier and must not be a global or a
module that exists already (*string*, *os*, *hobby*); either is a
usage error. Package names are case-sensitive on every system.

*require()* in a package finds the package's own modules first: _a.b_
is _a/b.lua_ or _a/b/init.lua_ in the package directory. They run in
the package's environment, also under *--safe*, and neither other
packages nor the document see them, so two packages can both have a
_util.lua_. Every other name goes to the global *require()*.

Options go in the front matter under the package name and are read
from *\_frontmatter.offer*.

A package documents itself in a doc comment at the top of
_<name>.lua_: the lines starting with *---*, as for LDoc and the Lua
language server. The first line is the description *glu list* shows,
the rest is what *glu help* adds, written in Markdown (headings with
*##*, fenced code blocks), which reads well in a terminal and can be
typeset. Without one glu takes a comment
starting with */\*\** at the top of _<name>.css_. Blank lines may come
before the comment, nothing else.

*glu list packages* shows the packages, *glu help offer* the
documentation of one. *glu doctor* lists the packages, templates and
bundles of each *GLUPATH* directory.

# AUX FILE AND AUTO-RERUN

Forward references (page counts, headings, custom Lua state in the
*_aux* global) are persisted to _<output>-aux.json_. Each run:

. reads the previous run's aux into _aux*/*_toc;
. runs the pipeline;
. writes the new aux back.

*glu* re-runs the pipeline with a fresh Lua state only when something
the pass read has changed: the page count if *counter(pages)* was used,
or an anchor that *target-counter()* or *target-text()* looked up. When
user Lua ran (a companion script, a {lua} block or an inline
expression), any change of the aux data counts, since the script may
have read all of it. A document that uses none of these is done after
one pass, also when it had no aux file yet. Up to *--max-passes*
iterations are attempted. Cycle detection: if aux content (SHA prefix)
repeats, abort early with exit code 6.

# LIFECYCLE CALLBACKS

Register via *glu.frontend.add_callback(name, fn)* in a companion or
.lua entry script:

[[ *event*
:[ *fires*
|  document_start
:  after companion .lua loads, before aux is read
|  content_ready
:  after _aux/_toc set, before {lua} blocks run
|  page_init
:  each new page after @page resolution
|  pre_shipout
:  each page right before PDF shipout
|  post_element
:  after each emitted block/inline element
|  document_end
:  after fe.Finish; aux is then read back from Lua

# MULTI-CALL BINARY

When *glu*'s basename is not literally "glu" (typically reached via a
symlink; a Windows _.exe_ suffix is ignored), *glu* searches for
_<basename>.lua_ in:

. the current working directory;
. the directory of the symlink (*os.Args[0]*).

The first match is run with all positional arguments forwarded.
Flags that *glu* owns are still parsed first.

*--as* _NAME_ overrides the detected basename in both directions:
*--as glu* turns a renamed binary back into plain *glu*, and
*--as report* dispatches to _report.lua_ without a symlink. The
latter is handy on Windows, where creating symlinks requires
elevated rights; a wrapper script passing *--as* does the job.

# EXIT CODES

[[ *code*
:[ *meaning*
|  0
:  success
|  1
:  generic / unknown error
|  2
:  usage (bad flags, missing arguments)
|  3
:  io (file not found, permission denied)
|  4
:  lua (syntax or runtime in {lua} or companion)
|  5
:  typesetting (boxesandglue / htmlbag failure)
|  6
:  aux file did not converge after --max-passes

# FILES

_<input>.lua_
	Companion Lua script auto-loaded for Markdown/HTML inputs.

_packages/<name>/<name>.css_, _packages/<name>/<name>.lua_
	A package, next to the document, in a *GLUPATH* directory or in
	one of its bundles.

_templates/<name>/_
	A template for *glu init*, in a *GLUPATH* directory or one of its
	bundles.

_bundles/<name>/_
	A bundle in a *GLUPATH* directory, with _packages/_ and
	_templates/_ of its own.

_bundles/<name>/glu-bundle.yaml_
	Name, version, license and the glu release a bundle needs.

_<output>-aux.json_
	Persisted aux/_toc state for forward-reference convergence.

_<output>.log_
	Transcript of the run. Override with *--log-file* or disable with
	*--log-file -*.

# ENVIRONMENT

*GLUPATH*
	Directories, separated like *PATH*, searched after the document's
	own directory for the *css:* file, attachments and packages, like
	*TEXINPUTS* for TeX. Outside *--safe* each directory also goes in
	front of *package.path* (_dir/?.lua_ and _dir/?/init.lua_), so
	*require()* finds modules there. Relative entries resolve against
	the working directory at startup. *glu init* looks there for
	templates (_templates_/_name_/, also in bundles) before its
	built-in ones.

*LUA_PATH*
	The standard Lua module path; it stays behind the *GLUPATH*
	entries in *package.path*.

*SOURCE_DATE_EPOCH*
	Fixed PDF creation date, as with *--source-date-epoch*.

*GOMAXPROCS*, *GOGC*
	Standard Go runtime knobs. boxesandglue is largely single-threaded
	for now; tuning *GOGC* (default 100) up may reduce GC pressure on
	large documents.

# SEE ALSO

*boxesandglue.dev/glu* for the full documentation and the Lua API
reference.

# AUTHORS

Patrick Gundlach and contributors. *glu* is part of the boxesandglue
ecosystem (boxesandglue.dev).
