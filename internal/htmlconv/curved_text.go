package htmlconv

import (
	"fmt"
	"html"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

type curvedEntry struct {
	node      *Node
	textPaths []TextPathInfo
}

// SystemFontDirs returns OS directories where installed TTF/OTF fonts live.
func SystemFontDirs() []string {
	var dirs []string
	if wd := os.Getenv("WINDIR"); wd != "" {
		dirs = append(dirs, filepath.Join(wd, "Fonts"))
	}
	if la := os.Getenv("LOCALAPPDATA"); la != "" {
		dirs = append(dirs, filepath.Join(la, "Microsoft", "Windows", "Fonts"))
	}
	return dirs
}

type fontCandidate struct {
	font     *sfnt.Font
	family   string
	family2  string
	sub      string
}

// findFontFile searches dirs for a TTF/OTF font matching the CSS font-family list and weight.
func findFontFile(cssFamily string, weight int, dirs []string) (*sfnt.Font, string) {
	families := parseFontFamilies(cssFamily)
	if len(families) == 0 {
		return nil, ""
	}
	var candidates []fontCandidate
	var buf sfnt.Buffer
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if ext != ".ttf" && ext != ".otf" {
				continue
			}
			data, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				continue
			}
			f, err := sfnt.Parse(data)
			if err != nil {
				continue
			}
			fam, _ := f.Name(&buf, sfnt.NameIDTypographicFamily)
			fam2, _ := f.Name(&buf, sfnt.NameIDFamily)
			if fam == "" {
				fam = fam2
			}
			sub, _ := f.Name(&buf, sfnt.NameIDTypographicSubfamily)
			if sub == "" {
				sub, _ = f.Name(&buf, sfnt.NameIDSubfamily)
			}
			if fam != "" {
				candidates = append(candidates, fontCandidate{font: f, family: fam, family2: fam2, sub: sub})
			}
		}
	}

	for _, want := range families {
		var fallback *fontCandidate
		for i := range candidates {
			c := &candidates[i]
			if !strings.EqualFold(c.family, want) && !strings.EqualFold(c.family2, want) {
				continue
			}
			if fallback == nil {
				fallback = c
			}
			if matchWeightSub(c.sub, weight) {
				return c.font, c.family
			}
		}
		if fallback != nil {
			return fallback.font, fallback.family
		}
	}
	return nil, families[0]
}

