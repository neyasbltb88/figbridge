package pptxconv

import (
	"math"
	"sort"

	"github.com/neyasbltb88/figbridge/internal/htmlconv"
)

func nodeBox(n *htmlconv.Node) (x, y, w, h float64) {
	if n == nil || n.Props == nil {
		return 0, 0, 0, 0
	}
	x, _ = n.Props["x"].(float64)
	y, _ = n.Props["y"].(float64)
	w, _ = n.Props["width"].(float64)
	h, _ = n.Props["height"].(float64)
	return x, y, w, h
}

// groupSlideContainers converts flat background rectangles into autoLayout buttons/pills
// or parent frames when they cleanly contain following sibling nodes in z-order.
func groupSlideContainers(node *htmlconv.Node) {
	if node == nil || len(node.Children) == 0 {
		return
	}

	for {
		cands := collectRectCandidates(node.Children)
		if len(cands) == 0 {
			break
		}
		merged := false
		for _, r := range cands {
			ri := indexOfNode(node.Children, r)
			if ri < 0 {
				continue
			}
			contained := findSafeContained(node.Children, ri, r)
			if len(contained) == 0 {
				continue
			}
			if tryConvertToAutoLayout(node, r, contained) || tryConvertToFrame(node, r, contained) {
				merged = true
				break
			}
		}
		if !merged {
			break
		}
	}

	for _, ch := range node.Children {
		if ch.Type == "frame" && len(ch.Children) > 0 {
			groupSlideContainers(ch)
		}
	}
}

func collectRectCandidates(children []*htmlconv.Node) []*htmlconv.Node {
	var out []*htmlconv.Node
	for _, ch := range children {
		if ch.Type != "rectangle" {
			continue
		}
		_, _, w, h := nodeBox(ch)
		if w <= 4 || h <= 4 {
			continue
		}
		if rot, _ := ch.Props["rotation"].(float64); rot != 0 {
			continue
		}
		if vis, ok := ch.Props["visible"].(bool); ok && !vis {
			continue
		}
		if !hasRectFillOrStroke(ch) {
			continue
		}
		out = append(out, ch)
	}
	sort.SliceStable(out, func(i, j int) bool {
		_, _, wi, hi := nodeBox(out[i])
		_, _, wj, hj := nodeBox(out[j])
		return wi*hi < wj*hj
	})
	return out
}

func hasRectFillOrStroke(n *htmlconv.Node) bool {
	if fc, _ := n.Props["fillColor"].(string); fc != "" && fc != "none" {
		return true
	}
	if sc, _ := n.Props["strokeColor"].(string); sc != "" && sc != "none" {
		return true
	}
	return false
}

func indexOfNode(list []*htmlconv.Node, target *htmlconv.Node) int {
	for i, n := range list {
		if n == target {
			return i
		}
	}
	return -1
}

func isContainedIn(inner, outer *htmlconv.Node) bool {
	const tol = 2.0
	ix, iy, iw, ih := nodeBox(inner)
	ox, oy, ow, oh := nodeBox(outer)
	return ix >= ox-tol &&
		iy >= oy-tol &&
		ix+iw <= ox+ow+tol &&
		iy+ih <= oy+oh+tol
}

func boxesOverlap(a, b *htmlconv.Node) bool {
	ax, ay, aw, ah := nodeBox(a)
	bx, by, bw, bh := nodeBox(b)
	return ax < bx+bw && ax+aw > bx && ay < by+bh && ay+ah > by
}

func findSafeContained(children []*htmlconv.Node, ri int, r *htmlconv.Node) []*htmlconv.Node {
	var contained []*htmlconv.Node
	var nonContained []*htmlconv.Node
	for j := ri + 1; j < len(children); j++ {
		ch := children[j]
		if isContainedIn(ch, r) {
			blocked := false
			for _, prev := range nonContained {
				if boxesOverlap(prev, ch) {
					blocked = true
					break
				}
			}
			if !blocked {
				contained = append(contained, ch)
				continue
			}
		}
		nonContained = append(nonContained, ch)
	}
	return contained
}

