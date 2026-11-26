package compare

import (
	"math"
	"sort"
)

type pair struct {
	ref, res element
	// dyAbs: the element's shift beyond its section's (result y − reference y − the section's shift);
	// dyRel: dyAbs minus that of the matched element above — the error of the gap above it.
	dx, dyAbs, dyRel int
	hasAbove         bool
}

func overlapX(a, b element) bool { return a.R.Min.X < b.R.Max.X && b.R.Min.X < a.R.Max.X }

// dxOf is the horizontal error: the least of the left edges, centres and right edges, so a line
// set in a wider substitute font is not counted as moved.
func dxOf(a, b element) int {
	l := abs(a.R.Min.X - b.R.Min.X)
	r := abs(a.R.Max.X - b.R.Max.X)
	c := abs((a.R.Min.X+a.R.Max.X)/2 - (b.R.Min.X+b.R.Max.X)/2)
	return min(l, r, c)
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// above is the matched pair nearest above e that overlaps it horizontally, or -1.
func above(pairs []pair, e element) int {
	best := -1
	for i, p := range pairs {
		if p.ref.R.Max.Y <= e.R.Min.Y+2 && overlapX(p.ref, e) && (best < 0 || p.ref.R.Max.Y > pairs[best].ref.R.Max.Y) {
			best = i
		}
	}
	return best
}

// matchElements pairs the elements of a reference section with the result's elements not used yet
// (res and used are the whole result's: a section split differently still finds its elements);
// base is the section's expected shift, result y − reference y. The
// first pass walks the reference top to bottom expecting each element where the matched element
// above it moved to, so a block pushed down by a taller heading still finds its pairs; the second
// gives the elements left over a wide window, if size and colour agree closely (a block moved far).
func matchElements(ref, res []element, used []bool, base int) (pairs []pair, missing []element) {
	done := make([]bool, len(ref))
	expectFor := func(e element) int {
		if a := above(pairs, e); a >= 0 {
			return pairs[a].res.R.Min.Y - pairs[a].ref.R.Min.Y
		}
		return base
	}
	take := func(i, j int) {
		used[j], done[i] = true, true
		e, c := ref[i], res[j]
		pairs = append(pairs, pair{ref: e, res: c, dx: dxOf(e, c), dyAbs: c.R.Min.Y - e.R.Min.Y - base})
	}
	for i, e := range ref {
		expect := expectFor(e)
		best, bestCost := -1, math.MaxFloat64
		for j, c := range res {
			if used[j] {
				continue
			}
			dx := dxOf(e, c)
			ddy := abs(c.R.Min.Y - e.R.Min.Y - expect)
			if dx > matchDX || ddy > max(matchDY, e.h()) {
				continue
			}
			cost := float64(dx + ddy + 2*abs(c.h()-e.h()))
			if c.Kind != e.Kind {
				cost += kindPenalty
			}
			if cost < bestCost {
				best, bestCost = j, cost
			}
		}
		if best >= 0 {
			take(i, best)
		}
	}
	for i, e := range ref {
		if done[i] {
			continue
		}
		expect := expectFor(e)
		best, bestCost := -1, math.MaxFloat64
		for j, c := range res {
			if used[j] || c.Kind != e.Kind {
				continue
			}
			dx := dxOf(e, c)
			ddy := abs(c.R.Min.Y - e.R.Min.Y - expect)
			wr := float64(c.w()) / float64(e.w())
			if dx > looseDX || ddy > looseDY || abs(c.h()-e.h()) > max(2, e.h()/10) || math.Abs(wr-1) > looseWidth || deltaE(c.Ink, e.Ink) > inkDeltaE {
				continue
			}
			if cost := float64(ddy); cost < bestCost {
				best, bestCost = j, cost
			}
		}
		if best >= 0 {
			take(i, best)
		} else {
			missing = append(missing, e)
		}
	}
	sort.SliceStable(pairs, func(i, j int) bool {
		a, b := pairs[i].ref.R, pairs[j].ref.R
		if a.Min.Y != b.Min.Y {
			return a.Min.Y < b.Min.Y
		}
		return a.Min.X < b.Min.X
	})
	for i := range pairs {
		pairs[i].dyRel = pairs[i].dyAbs
		if a := above(pairs, pairs[i].ref); a >= 0 {
			pairs[i].dyRel = pairs[i].dyAbs - pairs[a].dyAbs
			pairs[i].hasAbove = true
		}
	}
	return pairs, missing
}
