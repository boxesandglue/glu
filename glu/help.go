package main

// helpCoda returns the long-form help text shown after the flag list
// by `glu --help`. Kept in a separate file so the option-parser
// boilerplate in main stays readable.
func helpCoda() string {
	return `
Usage: glu [options] <filename.lua|filename.md|filename.html>
       glu [options] --input-format md -o out.pdf -   (read from stdin)
       glu doctor                                     (environment checks)
       glu completion bash|zsh|fish                   (shell completion)
       glu init [TEMPLATE] [DIR]                      (scaffold a project)
       glu list [templates|packages]                  (what init and use: find)
       glu help NAME                                  (about a template or package)

EXAMPLES

  glu story.md
      Render story.md to story.pdf next to the input. Companion
      story.lua (if present) is loaded for callbacks.

  glu -o /tmp/build.pdf --max-passes 5 story.md
      Write the PDF to /tmp/build.pdf and the log to /tmp/build.log.
      Allow up to 5 aux iterations for forward-reference convergence.

  glu --safe untrusted.md
      Render with the Lua sandbox enabled. {lua} blocks cannot reach
      os, io, debug, or load arbitrary files.

  cat story.md | glu --input-format md -o out.pdf -
      Read Markdown from stdin.

  glu --input-format html -o - - < page.html > out.pdf
      Write the PDF to stdout. Log messages go to stderr, and no log or
      aux file is left behind. Not for --watch or a Lua script.

  glu --log-format json --log-file /var/log/glu.log story.md
      Write structured JSON logs for CI consumption.

  glu --manifest build.json story.md
      Write a JSON sidecar with pages, passes, duration, headings.

  glu --watch story.md
      Rebuild story.pdf whenever story.md, story.lua (if present), the
      --css file, the frontmatter css: file, or a file of a use:
      package changes. The list is
      computed once at watch start — editing 'css: a.css' to 'css:
      b.css' inside the frontmatter won't pick up b.css until next
      restart. Ctrl-C exits.

  GLUPATH=~/glu glu offer.md
      Look up the css: file, attachments, use: packages and require()d
      Lua modules next to offer.md first, then in ~/glu.
      'glu list' shows the templates and packages it finds there.

  glu help offer
      Show the template or package offer: where it is, its files and
      its documentation. A package documents itself with --- lines at
      the top of offer.lua (or a /** comment at the top of offer.css):
      the first line is the description 'glu list' shows.

  glu init report mydoc
      Scaffold a new glu project in ./mydoc using the 'report' template
      (index.md + style.css). Without a directory the files go into
      the current one. Run 'glu list templates' to see all templates.

  glu init offer
      Copy your own template offer from $GLUPATH: a directory
      templates/offer/ there or in one of its bundles. Its files ending in .tmpl run through Go
      text/template and lose the suffix; {{ date "de" }} inserts today
      as 3. Dezember 2026 ("en", "iso" or a Go layout such as
      "02.01.2006" also work). Other files are copied as they are.

  glu completion zsh > ~/.zfunc/_glu
      Generate shell completion. Supported: bash, zsh, fish.
      For bash:  glu completion bash > /etc/bash_completion.d/glu
      For fish:  glu completion fish > ~/.config/fish/completions/glu.fish

FRONTMATTER (Markdown mode, YAML between '---' lines)

  title:           document /Title
  author:          document /Author
  css:             extra CSS file (next to the document, then $GLUPATH)
  use:             packages: directories packages/<name>/ with <name>.css
                   and/or <name>.lua, next to the document or in $GLUPATH
  papersize:       e.g. 'a4', 'letter'
  format:          'PDF/UA' enables the accessibility pipeline
  lang:            BCP47 tag (drives /Lang and hyphenation defaults)
  highlight-style: chroma highlight name (default 'github')

AUX FILE

  Forward references (counter(pages), TOC entries, custom Lua state in
  the _aux global) live in <output>-aux.json. glu auto-reruns up to
  --max-passes times to converge. Oscillating runs (aux flips between
  two states) abort with exit code 6.

ENVIRONMENT

  GLUPATH          directories (separated like PATH) searched after the
                   document's own directory, like TEXINPUTS for TeX;
                   glu init looks there for templates before its own
  SOURCE_DATE_EPOCH  fixed PDF creation date (see --source-date-epoch)

EXIT CODES

  0  success
  1  generic / unknown error
  2  usage error (bad flags, missing arguments)
  3  io error (file not found, permission denied)
  4  lua error (syntax or runtime in a {lua} block or companion)
  5  typesetting error (boxesandglue or htmlbag failure)
  6  aux file did not converge after --max-passes

LIFECYCLE CALLBACKS (register from companion .lua via glu.frontend.add_callback)

  document_start    after companion .lua loads, before aux is read
  content_ready     after _aux/_toc are set, before {lua} blocks run
  page_init         each new page (post @page resolution)
  pre_shipout       each page about to be shipped to the PDF
  post_element      after each emitted block/inline element
  document_end      after fe.Finish; aux is then read back from Lua

See 'glu doctor' for environment diagnostics.
`
}
