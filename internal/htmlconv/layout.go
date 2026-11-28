package htmlconv

import (
	"math"
	"sort"
	"strings"
)

// Auto-layout from the browser's geometry. CSS says which direction and alignment to try first;
// the positions decide: spacing and padding are measured, uneven gaps become spacers, and the
// result is simulated the way Figma lays it out. When the simulation is off by more than tol
// anywhere, the frame keeps no auto-layout and its children are placed by coordinates.

type span struct{ a0, a1, b0, b1 float64 } // main start/end, cross start/end

type stack struct {
	horizontal bool
	wrap       bool
	primary    string
	counter    string
	spacing    float64
	rowGap     float64
	pad        [4]float64 // top right bottom left
	spacers    []spacerAt
	hugMain    bool
	hugCross   bool
	fillMain   []bool
	fillCross  []bool
	textWidth  []float64 // wrapping texts stretched to the content width (0: unchanged)
}

type spacerAt struct {
	after int // index of the flow child it follows
	size  float64
	grow  bool
}

func (c *converter) layout(n *Node, b *Box, pad [4]float64) {
	s := b.S
	var flow, below, above []*Node
	for _, k := range n.Children {
		switch {
		case !k.abs:
			flow = append(flow, k)
		case k.z < 0:
			below = append(below, k)
		default:
			above = append(above, k)
		}
	}
	display := s["display"]
	flex := strings.HasSuffix(display, "flex")
	if flex && strings.HasSuffix(s["flexDirection"], "-reverse") {
		for i, j := 0, len(flow)-1; i < j; i, j = i+1, j-1 {
			flow[i], flow[j] = flow[j], flow[i]
		}
	}
	order := func(mid []*Node) []*Node {
		out := append([]*Node{}, below...)
		out = append(out, mid...)
		return append(out, above...)
	}
	if len(flow) == 0 {
		n.Type = "frame"
		n.Children = order(nil)
		return
	}

	type try struct {
		horizontal, wrap bool
	}
	var tries []try
	switch {
	case flex:
		h := !strings.HasPrefix(s["flexDirection"], "column")
		tries = []try{{h, false}}
		if strings.HasPrefix(s["flexWrap"], "wrap") && h {
			tries = append(tries, try{true, true})
		}
		tries = append(tries, try{!h, false})
	default:
		tries = []try{{false, false}, {true, false}, {true, true}}
	}

	var reasons []string
	for _, t := range tries {
		var st *stack
		var why string
		if t.wrap {
			st, why = c.wrapRows(n, flow, pad, s)
		} else {
			st, why = c.stackOf(n, flow, pad, s, t.horizontal, flex)
		}
		if st == nil {
			reasons = append(reasons, why)
			continue
		}
		if len(st.spacers) > 0 && !t.wrap && !st.spacers[0].grow {
			if f2, st2 := c.regroup(n, flow, pad, s, t.horizontal, flex, len(st.spacers)); st2 != nil {
				flow, st = f2, st2
			}
		}
		c.applyStack(n, flow, st)
		var mid []*Node
		next := 0
		for i, k := range flow {
			mid = append(mid, k)
			for next < len(st.spacers) && st.spacers[next].after == i {
				mid = append(mid, c.spacerNode(st.spacers[next], st.horizontal))
				next++
			}
		}
		n.Children = order(mid)
		return
	}
	n.Type = "frame"
	n.Children = order(flow)
	why := "children do not line up"
	if len(reasons) > 0 {
		why = reasons[0]
	}
	n.warns = append(n.warns, "no auto-layout ("+why+") — children placed by coordinates")
}