func tryConvertToAutoLayout(parent, r *htmlconv.Node, contained []*htmlconv.Node) bool {
	rx, _, rw, rh := nodeBox(r)

	if len(contained) == 1 && contained[0].Type == "text" {
		t := contained[0]
		tx, _, tw, th := nodeBox(t)
		if rh > 3*th+48 && tw < rw-4 {
			return false
		}
		r.Type = "autoLayout"
		r.Props["layoutMode"] = "HORIZONTAL"
		r.Props["counterAxisAlignItems"] = "CENTER"
		alignH, _ := t.Props["textAlignHorizontal"].(string)
		if alignH == "CENTER" || math.Abs((tx+tw/2)-(rx+rw/2)) <= 4 {
			r.Props["primaryAxisAlignItems"] = "CENTER"
		} else if padL := math.Max(0, round2(tx-rx)); padL > 0 {
			r.Props["paddingLeft"] = padL
		}
		delete(t.Props, "x")
		delete(t.Props, "y")
		r.Children = append(r.Children, t)
		removeChildren(parent, contained)
		return true
	}

	if len(contained) == 2 {
		var icon, txt *htmlconv.Node
		for _, ch := range contained {
			_, _, cw, chH := nodeBox(ch)
			switch {
			case ch.Type == "text" && txt == nil:
				txt = ch
			case (ch.Type == "svg" || ch.Type == "frame") && cw <= rh+4 && chH <= rh+4 && icon == nil:
				icon = ch
			}
		}
		if icon == nil || txt == nil {
			return false
		}
		first, second := icon, txt
		fx, fy, fw, fh := nodeBox(first)
		sx, sy, sw, sh := nodeBox(second)
		if sx < fx {
			first, second = second, first
			fx, fy, fw, fh = nodeBox(first)
			sx, sy, sw, sh = nodeBox(second)
		}
		if fx+fw > sx+4 {
			return false
		}
		if math.Abs((fy+fh/2)-(sy+sh/2)) > rh/2+4 {
			return false
		}

		r.Type = "autoLayout"
		r.Props["layoutMode"] = "HORIZONTAL"
		r.Props["counterAxisAlignItems"] = "CENTER"
		padL := math.Max(0, round2(fx-rx))
		padR := math.Max(0, round2((rx+rw)-(sx+sw)))
		gap := math.Max(0, round2(sx-(fx+fw)))
		r.Props["padding"] = []float64{0, padR, 0, padL}
		r.Props["itemSpacing"] = gap

		delete(first.Props, "x")
		delete(first.Props, "y")
		delete(second.Props, "x")
		delete(second.Props, "y")
		r.Children = append(r.Children, first, second)
		removeChildren(parent, contained)
		return true
	}

	return false
}

func tryConvertToFrame(parent, r *htmlconv.Node, contained []*htmlconv.Node) bool {
	if len(contained) < 2 {
		return false
	}
	rx, ry, _, _ := nodeBox(r)
	r.Type = "frame"
	r.Props["clipsContent"] = false
	for _, ch := range contained {
		cx, cy, cw, chH := nodeBox(ch)
		lx := round2(cx - rx)
		ly := round2(cy - ry)
		ch.Props["x"] = lx
		ch.Props["y"] = ly
		ch.SetBox(lx, ly, cw, chH)
		r.Children = append(r.Children, ch)
	}
	removeChildren(parent, contained)
	return true
}

func removeChildren(parent *htmlconv.Node, toRemove []*htmlconv.Node) {
	drop := make(map[*htmlconv.Node]bool, len(toRemove))
	for _, n := range toRemove {
		drop[n] = true
	}
	kept := parent.Children[:0]
	for _, ch := range parent.Children {
		if !drop[ch] {
			kept = append(kept, ch)
		}
	}
	parent.Children = kept
}
