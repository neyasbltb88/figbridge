package compare

import (
	"image"
	"math"

	"github.com/vkhanhqui/figma-mcp-go/internal/imgmeasure"
)

// plane is luminance averaged over ssimScale×ssimScale pixels.
type plane struct {
	w, h int
	v    []float64
}

func luminance(img image.Image) plane {
	b := img.Bounds()
	p := plane{w: b.Dx() / ssimScale, h: b.Dy() / ssimScale}
	p.v = make([]float64, p.w*p.h)
	for y := 0; y < p.h; y++ {
		for x := 0; x < p.w; x++ {
			var s float64
			for dy := 0; dy < ssimScale; dy++ {
				for dx := 0; dx < ssimScale; dx++ {
					s += imgmeasure.Lum(imgmeasure.RGBAAt(img, b.Min.X+x*ssimScale+dx, b.Min.Y+y*ssimScale+dy))
				}
			}
			p.v[y*p.w+x] = s / (ssimScale * ssimScale)
		}
	}
	return p
}

type window struct {
	x, y   int // top left, reference pixels
	ssim   float64
	weight float64
}

// ssimWindows compares a reference section with its result section window by window; the result
// window of a reference row y starts at y + off[y - ref.Y], so content moved inside the section
// is compared with itself.
func ssimWindows(a, b plane, ref, res section, off []int) []window {
	const c1, c2 = (0.01 * 255) * (0.01 * 255), (0.03 * 255) * (0.03 * 255)
	const win = ssimWindow / ssimScale
	const n = float64(win * win)
	const flat = flatSigma * flatSigma
	var out []window
	for y := ref.Y; y+ssimWindow <= ref.Y+ref.H; y += ssimStep {
		ry := y + off[y-ref.Y]
		inside := ry >= res.Y && ry+ssimWindow <= res.Y+res.H
		ay, by := y/ssimScale, ry/ssimScale
		if ay+win > a.h {
			break
		}
		inside = inside && by >= 0 && by+win <= b.h
		for x := 0; x+ssimWindow <= a.w*ssimScale; x += ssimStep {
			ax := x / ssimScale
			var sa, saa float64
			for yy := 0; yy < win; yy++ {
				for _, v := range a.v[(ay+yy)*a.w+ax : (ay+yy)*a.w+ax+win] {
					sa += v
					saa += v * v
				}
			}
			ma := sa / n
			va := saa/n - ma*ma
			if !inside || ax+win > b.w {
				w := 1.0
				if va < flat {
					w = flatWeight
				}
				out = append(out, window{x, y, 0, w})
				continue
			}
			var sb, sbb, sab float64
			for yy := 0; yy < win; yy++ {
				ra := a.v[(ay+yy)*a.w+ax : (ay+yy)*a.w+ax+win]
				rb := b.v[(by+yy)*b.w+ax : (by+yy)*b.w+ax+win]
				for i, v := range rb {
					sb += v
					sbb += v * v
					sab += v * ra[i]
				}
			}
			mb := sb / n
			vb := sbb/n - mb*mb
			cov := sab/n - ma*mb
			s := ((2*ma*mb + c1) * (2*cov + c2)) / ((ma*ma + mb*mb + c1) * (va + vb + c2))
			w := 1.0
			if va < flat && vb < flat {
				w = flatWeight
			}
			out = append(out, window{x, y, math.Max(0, s), w})
		}
	}
	return out
}

// offsets gives each row of a reference section the vertical shift of its content in the result:
// the shift of the nearest matched element, the section's own shift where nothing matched.
func offsets(ref section, base int, matched []pair) []int {
	off := make([]int, ref.H)
	dist := make([]int, ref.H)
	for i := range off {
		off[i] = base
		dist[i] = math.MaxInt32
	}
	for _, p := range matched {
		dy := p.res.R.Min.Y - p.ref.R.Min.Y
		for y := 0; y < ref.H; y++ {
			ay := ref.Y + y
			d := 0
			if ay < p.ref.R.Min.Y {
				d = p.ref.R.Min.Y - ay
			} else if ay >= p.ref.R.Max.Y {
				d = ay - p.ref.R.Max.Y + 1
			}
			if d < dist[y] {
				dist[y], off[y] = d, dy
			}
		}
	}
	return off
}
