package markdown

import (
	"strings"
	"testing"
)

// element:lines() gives the set text of each line, not the full measure of
// the block: a highlighter behind a heading needs where the text is.
func TestElementLines(t *testing.T) {
	doc := `<!DOCTYPE html><html><head><style>
h1 { text-align: center }
h3 { text-align: right }
</style></head><body>
<h1>Center</h1>
<h2>Left</h2>
<h3>Right</h3>
<h4>A heading that is long enough to wrap onto a second line in this measure, ` + strings.Repeat("and more words ", 6) + `</h4>
</body></html>`
	companion := `local frontend = require("glu.frontend")
local function check(cond, msg)
    if not cond then error(msg, 2) end
end
local seen = 0
frontend.add_callback("post_element", "lines", function(el)
    if el.tag_name:match("^h%d$") then seen = seen + 1 end
    local lines = el:lines()
    local W = el.width.pt
    if el.tag_name == "h1" then
        check(#lines == 1, "h1: want one line, got " .. #lines)
        local l = lines[1]
        check(l.width.pt > 10 and l.width.pt < W / 2, "h1: width " .. l.width.pt)
        local left, right = l.x.pt, W - l.x.pt - l.width.pt
        check(math.abs(left - right) < 1, "h1: not centered: " .. left .. " " .. right)
    elseif el.tag_name == "h2" then
        local l = lines[1]
        check(l.x.pt < 1, "h2: x " .. l.x.pt)
        check(l.width.pt < W / 2, "h2: width " .. l.width.pt)
        check(math.abs(l.y.pt - l.height.pt) < 0.01, "h2: baseline " .. l.y.pt .. " height " .. l.height.pt)
    elseif el.tag_name == "h3" then
        local l = lines[1]
        check(math.abs(l.x.pt + l.width.pt - W) < 1, "h3: not flush right: " .. l.x.pt + l.width.pt .. " " .. W)
    elseif el.tag_name == "h4" then
        check(#lines == 2, "h4: want two lines, got " .. #lines)
        check(lines[2].y.pt > lines[1].y.pt, "h4: second line not below the first")
        check(lines[2].width.pt < lines[1].width.pt, "h4: last line not shorter")
    end
end)
frontend.add_callback("pre_shipout", "seen", function()
    check(seen == 4, "saw " .. seen .. " headings, want 4")
end)
`
	err, hasPDF := renderWithCompanion(t, ".html", doc, companion)
	if err != nil {
		t.Fatal(err)
	}
	if !hasPDF {
		t.Fatal("no PDF")
	}
}
