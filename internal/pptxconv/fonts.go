package pptxconv

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/neyasbltb88/figbridge/internal/htmlconv"
	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// ExtractedFont holds one unpacked TTF/OTF font extracted from ppt/fonts/*.fntdata.
type ExtractedFont struct {
	Family  string
	Style   string
	RelPath string // e.g. "fonts/misans-regular.ttf"
	OutPath string // full path on disk when written
	Data    []byte
}

// ExtractEOT unpacks an uncompressed EOT (.fntdata) font into raw TTF/OTF bytes.
// Compressed (MTX) or XOR-encrypted EOT fonts return an error.
func ExtractEOT(data []byte) ([]byte, error) {
	if _, err := sfnt.Parse(data); err == nil {
		return data, nil
	}
	if len(data) < 82 {
		return nil, fmt.Errorf("fntdata too short (%d bytes)", len(data))
	}
	eotSize := binary.LittleEndian.Uint32(data[0:4])
	fontDataSize := binary.LittleEndian.Uint32(data[4:8])
	version := binary.LittleEndian.Uint32(data[8:12])
	flags := binary.LittleEndian.Uint32(data[12:16])

	switch version {
	case 0x00010000, 0x00020001, 0x00020002:
	default:
		return nil, fmt.Errorf("unsupported EOT version 0x%08x", version)
	}
	if flags != 0 {
		return nil, fmt.Errorf("compressed or encrypted EOT font (flags=0x%x) is not supported", flags)
	}
	if fontDataSize == 0 || int(fontDataSize) >= len(data) {
		return nil, fmt.Errorf("invalid EOT FontDataSize %d (total %d)", fontDataSize, len(data))
	}

	var fontBytes []byte
	if eotSize >= fontDataSize && int(eotSize) <= len(data) {
		start := int(eotSize - fontDataSize)
		fontBytes = data[start:eotSize]
	} else {
		start := len(data) - int(fontDataSize)
		fontBytes = data[start:]
	}

	if _, err := sfnt.Parse(fontBytes); err != nil {
		return nil, fmt.Errorf("extracted EOT font is not valid TTF/OTF: %w", err)
	}
	return fontBytes, nil
}

// ExtractEmbeddedFonts unpacks all embedded fonts listed in presentation.xml.
func ExtractEmbeddedFonts(pkg *Package, pres *Presentation, outDir string) ([]ExtractedFont, []string) {
	if pkg == nil || pres == nil || len(pres.EmbeddedFonts) == 0 {
		return nil, nil
	}
	var out []ExtractedFont
	var warns []string
	var buf sfnt.Buffer

	extractOne := func(typeface, styleHint, partPath string) {
		if partPath == "" {
			return
		}
		raw, err := pkg.ReadFile(partPath)
		if err != nil {
			warns = append(warns, fmt.Sprintf("embedded font %q (%s): %v", typeface, partPath, err))
			return
		}
		ttf, err := ExtractEOT(raw)
		if err != nil {
			warns = append(warns, fmt.Sprintf("embedded font %q (%s): %v", typeface, partPath, err))
			return
		}
		fam := typeface
		sty := styleHint
		if f, err := sfnt.Parse(ttf); err == nil {
			if n, err := f.Name(&buf, sfnt.NameIDTypographicFamily); err == nil && n != "" {
				fam = n
			} else if n, err := f.Name(&buf, sfnt.NameIDFamily); err == nil && n != "" {
				fam = n
			}
			if s, err := f.Name(&buf, sfnt.NameIDTypographicSubfamily); err == nil && s != "" {
				sty = s
			} else if s, err := f.Name(&buf, sfnt.NameIDSubfamily); err == nil && s != "" {
				sty = s
			}
		}
		if sty == "" {
			sty = "Regular"
		}
		fileName := fmt.Sprintf("%s-%s.ttf", slug(fam, "font"), slug(sty, "regular"))
		rel := "fonts/" + fileName
		full := rel
		if outDir != "" {
			full = filepath.Join(outDir, "fonts", fileName)
		}
		out = append(out, ExtractedFont{
			Family:  fam,
			Style:   sty,
			RelPath: rel,
			OutPath: full,
			Data:    ttf,
		})
	}

	for _, ef := range pres.EmbeddedFonts {
		extractOne(ef.Typeface, "Regular", ef.Regular)
		extractOne(ef.Typeface, "Bold", ef.Bold)
		extractOne(ef.Typeface, "Italic", ef.Italic)
		extractOne(ef.Typeface, "Bold Italic", ef.BoldItalic)
	}
	return out, warns
}

