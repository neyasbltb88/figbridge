package psdconv

import (
	"fmt"
	"math"
	"strings"
)

func (c *converter) applyEffects(l *PsdLayer, key string, props map[string]interface{}) {
	if len(l.Effects) == 0 {
		return
	}
	isEditable := l.Kind == "text" || l.Kind == "shape"
	var out []map[string]interface{}

	for _, fx := range l.Effects {
		switch fx.Type {
		case "dropShadow", "innerShadow":
			typ := "DROP_SHADOW"
			chokeOrSpread := fx.Spread
			if fx.Type == "innerShadow" {
				typ = "INNER_SHADOW"
				chokeOrSpread = fx.Choke
			}
			rad := fx.Angle * math.Pi / 180.0
			ox := round2(-math.Cos(rad) * fx.Distance * c.scale)
			oy := round2(math.Sin(rad) * fx.Distance * c.scale)
			radius := round2(fx.Size * c.scale)
			spread := round2(fx.Size * (chokeOrSpread / 100.0) * c.scale)
			col := RGBA{0, 0, 0, clampByte(fx.Opacity * 255)}
			if fx.Color != nil {
				col = RGBA{fx.Color[0], fx.Color[1], fx.Color[2], clampByte(fx.Opacity * 255)}
			}
			out = append(out, map[string]interface{}{
				"type":    typ,
				"color":   hexRGBA(col),
				"offsetX": ox,
				"offsetY": oy,
				"radius":  radius,
				"spread":  spread,
			})

		case "outerGlow", "innerGlow":
			if fx.GlowGradient != nil {
				c.warn(key, fmt.Sprintf("gradient %s not supported in Figma", fx.Type))
				continue
			}
			if fx.Type == "innerGlow" && fx.Source == "center" {
				c.warn(key, "center innerGlow not supported in Figma")
				continue
			}
			typ := "DROP_SHADOW"
			chokeOrSpread := fx.Spread
			if fx.Type == "innerGlow" {
				typ = "INNER_SHADOW"
				chokeOrSpread = fx.Choke
			}
			col := RGBA{255, 255, 190, clampByte(fx.Opacity * 255)}
			if fx.Color != nil {
				col = RGBA{fx.Color[0], fx.Color[1], fx.Color[2], clampByte(fx.Opacity * 255)}
			}
			out = append(out, map[string]interface{}{
				"type":    typ,
				"color":   hexRGBA(col),
				"offsetX": 0.0,
				"offsetY": 0.0,
				"radius":  round2(fx.Size * c.scale),
				"spread":  round2(fx.Size * (chokeOrSpread / 100.0) * c.scale),
			})

		case "stroke":
			if !isEditable {
				c.warn(key, "stroke effect on raster layer not supported in Figma")
				continue
			}
			if _, hasStroke := props["strokeWeight"]; hasStroke {
				c.warn(key, "stroke effect ignored because layer already has vector stroke")
				continue
			}
			if fx.Color != nil {
				col := RGBA{fx.Color[0], fx.Color[1], fx.Color[2], clampByte(fx.Opacity * 255)}
				props["strokeColor"] = hexRGBA(col)
			} else if fx.Gradient != nil {
				if paint, ok := gradientToFigmaPaint(fx.Gradient); ok {
					props["strokes"] = []interface{}{paint}
				} else {
					c.warn(key, "reflected gradient stroke effect not supported in Figma")
					continue
				}
			}
			props["strokeWeight"] = round2(fx.Size * c.scale)
			if fx.Position != "" {
				props["strokeAlign"] = strings.ToUpper(fx.Position)
			}

		case "colorOverlay":
			if isEditable && fx.Color != nil {
				delete(props, "fills")
				col := RGBA{fx.Color[0], fx.Color[1], fx.Color[2], clampByte(fx.Opacity * 255)}
				props["fillColor"] = hexRGBA(col)
				stripRangeFills(props)
			}
			// For raster layers, colorOverlay is baked into the PNG by entry.ts.

		case "gradientOverlay":
			if isEditable && fx.Gradient != nil {
				if paint, ok := gradientToFigmaPaint(fx.Gradient); ok {
					delete(props, "fillColor")
					if fx.Opacity < 1 {
						paint["opacity"] = round3(fx.Opacity)
					}
					props["fills"] = []interface{}{paint}
					stripRangeFills(props)
				} else {
					c.warn(key, "reflected gradientOverlay not supported in Figma")
				}
			}
			// For raster layers, gradientOverlay is baked into the PNG by entry.ts.

		case "bevel", "satin", "patternOverlay":
			c.warn(key, fmt.Sprintf("effect %q not supported in Figma", fx.Type))
		}
	}

	if len(out) > 0 {
		props["effects"] = out
	}
}

func stripRangeFills(props map[string]interface{}) {
	raw, ok := props["ranges"].([]map[string]interface{})
	if !ok || len(raw) == 0 {
		return
	}
	var kept []map[string]interface{}
	for _, r := range raw {
		delete(r, "fillColor")
		delete(r, "fills")
		if len(r) > 2 { // has properties beyond start and end
			kept = append(kept, r)
		}
	}
	if len(kept) > 0 {
		props["ranges"] = kept
	} else {
		delete(props, "ranges")
	}
}