// regroup removes spacers by wrapping the longest run of evenly spaced children (a list between
// a heading and a button) in a nested stack of their own, when the outer stack then needs no
// more spacers than before.
func (c *converter) regroup(n *Node, flow []*Node, pad [4]float64, s map[string]string, horizontal, flex bool, spacers int) ([]*Node, *stack) {
	if len(flow) < 3 {
		return nil, nil
	}
	gaps := make([]float64, len(flow)-1)
	for i := range gaps {
		a, b := spanOf(flow[i], horizontal), spanOf(flow[i+1], horizontal)
		gaps[i] = b.a0 - a.a1
	}
	even := func(g []float64) bool {
		for _, base := range candidates(g, 0) {
			if sp, ok := spacersFor(g, base); ok && len(sp) == 0 {
				return true
			}
		}
		return false
	}
	// Maximal runs of even gaps, longest first; a run of gaps [a, b) groups children [a, b].
	// Runs of one gap (a pair) go last and the narrower gap first: a pair is worth grouping
	// only when it is the tight one and the grouping really removes a spacer.
	type run struct{ a, b int } // gap indexes [a, b): children a…b
	var runs []run
	for i := 0; i < len(gaps); {
		if !even(gaps[i : i+1]) {
			i++
			continue
		}
		j := i + 1
		for j < len(gaps) && even(gaps[i:j+1]) {
			j++
		}
		if j < len(gaps) || i > 0 { // a run of every gap means no spacers to remove
			runs = append(runs, run{i, j})
		}
		i = j
	}
	sort.SliceStable(runs, func(x, y int) bool {
		lx, ly := runs[x].b-runs[x].a, runs[y].b-runs[y].a
		if lx != ly {
			return lx > ly
		}
		return gaps[runs[x].a] < gaps[runs[y].a]
	})
	for _, r := range runs {
		g := c.group(flow[r.a:r.b+1], horizontal, s, flex)
		if g == nil {
			continue
		}
		f2 := append(append([]*Node{}, flow[:r.a]...), g)
		f2 = append(f2, flow[r.b+1:]...)
		st, _ := c.stackOf(n, f2, pad, s, horizontal, flex)
		if st == nil {
			continue
		}
		if r.b-r.a >= 2 {
			if len(st.spacers) > spacers {
				continue
			}
		} else if len(st.spacers) >= spacers {
			continue
		}
		return f2, st
	}
	return nil, nil
}

// group wraps children in a new stack of the same direction, laid out like any other.
func (c *converter) group(kids []*Node, horizontal bool, s map[string]string, flex bool) *Node {
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, k := range kids {
		x0, y0 = math.Min(x0, k.x), math.Min(y0, k.y)
		x1, y1 = math.Max(x1, k.x+k.w), math.Max(y1, k.y+k.h)
	}
	g := &Node{Type: "autoLayout", Name: "Group", Key: c.key("group"), Props: map[string]interface{}{}, x: x0, y: y0, w: x1 - x0, h: y1 - y0}
	inner := map[string]string{"alignItems": s["alignItems"]}
	st, _ := c.stackOf(g, kids, [4]float64{}, inner, horizontal, flex)
	if st == nil || len(st.spacers) > 0 {
		return nil
	}
	g.Children = kids
	c.applyStack(g, kids, st)
	return g
}

func (c *converter) spacerNode(sp spacerAt, horizontal bool) *Node {
	n := &Node{Type: "frame", Name: "Spacer", Key: c.key("spacer"), spacer: true, Props: map[string]interface{}{}}
	main, cross := "width", "height"
	sizing := "layoutSizingHorizontal"
	if !horizontal {
		main, cross = "height", "width"
		sizing = "layoutSizingVertical"
	}
	n.Props[cross] = 1.0
	if sp.grow {
		n.Props[sizing] = "FILL"
	} else {
		n.Props[main] = round2(sp.size)
	}
	return n
}

func spanOf(k *Node, horizontal bool) span {
	if horizontal {
		return span{k.x, k.x + k.w, k.y, k.y + k.h}
	}
	return span{k.y, k.y + k.h, k.x, k.x + k.w}
}

// content returns the main and cross extent of the content box.
func content(n *Node, pad [4]float64, horizontal bool) (cs, ce, xs, xe float64) {
	if horizontal {
		return n.x + pad[3], n.x + n.w - pad[1], n.y + pad[0], n.y + n.h - pad[2]
	}
	return n.y + pad[0], n.y + n.h - pad[2], n.x + pad[3], n.x + n.w - pad[1]
}

