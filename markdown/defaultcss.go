package markdown

// defaultCSS is the base stylesheet shared by the Markdown and HTML
// modes (loaded in renderHTMLToPDF, beneath front-matter css, --css
// and the document's own <style>/<link>). It sits on top of htmlbag's
// browser-like defaults (htmlbag.CSSdefaults) and repeats nothing that
// is already set there, such as bold headings, italic em or the
// monospace font of code.
//
// Every size follows the font size of the text: font sizes are in em
// of the parent, spacing in em of the element itself (which is what an
// em in a margin means in CSS). A document or package that sets
// body { font-size: 12pt } or html { font-size: 12pt } scales headings,
// code and spacing with it. Only the page margins and hairlines stay
// absolute.
const defaultCSS = `
@page {
	size: a4;
	margin: 2cm;
}

/* The base size goes on the root and is inherited, so that rem and the
   relative sizes below follow it whether a document changes html or
   body. */
html {
	font-size: 10pt;
}

body {
	line-height: 1.4;
}

/* Content rarely sets an explicit direction, so the base direction of
 * each paragraph is derived from its first strong character (CSS Writing
 * Modes 3 §2.2). unicode-bidi is not inherited, so it goes on the blocks
 * that hold the text. Applies to Markdown and HTML mode alike; a dir=
 * attribute or an explicit unicode-bidi declaration overrides it. */
p, div, li, dd, dt, h1, h2, h3, h4, h5, h6, blockquote, pre, td, th,
caption, figcaption {
	unicode-bidi: plaintext;
}

/* Sizes and spacing as factors of the 10pt text: h1 is 24pt with 18pt
   above and 12pt below. The margins are in em of the heading itself. */
h1 { font-size: 2.4em; margin: .75em 0 .5em; }
h2 { font-size: 1.8em; margin: .8em 0 .55em; }
h3 { font-size: 1.4em; margin: .85em 0 .55em; }
h4 { font-size: 1.2em; margin: .85em 0 .5em; }
h5 { font-size: 1em; margin: .8em 0 .4em; }
h6 { font-size: 1em; margin: .8em 0 .4em; font-style: italic; }

/* A heading of several lines is set tighter than the text, it is not
   hyphenated and stays with what follows. */
h1, h2, h3, h4, h5, h6 {
	line-height: 1.2;
	hyphens: manual;
	break-after: avoid;
}

p {
	margin: .6em 0;
}

/* Set off by the indent only: in italics an emphasis inside the quote
   would not show. */
blockquote {
	margin: .6em 2em;
}

/* Code is set a little smaller than the text around it, also in a
   heading. In a block the size goes on pre, so pre code must not
   reduce it a second time. :where() keeps that rule at the specificity
   of a plain code selector, so a document's code { font-size: … }
   still reaches code blocks. */
code {
	font-size: .9em;
}

pre {
	font-size: .9em;
	margin: .6em 0;
	padding: .6em;
	background-color: #f5f5f5;
}

:where(pre) code {
	font-size: 1em;
}

table {
	margin: .8em 0;
	border-collapse: collapse;
}

/* No rules, as in a browser: a document or package draws the lines it
   wants and does not have to take away a default one first. Header
   cells start at the same edge as the cells below them; a Markdown
   column alignment (:---:) still overrides this. */
th, td {
	padding: .2em .6em;
	line-height: 1.2;
}

th {
	text-align: start;
}

ul, ol {
	margin: .4em 0;
	padding-left: 2em;
}

li {
	margin: .2em 0;
}

/* Definition lists (on by default in Markdown) are spaced like
   paragraphs, the term is bold and the definition indented below it. */
dl {
	margin: .6em 0;
}

dt {
	font-weight: bold;
}

dd {
	margin: 0 0 .3em;
	padding-left: 2em;
}

hr {
	margin: 1.2em 0;
	border-top: 0.5pt solid #999999;
}

/* The footnotes extension collects all notes in an endnote block
   (div.footnotes) separated by an <hr>. Notes are set smaller, and the
   web-style backlink (↩, a glyph most text fonts lack) is hidden for
   print; re-enable it with .footnote-backref { display: inline; }. */
div.footnotes {
	font-size: 0.85em;
}

.footnote-backref {
	display: none;
}

/* An image keeps its natural size but never gets wider than the text
   column, as in a browser with the usual img { max-width: 100% }. */
img {
	max-width: 100%;
}
`

// markdownOutlineCSS is loaded on top of defaultCSS in Markdown mode only.
// It encodes the Markdown outline convention: "#" is usually the one-off
// document title and "##" the sections, so h1 and h2 share the top PDF
// bookmark level; deeper headings nest one rung per level and start
// collapsed. h1 keeps htmlbag's default level 1, so only h2+ need an
// explicit -bag-bookmark level. HTML (and the htmlbag Lua bridge, e.g.
// the XSL-FO walker) intentionally stays on htmlbag's neutral 1:1
// nesting: there the author chose the heading levels deliberately and
// the outline should mirror them.
const markdownOutlineCSS = `
h2 { -bag-bookmark: 1; }
h3 { -bag-bookmark: 2 closed; }
h4 { -bag-bookmark: 3 closed; }
h5 { -bag-bookmark: 4 closed; }
h6 { -bag-bookmark: 5 closed; }
`

// markdownFootnoteCSS is loaded on top of defaultCSS in Markdown mode only.
// A Markdown footnote becomes <span class="footnote"> at the place of its
// reference, which htmlbag sets at the foot of the page; the note is set
// as small as the endnotes. HTML keeps htmlbag's size for .footnote.
const markdownFootnoteCSS = `
span.footnote { font-size: 0.85em; }
`
