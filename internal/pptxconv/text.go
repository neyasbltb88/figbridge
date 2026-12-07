package pptxconv

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf16"

	"github.com/neyasbltb88/figbridge/internal/htmlconv"
)

func hasNonEmptyText(tb *TextBody) bool {
	if tb == nil {
		return false
	}
	for _, p := range tb.Paragraphs {
		for _, r := range p.Runs {
			if strings.TrimSpace(r.Text) != "" {
				return true
			}
		}
	}
	return false
}

type resolvedRunStyle struct {
	text          string
	fontFamily    string
	fontStyle     string
	fontSize      float64
	fillHex       string
	lineHeight    interface{}
	letterSpacing interface{}
	textCase      string
	textDeco      string
}

func (c *converter) buildTextNode(tb *TextBody, key, name string, x, y, w, h float64, clrMap map[string]string, styleRef *ShapeStyleRef) *htmlconv.Node {
	if tb == nil || !hasNonEmptyText(tb) {
		return nil
	}

	lIns := int64(91440)
	if tb.HasLIns {
		lIns = tb.LIns
	}
	rIns := int64(91440)
	if tb.HasRIns {
		rIns = tb.RIns
	}
	tIns := int64(45720)
	if tb.HasTIns {
		tIns = tb.TIns
	}
	bIns := int64(45720)
	if tb.HasBIns {
		bIns = tb.BIns
	}

	ix := round2(x + float64(lIns)/c.emuPerPx)
	iy := round2(y + float64(tIns)/c.emuPerPx)
	iw := math.Max(1, round2(w-float64(lIns+rIns)/c.emuPerPx))
	ih := math.Max(1, round2(h-float64(tIns+bIns)/c.emuPerPx))

	var fullText strings.Builder
	var styledRuns []resolvedRunStyle
	autoNumCounter := 0

	for pi, para := range tb.Paragraphs {
		if pi > 0 {
			fullText.WriteByte('\n')
		}
		var lstDef *TextRun
		var lstPara *TextParagraph
		if lp, ok := tb.LstStyle[para.Level]; ok {
			lstPara = lp
			lstDef = lp.DefRPr
		} else if lp, ok := tb.LstStyle[-1]; ok {
			lstPara = lp
			lstDef = lp.DefRPr
		}

		bullet := para.Bullet
		bulletNum := para.BulletNum
		if bullet == "" && !para.BuNone && lstPara != nil && !lstPara.BuNone {
			bullet = lstPara.Bullet
			if bulletNum <= 0 {
				bulletNum = lstPara.BulletNum
			}
		}

		prefix := ""
		if !para.BuNone && bullet != "" {
			if bullet == "auto" {
				if autoNumCounter == 0 && bulletNum > 0 {
					autoNumCounter = bulletNum
				} else {
					autoNumCounter++
				}
				prefix = fmt.Sprintf("%d. ", autoNumCounter)
			} else {
				prefix = bullet + " "
			}
		} else {
			autoNumCounter = 0
		}

		lineSpc := para.LineSpc
		if lineSpc == 0 && lstPara != nil {
			lineSpc = lstPara.LineSpc
		}

		if len(para.Runs) == 0 && prefix != "" {
			st := c.resolveRunStyle(TextRun{Text: prefix}, para.DefRPr, lstDef, lineSpc, clrMap, styleRef)
			styledRuns = append(styledRuns, st)
			fullText.WriteString(prefix)
			continue
		}

		for ri, run := range para.Runs {
			txt := run.Text
			if ri == 0 && prefix != "" {
				txt = prefix + txt
			}
			if txt == "" {
				continue
			}
			rCopy := run
			rCopy.Text = txt
			st := c.resolveRunStyle(rCopy, para.DefRPr, lstDef, lineSpc, clrMap, styleRef)
			styledRuns = append(styledRuns, st)
			fullText.WriteString(txt)
		}
	}

	textStr := fullText.String()
	if strings.TrimSpace(textStr) == "" || len(styledRuns) == 0 {
		return nil
	}

	// Pick base style = longest run.
	baseIdx := 0
	maxLen := -1
	for i, sr := range styledRuns {
		if l := len(utf16.Encode([]rune(sr.text))); l > maxLen {
			maxLen = l
			baseIdx = i
		}
	}
	base := styledRuns[baseIdx]

	alignH := "LEFT"
	if len(tb.Paragraphs) > 0 {
		alignH = mapPPTXAlign(tb.Paragraphs[0].Align)
	}
	alignV := mapPPTXAnchor(tb.Anchor)

	autoResize := "NONE"

	props := map[string]interface{}{
		"x":                   ix,
		"y":                   iy,
		"width":               iw,
		"height":              ih,
		"text":                textStr,
		"fontFamily":          base.fontFamily,
		"fontStyle":           base.fontStyle,
		"fontSize":            base.fontSize,
		"fillColor":           base.fillHex,
		"textAlignHorizontal": alignH,
		"textAlignVertical":   alignV,
		"textAutoResize":      autoResize,
	}
	if base.lineHeight != nil {
		props["lineHeight"] = base.lineHeight
	}
	if base.letterSpacing != nil {
		props["letterSpacing"] = base.letterSpacing
	}
	if base.textCase != "" {
		props["textCase"] = base.textCase
	}
	if base.textDeco != "" {
		props["textDecoration"] = base.textDeco
	}

	// Build ranges for runs differing from base.
	var ranges []map[string]interface{}
	pos := 0
	for pi, para := range tb.Paragraphs {
		if pi > 0 {
			pos++ // '\n'
		}
		var lstDef *TextRun
		var lstPara *TextParagraph
		if lp, ok := tb.LstStyle[para.Level]; ok {
			lstPara = lp
			lstDef = lp.DefRPr
		} else if lp, ok := tb.LstStyle[-1]; ok {
			lstPara = lp
			lstDef = lp.DefRPr
		}
		bullet := para.Bullet
		if bullet == "" && !para.BuNone && lstPara != nil && !lstPara.BuNone {
			bullet = lstPara.Bullet
		}
		prefixLen := 0
		if !para.BuNone && bullet != "" {
			if bullet == "auto" {
				prefixLen = len(utf16.Encode([]rune(fmt.Sprintf("%d. ", maxInt(1, para.BulletNum)))))
			} else {
				prefixLen = len(utf16.Encode([]rune(bullet + " ")))
			}
		}
		lineSpc := para.LineSpc
		if lineSpc == 0 && lstPara != nil {
			lineSpc = lstPara.LineSpc
		}
		for ri, run := range para.Runs {
			txt := run.Text
			if txt == "" && !(ri == 0 && prefixLen > 0) {
				continue
			}
			rCopy := run
			if ri == 0 && prefixLen > 0 {
				rCopy.Text = strings.Repeat(" ", prefixLen) + txt
			}
			nUnits := len(utf16.Encode([]rune(rCopy.Text)))
			st := c.resolveRunStyle(rCopy, para.DefRPr, lstDef, lineSpc, clrMap, styleRef)
			rp := map[string]interface{}{}
			if st.fontFamily != base.fontFamily || st.fontStyle != base.fontStyle {
				rp["fontFamily"] = st.fontFamily
				rp["fontStyle"] = st.fontStyle
			}
			if st.fontSize != base.fontSize {
				rp["fontSize"] = st.fontSize
			}
			if st.fillHex != base.fillHex {
				rp["fillColor"] = st.fillHex
			}
			if st.textCase != base.textCase && st.textCase != "" {
				rp["textCase"] = st.textCase
			}
			if st.textDeco != base.textDeco && st.textDeco != "" {
				rp["textDecoration"] = st.textDeco
			}
			if st.lineHeight != nil && st.lineHeight != base.lineHeight {
				rp["lineHeight"] = st.lineHeight
			}
			if st.letterSpacing != nil && st.letterSpacing != base.letterSpacing {
				rp["letterSpacing"] = st.letterSpacing
			}
			if len(rp) > 0 {
				rp["start"] = pos
				rp["end"] = pos + nUnits
				ranges = append(ranges, rp)
			}
			pos += nUnits
		}
	}
	if len(ranges) > 0 {
		props["ranges"] = ranges
	}

	boxX, boxY, boxW, boxH := ix, iy, iw, ih
	switch tb.Vert {
	case "vert", "eaVert":
		props["rotation"] = -90.0
		boxX = round2(ix + iw)
		boxY = iy
		boxW = ih
		boxH = iw
		props["x"] = boxX
		props["y"] = boxY
		props["width"] = boxW
		props["height"] = boxH
	case "vert270":
		props["rotation"] = 90.0
		boxX = ix
		boxY = round2(iy + ih)
		boxW = ih
		boxH = iw
		props["x"] = boxX
		props["y"] = boxY
		props["width"] = boxW
		props["height"] = boxH
	}

	n := &htmlconv.Node{
		Type:  "text",
		Key:   key,
		Name:  name,
		Props: props,
	}
	n.SetBox(boxX, boxY, boxW, boxH)
	return n
}