type resolvedFont struct {
	family string
	style  string
	file   string
}

type fontResolver struct {
	theme          *Theme
	availableFonts map[string]bool
	figmaFonts     map[string][]string
	figmaLow       map[string]string
	embedded       map[string]ExtractedFont // FontKey(family, style) -> ExtractedFont
	embeddedFam    map[string]string        // squash(family) -> canonical family
	scanned        bool
	systemFiles    map[string]string // FontKey(family, style) -> path
	fontDirs       []string
	used           map[string]*htmlconv.FontUse
	order          []*htmlconv.FontUse
	fallbackSeen   map[string]bool
	warnings       []string
	lineRatios     map[string]float64
}

func newFontResolver(theme *Theme, available map[string]bool, figmaFonts map[string][]string, embedded []ExtractedFont, fontDirs []string) *fontResolver {
	r := &fontResolver{
		theme:          theme,
		availableFonts: available,
		figmaFonts:     figmaFonts,
		figmaLow:       make(map[string]string),
		embedded:       make(map[string]ExtractedFont),
		embeddedFam:    make(map[string]string),
		systemFiles:    make(map[string]string),
		fontDirs:       fontDirs,
		used:           make(map[string]*htmlconv.FontUse),
		fallbackSeen:   make(map[string]bool),
		lineRatios:     make(map[string]float64),
	}
	for fam := range figmaFonts {
		r.figmaLow[squashName(fam)] = fam
	}
	for _, ef := range embedded {
		r.embedded[htmlconv.FontKey(ef.Family, ef.Style)] = ef
		r.embeddedFam[squashName(ef.Family)] = ef.Family
	}
	return r
}

func (r *fontResolver) resolveTypeface(tf string) string {
	tf = strings.TrimSpace(tf)
	if r.theme != nil {
		switch tf {
		case "+mj-lt":
			if r.theme.FontScheme.MajorLatin != "" {
				return r.theme.FontScheme.MajorLatin
			}
		case "+mj-ea":
			if r.theme.FontScheme.MajorEA != "" {
				return r.theme.FontScheme.MajorEA
			}
			if r.theme.FontScheme.MajorLatin != "" {
				return r.theme.FontScheme.MajorLatin
			}
		case "+mn-lt":
			if r.theme.FontScheme.MinorLatin != "" {
				return r.theme.FontScheme.MinorLatin
			}
		case "+mn-ea":
			if r.theme.FontScheme.MinorEA != "" {
				return r.theme.FontScheme.MinorEA
			}
			if r.theme.FontScheme.MinorLatin != "" {
				return r.theme.FontScheme.MinorLatin
			}
		}
	}
	if tf == "" || strings.HasPrefix(tf, "+") {
		if r.theme != nil && r.theme.FontScheme.MinorLatin != "" {
			return r.theme.FontScheme.MinorLatin
		}
		return "Arial"
	}
	return tf
}

func (r *fontResolver) resolve(typeface string, bold, italic bool) resolvedFont {
	fam := r.resolveTypeface(typeface)
	style := "Regular"
	switch {
	case bold && italic:
		style = "Bold Italic"
	case bold:
		style = "Bold"
	case italic:
		style = "Italic"
	}

	if exact, ok := r.figmaLow[squashName(fam)]; ok {
		fam = exact
	} else if exact, ok := r.embeddedFam[squashName(fam)]; ok {
		fam = exact
	}
	wantStyle := style
	matched, fellBack := r.matchFigmaStyle(fam, wantStyle, bold, italic)
	style = matched
	if fellBack {
		k := fam + "|" + wantStyle
		if !r.fallbackSeen[k] {
			r.fallbackSeen[k] = true
			r.warnings = append(r.warnings, fmt.Sprintf("font %q has no %q style in Figma — using %q", fam, wantStyle, style))
		}
	}

	file := ""
	if ef, ok := r.embedded[htmlconv.FontKey(fam, style)]; ok {
		file = ef.OutPath
	} else if ef, ok := r.embedded[htmlconv.FontKey(fam, "Regular")]; ok && !bold && !italic {
		file = ef.OutPath
	} else {
		r.ensureScanned()
		if p, ok := r.systemFiles[htmlconv.FontKey(fam, style)]; ok {
			file = p
		}
	}

	res := resolvedFont{
		family: fam,
		style:  style,
		file:   file,
	}
	r.recordUse(res, bold, italic)
	return res
}

