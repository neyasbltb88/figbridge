package compare

import (
	"image"
	"image/color"
	"sort"

	"github.com/vkhanhqui/figma-mcp-go/internal/imgmeasure"
)

type kind int

const (
	kindText    kind = iota // a line of text (or a small icon of the same size)
	kindShape               // a filled shape: button, badge, checkbox, input
	kindGraphic             // a large sparse mark: an icon, an illustration
)

func (k kind) String() string {
	return [...]string{"text line", "shape", "graphic"}[k]
}

// element is a connected mark of ink on a section's background.
type element struct {
	R        image.Rectangle
	Baseline int
	Ink      color.RGBA
	Kind     kind
}

func (e element) h() int { return e.R.Dy() }
func (e element) w() int { return e.R.Dx() }

type run struct {
	y, x0, x1, ink int
	far            color.RGBA
	farD           float64
}

// elementsOf finds the elements inside r on background bg; inside a filled shape it looks once
// more with the shape's colour as background (the text of a button).
func elementsOf(img image.Image, r image.Rectangle, bg color.RGBA, nested bool) []element {
	var runs []run
	rowStart := make([]int, 0, r.Dy()+1)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		rowStart = append(rowStart, len(runs))
		cur := -1
		gap := 0
		for x := r.Min.X; x < r.Max.X; x++ {
			c := imgmeasure.RGBAAt(img, x, y)
			d := imgmeasure.Distance(c, bg)
			if d <= inkDistance*inkDistance {
				gap++
				continue
			}
			if cur >= 0 && gap <= joinGap {
				runs[cur].x1 = x + 1
			} else {
				runs = append(runs, run{y: y, x0: x, x1: x + 1})
				cur = len(runs) - 1
			}
			runs[cur].ink++
			if d > runs[cur].farD {
				runs[cur].far, runs[cur].farD = c, d
			}
			gap = 0
		}
	}
	rowStart = append(rowStart, len(runs))

	parent := make([]int, len(runs))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	for row := 1; row+1 < len(rowStart); row++ {
		prev := runs[rowStart[row-1]:rowStart[row]]
		for i := rowStart[row]; i < rowStart[row+1]; i++ {
			for j, p := range prev {
				if p.x0 < runs[i].x1 && runs[i].x0 < p.x1 {
					a, b := find(i), find(rowStart[row-1]+j)
					if a != b {
						parent[a] = b
					}
				}
			}
		}
	}

	type comp struct {
		r    image.Rectangle
		ink  int
		rows map[int]int
		far  color.RGBA
		farD float64
	}
	comps := map[int]*comp{}
	var order []int
	for i, ru := range runs {
		root := find(i)
		c := comps[root]
		rr := image.Rect(ru.x0, ru.y, ru.x1, ru.y+1)
		if c == nil {
			c = &comp{r: rr, rows: map[int]int{}, farD: -1}
			comps[root] = c
			order = append(order, root)
		}
		c.r = c.r.Union(rr)
		c.ink += ru.ink
		c.rows[ru.y] += ru.ink
		if ru.farD > c.farD {
			c.far, c.farD = ru.far, ru.farD
		}
	}

	// A short mark just above a line (a breve, a dot, an accent) belongs to that line.
	sort.Slice(order, func(i, j int) bool { return comps[order[i]].r.Min.Y < comps[order[j]].r.Min.Y })
	for _, a := range order {
		ca := comps[a]
		if ca == nil || ca.r.Dy() > 6 {
			continue
		}
		for _, b := range order {
			cb := comps[b]
			if b == a || cb == nil || cb.r.Min.Y < ca.r.Max.Y || cb.r.Min.Y-ca.r.Max.Y > 3 || ca.r.Dx() >= cb.r.Dx() {
				continue
			}
			if ca.r.Min.X >= cb.r.Min.X-2 && ca.r.Max.X <= cb.r.Max.X+2 {
				cb.r = cb.r.Union(ca.r)
				cb.ink += ca.ink
				for y, n := range ca.rows {
					cb.rows[y] += n
				}
				comps[a] = nil
				break
			}
		}
	}

	var out []element
	for _, id := range order {
		c := comps[id]
		if c == nil || c.r.Dy() < minElement || c.r.Dx() < 2 || c.r.Dx()*c.r.Dy() < minArea {
			continue
		}
		// Inside a shape, ink touching its box is the background outside rounded corners.
		if nested && (c.r.Min.X == r.Min.X || c.r.Min.Y == r.Min.Y || c.r.Max.X == r.Max.X || c.r.Max.Y == r.Max.Y) {
			continue
		}
		e := element{R: c.r, Ink: c.far}
		peak := 0
		for _, n := range c.rows {
			if n > peak {
				peak = n
			}
		}
		for y := c.r.Min.Y; y < c.r.Max.Y; y++ {
			if float64(c.rows[y]) >= 0.35*float64(peak) {
				e.Baseline = y
			}
		}
		density := float64(c.ink) / float64(c.r.Dx()*c.r.Dy())
		// A filled shape's own colour is far from the background; dense bold text or an outlined
		// box are mostly background inside.
		fill := imgmeasure.Dominant(img, c.r, 2)
		switch {
		case density >= solidDensity && c.r.Dx() >= solidSide && c.r.Dy() >= solidSide && imgmeasure.Distance(fill, bg) > inkDistance*inkDistance:
			e.Kind = kindShape
			e.Ink = fill
			out = append(out, e)
			if !nested {
				out = append(out, elementsOf(img, c.r, fill, true)...)
			}
			continue
		case c.r.Dy() > maxText:
			e.Kind = kindGraphic
		default:
			e.Kind = kindText
		}
		out = append(out, e)
		if len(out) >= maxElements {
			break
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].R.Min.Y != out[j].R.Min.Y {
			return out[i].R.Min.Y < out[j].R.Min.Y
		}
		return out[i].R.Min.X < out[j].R.Min.X
	})
	return out
}