// padIndex: which entries of [top right bottom left] are main start/end and cross start/end.
func padIndex(horizontal bool) (ms, me, xs, xe int) {
	if horizontal {
		return 3, 1, 0, 2
	}
	return 0, 2, 3, 1
}

func grows(k *Node) bool { return k.item != nil && px(k.item["flexGrow"]) > 0 }

func (c *converter) stackOf(n *Node, flow []*Node, pad [4]float64, s map[string]string, horizontal, flex bool) (*stack, string) {
	cs, ce, xs, xe := content(n, pad, horizontal)
	spans := make([]span, len(flow))
	for i, k := range flow {
		spans[i] = spanOf(k, horizontal)
		if i > 0 && spans[i].a0 < spans[i-1].a1-tol {
			if horizontal {
				return nil, "children overlap or are not in one row"
			}
			return nil, "children overlap or are not in one column"
		}
	}
	st := &stack{horizontal: horizontal, pad: pad, fillMain: make([]bool, len(flow)), fillCross: make([]bool, len(flow)), textWidth: make([]float64, len(flow))}
	ms, me, pxs, pxe := padIndex(horizontal)
	last := len(flow) - 1
	lead, trail := spans[0].a0-cs, ce-spans[last].a1
	anyGrow := false
	for i, k := range flow {
		if flex && grows(k) {
			st.fillMain[i] = true
			anyGrow = true
		}
	}
	// Figma's FILL shares the free space equally: growing children of different sizes (flex: 2
	// beside flex: 1, different bases) keep their widths instead.
	var grown []float64
	for i := range flow {
		if st.fillMain[i] {
			grown = append(grown, spans[i].a1-spans[i].a0)
		}
	}
	for _, g := range grown {
		if math.Abs(g-grown[0]) > tol {
			for i := range st.fillMain {
				st.fillMain[i] = false
			}
			anyGrow = false
			break
		}
	}

	// Main axis.
	justify := s["justifyContent"]
	switch {
	case len(flow) > 1 && strings.HasPrefix(justify, "space-between") && lead <= tol && trail <= tol && !anyGrow:
		st.primary = "SPACE_BETWEEN"
		st.pad[ms] += math.Max(lead, 0)
		st.pad[me] += math.Max(trail, 0)
	case !anyGrow && lead > tol && trail > tol && math.Abs(lead-trail) <= tol:
		st.primary = "CENTER"
	case !anyGrow && lead > tol && trail <= tol:
		st.primary = "MAX"
		st.pad[me] += math.Max(trail, 0)
	default:
		st.primary = "MIN"
		if st.pad[ms]+lead < -0.5 {
			return nil, "a child sticks out of the padding"
		}
		st.pad[ms] += lead
	}
	if st.primary != "SPACE_BETWEEN" && len(flow) > 1 {
		gaps := make([]float64, last)
		for i := 0; i < last; i++ {
			gaps[i] = spans[i+1].a0 - spans[i].a1
		}
		cssGap := px(s["columnGap"])
		if !horizontal {
			cssGap = px(s["rowGap"])
		}
		best := -1
		var bestSpacers []spacerAt
		var bestBase float64
		for _, base := range candidates(gaps, cssGap) {
			sp, ok := spacersFor(gaps, base)
			if ok && (best < 0 || len(sp) < best) {
				best, bestSpacers, bestBase = len(sp), sp, base
			}
		}
		if best < 0 {
			return nil, "gaps between children do not fit one spacing"
		}
		st.spacing, st.spacers = round2(bestBase), bestSpacers
		// A single wide gap before a last child flush with the end: a margin:auto push.
		if flex && len(st.spacers) == 1 && st.primary == "MIN" && trail <= tol && st.spacers[0].size > 8 && !anyGrow {
			st.spacers[0].grow = true
		}
	}

	// Cross axis.
	cross := s["alignItems"]
	order := []string{}
	switch {
	case strings.Contains(cross, "center"):
		order = append(order, "CENTER")
	case strings.Contains(cross, "end"):
		order = append(order, "MAX")
	case strings.Contains(cross, "baseline") && horizontal:
		order = append(order, "BASELINE")
	}
	order = append(order, "MIN", "CENTER", "MAX")
	fits := make([]bool, len(flow))
	for i, k := range flow {
		l, r := spans[i].b0-xs, xe-spans[i].b1
		if k.Type == "text" && k.text != nil && k.text.wraps && !horizontal && l <= tol && l >= -tol {
			// A wrapping text runs the full content width, however long its longest line.
			st.textWidth[i] = xe - xs
			fits[i] = true
			continue
		}
		fits[i] = l <= tol && r <= tol && l >= -tol && r >= -tol
	}
	var extra float64
	for _, a := range order {
		ok := true
		extra = 0
		first := true
		for i := range flow {
			if fits[i] {
				continue
			}
			l, r := spans[i].b0-xs, xe-spans[i].b1
			switch a {
			case "MIN":
				if first {
					extra, first = l, false
				}
				ok = ok && math.Abs(l-extra) <= tol
			case "CENTER":
				ok = ok && math.Abs(l-r) <= tol
			case "MAX":
				ok = ok && r <= tol && r >= -tol
			}
		}
		if a == "MIN" && math.Abs(extra) > tol {
			for i := range flow {
				if fits[i] {
					ok = false
				}
			}
		}
		if ok {
			st.counter = a
			break
		}
	}
	if st.counter == "" {
		return nil, "children are aligned differently across the " + map[bool]string{true: "row", false: "column"}[horizontal]
	}
	if st.counter == "MIN" && math.Abs(extra) > 0.5 {
		if st.pad[pxs]+extra < -0.5 {
			return nil, "a child sticks out of the padding"
		}
		st.pad[pxs] += extra
	}
	// Stretching across: a column's frames, shapes and wrapping texts fill its width; in a row
	// only a frame whose height is not its content's fills, and only beside another child as
	// tall (else it is the one that gives the row its height). A single-line text hugs.
	fitting := 0
	for i := range flow {
		if fits[i] {
			fitting++
		}
	}
	for i, k := range flow {
		if !fits[i] || k.Type == "svg" || k.Type == "image" {
			continue
		}
		if !horizontal {
			if k.Type == "text" && !k.text.wraps {
				continue
			}
			st.fillCross[i] = true
			continue
		}
		switch {
		case k.Type == "text":
		case (k.Type == "autoLayout" || k.Type == "frame") && !k.hugH && fitting > 1:
			st.fillCross[i] = true
		case k.Type == "rectangle" && k.h > 2*k.w && fitting > 1:
			st.fillCross[i] = true
		}
	}

	// Hugging: the content gives the size when nothing is left over.
	st.hugMain = (st.primary == "MIN" && trail <= tol || st.primary == "MAX" && lead <= tol) && !anyGrow
	for _, sp := range st.spacers {
		if sp.grow {
			st.hugMain = false
		}
	}
	_, _, cxs, cxe := content(n, st.pad, horizontal)
	for i := range flow {
		b0, b1 := spans[i].b0, spans[i].b1
		if st.textWidth[i] > 0 {
			b1 = b0 + st.textWidth[i]
		}
		if b0-cxs <= tol && cxe-b1 <= tol {
			st.hugCross = true
		}
	}
	_ = pxe

	if why := simulate(n, flow, st, spans); why != "" {
		return nil, why
	}
	return st, ""
}

