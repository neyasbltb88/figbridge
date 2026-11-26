// Package compare scores a rendered layout against its reference picture: are the reference's
// sections and elements there (B1), in their places and sizes (B2), in its colours and type (B3),
// and does it look alike (B4). Pure Go: the pictures and the node boxes come from the caller.
package compare

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"sort"

	"github.com/vkhanhqui/figma-mcp-go/internal/imgmeasure"
)

// Box is a node of the layout, relative to the root, in the root's units.
type Box struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Type   string  `json:"type"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	Depth  int     `json:"depth"`
}

type Input struct {
	Reference image.Image
	// Result: the root rendered at any scale; it is resized to the reference's width.
	Result image.Image
	// RootWidth, RootHeight: the root's own size (0 — the Result's size), checked against the reference's.
	// A reference 2 or 3 times wider (a Retina screenshot) is scaled down to 1× first.
	RootWidth, RootHeight float64
	Boxes                 []Box
	MaxFindings           int // 0 — 30
}

type Parts struct {
	B1 float64 `json:"B1"`
	B2 float64 `json:"B2"`
	B3 float64 `json:"B3"`
	B4 float64 `json:"B4"`
}

// Finding is one difference above the thresholds. Region is in reference pixels; for an extra
// item it is where the item lies in the result scaled to the reference's width.
type Finding struct {
	Code     string `json:"code"`
	Part     string `json:"part"`
	NodeID   string `json:"nodeId,omitempty"`
	NodeName string `json:"nodeName,omitempty"`
	Region   [4]int `json:"region"`
	Expected string `json:"expected"`
	Actual   string `json:"actual"`
	Why      string `json:"why"`
	Fix      string `json:"fix"`
	// Cost: points of Similarity this difference takes, roughly; findings are sorted by it.
	Cost float64 `json:"cost"`
	n    int     // elements in a grouped finding
}

type Stats struct {
	ReferenceSections int `json:"referenceSections"`
	ResultSections    int `json:"resultSections"`
	MatchedSections   int `json:"matchedSections"`
	ReferenceElements int `json:"referenceElements"`
	ResultElements    int `json:"resultElements"`
	MatchedElements   int `json:"matchedElements"`
}

type Result struct {
	Similarity float64   `json:"similarity"`
	Parts      Parts     `json:"parts"`
	Findings   []Finding `json:"findings"`
	// Omitted: findings past MaxFindings.
	Omitted int   `json:"omitted,omitempty"`
	Stats   Stats `json:"stats"`
}

var texts = map[string][2]string{
	"root_size":          {"the frame's size differs from the reference's by more than 2 %", "resize the root frame to the reference's size; set the sections' widths to FILL"},
	"section_missing":    {"a stripe of the reference with its own background has no counterpart", "build the section, or give it the reference's background"},
	"section_extra":      {"a stripe of a background the reference does not have", "remove it, or give it the background of the reference section it stands for"},
	"section_bounds":     {"a section starts or ends far from where it does in the reference", "fix the heights and paddings of this section and of the ones above it"},
	"section_background": {"the section's background colour differs from the reference's", "set the section's fill to the expected colour"},
	"element_missing":    {"a text line or a shape of the reference has no counterpart nearby", "add the missing element (inspect_image the region of the reference to see what it is)"},
	"element_extra":      {"an element the reference does not have at this place", "remove it, or move it to where the reference has it"},
	"element_position":   {"the gap between this element and the one above differs from the reference's by more than 8 px", "fix itemSpacing or padding of the container that holds it"},
	"element_size":       {"the line's height (≈ font size) differs from the reference's", "set the font size the reference has (height ÷ 0.93 with descenders, ÷ 0.72 capitals only)"},
	"line_pitch":         {"the distance between baselines (line height) differs from the reference's", "set lineHeight to the expected pitch"},
	"element_color":      {"the colour of the text or the fill differs from the reference's", "set the fill to the expected colour"},
	"visual_diff":        {"this area looks different from the reference beyond the other findings", "compare the area with inspect_image crop of the reference and rebuild what differs"},
}

var partOf = map[string]string{
	"root_size": "B2", "section_missing": "B1", "section_extra": "B1", "section_bounds": "B2",
	"section_background": "B3", "element_missing": "B1", "element_extra": "B1", "element_position": "B2",
	"element_size": "B3", "line_pitch": "B3", "element_color": "B3", "visual_diff": "B4",
}

type scorer struct {
	in    Input
	ref   image.Image
	res   image.Image
	w     int
	k     float64 // reference pixels per root unit
	finds []Finding
	boxes []Box
	// Credits of matched elements and their counts.
	pos, size, sizeN, pitch, pitchN, color, colorN float64
}

func (s *scorer) add(code string, region image.Rectangle, inResult image.Rectangle, expected, actual string, cost float64) {
	t := texts[code]
	f := Finding{Code: code, Part: partOf[code], Region: [4]int{region.Min.X, region.Min.Y, region.Dx(), region.Dy()},
		Expected: expected, Actual: actual, Why: t[0], Fix: t[1], Cost: math.Round(cost*100) / 100}
	if b, ok := s.nodeAt(inResult); ok {
		f.NodeID, f.NodeName = b.ID, b.Name
	}
	s.finds = append(s.finds, f)
}

// nodeAt is the deepest node whose box covers r (result pixels); failing that, the deepest of
// those covering most of it.
func (s *scorer) nodeAt(r image.Rectangle) (Box, bool) {
	var best Box
	found := false
	bestArea := math.MaxFloat64
	area := float64(max(1, r.Dx()*r.Dy()))
	for _, b := range s.boxes {
		br := image.Rect(int(b.X*s.k)-2, int(b.Y*s.k)-2, int(math.Ceil((b.X+b.Width)*s.k))+2, int(math.Ceil((b.Y+b.Height)*s.k))+2)
		in := r.Intersect(br)
		if float64(in.Dx()*in.Dy()) < 0.5*area && !r.In(br) {
			continue
		}
		covers := r.In(br)
		a := b.Width * b.Height
		better := !found ||
			(covers && b.Depth > best.Depth) ||
			(covers && b.Depth == best.Depth && a < bestArea)
		if better {
			best, bestArea, found = b, a, true
		}
	}
	return best, found
}

func Compare(in Input) (Result, error) {
	if in.Reference == nil || in.Result == nil {
		return Result{}, fmt.Errorf("compare: a reference and a result picture are needed")
	}
	ref := rebase(in.Reference)
	rb := in.Result.Bounds()
	if in.RootWidth <= 0 || in.RootHeight <= 0 {
		in.RootWidth, in.RootHeight = float64(rb.Dx()), float64(rb.Dy())
	}
	// A Retina reference is compared at 1×: findings and thresholds are in the root's units.
	if d := Density(ref.Bounds().Dx(), in.RootWidth); d > 1 {
		b := ref.Bounds()
		ref = resize(ref, int(math.Round(float64(b.Dx())/d)), int(math.Round(float64(b.Dy())/d)))
	}
	w, h := ref.Bounds().Dx(), ref.Bounds().Dy()
	res := rebase(in.Result)
	if rb.Dx() != w {
		res = resize(in.Result, w, int(math.Round(float64(rb.Dy())*float64(w)/float64(rb.Dx()))))
	}
	if in.MaxFindings <= 0 {
		in.MaxFindings = 30
	}
	s := &scorer{in: in, ref: ref, res: res, w: w, k: float64(w) / in.RootWidth}
	for _, b := range in.Boxes {
		if b.Width > 0 && b.Height > 0 {
			s.boxes = append(s.boxes, b)
		}
	}
	var st Stats

	// Root size.
	rootErr := math.Max(math.Abs(in.RootWidth/float64(w)-1), math.Abs(in.RootHeight/float64(h)-1))
	rootCredit := credit(rootErr, rootTolerance, rootTolerance+rootZero)
	if rootErr > rootTolerance {
		s.add("root_size", image.Rect(0, 0, w, h), res.Bounds(), fmt.Sprintf("%d×%d", w, h),
			fmt.Sprintf("%.0f×%.0f", in.RootWidth, in.RootHeight), WeightB2*geometryRoot*(1-rootCredit))
	}

	refSecs, resSecs := sectionsOf(ref), sectionsOf(res)
	st.ReferenceSections, st.ResultSections = len(refSecs), len(resSecs)
	secPairs := matchSections(refSecs, resSecs)
	usedRes := make([]bool, len(resSecs))
	for _, j := range secPairs {
		if j >= 0 {
			usedRes[j] = true
			st.MatchedSections++
		}
	}
	// shiftAt: where a reference row lies in the result, by the nearest matched section above.
	shiftAt := func(y int) int {
		d := 0
		for i, j := range secPairs {
			if j >= 0 && refSecs[i].Y <= y {
				d = resSecs[j].Y - refSecs[i].Y
			}
		}
		return d
	}

	var refEls, matchedEls, extraEls int
	var matchedH, extraH float64
	var secCredit, secN float64
	var bgCredit, bgN float64
	var winSum, winW float64
	var allWindows []window
	var explained []image.Rectangle

	lumRef, lumRes := luminance(ref), luminance(res)
	// The result's elements, section by section; a reference section matches its elements against
	// all of them, so a stripe split or merged differently in the result still finds its content.
	var resEls []element
	resOwner := []int{}
	for j, ss := range resSecs {
		if ss.Mixed {
			continue
		}
		for _, e := range elementsOf(res, ss.rect(w), ss.Bg, false) {
			resEls = append(resEls, e)
			resOwner = append(resOwner, j)
		}
	}
	used := make([]bool, len(resEls))
	for i, rs := range refSecs {
		j := secPairs[i]
		var re []element
		if !rs.Mixed {
			re = elementsOf(ref, rs.rect(w), rs.Bg, false)
		}
		refEls += len(re)
		if j < 0 {
			d := shiftAt(rs.Y)
			pairs, missing := matchElements(re, resEls, used, d)
			matchedEls += len(pairs)
			s.scorePairs(pairs, d)
			// A stripe of the reference the result draws as part of another: present, if its content is.
			if len(re) > 0 && 2*len(pairs) >= len(re) {
				matchedH += float64(rs.H)
				s.missingFindings(missing, pairs, d)
				continue
			}
			s.add("section_missing", rs.rect(w), image.Rect(0, rs.Y+d, w, rs.Y+d+rs.H),
				fmt.Sprintf("a section %d px tall on %s", rs.H, rs.background()), "absent",
				WeightB1*presenceSections*float64(rs.H)/float64(h))
			explained = append(explained, rs.rect(w))
			ww := float64((rs.H/ssimStep)*(w/ssimStep)) * secWeight(rs)
			winW += ww
			continue
		}
		ss := resSecs[j]
		matchedH += float64(rs.H)
		// Bounds.
		e := math.Max(math.Abs(float64(ss.Y-rs.Y)), math.Abs(float64(ss.H-rs.H)))
		c := credit(e, posTolerance, posTolerance+posZero)
		secCredit += c
		secN++
		if e > sectionBad {
			s.add("section_bounds", rs.rect(w), ss.rect(w), fmt.Sprintf("y %d, height %d", rs.Y, rs.H),
				fmt.Sprintf("y %d, height %d", ss.Y, ss.H), WeightB2*geometrySections*(1-c)/float64(len(refSecs)))
		}
		// Background.
		var bc float64
		switch {
		case rs.Mixed && ss.Mixed:
			bc = 1
		case rs.Mixed != ss.Mixed:
			bc = 0
		default:
			bc = credit(deltaE(rs.Bg, ss.Bg), backgroundDeltaE, colorZero)
		}
		bgCredit += bc
		bgN++
		if bc < 1 {
			s.add("section_background", rs.rect(w), ss.rect(w), rs.background(), ss.background(),
				WeightB3*styleBackground*(1-bc)/float64(len(refSecs)))
		}
		// Elements.
		pairs, missing := matchElements(re, resEls, used, ss.Y-rs.Y)
		matchedEls += len(pairs)
		s.missingFindings(missing, pairs, ss.Y-rs.Y)
		s.scorePairs(pairs, ss.Y-rs.Y)
		// Visual.
		off := offsets(rs, ss.Y-rs.Y, pairs)
		wins := ssimWindows(lumRef, lumRes, rs, ss, off)
		sw := secWeight(rs)
		for _, win := range wins {
			m := clamp01((win.ssim - ssimNone) / (ssimFull - ssimNone))
			winSum += m * win.weight * sw
			winW += win.weight * sw
		}
		allWindows = append(allWindows, wins...)
	}
	var extra []element
	usedBy := make([]int, len(resSecs))
	ownBy := make([]int, len(resSecs))
	for k, e := range resEls {
		ownBy[resOwner[k]]++
		if used[k] {
			usedBy[resOwner[k]]++
		} else {
			extra = append(extra, e)
		}
	}
	extraEls = len(extra)
	for _, group := range cluster(extra) {
		r := union(group)
		s.add("element_extra", r, r, "nothing here", describeAll(group), 0)
		s.finds[len(s.finds)-1].n = len(group)
	}
	for j, ss := range resSecs {
		// A stripe the reference draws as part of another, if its content was matched there.
		if usedRes[j] || (ownBy[j] > 0 && 2*usedBy[j] >= ownBy[j]) {
			continue
		}
		extraH += float64(ss.H)
		s.add("section_extra", ss.rect(w), ss.rect(w), "nothing here", fmt.Sprintf("a section %d px tall on %s", ss.H, ss.background()),
			WeightB1*presenceSections*extraWeight*float64(ss.H)/float64(h))
	}
	st.ReferenceElements, st.MatchedElements = refEls, matchedEls
	st.ResultElements = len(resEls)

	// B1.
	secPresence := matchedH / (float64(h) + extraWeight*extraH)
	elPresence := 1.0
	if refEls+extraEls > 0 {
		elPresence = float64(matchedEls) / (float64(refEls) + extraWeight*float64(extraEls))
	}
	b1 := presenceSections*secPresence + (1-presenceSections)*elPresence
	// B2.
	geoSec := avg(secCredit, secN, 0)
	geoEl := avg(s.pos, float64(matchedEls), 1)
	b2 := geometryRoot*rootCredit + geometrySections*geoSec + geometryElements*geoEl
	// B3.
	b3 := weighted([][3]float64{
		{styleBackground, bgCredit, bgN}, {styleSize, s.size, s.sizeN},
		{stylePitch, s.pitch, s.pitchN}, {styleColor, s.color, s.colorN},
	})
	// B4.
	b4 := avg(winSum, winW, 0)

	parts := Parts{B1: round1(100 * b1), B2: round1(100 * b2), B3: round1(100 * b3), B4: round1(100 * b4)}
	sim := (WeightB1*b1 + WeightB2*b2 + WeightB3*b3 + WeightB4*b4) / (WeightB1 + WeightB2 + WeightB3 + WeightB4) * 100

	// Costs of the per-element findings, now that the counts are known.
	for i := range s.finds {
		f := &s.finds[i]
		if f.Cost > 0 {
			continue
		}
		var c float64
		switch f.Code {
		case "element_missing":
			c = WeightB1 * (1 - presenceSections) * float64(f.n) / math.Max(1, float64(refEls))
		case "element_extra":
			c = WeightB1 * (1 - presenceSections) * extraWeight * float64(f.n) / math.Max(1, float64(refEls))
		case "element_position":
			c = WeightB2 * geometryElements / math.Max(1, float64(matchedEls))
		case "element_size":
			c = WeightB3 * styleSize / math.Max(1, s.sizeN)
		case "line_pitch":
			c = WeightB3 * stylePitch / math.Max(1, s.pitchN)
		case "element_color":
			c = WeightB3 * styleColor / math.Max(1, s.colorN)
		}
		f.Cost = math.Round(c*100) / 100
		explained = append(explained, image.Rect(f.Region[0], f.Region[1], f.Region[0]+f.Region[2], f.Region[1]+f.Region[3]))
	}
	s.visualFindings(allWindows, explained, winW)

	sort.SliceStable(s.finds, func(i, j int) bool { return s.finds[i].Cost > s.finds[j].Cost })
	out := Result{Similarity: round1(sim), Parts: parts, Stats: st, Findings: s.finds}
	if len(out.Findings) > in.MaxFindings {
		out.Omitted = len(out.Findings) - in.MaxFindings
		out.Findings = out.Findings[:in.MaxFindings]
	}
	if out.Findings == nil {
		out.Findings = []Finding{}
	}
	return out, nil
}

// missingFindings reports missing elements, grouped, where they should be in the result: shifted
// like the matched element above them, else by the section's shift.
func (s *scorer) missingFindings(missing []element, pairs []pair, shift int) {
	for _, group := range cluster(missing) {
		m := group[0]
		d := shift
		for _, p := range pairs {
			if p.ref.R.Max.Y <= m.R.Min.Y+2 && overlapX(p.ref, m) {
				d = p.res.R.Min.Y - p.ref.R.Min.Y
			}
		}
		r := union(group)
		s.add("element_missing", r, r.Add(image.Pt(0, d)), describeAll(group), "absent", 0)
		s.finds[len(s.finds)-1].n = len(group)
	}
}

// scorePairs adds the position, size, colour and pitch credits of matched elements and their
// findings; shift is their section's expected shift.
func (s *scorer) scorePairs(pairs []pair, shift int) {
	for _, p := range pairs {
		absErr := float64(max(p.dx, abs(p.dyAbs)))
		relErr := float64(max(p.dx, abs(p.dyRel)))
		pc := posAbsolute*credit(absErr, posTolerance, posTolerance+posZero) +
			(1-posAbsolute)*credit(relErr, posTolerance, posTolerance+posZero)
		pc *= 1 - math.Min(widthCap, math.Abs(float64(p.res.w())/float64(p.ref.w())-1))
		s.pos += pc
		if relErr > posTolerance {
			s.add("element_position", p.ref.R, p.res.R, fmt.Sprintf("%s at x %d, y %d", p.ref.Kind, p.ref.R.Min.X, p.ref.R.Min.Y),
				fmt.Sprintf("at x %d, y %d (%s)", p.res.R.Min.X, p.res.R.Min.Y-shift, shiftText(p)), 0)
		}
		if p.ref.Kind == kindText && p.res.Kind == kindText {
			r := float64(p.res.h())/float64(p.ref.h()) - 1
			// One pixel is antialiasing, not a size.
			if abs(p.res.h()-p.ref.h()) <= 1 {
				r = 0
			}
			sc := credit(math.Abs(r), sizeTolerance, sizeZero)
			s.size += sc
			s.sizeN++
			if sc < 1 {
				s.add("element_size", p.ref.R, p.res.R, fmt.Sprintf("height %d px (≈ %s)", p.ref.h(), fontGuess(p.ref.h())),
					fmt.Sprintf("height %d px (≈ %s)", p.res.h(), fontGuess(p.res.h())), 0)
			}
		} else {
			// A shape or a graphic: both sides; another kind in its place (a photo for an icon) is no match in size.
			r := math.Max(math.Abs(float64(p.res.w())/float64(p.ref.w())-1), math.Abs(float64(p.res.h())/float64(p.ref.h())-1))
			if max(abs(p.res.w()-p.ref.w()), abs(p.res.h()-p.ref.h())) <= 2 {
				r = 0
			}
			if p.res.Kind != p.ref.Kind {
				r = math.Max(r, sizeZero)
			}
			sc := credit(r, sizeTolerance, sizeZero)
			s.size += sc
			s.sizeN++
			if sc < 1 {
				s.add("element_size", p.ref.R, p.res.R, describe(p.ref), describe(p.res), 0)
			}
		}
		if p.ref.Kind != kindGraphic {
			cc := credit(deltaE(p.ref.Ink, p.res.Ink), inkDeltaE, colorZero)
			s.color += cc
			s.colorN++
			if cc < 1 {
				s.add("element_color", p.ref.R, p.res.R, imgmeasure.Hex(p.ref.Ink), imgmeasure.Hex(p.res.Ink), 0)
			}
		}
	}
	// Baseline pitch of the lines of one paragraph.
	for a := 0; a < len(pairs); a++ {
		for b := a + 1; b < len(pairs); b++ {
			pa, pb := pairs[a], pairs[b]
			if pa.ref.Kind != kindText || pb.ref.Kind != kindText || !overlapX(pa.ref, pb.ref) ||
				abs(pa.ref.R.Min.X-pb.ref.R.Min.X) > 4 || abs(pa.ref.h()-pb.ref.h()) > 3 {
				continue
			}
			gap := pb.ref.R.Min.Y - pa.ref.R.Max.Y
			if gap < 0 || gap > pa.ref.h() {
				continue
			}
			want := float64(pb.ref.Baseline - pa.ref.Baseline)
			got := float64(pb.res.Baseline - pa.res.Baseline)
			tol := math.Max(pitchTolerancePx, pitchTolerance*want)
			pc := credit(math.Abs(got-want), tol, tol+8)
			s.pitch += pc
			s.pitchN++
			if pc < 1 {
				s.add("line_pitch", pa.ref.R.Union(pb.ref.R), pa.res.R.Union(pb.res.R),
					fmt.Sprintf("baselines %.0f px apart", want), fmt.Sprintf("%.0f px apart", got), 0)
			}
			break
		}
	}
}

// Density is 2 or 3 for a reference that many times wider than the root (within the root size
// tolerance) — a Retina screenshot of a root that size — else 1.
func Density(refWidth int, rootWidth float64) float64 {
	if rootWidth <= 0 {
		return 1
	}
	r := float64(refWidth) / rootWidth
	if d := math.Round(r); d >= 2 && d <= 3 && math.Abs(r/d-1) <= rootTolerance {
		return d
	}
	return 1
}

// visualFindings groups 64 px cells whose content windows look unlike the reference and that no
// other finding explains.
func (s *scorer) visualFindings(wins []window, explained []image.Rectangle, totalW float64) {
	type cell struct{ sum, w float64 }
	cells := map[image.Point]*cell{}
	for _, win := range wins {
		if win.weight < 1 {
			continue
		}
		p := image.Pt(win.x/visualCell, win.y/visualCell)
		c := cells[p]
		if c == nil {
			c = &cell{}
			cells[p] = c
		}
		c.sum += win.ssim
		c.w++
	}
	bad := map[image.Point]bool{}
	for p, c := range cells {
		if c.w < 4 || c.sum/c.w >= visualBad {
			continue
		}
		r := image.Rect(p.X*visualCell, p.Y*visualCell, (p.X+1)*visualCell, (p.Y+1)*visualCell)
		covered := 0
		for _, e := range explained {
			in := r.Intersect(e)
			covered += in.Dx() * in.Dy()
		}
		if covered*2 < r.Dx()*r.Dy() {
			bad[p] = true
		}
	}
	seen := map[image.Point]bool{}
	var keys []image.Point
	for p := range bad {
		keys = append(keys, p)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].Y != keys[j].Y {
			return keys[i].Y < keys[j].Y
		}
		return keys[i].X < keys[j].X
	})
	for _, p := range keys {
		if seen[p] {
			continue
		}
		stack := []image.Point{p}
		seen[p] = true
		r := image.Rectangle{}
		var sum, n float64
		for len(stack) > 0 {
			q := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			r = r.Union(image.Rect(q.X*visualCell, q.Y*visualCell, (q.X+1)*visualCell, (q.Y+1)*visualCell))
			sum += cells[q].sum
			n += cells[q].w
			for _, d := range []image.Point{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
				nq := q.Add(d)
				if bad[nq] && !seen[nq] {
					seen[nq] = true
					stack = append(stack, nq)
				}
			}
		}
		r = r.Intersect(image.Rect(0, 0, s.w, s.ref.Bounds().Dy()))
		cost := 0.0
		if totalW > 0 {
			cost = WeightB4 * n * (1 - clamp01((sum/n-ssimNone)/(ssimFull-ssimNone))) / totalW
		}
		s.add("visual_diff", r, r, "as in the reference", fmt.Sprintf("SSIM %.2f", sum/n), cost)
	}
}

// cluster groups elements whose boxes come closer than clusterGap.
func cluster(els []element) [][]element {
	parent := make([]int, len(els))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(i int) int {
		for parent[i] != i {
			i = parent[i]
		}
		return i
	}
	for i := range els {
		grown := els[i].R.Inset(-clusterGap / 2)
		for j := i + 1; j < len(els); j++ {
			if grown.Overlaps(els[j].R.Inset(-clusterGap / 2)) {
				if a, b := find(i), find(j); a != b {
					parent[b] = a
				}
			}
		}
	}
	var out [][]element
	index := map[int]int{}
	for i, e := range els {
		root := find(i)
		k, ok := index[root]
		if !ok {
			k = len(out)
			index[root] = k
			out = append(out, nil)
		}
		out[k] = append(out[k], e)
	}
	return out
}

func union(els []element) image.Rectangle {
	r := els[0].R
	for _, e := range els[1:] {
		r = r.Union(e.R)
	}
	return r
}

func describeAll(els []element) string {
	if len(els) == 1 {
		return describe(els[0])
	}
	return fmt.Sprintf("%d elements, the first: %s", len(els), describe(els[0]))
}

func secWeight(s section) float64 {
	if s.Mixed {
		return mixedWeight
	}
	return 1
}

func describe(e element) string {
	switch e.Kind {
	case kindText:
		return fmt.Sprintf("a text line %d×%d px (≈ %s), %s", e.w(), e.h(), fontGuess(e.h()), imgmeasure.Hex(e.Ink))
	case kindShape:
		return fmt.Sprintf("a shape %d×%d px filled %s", e.w(), e.h(), imgmeasure.Hex(e.Ink))
	}
	return fmt.Sprintf("a graphic %d×%d px", e.w(), e.h())
}

// fontGuess turns a line's ink height into a font size range: ÷ 0.93 with descenders, ÷ 0.72 capitals only.
func fontGuess(h int) string {
	return fmt.Sprintf("%.0f–%.0f px font", float64(h)/0.93, float64(h)/0.72)
}

func shiftText(p pair) string {
	parts := ""
	if p.dyRel > 0 {
		parts = fmt.Sprintf("%d px lower", p.dyRel)
	} else if p.dyRel < 0 {
		parts = fmt.Sprintf("%d px higher", -p.dyRel)
	}
	if p.hasAbove {
		parts += " than the element above allows"
	}
	if p.dx > posTolerance {
		if parts != "" {
			parts += ", "
		}
		parts += fmt.Sprintf("%d px aside", p.dx)
	}
	return parts
}

func avg(sum, n, empty float64) float64 {
	if n == 0 {
		return empty
	}
	return sum / n
}

// weighted averages the parts that have samples, renormalising the weights; no samples at all — 1.
func weighted(parts [][3]float64) float64 {
	var sum, w float64
	for _, p := range parts {
		if p[2] > 0 {
			sum += p[0] * p[1] / p[2]
			w += p[0]
		}
	}
	if w == 0 {
		return 1
	}
	return sum / w
}

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

func round1(v float64) float64 { return math.Round(v*10) / 10 }

func rebase(img image.Image) image.Image {
	b := img.Bounds()
	if b.Min == (image.Point{}) {
		return img
	}
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			out.SetRGBA(x, y, imgmeasure.RGBAAt(img, b.Min.X+x, b.Min.Y+y))
		}
	}
	return out
}

// resize scales with box averaging when shrinking and bilinear sampling when enlarging.
func resize(src image.Image, w, h int) image.Image {
	b := src.Bounds()
	sx, sy := float64(b.Dx())/float64(w), float64(b.Dy())/float64(h)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var c color.RGBA
			if sx > 1 || sy > 1 {
				x0, y0 := int(float64(x)*sx), int(float64(y)*sy)
				x1, y1 := max(x0+1, int(float64(x+1)*sx)), max(y0+1, int(float64(y+1)*sy))
				var r, g, bl, n float64
				for yy := y0; yy < y1 && yy < b.Dy(); yy++ {
					for xx := x0; xx < x1 && xx < b.Dx(); xx++ {
						p := imgmeasure.RGBAAt(src, b.Min.X+xx, b.Min.Y+yy)
						r, g, bl, n = r+float64(p.R), g+float64(p.G), bl+float64(p.B), n+1
					}
				}
				n = math.Max(n, 1)
				c = color.RGBA{uint8(r/n + 0.5), uint8(g/n + 0.5), uint8(bl/n + 0.5), 255}
			} else {
				fx, fy := (float64(x)+0.5)*sx-0.5, (float64(y)+0.5)*sy-0.5
				x0, y0 := int(math.Floor(fx)), int(math.Floor(fy))
				tx, ty := fx-float64(x0), fy-float64(y0)
				at := func(xx, yy int) color.RGBA {
					return imgmeasure.RGBAAt(src, b.Min.X+imgmeasure.Clamp(xx, 0, b.Dx()-1), b.Min.Y+imgmeasure.Clamp(yy, 0, b.Dy()-1))
				}
				p00, p10, p01, p11 := at(x0, y0), at(x0+1, y0), at(x0, y0+1), at(x0+1, y0+1)
				mix := func(a, b, c, d uint8) uint8 {
					top := float64(a)*(1-tx) + float64(b)*tx
					bot := float64(c)*(1-tx) + float64(d)*tx
					return uint8(top*(1-ty) + bot*ty + 0.5)
				}
				c = color.RGBA{mix(p00.R, p10.R, p01.R, p11.R), mix(p00.G, p10.G, p01.G, p11.G), mix(p00.B, p10.B, p01.B, p11.B), 255}
			}
			dst.SetRGBA(x, y, c)
		}
	}
	return dst
}
