package pptxconv

import (
	"encoding/xml"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// RGBA represents an 8-bit sRGB color with alpha.
type RGBA [4]uint8

func hexRGBA(c RGBA) string {
	if c[3] == 255 {
		return fmt.Sprintf("#%02X%02X%02X", c[0], c[1], c[2])
	}
	return fmt.Sprintf("#%02X%02X%02X%02X", c[0], c[1], c[2], c[3])
}

// Theme holds the color scheme, font scheme, and format scheme from ppt/theme/theme*.xml.
type Theme struct {
	Name       string
	ClrScheme  map[string]RGBA
	FontScheme FontScheme
}

// FontScheme holds major and minor font families from a:fontScheme.
type FontScheme struct {
	MajorLatin string
	MajorEA    string
	MinorLatin string
	MinorEA    string
}

// DefaultClrMap returns the standard OOXML color map.
func DefaultClrMap() map[string]string {
	return map[string]string{
		"bg1":     "lt1",
		"tx1":     "dk1",
		"bg2":     "lt2",
		"tx2":     "dk2",
		"accent1": "accent1",
		"accent2": "accent2",
		"accent3": "accent3",
		"accent4": "accent4",
		"accent5": "accent5",
		"accent6": "accent6",
		"hlink":   "hlink",
		"folHlink": "folHlink",
	}
}

// ParseTheme parses a theme XML file.
func ParseTheme(data []byte) (*Theme, error) {
	var raw struct {
		Name          string `xml:"name,attr"`
		ThemeElements struct {
			ClrScheme struct {
				Dk1      colorChoiceXML `xml:"dk1"`
				Lt1      colorChoiceXML `xml:"lt1"`
				Dk2      colorChoiceXML `xml:"dk2"`
				Lt2      colorChoiceXML `xml:"lt2"`
				Accent1  colorChoiceXML `xml:"accent1"`
				Accent2  colorChoiceXML `xml:"accent2"`
				Accent3  colorChoiceXML `xml:"accent3"`
				Accent4  colorChoiceXML `xml:"accent4"`
				Accent5  colorChoiceXML `xml:"accent5"`
				Accent6  colorChoiceXML `xml:"accent6"`
				Hlink    colorChoiceXML `xml:"hlink"`
				FolHlink colorChoiceXML `xml:"folHlink"`
			} `xml:"clrScheme"`
			FontScheme struct {
				MajorFont struct {
					Latin struct{ Typeface string `xml:"typeface,attr"` } `xml:"latin"`
					EA    struct{ Typeface string `xml:"typeface,attr"` } `xml:"ea"`
				} `xml:"majorFont"`
				MinorFont struct {
					Latin struct{ Typeface string `xml:"typeface,attr"` } `xml:"latin"`
					EA    struct{ Typeface string `xml:"typeface,attr"` } `xml:"ea"`
				} `xml:"minorFont"`
			} `xml:"fontScheme"`
		} `xml:"themeElements"`
	}
	if err := xml.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse theme: %w", err)
	}

	t := &Theme{
		Name:      raw.Name,
		ClrScheme: map[string]RGBA{},
		FontScheme: FontScheme{
			MajorLatin: raw.ThemeElements.FontScheme.MajorFont.Latin.Typeface,
			MajorEA:    raw.ThemeElements.FontScheme.MajorFont.EA.Typeface,
			MinorLatin: raw.ThemeElements.FontScheme.MinorFont.Latin.Typeface,
			MinorEA:    raw.ThemeElements.FontScheme.MinorFont.EA.Typeface,
		},
	}

	entries := []struct {
		name string
		ch   colorChoiceXML
	}{
		{"dk1", raw.ThemeElements.ClrScheme.Dk1},
		{"lt1", raw.ThemeElements.ClrScheme.Lt1},
		{"dk2", raw.ThemeElements.ClrScheme.Dk2},
		{"lt2", raw.ThemeElements.ClrScheme.Lt2},
		{"accent1", raw.ThemeElements.ClrScheme.Accent1},
		{"accent2", raw.ThemeElements.ClrScheme.Accent2},
		{"accent3", raw.ThemeElements.ClrScheme.Accent3},
		{"accent4", raw.ThemeElements.ClrScheme.Accent4},
		{"accent5", raw.ThemeElements.ClrScheme.Accent5},
		{"accent6", raw.ThemeElements.ClrScheme.Accent6},
		{"hlink", raw.ThemeElements.ClrScheme.Hlink},
		{"folHlink", raw.ThemeElements.ClrScheme.FolHlink},
	}
	for _, e := range entries {
		if spec := e.ch.toSpec(); spec != nil {
			if col, ok := ResolveColor(spec, nil, nil); ok {
				t.ClrScheme[e.name] = col
			}
		}
	}
	return t, nil
}

