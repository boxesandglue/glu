---@meta

-- LuaCATS type definitions for glu.markdown
-- Definitions for the Markdown text of a document

---@class glu.markdown
local markdown = {}

---Define the entity &name; for the Markdown text of the document. The value
---is HTML, or a function that gets the name and returns HTML for every use.
---A name the document defines replaces the HTML entity of that name; the
---frontmatter key entities wins over a definition here.
---@param name string A letter, then letters or digits
---@param value string|fun(name: string): string
function markdown.entity(name, value) end

return markdown
