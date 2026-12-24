package frontend

import (
	"github.com/boxesandglue/boxesandglue/backend/bag"
	"github.com/boxesandglue/boxesandglue/backend/node"
	"github.com/boxesandglue/htmlbag"
	"github.com/speedata/go-lua"
)

const elementInfoMetaTable = "ElementInfo"

// ElementInfo wraps an htmlbag.ElementEvent to expose element information
// to Lua callbacks.
type ElementInfo struct {
	event htmlbag.ElementEvent
}

func checkElementInfo(l *lua.State, index int) *ElementInfo {
	ud := lua.CheckUserData(l, index, elementInfoMetaTable)
	if ei, ok := ud.(*ElementInfo); ok {
		return ei
	}
	lua.Errorf(l, "ElementInfo expected")
	return nil
}

func elementInfoIndex(l *lua.State) int {
	ei := checkElementInfo(l, 1)
	key := lua.CheckString(l, 2)

	switch key {
	case "tag_name":
		l.PushString(ei.event.TagName)
		return 1
	case "text_content":
		l.PushString(ei.event.TextContent)
		return 1
	case "width":
		if ei.event.VList != nil {
			pushScaledPoint(l, ei.event.VList.Width)
			return 1
		}
	case "height":
		if ei.event.VList != nil {
			pushScaledPoint(l, ei.event.VList.Height)
			return 1
		}
	case "depth":
		if ei.event.VList != nil {
			pushScaledPoint(l, ei.event.VList.Depth)
			return 1
		}
	case "set_background":
		l.PushGoFunction(elementInfoSetBackground)
		return 1
	case "lines":
		l.PushGoFunction(elementInfoLines)
		return 1
	}

	l.PushNil()
	return 1
}

// elementInfoSetBackground inserts a background node behind the element's
// content using the negative-kern overlay technique:
//
//	Kern(dy) → bgNode → Kern(-dy-bgHeight) → original content
//
// The background is rendered first (behind), then the kern moves back up,
// so the original content is drawn on top. The optional dx and dy move the
// background right and down from the element's top left corner; negative
// values let it reach out of the element, as a highlighter does.
// Accepts SVGNode or VList as the background argument.
func elementInfoSetBackground(l *lua.State) int {
	ei := checkElementInfo(l, 1)
	vl := ei.event.VList
	if vl == nil || vl.List == nil {
		return 0
	}

	var bgNode node.Node
	var bgHeight bag.ScaledPoint

	if ud := lua.TestUserData(l, 2, svgNodeMetaTable); ud != nil {
		if v, ok := ud.(*SVGNode); ok {
			bgNode = v.Value
			bgHeight = v.Value.Height + v.Value.Depth
		}
	} else if ud := lua.TestUserData(l, 2, vlistMetaTable); ud != nil {
		if v, ok := ud.(*VList); ok {
			bgNode = v.Value
			bgHeight = v.Value.Height + v.Value.Depth
		}
	}

	if bgNode == nil {
		lua.Errorf(l, "set_background: SVGNode or VList expected")
		return 0
	}
	dx := optDimension(l, 3, 0)
	dy := optDimension(l, 4, 0)

	if dx != 0 {
		// A box in a vertical list moves right with ShiftX; wrap the
		// background so the caller's node stays as it is.
		wrap := node.Vpack(bgNode)
		wrap.ShiftX = dx
		bgNode = wrap
	}

	// Insert negative kern to compensate for background height
	k := node.NewKern()
	k.Kern = -bgHeight - dy

	// Prepend: [kern(dy)] → bgNode → kern(-dy-H) → original list content
	vl.List = node.InsertBefore(vl.List, vl.List, k)
	vl.List = node.InsertBefore(vl.List, vl.List, bgNode)
	if dy != 0 {
		down := node.NewKern()
		down.Kern = dy
		vl.List = node.InsertBefore(vl.List, vl.List, down)
	}

	return 0
}