// ColorSpec describes an OOXML color element and its modifiers.
type ColorSpec struct {
	Kind string // "srgb" | "scheme" | "prst" | "sys"
	Val  string
	Mods []ColorMod
}

// ColorMod is one OOXML color transform child (alpha, lumMod, lumOff, tint, shade).
type ColorMod struct {
	Name string
	Val  float64 // 0..1 normalized (XML value / 100000)
}

type colorValXML struct {
	Val string `xml:"val,attr"`
}

type colorModsXML struct {
	Alpha  *colorValXML `xml:"alpha"`
	LumMod *colorValXML `xml:"lumMod"`
	LumOff *colorValXML `xml:"lumOff"`
	Tint   *colorValXML `xml:"tint"`
	Shade  *colorValXML `xml:"shade"`
}

func (m colorModsXML) toMods() []ColorMod {
	var out []ColorMod
	add := func(name string, v *colorValXML) {
		if v == nil || v.Val == "" {
			return
		}
		if n, err := strconv.ParseFloat(v.Val, 64); err == nil {
			out = append(out, ColorMod{Name: name, Val: n / 100000.0})
		}
	}
	add("alpha", m.Alpha)
	add("lumMod", m.LumMod)
	add("lumOff", m.LumOff)
	add("tint", m.Tint)
	add("shade", m.Shade)
	return out
}

type srgbClrXML struct {
	Val string `xml:"val,attr"`
	colorModsXML
}

type schemeClrXML struct {
	Val string `xml:"val,attr"`
	colorModsXML
}

type prstClrXML struct {
	Val string `xml:"val,attr"`
	colorModsXML
}

type sysClrXML struct {
	Val     string `xml:"val,attr"`
	LastClr string `xml:"lastClr,attr"`
	colorModsXML
}

type colorChoiceXML struct {
	Srgb   *srgbClrXML   `xml:"srgbClr"`
	Scheme *schemeClrXML `xml:"schemeClr"`
	Prst   *prstClrXML   `xml:"prstClr"`
	Sys    *sysClrXML    `xml:"sysClr"`
}

func (c colorChoiceXML) toSpec() *ColorSpec {
	switch {
	case c.Srgb != nil:
		return &ColorSpec{Kind: "srgb", Val: c.Srgb.Val, Mods: c.Srgb.toMods()}
	case c.Scheme != nil:
		return &ColorSpec{Kind: "scheme", Val: c.Scheme.Val, Mods: c.Scheme.toMods()}
	case c.Prst != nil:
		return &ColorSpec{Kind: "prst", Val: c.Prst.Val, Mods: c.Prst.toMods()}
	case c.Sys != nil:
		val := c.Sys.LastClr
		if val == "" {
			val = c.Sys.Val
		}
		return &ColorSpec{Kind: "sys", Val: val, Mods: c.Sys.toMods()}
	}
	return nil
}

// ResolveColor resolves a ColorSpec into an RGBA value using theme colors, clrMap, and modifiers.
func ResolveColor(spec *ColorSpec, theme *Theme, clrMap map[string]string) (RGBA, bool) {
	if spec == nil {
		return RGBA{}, false
	}
	var base RGBA
	var ok bool
	switch spec.Kind {
	case "srgb":
		base, ok = parseHexRGB(spec.Val)
	case "sys":
		if col, err := parseHexRGBStrict(spec.Val); err == nil {
			base, ok = col, true
		} else if col, found := presetColors[strings.ToLower(spec.Val)]; found {
			base, ok = col, true
		}
	case "prst":
		base, ok = presetColors[strings.ToLower(spec.Val)]
	case "scheme":
		key := spec.Val
		if clrMap != nil {
			if mapped, exists := clrMap[key]; exists && mapped != "" {
				key = mapped
			}
		}
		if theme != nil {
			base, ok = theme.ClrScheme[key]
		}
		if !ok {
			base, ok = defaultSchemeColors[key]
		}
	}
	if !ok {
		return RGBA{}, false
	}

	r, g, b := float64(base[0])/255.0, float64(base[1])/255.0, float64(base[2])/255.0
	a := float64(base[3]) / 255.0

	for _, mod := range spec.Mods {
		switch mod.Name {
		case "alpha":
			a = clamp01(mod.Val)
		case "lumMod":
			h, s, l := rgbToHSL(r, g, b)
			l = clamp01(l * mod.Val)
			r, g, b = hslToRGB(h, s, l)
		case "lumOff":
			h, s, l := rgbToHSL(r, g, b)
			l = clamp01(l + mod.Val)
			r, g, b = hslToRGB(h, s, l)
		case "tint":
			t := clamp01(mod.Val)
			r = r*t + (1 - t)
			g = g*t + (1 - t)
			b = b*t + (1 - t)
		case "shade":
			s := clamp01(mod.Val)
			r = r * s
			g = g * s
			b = b * s
		}
	}

	return RGBA{
		uint8(math.Round(clamp01(r) * 255)),
		uint8(math.Round(clamp01(g) * 255)),
		uint8(math.Round(clamp01(b) * 255)),
		uint8(math.Round(clamp01(a) * 255)),
	}, true
}