func fontLineHeightRatio(data []byte) (float64, bool) {
	f, err := sfnt.Parse(data)
	if err != nil {
		return 0, false
	}
	upem := f.UnitsPerEm()
	if upem <= 0 {
		return 0, false
	}
	var buf sfnt.Buffer
	m, err := f.Metrics(&buf, fixed.I(int(upem)), font.HintingNone)
	if err != nil || m.Height <= 0 {
		return 0, false
	}
	ratio := float64(m.Height) / float64(fixed.I(int(upem)))
	if ratio < 1.0 || ratio > 1.6 {
		return 0, false
	}
	return ratio, true
}

func (r *fontResolver) lineHeightRatio(rf resolvedFont) float64 {
	const fallbackRatio = 1.20
	if r == nil {
		return fallbackRatio
	}
	k := htmlconv.FontKey(rf.family, rf.style)
	if v, ok := r.lineRatios[k]; ok {
		return v
	}

	var data []byte
	if ef, ok := r.embedded[k]; ok && len(ef.Data) > 0 {
		data = ef.Data
	} else if ef, ok := r.embedded[htmlconv.FontKey(rf.family, "Regular")]; ok && len(ef.Data) > 0 {
		data = ef.Data
	} else if rf.file != "" {
		if b, err := os.ReadFile(rf.file); err == nil {
			data = b
		}
	}

	ratio := fallbackRatio
	if len(data) > 0 {
		if parsed, ok := fontLineHeightRatio(data); ok {
			ratio = parsed
		}
	}
	r.lineRatios[k] = ratio
	return ratio
}

func (r *fontResolver) matchFigmaStyle(family, wantStyle string, bold, italic bool) (string, bool) {
	styles, ok := r.figmaFonts[family]
	if !ok || len(styles) == 0 {
		return wantStyle, false
	}
	want := squashName(wantStyle)
	for _, s := range styles {
		if squashName(s) == want {
			return s, false
		}
	}
	if want == "regular" {
		for _, alt := range []string{"normal", "book", "roman"} {
			for _, s := range styles {
				if squashName(s) == alt {
					return s, false
				}
			}
		}
	}
	if bold && !italic {
		for _, alt := range []string{"semibold", "demibold", "medium"} {
			for _, s := range styles {
				if squashName(s) == alt {
					return s, false
				}
			}
		}
	}
	if bold && italic {
		for _, alt := range []string{"semibolditalic", "bold", "italic"} {
			for _, s := range styles {
				if squashName(s) == alt {
					return s, true
				}
			}
		}
	}
	for _, alt := range []string{"regular", "normal", "book", "roman"} {
		for _, s := range styles {
			if squashName(s) == alt {
				return s, true
			}
		}
	}
	return styles[0], true
}

func (r *fontResolver) ensureScanned() {
	if r.scanned {
		return
	}
	r.scanned = true
	dirs := r.fontDirs
	if len(dirs) == 0 {
		dirs = htmlconv.SystemFontDirs()
	}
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
			full := filepath.Join(dir, e.Name())
			data, err := os.ReadFile(full)
			if err != nil {
				continue
			}
			f, err := sfnt.Parse(data)
			if err != nil {
				continue
			}
			fam, _ := f.Name(&buf, sfnt.NameIDTypographicFamily)
			if fam == "" {
				fam, _ = f.Name(&buf, sfnt.NameIDFamily)
			}
			if fam == "" {
				continue
			}
			sub, _ := f.Name(&buf, sfnt.NameIDTypographicSubfamily)
			if sub == "" {
				sub, _ = f.Name(&buf, sfnt.NameIDSubfamily)
			}
			if sub == "" {
				sub = "Regular"
			}
			k := htmlconv.FontKey(fam, sub)
			if _, exists := r.systemFiles[k]; !exists {
				r.systemFiles[k] = full
			}
		}
	}
}

func (r *fontResolver) recordUse(res resolvedFont, bold, italic bool) {
	k := htmlconv.FontKey(res.family, res.style)
	if existing, ok := r.used[k]; ok {
		if res.file != "" && len(existing.Files) == 0 {
			existing.Files = []string{res.file}
			if existing.Figma == "no" {
				existing.Status = "install"
			}
		}
		return
	}
	weight := 400
	if bold {
		weight = 700
	}
	u := &htmlconv.FontUse{
		Family: res.family,
		Style:  res.style,
		Weight: weight,
		Italic: italic,
	}
	if res.file != "" {
		u.Files = []string{res.file}
	}
	if r.availableFonts != nil {
		if r.availableFonts[k] {
			u.Figma = "yes"
		} else {
			u.Figma = "no"
			if len(u.Files) > 0 {
				u.Status = "install"
			}
		}
	}
	r.used[k] = u
	r.order = append(r.order, u)
}

func squashName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
