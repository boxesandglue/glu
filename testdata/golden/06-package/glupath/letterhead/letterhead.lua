-- The letterhead package. glu passes the package name and directory,
-- the options come from the front matter under the package name.
local name, dir = ...
local format = require("letterhead_format")
local options = _frontmatter[name] or {}

return {
  sender = function()
    return format.sender(options.company or "?", options.city or "?")
  end,
}