func parseHexRGB(s string) (RGBA, bool) {
	col, err := parseHexRGBStrict(s)
	return col, err == nil
}

func parseHexRGBStrict(s string) (RGBA, error) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 && len(s) != 8 {
		return RGBA{}, fmt.Errorf("invalid hex color %q", s)
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return RGBA{}, err
	}
	if len(s) == 6 {
		return RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}, nil
	}
	return RGBA{uint8(v >> 24), uint8(v >> 16), uint8(v >> 8), uint8(v)}, nil
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func rgbToHSL(r, g, b float64) (h, s, l float64) {
	mx := math.Max(r, math.Max(g, b))
	mn := math.Min(r, math.Min(g, b))
	l = (mx + mn) / 2
	if mx == mn {
		return 0, 0, l
	}
	d := mx - mn
	if l > 0.5 {
		s = d / (2 - mx - mn)
	} else {
		s = d / (mx + mn)
	}
	switch mx {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	case b:
		h = (r-g)/d + 4
	}
	h /= 6
	return h, s, l
}

func hslToRGB(h, s, l float64) (r, g, b float64) {
	if s == 0 {
		return l, l, l
	}
	var q float64
	if l < 0.5 {
		q = l * (1 + s)
	} else {
		q = l + s - l*s
	}
	p := 2*l - q
	hue2rgb := func(t float64) float64 {
		if t < 0 {
			t += 1
		}
		if t > 1 {
			t -= 1
		}
		switch {
		case t < 1.0/6.0:
			return p + (q-p)*6*t
		case t < 0.5:
			return q
		case t < 2.0/3.0:
			return p + (q-p)*(2.0/3.0-t)*6
		default:
			return p
		}
	}
	return hue2rgb(h + 1.0/3.0), hue2rgb(h), hue2rgb(h - 1.0/3.0)
}

var defaultSchemeColors = map[string]RGBA{
	"dk1":      {0, 0, 0, 255},
	"lt1":      {255, 255, 255, 255},
	"dk2":      {31, 41, 55, 255},
	"lt2":      {243, 244, 246, 255},
	"accent1":  {68, 114, 196, 255},
	"accent2":  {237, 125, 49, 255},
	"accent3":  {165, 165, 165, 255},
	"accent4":  {255, 192, 0, 255},
	"accent5":  {91, 155, 213, 255},
	"accent6":  {112, 173, 71, 255},
	"hlink":    {5, 99, 193, 255},
	"folHlink": {149, 79, 114, 255},
}

var presetColors = map[string]RGBA{
	"black":      {0, 0, 0, 255},
	"white":      {255, 255, 255, 255},
	"red":        {255, 0, 0, 255},
	"green":      {0, 128, 0, 255},
	"blue":       {0, 0, 255, 255},
	"yellow":     {255, 255, 0, 255},
	"cyan":       {0, 255, 255, 255},
	"magenta":    {255, 0, 255, 255},
	"gray":       {128, 128, 128, 255},
	"grey":       {128, 128, 128, 255},
	"darkgray":   {169, 169, 169, 255},
	"darkgrey":   {169, 169, 169, 255},
	"lightgray":  {211, 211, 211, 255},
	"lightgrey":  {211, 211, 211, 255},
	"orange":     {255, 165, 0, 255},
	"purple":     {128, 0, 128, 255},
	"navy":       {0, 0, 128, 255},
	"teal":       {0, 128, 128, 255},
	"silver":     {192, 192, 192, 255},
	"maroon":     {128, 0, 0, 255},
	"olive":      {128, 128, 0, 255},
	"window":     {255, 255, 255, 255},
	"windowtext": {0, 0, 0, 255},
}
