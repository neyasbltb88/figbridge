package pptxconv

import (
	"fmt"
	"math"
)

func (c *converter) applyEffects(effects []Effect, clrMap map[string]string, key string, props map[string]interface{}) {
	if len(effects) == 0 {
		return
	}
	var out []map[string]interface{}
	for _, fx := range effects {
		switch fx.Kind {
		case "outerShdw", "innerShdw":
			typ := "DROP_SHADOW"
			if fx.Kind == "innerShdw" {
				typ = "INNER_SHADOW"
			}
			rad := fx.Dir * math.Pi / 180.0
			distPx := float64(fx.Dist) / c.emuPerPx
			ox := round2(math.Cos(rad) * distPx)
			oy := round2(math.Sin(rad) * distPx)
			radius := round2(float64(fx.BlurRad) / c.emuPerPx)
			col := RGBA{0, 0, 0, 128}
			if resolved, ok := ResolveColor(fx.Color, c.theme, clrMap); ok {
				col = resolved
			}
			out = append(out, map[string]interface{}{
				"type":    typ,
				"color":   hexRGBA(col),
				"offsetX": ox,
				"offsetY": oy,
				"radius":  radius,
				"spread":  0.0,
			})
		case "glow":
			col := RGBA{255, 255, 190, 160}
			if resolved, ok := ResolveColor(fx.Color, c.theme, clrMap); ok {
				col = resolved
			}
			out = append(out, map[string]interface{}{
				"type":    "DROP_SHADOW",
				"color":   hexRGBA(col),
				"offsetX": 0.0,
				"offsetY": 0.0,
				"radius":  round2(float64(fx.Rad) / c.emuPerPx),
				"spread":  0.0,
			})
		case "blur":
			out = append(out, map[string]interface{}{
				"type":   "LAYER_BLUR",
				"radius": round2(float64(fx.Rad) / c.emuPerPx),
			})
		default:
			c.warn(key, fmt.Sprintf("effect %q is not supported in Figma", fx.Kind))
		}
	}
	if len(out) > 0 {
		props["effects"] = out
	}
}

func (c *converter) applyFillProps(fill Fill, clrMap map[string]string, key string, props map[string]interface{}) bool {
	switch fill.Kind {
	case "solid":
		if col, ok := ResolveColor(fill.Color, c.theme, clrMap); ok {
			props["fillColor"] = hexRGBA(col)
			return true
		}
	case "gradient":
		if paint, ok := c.gradientToFigmaPaint(fill.Gradient, clrMap); ok {
			props["fills"] = []interface{}{paint}
			return true
		}
		c.warn(key, "empty gradient fill skipped")
	case "pattern":
		if col, ok := ResolveColor(fill.Color, c.theme, clrMap); ok {
			props["fillColor"] = hexRGBA(col)
			c.warn(key, "pattern fill approximated by solid color")
			return true
		}
		c.warn(key, "pattern fill not supported")
	}
	return false
}

func (c *converter) applyStrokeProps(st *Stroke, clrMap map[string]string, key string, props map[string]interface{}) {
	if st == nil || st.IsNone || st.Fill.Kind == "none" {
		return
	}
	w := float64(st.WidthEMU) / c.emuPerPx
	if w <= 0 && st.Fill.Kind != "" {
		w = 1.0
	}
	if w <= 0 {
		return
	}
	switch st.Fill.Kind {
	case "solid":
		if col, ok := ResolveColor(st.Fill.Color, c.theme, clrMap); ok {
			props["strokeColor"] = hexRGBA(col)
			props["strokeWeight"] = round2(w)
			props["strokeAlign"] = "CENTER"
		}
	case "gradient":
		if paint, ok := c.gradientToFigmaPaint(st.Fill.Gradient, clrMap); ok {
			props["strokes"] = []interface{}{paint}
			props["strokeWeight"] = round2(w)
			props["strokeAlign"] = "CENTER"
		}
	}
	if st.Dash != "" && st.Dash != "solid" {
		switch st.Dash {
		case "dot", "sysDot":
			props["dashPattern"] = []float64{round2(w), round2(w * 2)}
		case "dash", "sysDash", "lgDash":
			props["dashPattern"] = []float64{round2(w * 4), round2(w * 2)}
		case "dashDot", "lgDashDot":
			props["dashPattern"] = []float64{round2(w * 4), round2(w * 2), round2(w), round2(w * 2)}
		default:
			c.warn(key, fmt.Sprintf("stroke dash %q approximated", st.Dash))
		}
	}
}

func (c *converter) gradientToFigmaPaint(g *Gradient, clrMap map[string]string) (map[string]interface{}, bool) {
	if g == nil || len(g.Stops) == 0 {
		return nil, false
	}
	stops := make([]map[string]interface{}, 0, len(g.Stops))
	for _, st := range g.Stops {
		col := RGBA{0, 0, 0, 255}
		if resolved, ok := ResolveColor(st.Color, c.theme, clrMap); ok {
			col = resolved
		}
		stops = append(stops, map[string]interface{}{
			"position": round3(st.Pos),
			"color":    hexRGBA(col),
		})
	}
	typ := "GRADIENT_LINEAR"
	if g.Kind == "radial" {
		typ = "GRADIENT_RADIAL"
	}
	// Figma linear gradient angle: 0° = left-to-right, 90° = top-to-bottom (same as OOXML lin/@ang).
	return map[string]interface{}{
		"type":  typ,
		"angle": round2(g.Angle),
		"stops": stops,
	}, true
}

func (c *converter) svgFillStrokeAttrs(fill Fill, st *Stroke, clrMap map[string]string) (string, string) {
	fillAttr := `fill="none"`
	if fill.Kind == "solid" {
		if col, ok := ResolveColor(fill.Color, c.theme, clrMap); ok {
			fillAttr = fmt.Sprintf(`fill="#%02X%02X%02X"`, col[0], col[1], col[2])
			if col[3] < 255 {
				fillAttr += fmt.Sprintf(` fill-opacity="%.3f"`, float64(col[3])/255.0)
			}
		}
	} else if fill.Kind == "gradient" && fill.Gradient != nil && len(fill.Gradient.Stops) > 0 {
		if col, ok := ResolveColor(fill.Gradient.Stops[0].Color, c.theme, clrMap); ok {
			fillAttr = fmt.Sprintf(`fill="#%02X%02X%02X"`, col[0], col[1], col[2])
		}
	}

	strokeAttr := ""
	if st != nil && !st.IsNone && st.Fill.Kind == "solid" {
		if col, ok := ResolveColor(st.Fill.Color, c.theme, clrMap); ok {
			sw := round2(math.Max(1, float64(st.WidthEMU)/c.emuPerPx))
			strokeAttr = fmt.Sprintf(`stroke="#%02X%02X%02X" stroke-width="%g"`, col[0], col[1], col[2], sw)
			if col[3] < 255 {
				strokeAttr += fmt.Sprintf(` stroke-opacity="%.3f"`, float64(col[3])/255.0)
			}
		}
	}
	return fillAttr, strokeAttr
}