func (c *converter) resolveRunStyle(run TextRun, paraDef, lstDef *TextRun, lineSpc float64, clrMap map[string]string, styleRef *ShapeStyleRef) resolvedRunStyle {
	pickStr := func(vals ...string) string {
		for _, v := range vals {
			if v != "" {
				return v
			}
		}
		return ""
	}
	pickBool := func(vals ...*bool) bool {
		for _, v := range vals {
			if v != nil {
				return *v
			}
		}
		return false
	}

	var pDef, lDef TextRun
	if paraDef != nil {
		pDef = *paraDef
	}
	if lstDef != nil {
		lDef = *lstDef
	}

	sizePt := run.SizePt
	if sizePt <= 0 {
		sizePt = pDef.SizePt
	}
	if sizePt <= 0 {
		sizePt = lDef.SizePt
	}
	if sizePt <= 0 {
		sizePt = 18.0
	}
	fontSize := round2(math.Max(1, sizePt*c.ptToPx))

	bold := pickBool(run.Bold, pDef.Bold, lDef.Bold)
	italic := pickBool(run.Italic, pDef.Italic, lDef.Italic)
	typeface := pickStr(run.LatinFont, run.EAFont, pDef.LatinFont, pDef.EAFont, lDef.LatinFont, lDef.EAFont)
	rf := c.fonts.resolve(typeface, bold, italic)

	fill := run.Fill
	if fill.Kind == "" {
		fill = pDef.Fill
	}
	if fill.Kind == "" {
		fill = lDef.Fill
	}
	col := RGBA{0, 0, 0, 255}
	if fill.Kind == "solid" {
		if resolved, ok := ResolveColor(fill.Color, c.theme, clrMap); ok {
			col = resolved
		}
	} else if styleRef != nil && styleRef.FontColor != nil {
		if resolved, ok := ResolveColor(styleRef.FontColor, c.theme, clrMap); ok {
			col = resolved
		}
	}

	var lh interface{}
	if lineSpc > 0 {
		lh = fmt.Sprintf("%.0f%%", math.Round(lineSpc*c.fonts.lineHeightRatio(rf)*100))
	} else if lineSpc < 0 {
		lh = round2((-lineSpc) * c.ptToPx)
	}

	var ls interface{}
	if run.HasSpc && run.Spacing != 0 {
		ls = round2(run.Spacing * c.ptToPx)
	} else if pDef.HasSpc && pDef.Spacing != 0 {
		ls = round2(pDef.Spacing * c.ptToPx)
	}

	textCase := ""
	switch pickStr(run.Cap, pDef.Cap, lDef.Cap) {
	case "all":
		textCase = "UPPER"
	}

	textDeco := ""
	u := pickStr(run.Underline, pDef.Underline, lDef.Underline)
	st := pickStr(run.Strike, pDef.Strike, lDef.Strike)
	if u != "" && u != "none" {
		textDeco = "UNDERLINE"
	} else if st != "" && st != "none" && st != "noStrike" {
		textDeco = "STRIKETHROUGH"
	}

	return resolvedRunStyle{
		text:          run.Text,
		fontFamily:    rf.family,
		fontStyle:     rf.style,
		fontSize:      fontSize,
		fillHex:       hexRGBA(col),
		lineHeight:    lh,
		letterSpacing: ls,
		textCase:      textCase,
		textDeco:      textDeco,
	}
}

func mapPPTXAlign(a string) string {
	switch a {
	case "ctr":
		return "CENTER"
	case "r":
		return "RIGHT"
	case "just", "dist":
		return "JUSTIFIED"
	default:
		return "LEFT"
	}
}

func mapPPTXAnchor(a string) string {
	switch a {
	case "ctr":
		return "CENTER"
	case "b":
		return "BOTTOM"
	default:
		return "TOP"
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