// lineBox is the set text of one line of an element: where its first
// visible item starts and its last one ends, measured from the element's
// top left corner, with y at the line's baseline.
type lineBox struct {
	x, y, width, height, depth bag.ScaledPoint
}

// elementLines collects the lines of an element's VList. The line breaker
// has set the glue of each line, so the widths in the list are the widths
// on the page. Space before the first and after the last visible item (the
// left and right skip of a centered or right aligned line, the fill at the
// end of a paragraph) is not part of the line box. Boxes inside the VList,
// from padding or borders for example, are searched for lines too.
func elementLines(vl *node.VList) []lineBox {
	var lines []lineBox
	var walkV func(head node.Node, x, y bag.ScaledPoint)
	var walkH func(hl *node.HList, x, baseline bag.ScaledPoint)
	walkV = func(head node.Node, x, y bag.ScaledPoint) {
		for n := head; n != nil; n = n.Next() {
			switch t := n.(type) {
			case *node.HList:
				walkH(t, x+t.ShiftX, y+t.Height-t.Shift)
				y += t.Height + t.Depth
			case *node.VList:
				walkV(t.List, x+t.ShiftX, y-t.Shift)
				y += t.Height + t.Depth
			case *node.Glue:
				y += t.Width
			case *node.Kern:
				y += t.Kern
			case *node.Rule:
				y += t.Height + t.Depth
			case *node.Image:
				y += t.Height
			}
		}
	}
	walkH = func(hl *node.HList, x, baseline bag.ScaledPoint) {
		start, end := bag.ScaledPoint(0), bag.ScaledPoint(0)
		found := false
		pos := x
		for n := hl.List; n != nil; n = n.Next() {
			var w bag.ScaledPoint
			visible := false
			switch t := n.(type) {
			case *node.Glyph:
				w, visible = t.Width, true
			case *node.Glue:
				w = t.Width
				visible = t.Leader != nil
			case *node.Kern:
				w = t.Kern
			case *node.HList:
				w, visible = t.Width, true
			case *node.VList:
				// A box in a line, or the content of a box that wraps
				// a whole block: search it for lines of its own.
				walkV(t.List, pos+t.ShiftX, baseline-t.Height-t.Shift)
				w, visible = t.Width, true
			case *node.Rule:
				w, visible = t.Width, !t.Hide
			case *node.Image:
				w, visible = t.Width, true
			}
			if visible {
				if !found {
					start = pos
					found = true
				}
				end = pos + w
			}
			pos += w
		}
		if found && hasGlyph(hl.List) {
			lines = append(lines, lineBox{x: start, y: baseline, width: end - start, height: hl.Height, depth: hl.Depth})
		}
	}
	walkV(vl.List, 0, 0)
	return lines
}

// hasGlyph reports whether a horizontal list holds text at its top level,
// which tells a line from a box that only wraps other boxes.
func hasGlyph(head node.Node) bool {
	for n := head; n != nil; n = n.Next() {
		if _, ok := n.(*node.Glyph); ok {
			return true
		}
	}
	return false
}

// elementInfoLines returns the lines of the element as an array of tables
// with x, y, width, height and depth: element:lines().
func elementInfoLines(l *lua.State) int {
	ei := checkElementInfo(l, 1)
	l.NewTable()
	if ei.event.VList == nil {
		return 1
	}
	for i, lb := range elementLines(ei.event.VList) {
		l.NewTable()
		for _, f := range []struct {
			key string
			val bag.ScaledPoint
		}{{"x", lb.x}, {"y", lb.y}, {"width", lb.width}, {"height", lb.height}, {"depth", lb.depth}} {
			pushScaledPoint(l, f.val)
			l.SetField(-2, f.key)
		}
		l.RawSetInt(-2, i+1)
	}
	return 1
}

func registerElementInfoMetaTable(l *lua.State) {
	lua.NewMetaTable(l, elementInfoMetaTable)
	lua.SetFunctions(l, []lua.RegistryFunction{
		{Name: "__index", Function: elementInfoIndex},
	}, 0)
	l.Pop(1)
}
