package pptxconv

import (
	"fmt"
	"math"
	"strings"
)

const emuPerInch = 914400.0

// DefaultDPI picks 96 DPI for standard PowerPoint 16:9 / 4:3 slide sizes and 72 DPI for custom sizes.
func DefaultDPI(cx, cy int64) float64 {
	near := func(a, b int64) bool {
		d := a - b
		if d < 0 {
			d = -d
		}
		return d <= 2000
	}
	switch {
	case near(cx, 12192000) && near(cy, 6858000): // 16:9 widescreen (1280x720 at 96 DPI)
		return 96.0
	case near(cx, 9144000) && near(cy, 6858000): // 4:3 (960x720 at 96 DPI)
		return 96.0
	case near(cx, 9144000) && near(cy, 5143500): // 16:9 standard (960x540 at 96 DPI)
		return 96.0
	default:
		return 72.0
	}
}

// ScaleParams returns (emuPerPx, ptToPx, effectiveDPI).
// If overrideScale > 0, it overrides the multiplier relative to 72 DPI.
func ScaleParams(cx, cy int64, overrideScale float64) (emuPerPx, ptToPx, dpi float64) {
	if overrideScale > 0 {
		dpi = 72.0 * overrideScale
		return 12700.0 / overrideScale, overrideScale, dpi
	}
	dpi = DefaultDPI(cx, cy)
	return emuPerInch / dpi, dpi / 72.0, dpi
}

func isPrimitivePreset(prst string) bool {
	switch prst {
	case "", "rect", "roundRect", "round2SameRect", "ellipse", "line", "straightConnector1":
		return true
	}
	return false
}

func applyPresetCornerRadii(geom *ShapeGeom, w, h float64, props map[string]interface{}) {
	if geom == nil || geom.Kind != "prst" {
		return
	}
	minSide := math.Min(w, h)
	switch geom.Preset {
	case "roundRect":
		adj := 16667.0
		if v, ok := geom.Guides["adj"]; ok {
			adj = v
		}
		r := round2(minSide * adj / 100000.0)
		if r > 0 {
			props["cornerRadius"] = r
		}
	case "round2SameRect":
		adj1 := 16667.0
		if v, ok := geom.Guides["adj1"]; ok {
			adj1 = v
		}
		adj2 := 0.0
		if v, ok := geom.Guides["adj2"]; ok {
			adj2 = v
		}
		rTop := round2(minSide * adj1 / 100000.0)
		rBot := round2(minSide * adj2 / 100000.0)
		if rTop > 0 || rBot > 0 {
			props["cornerRadius"] = []float64{rTop, rTop, rBot, rBot}
		}
	}
}

func buildCustGeomSVG(geom *ShapeGeom, emuW, emuH int64, w, h float64, flipH, flipV bool, fillAttr, strokeAttr string) []byte {
	var pathsOut strings.Builder
	vbW := w
	vbH := h
	if len(geom.Paths) > 0 && geom.Paths[0].W > 0 && geom.Paths[0].H > 0 {
		vbW = float64(geom.Paths[0].W)
		vbH = float64(geom.Paths[0].H)
	} else if emuW > 0 && emuH > 0 {
		vbW = float64(emuW)
		vbH = float64(emuH)
	}
	if vbW <= 0 {
		vbW = 100
	}
	if vbH <= 0 {
		vbH = 100
	}

	for _, p := range geom.Paths {
		pw := float64(p.W)
		ph := float64(p.H)
		sx, sy := 1.0, 1.0
		if pw > 0 && pw != vbW {
			sx = vbW / pw
		}
		if ph > 0 && ph != vbH {
			sy = vbH / ph
		}
		var d strings.Builder
		var curX, curY float64
		for _, cmd := range p.Cmds {
			switch cmd.Op {
			case "M":
				if len(cmd.Pts) > 0 {
					curX, curY = cmd.Pts[0][0]*sx, cmd.Pts[0][1]*sy
					fmt.Fprintf(&d, "M%g %g ", curX, curY)
				}
			case "L":
				if len(cmd.Pts) > 0 {
					curX, curY = cmd.Pts[0][0]*sx, cmd.Pts[0][1]*sy
					fmt.Fprintf(&d, "L%g %g ", curX, curY)
				}
			case "C":
				if len(cmd.Pts) >= 3 {
					x1, y1 := cmd.Pts[0][0]*sx, cmd.Pts[0][1]*sy
					x2, y2 := cmd.Pts[1][0]*sx, cmd.Pts[1][1]*sy
					x3, y3 := cmd.Pts[2][0]*sx, cmd.Pts[2][1]*sy
					curX, curY = x3, y3
					fmt.Fprintf(&d, "C%g %g %g %g %g %g ", x1, y1, x2, y2, x3, y3)
				}
			case "Q":
				if len(cmd.Pts) >= 2 {
					x1, y1 := cmd.Pts[0][0]*sx, cmd.Pts[0][1]*sy
					x2, y2 := cmd.Pts[1][0]*sx, cmd.Pts[1][1]*sy
					curX, curY = x2, y2
					fmt.Fprintf(&d, "Q%g %g %g %g ", x1, y1, x2, y2)
				}
			case "A":
				rx := cmd.WR * sx
				ry := cmd.HR * sy
				stRad := cmd.StAng * math.Pi / 180.0
				endRad := (cmd.StAng + cmd.SwAng) * math.Pi / 180.0
				cx := curX - rx*math.Cos(stRad)
				cy := curY - ry*math.Sin(stRad)
				nx := cx + rx*math.Cos(endRad)
				ny := cy + ry*math.Sin(endRad)
				largeArc := 0
				if math.Abs(cmd.SwAng) > 180 {
					largeArc = 1
				}
				sweep := 1
				if cmd.SwAng < 0 {
					sweep = 0
				}
				curX, curY = nx, ny
				fmt.Fprintf(&d, "A%g %g 0 %d %d %g %g ", rx, ry, largeArc, sweep, nx, ny)
			case "Z":
				d.WriteString("Z ")
			}
		}
		pathStr := strings.TrimSpace(d.String())
		if pathStr != "" {
			fmt.Fprintf(&pathsOut, `<path fill-rule="evenodd" d="%s" %s %s/>`, pathStr, fillAttr, strokeAttr)
		}
	}

	var transform string
	if flipH || flipV {
		tx, ty := 0.0, 0.0
		sx, sy := 1.0, 1.0
		if flipH {
			tx = vbW
			sx = -1
		}
		if flipV {
			ty = vbH
			sy = -1
		}
		transform = fmt.Sprintf(` transform="translate(%g %g) scale(%g %g)"`, tx, ty, sx, sy)
	}

	return []byte(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %g %g"><g%s>%s</g></svg>`,
		vbW, vbH, transform, pathsOut.String()))
}