func parseFontFamilies(css string) []string {
	var out []string
	for _, part := range splitTop(css, ',') {
		f := strings.TrimSpace(strings.Trim(part, `"'`))
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}

func matchWeightSub(sub string, weight int) bool {
	low := strings.ToLower(sub)
	switch {
	case weight >= 700:
		return strings.Contains(low, "bold")
	case weight >= 600:
		return strings.Contains(low, "semi") || strings.Contains(low, "demi")
	case weight >= 500:
		return strings.Contains(low, "medium")
	case weight <= 300 && weight > 0:
		return strings.Contains(low, "light") || strings.Contains(low, "thin")
	default:
		return low == "regular" || low == "normal" || low == ""
	}
}

// curvedTextToSVGGroup converts a TextPathInfo into an SVG <g id="Curved text / ..."> of <path>
// elements using glyph outlines from font.
func curvedTextToSVGGroup(font *sfnt.Font, tp TextPathInfo) (string, error) {
	ppem := fixed.Int26_6(math.Round(tp.FontSize * 64))
	if ppem <= 0 {
		ppem = fixed.Int26_6(16 * 64)
	}
	fill := "#000000"
	if c, ok := parseColor(tp.Fill); ok {
		fill = c.hex()
	}
	var buf sfnt.Buffer
	var paths strings.Builder
	for _, ch := range tp.Chars {
		r, _ := utf8.DecodeRuneInString(ch.C)
		if r == utf8.RuneError {
			continue
		}
		gid, err := font.GlyphIndex(&buf, r)
		if err != nil || gid == 0 {
			continue
		}
		segs, err := font.LoadGlyph(&buf, gid, ppem, nil)
		if err != nil || len(segs) == 0 {
			continue
		}
		d := glyphSegmentsToPath(segs, ch.X, ch.Y, ch.Rot)
		if d == "" {
			continue
		}
		fmt.Fprintf(&paths, `<path d="%s" fill="%s"/>`, d, html.EscapeString(fill))
	}
	if paths.Len() == 0 {
		return "", nil
	}
	id := html.EscapeString("Curved text / " + tp.Text)
	return fmt.Sprintf(`<g id="%s">%s</g>`, id, paths.String()), nil
}

func glyphSegmentsToPath(segs sfnt.Segments, ox, oy, rotDeg float64) string {
	rad := rotDeg * math.Pi / 180
	cos, sin := math.Cos(rad), math.Sin(rad)
	tx := func(p fixed.Point26_6) (float64, float64) {
		px, py := float64(p.X)/64, float64(p.Y)/64
		return ox + px*cos - py*sin, oy + px*sin + py*cos
	}
	var b strings.Builder
	for _, seg := range segs {
		switch seg.Op {
		case sfnt.SegmentOpMoveTo:
			if b.Len() > 0 {
				b.WriteByte('Z')
			}
			x, y := tx(seg.Args[0])
			fmt.Fprintf(&b, "M%.2f %.2f", x, y)
		case sfnt.SegmentOpLineTo:
			x, y := tx(seg.Args[0])
			fmt.Fprintf(&b, "L%.2f %.2f", x, y)
		case sfnt.SegmentOpQuadTo:
			cx, cy := tx(seg.Args[0])
			x, y := tx(seg.Args[1])
			fmt.Fprintf(&b, "Q%.2f %.2f %.2f %.2f", cx, cy, x, y)
		case sfnt.SegmentOpCubeTo:
			cx1, cy1 := tx(seg.Args[0])
			cx2, cy2 := tx(seg.Args[1])
			x, y := tx(seg.Args[2])
			fmt.Fprintf(&b, "C%.2f %.2f %.2f %.2f %.2f %.2f", cx1, cy1, cx2, cy2, x, y)
		}
	}
	if b.Len() > 0 {
		b.WriteByte('Z')
	}
	return b.String()
}

var textPathTagRe = regexp.MustCompile(`(?s)<text\b[^>]*>.*?<textPath\b.*?</text>`)

func stripTextPathFromSVG(svg string) string {
	return textPathTagRe.ReplaceAllString(svg, "")
}

func insertGroupIntoSVG(svg, group string) string {
	if group == "" {
		return svg
	}
	idx := strings.LastIndex(svg, "</svg>")
	if idx < 0 {
		return svg + group
	}
	return svg[:idx] + group + svg[idx:]
}

func curvedFallbackNode(svgNode *Node, tp TextPathInfo, parentAuto bool, fam string, weight int, keyGen func(string) string) *Node {
	fill := "#000000"
	if c, ok := parseColor(tp.Fill); ok {
		fill = c.hex()
	}
	if fam == "" {
		fam = "Inter"
	}
	style := styleName(weight, false)
	props := map[string]interface{}{
		"width":     round2(svgNode.w),
		"height":    round2(svgNode.h),
		"fillColor": "none",
	}
	if parentAuto {
		props["layoutPositioning"] = "ABSOLUTE"
	}
	if x, ok := svgNode.Props["x"]; ok {
		props["x"] = x
	}
	if y, ok := svgNode.Props["y"]; ok {
		props["y"] = y
	}
	group := &Node{
		Type:  "frame",
		Name:  "Curved text / " + tp.Text,
		Key:   keyGen("curved-text"),
		Props: props,
		x:     svgNode.x,
		y:     svgNode.y,
		w:     svgNode.w,
		h:     svgNode.h,
	}
	fs := tp.FontSize
	if fs <= 0 {
		fs = 16
	}
	for _, ch := range tp.Chars {
		cp := map[string]interface{}{
			"text":           ch.C,
			"fontFamily":     fam,
			"fontStyle":      style,
			"fontSize":       round2(fs),
			"fillColor":      fill,
			"textAutoResize": "WIDTH_AND_HEIGHT",
			"x":              round2(ch.X),
			"y":              round2(ch.Y - fs),
		}
		if ch.Rot != 0 {
			cp["rotation"] = round2(-ch.Rot)
		}
		group.Children = append(group.Children, &Node{
			Type:  "text",
			Name:  ch.C,
			Key:   keyGen("curved-char"),
			Props: cp,
			x:     ch.X,
			y:     ch.Y - fs,
			w:     fs,
			h:     fs,
		})
	}
	return group
}

// ResolveCurvedText converts any <textPath> elements inside SVGs into glyph <path> outlines when
// the font file is found in fontDirs (or OS font folders), or falls back to rotated text nodes.
func (res *Result) ResolveCurvedText(fontDirs []string, outDir string) {
	if len(res.curved) == 0 {
		return
	}
	if len(fontDirs) == 0 {
		fontDirs = SystemFontDirs()
	}
	usedKeys := map[string]int{}
	var collectKeys func(n *Node)
	collectKeys = func(n *Node) {
		if n.Key != "" {
			usedKeys[n.Key] = 1
		}
		for _, ch := range n.Children {
			collectKeys(ch)
		}
	}
	collectKeys(res.Root)
	nextKey := func(base string) string {
		usedKeys[base]++
		if usedKeys[base] == 1 {
			return base
		}
		return fmt.Sprintf("%s-%d", base, usedKeys[base])
	}

	_, parents, _ := indexTree(res.Root)
	processedIcons := map[*Icon]bool{}
	for _, entry := range res.curved {
		svgNode := entry.node
		if svgNode.icon == nil {
			continue
		}
		parent := parents[svgNode]
		parentAuto := parent != nil && parent.Type == "autoLayout"
		iconDone := processedIcons[svgNode.icon]
		markup := svgNode.icon.Markup
		changed := false
		if !iconDone {
			stripped := stripTextPathFromSVG(markup)
			if stripped != markup {
				markup = stripped
				changed = true
			}
		}
		for _, tp := range entry.textPaths {
			w, _ := strconv.Atoi(tp.FontWeight)
			if w == 0 {
				w = 400
			}
			font, fam := findFontFile(tp.FontFamily, w, fontDirs)
			if font != nil {
				if !iconDone {
					if g, err := curvedTextToSVGGroup(font, tp); err == nil && g != "" {
						markup = insertGroupIntoSVG(markup, g)
						changed = true
						continue
					}
				} else {
					continue
				}
			}
			if parent != nil {
				grp := curvedFallbackNode(svgNode, tp, parentAuto, fam, w, nextKey)
				parent.Children = append(parent.Children, grp)
				res.Warnings = append(res.Warnings, Warning{
					Key:     svgNode.Key,
					Message: fmt.Sprintf("curved text %q: font %q not found — placed as rotated characters", tp.Text, fam),
				})
				changed = true
			}
		}
		processedIcons[svgNode.icon] = true
		if changed && !iconDone {
			svgNode.icon.Markup = markup
			if outDir != "" && svgNode.icon.Path != "" {
				_ = os.WriteFile(filepath.Join(outDir, filepath.FromSlash(svgNode.icon.Path)), []byte(markup), 0644)
			}
		}
	}
	res.curved = nil
}