// candidates for the item spacing: the CSS gap, the most common gap, the smallest, none.
func candidates(gaps []float64, cssGap float64) []float64 {
	var out []float64
	if cssGap > 0 {
		out = append(out, cssGap)
	}
	count := map[float64]int{}
	for _, g := range gaps {
		count[math.Round(g*2)/2]++
	}
	mode, best := 0.0, 0
	for g, n := range count {
		if n > best || n == best && g < mode {
			mode, best = g, n
		}
	}
	min := math.Inf(1)
	for _, g := range gaps {
		min = math.Min(min, g)
	}
	out = append(out, mode, math.Max(0, math.Round(min*2)/2), 0)
	return out
}

// spacersFor places spacers where a gap is wider than the spacing allows, carrying the small
// drift (≤ tol) the rest leave.
func spacersFor(gaps []float64, base float64) ([]spacerAt, bool) {
	if base < 0 {
		return nil, false
	}
	var out []spacerAt
	drift := 0.0
	for i, g := range gaps {
		d := drift + g - base
		if math.Abs(d) <= tol {
			drift = d
			continue
		}
		size := d - base // the spacer is an item: one more spacing after it
		if size < 0.5 {
			return nil, false
		}
		out = append(out, spacerAt{after: i, size: size})
		drift = 0
	}
	return out, true
}