func buildPresetSVG(geom *ShapeGeom, w, h float64, fillAttr, strokeAttr string) ([]byte, bool) {
	if geom == nil || geom.Kind != "prst" {
		return nil, false
	}
	var d string
	switch geom.Preset {
	case "triangle":
		adj := 0.5
		if v, ok := geom.Guides["adj"]; ok {
			adj = v / 100000.0
		}
		d = fmt.Sprintf("M%g 0 L%g %g L0 %g Z", w*adj, w, h, h)
	case "rtTriangle":
		d = fmt.Sprintf("M0 0 L%g %g L0 %g Z", w, h, h)
	case "diamond":
		d = fmt.Sprintf("M%g 0 L%g %g L%g %g L0 %g Z", w/2, w, h/2, w/2, h, h/2)
	case "rightArrow":
		d = fmt.Sprintf("M0 %g L%g %g L%g 0 L%g %g L%g %g L%g %g L0 %g Z",
			h*0.25, w*0.65, h*0.25, w*0.65, w, h*0.5, w*0.65, h, w*0.65, h*0.75, h*0.75)
	case "leftArrow":
		d = fmt.Sprintf("M%g %g L%g %g L%g 0 L0 %g L%g %g L%g %g L%g %g Z",
			w, h*0.25, w*0.35, h*0.25, w*0.35, h*0.5, w*0.35, h, w*0.35, h*0.75, w, h*0.75)
	case "upArrow":
		d = fmt.Sprintf("M%g 0 L%g %g L%g %g L%g %g L%g %g L%g %g L0 %g Z",
			w*0.5, w, h*0.35, w*0.75, h*0.35, w*0.75, h, w*0.25, h, w*0.25, h*0.35, h*0.35)
	case "downArrow":
		d = fmt.Sprintf("M%g 0 L%g 0 L%g %g L%g %g L%g %g L0 %g L%g %g Z",
			w*0.25, w*0.75, w*0.75, h*0.65, w, h*0.65, w*0.5, h, h*0.65, w*0.25, h*0.65)
	case "parallelogram":
		d = fmt.Sprintf("M%g 0 L%g 0 L%g %g L0 %g Z", w*0.2, w, w*0.8, h, h)
	case "trapezoid":
		d = fmt.Sprintf("M%g 0 L%g 0 L%g %g L0 %g Z", w*0.2, w*0.8, w, h, h)
	case "pentagon":
		d = fmt.Sprintf("M%g 0 L%g %g L%g %g L%g %g L0 %g Z",
			w*0.5, w, h*0.38, w*0.81, h, w*0.19, h, h*0.38)
	case "hexagon":
		d = fmt.Sprintf("M%g 0 L%g 0 L%g %g L%g %g L%g %g L0 %g Z",
			w*0.25, w*0.75, w, h*0.5, w*0.75, h, w*0.25, h, h*0.5)
	case "plus":
		t := 0.25
		d = fmt.Sprintf("M%g 0 L%g 0 L%g %g L%g %g L%g %g L%g %g L%g %g L%g %g L%g %g L0 %g L0 %g L%g %g Z",
			w*t, w*(1-t), w*(1-t), h*t, w, h*t, w, h*(1-t), w*(1-t), h*(1-t), w*(1-t), h, w*t, h, w*t, h*(1-t), h*(1-t), h*t, w*t, h*t)
	case "star5":
		var b strings.Builder
		cx, cy := w/2, h/2
		rx, ry := w/2, h/2
		irx, iry := w*0.2, h*0.2
		for i := 0; i < 10; i++ {
			ang := -math.Pi/2 + float64(i)*math.Pi/5
			rX, rY := rx, ry
			if i%2 == 1 {
				rX, rY = irx, iry
			}
			px := cx + rX*math.Cos(ang)
			py := cy + rY*math.Sin(ang)
			if i == 0 {
				fmt.Fprintf(&b, "M%g %g ", px, py)
			} else {
				fmt.Fprintf(&b, "L%g %g ", px, py)
			}
		}
		b.WriteString("Z")
		d = b.String()
	default:
		return nil, false
	}

	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %g %g"><path d="%s" %s %s/></svg>`,
		w, h, d, fillAttr, strokeAttr)
	return []byte(svg), true
}