// simulate lays the flow out as Figma would and compares with the browser.
func simulate(n *Node, flow []*Node, st *stack, spans []span) string {
	cs, ce, xs, xe := content(n, st.pad, st.horizontal)
	total := 0.0
	for i := range flow {
		total += spans[i].a1 - spans[i].a0
	}
	items := len(flow) + len(st.spacers)
	growSpacer := false
	for _, sp := range st.spacers {
		if sp.grow {
			growSpacer = true
			continue
		}
		total += sp.size
	}
	if items > 1 && st.primary != "SPACE_BETWEEN" {
		total += st.spacing * float64(items-1)
	}
	pos := cs
	gap := st.spacing
	switch st.primary {
	case "CENTER":
		pos = cs + (ce-cs-total)/2
	case "MAX":
		pos = ce - total
	case "SPACE_BETWEEN":
		if len(flow) > 1 {
			sum := 0.0
			for i := range flow {
				sum += spans[i].a1 - spans[i].a0
			}
			gap = (ce - cs - sum) / float64(len(flow)-1)
		}
	}
	if growSpacer {
		// The growing spacer takes what is left.
		for i := range st.spacers {
			if st.spacers[i].grow {
				st.spacers[i].size = math.Max(0, ce-cs-total)
			}
		}
	}
	next := 0
	for i, k := range flow {
		size := spans[i].a1 - spans[i].a0
		if math.Abs(pos-spans[i].a0) > tol {
			return "spacing differs from the page at \"" + k.Name + "\""
		}
		// Cross.
		cross := spans[i].b1 - spans[i].b0
		var at float64
		switch {
		case st.fillCross[i] || st.textWidth[i] > 0:
			at = xs
		case st.counter == "CENTER":
			at = xs + (xe-xs-cross)/2
		case st.counter == "MAX":
			at = xe - cross
		case st.counter == "BASELINE":
			at = spans[i].b0
		default:
			at = xs
		}
		if math.Abs(at-spans[i].b0) > tol {
			return "alignment differs from the page at \"" + k.Name + "\""
		}
		pos += size + gap
		for next < len(st.spacers) && st.spacers[next].after == i {
			pos += st.spacers[next].size + gap
			next++
		}
	}
	return ""
}

// wrapRows: a grid or a wrapping flex as one auto-layout with WRAP.
func (c *converter) wrapRows(n *Node, flow []*Node, pad [4]float64, s map[string]string) (*stack, string) {
	if len(flow) < 3 {
		return nil, "too few children to wrap"
	}
	cs, ce, ys, ye := content(n, pad, true)
	var rows [][]int
	var rowBottom float64
	for i, k := range flow {
		if i == 0 || k.y >= rowBottom-tol || k.x < flow[i-1].x+flow[i-1].w-tol {
			rows = append(rows, []int{i})
			rowBottom = k.y + k.h
			continue
		}
		rows[len(rows)-1] = append(rows[len(rows)-1], i)
		rowBottom = math.Max(rowBottom, k.y+k.h)
	}
	if len(rows) < 2 {
		return nil, "one row only"
	}
	var colGaps, rowGaps []float64
	lead := flow[0].x - cs
	prevBottom := 0.0
	for r, row := range rows {
		top, bottom := math.Inf(1), math.Inf(-1)
		for j, i := range row {
			k := flow[i]
			top, bottom = math.Min(top, k.y), math.Max(bottom, k.y+k.h)
			if j > 0 {
				p := flow[row[j-1]]
				colGaps = append(colGaps, k.x-(p.x+p.w))
			}
		}
		if math.Abs(flow[row[0]].x-cs-lead) > tol {
			return nil, "rows start at different places"
		}
		for _, i := range row {
			if math.Abs(flow[i].y-top) > tol {
				return nil, "children of a row are not top-aligned"
			}
		}
		if r > 0 {
			rowGaps = append(rowGaps, top-prevBottom)
		}
		prevBottom = bottom
	}
	spacing := median(colGaps)
	rowGap := median(rowGaps)
	if spacing < 0 || rowGap < 0 {
		return nil, "negative gaps"
	}
	st := &stack{horizontal: true, wrap: true, primary: "MIN", counter: "MIN", spacing: round2(spacing), rowGap: round2(rowGap), pad: pad,
		fillMain: make([]bool, len(flow)), fillCross: make([]bool, len(flow)), textWidth: make([]float64, len(flow))}
	st.pad[3] += lead
	cs += lead
	// Figma's wrap: left to right, a new row when the next child does not fit.
	x, y, rowH := cs, ys+(flow[0].y-ys), 0.0
	st.pad[0] += flow[0].y - ys
	for i, k := range flow {
		if i > 0 && x+k.w > ce+0.5 {
			x = cs
			y += rowH + rowGap
			rowH = 0
		}
		if math.Abs(x-k.x) > tol || math.Abs(y-k.y) > tol {
			return nil, "wrapping differs from the page at \"" + k.Name + "\""
		}
		x += k.w + spacing
		rowH = math.Max(rowH, k.h)
	}
	st.hugCross = math.Abs(ye-(y+rowH)) <= tol
	return st, ""
}

func median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]float64{}, v...)
	sort.Float64s(s)
	return s[len(s)/2]
}

// applyStack writes the auto-layout and tells each child how it sits.
func (c *converter) applyStack(n *Node, flow []*Node, st *stack) {
	n.Type = "autoLayout"
	p := n.Props
	if st.horizontal {
		p["layoutMode"] = "HORIZONTAL"
	} else {
		p["layoutMode"] = "VERTICAL"
	}
	if st.wrap {
		p["layoutWrap"] = "WRAP"
		if st.rowGap > 0 {
			p["counterAxisSpacing"] = st.rowGap
		}
	}
	if st.spacing != 0 && st.primary != "SPACE_BETWEEN" {
		p["itemSpacing"] = st.spacing
	}
	if st.primary != "MIN" {
		p["primaryAxisAlignItems"] = st.primary
	}
	if st.counter != "MIN" {
		p["counterAxisAlignItems"] = st.counter
	}
	var pad [4]float64
	for i, v := range st.pad {
		pad[i] = math.Max(0, round2(v))
	}
	switch {
	case pad == [4]float64{}:
	case pad[0] == pad[1] && pad[1] == pad[2] && pad[2] == pad[3]:
		p["padding"] = pad[0]
	case pad[0] == pad[2] && pad[1] == pad[3]:
		p["padding"] = []float64{pad[0], pad[1]}
	default:
		p["padding"] = []float64{pad[0], pad[1], pad[2], pad[3]}
	}
	if st.horizontal {
		n.hugW, n.hugH = st.hugMain, st.hugCross
	} else {
		n.hugW, n.hugH = st.hugCross, st.hugMain
	}
	if st.wrap {
		n.hugW = false
	}
	for i, k := range flow {
		if st.textWidth[i] > 0 {
			_, _, xs, _ := content(n, st.pad, st.horizontal)
			k.x, k.w = xs, st.textWidth[i]
		}
		if st.horizontal {
			k.fillW, k.fillH = st.fillMain[i], st.fillCross[i]
		} else {
			k.fillH, k.fillW = st.fillMain[i], st.fillCross[i]
		}
		if k.Type == "text" && k.fillH {
			k.fillH = false
		}
	}
}
