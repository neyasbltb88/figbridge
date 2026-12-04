package psdconv

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/vkhanhqui/figma-mcp-go/internal/htmlconv"
	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

type fontMetrics struct {
	ascent  float64 // ratio of em (e.g. 0.8)
	descent float64 // positive ratio of em (e.g. 0.2)
}

type scannedFont struct {
	psName  string
	family  string
	style   string
	path    string
	metrics fontMetrics
}

type resolvedFont struct {
	family          string
	style           string
	file            string
	metrics         fontMetrics
	metricsFallback bool
}

type fontResolver struct {
	opts     Options
	scanned  bool
	byPS     map[string]*scannedFont
	byPSLow  map[string]*scannedFont
	figmaLow map[string]string // squash(family) -> exact Figma family
	used     map[string]*htmlconv.FontUse
	order    []*htmlconv.FontUse
}

func newFontResolver(opts Options) *fontResolver {
	r := &fontResolver{
		opts:     opts,
		byPS:     make(map[string]*scannedFont),
		byPSLow:  make(map[string]*scannedFont),
		figmaLow: make(map[string]string),
		used:     make(map[string]*htmlconv.FontUse),
	}
	for fam := range opts.FigmaFonts {
		r.figmaLow[squashName(fam)] = fam
	}
	return r
}

func (r *fontResolver) ensureScanned() {
	if r.scanned {
		return
	}
	r.scanned = true
	dirs := r.opts.FontDirs
	if len(dirs) == 0 {
		if r.opts.PsdDir != "" {
			dirs = append(dirs, r.opts.PsdDir)
			if entries, err := os.ReadDir(r.opts.PsdDir); err == nil {
				for _, e := range entries {
					if e.IsDir() {
						dirs = append(dirs, filepath.Join(r.opts.PsdDir, e.Name()))
					}
				}
			}
		}
		dirs = append(dirs, htmlconv.SystemFontDirs()...)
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
			ps, _ := f.Name(&buf, sfnt.NameIDPostScript)
			if ps == "" {
				continue
			}
			fam, _ := f.Name(&buf, sfnt.NameIDTypographicFamily)
			if fam == "" {
				fam, _ = f.Name(&buf, sfnt.NameIDFamily)
			}
			sub, _ := f.Name(&buf, sfnt.NameIDTypographicSubfamily)
			if sub == "" {
				sub, _ = f.Name(&buf, sfnt.NameIDSubfamily)
			}
			m := fontMetrics{ascent: 0.8, descent: 0.2}
			if met, err := f.Metrics(&buf, fixed.Int26_6(1000<<6), font.HintingNone); err == nil {
				a := float64(met.Ascent) / (1000 * 64)
				d := float64(met.Descent) / (1000 * 64)
				if a > 0 && a+d > 0 {
					m = fontMetrics{ascent: a, descent: d}
				}
			}
			sf := &scannedFont{
				psName:  ps,
				family:  fam,
				style:   sub,
				path:    full,
				metrics: m,
			}
			if sf.style == "" {
				sf.style = "Regular"
			}
			if _, ok := r.byPS[ps]; !ok {
				r.byPS[ps] = sf
			}
			low := strings.ToLower(ps)
			if _, ok := r.byPSLow[low]; !ok {
				r.byPSLow[low] = sf
			}
		}
	}
}

func (r *fontResolver) resolve(psName string, fauxBold, fauxItalic bool, warn func(string)) resolvedFont {
	if psName == "" {
		psName = "Inter-Regular"
	}
	r.ensureScanned()

	var res resolvedFont
	sf := r.byPS[psName]
	if sf == nil {
		sf = r.byPSLow[strings.ToLower(psName)]
	}
	if sf != nil {
		res = resolvedFont{
			family:  sf.family,
			style:   sf.style,
			file:    sf.path,
			metrics: sf.metrics,
		}
	} else {
		fam, sty := parsePostScriptName(psName)
		res = resolvedFont{
			family:          fam,
			style:           sty,
			metrics:         fontMetrics{ascent: 0.8, descent: 0.2},
			metricsFallback: true,
		}
	}

	// Match family and style spelling against Figma's font list if available.
	if exactFam, ok := r.figmaLow[squashName(res.family)]; ok {
		res.family = exactFam
	} else if res.file == "" {
		res.family = splitCamelCase(res.family)
		if exactFam, ok := r.figmaLow[squashName(res.family)]; ok {
			res.family = exactFam
		}
	}
	res.style = r.matchFigmaStyle(res.family, res.style)

	// Apply fauxBold / fauxItalic rules.
	if fauxBold {
		newStyle, ok := r.pickFauxBold(res.family, res.style)
		if ok {
			res.style = newStyle
		}
		warn(fmt.Sprintf("fauxBold on %q mapped to style %q", psName, res.style))
	}
	if fauxItalic {
		newStyle, ok := r.pickFauxItalic(res.family, res.style)
		if ok {
			res.style = newStyle
		}
		warn(fmt.Sprintf("fauxItalic on %q mapped to style %q", psName, res.style))
	}

	if res.metricsFallback {
		warn(fmt.Sprintf("font file for %q not found — default ascent 0.8 / descent 0.2 used", psName))
	}

	r.recordUse(res)
	return res
}

func (r *fontResolver) matchFigmaStyle(family, style string) string {
	styles, ok := r.opts.FigmaFonts[family]
	if !ok || len(styles) == 0 {
		return style
	}
	want := squashName(style)
	for _, s := range styles {
		if squashName(s) == want {
			return s
		}
	}
	if want == "regular" {
		for _, alt := range []string{"normal", "book", "roman"} {
			for _, s := range styles {
				if squashName(s) == alt {
					return s
				}
			}
		}
	}
	return style
}

func (r *fontResolver) pickFauxBold(family, curStyle string) (string, bool) {
	if r.opts.AvailableFonts == nil {
		if strings.Contains(strings.ToLower(curStyle), "italic") {
			return "Bold Italic", true
		}
		return "Bold", true
	}
	styles := r.opts.FigmaFonts[family]
	isItal := strings.Contains(strings.ToLower(curStyle), "italic")
	candidates := []string{"Bold", "SemiBold", "Semi Bold"}
	if isItal {
		candidates = []string{"Bold Italic", "SemiBold Italic", "Semi Bold Italic", "Bold", "SemiBold"}
	}
	for _, c := range candidates {
		for _, s := range styles {
			if squashName(s) == squashName(c) {
				return s, true
			}
		}
		if r.opts.AvailableFonts[htmlconv.FontKey(family, c)] {
			return c, true
		}
	}
	return curStyle, false
}

func (r *fontResolver) pickFauxItalic(family, curStyle string) (string, bool) {
	if r.opts.AvailableFonts == nil {
		if strings.Contains(strings.ToLower(curStyle), "bold") {
			return "Bold Italic", true
		}
		return "Italic", true
	}
	styles := r.opts.FigmaFonts[family]
	isBold := strings.Contains(strings.ToLower(curStyle), "bold")
	candidates := []string{"Italic"}
	if isBold {
		candidates = []string{"Bold Italic", "Italic"}
	}
	for _, c := range candidates {
		for _, s := range styles {
			if squashName(s) == squashName(c) {
				return s, true
			}
		}
		if r.opts.AvailableFonts[htmlconv.FontKey(family, c)] {
			return c, true
		}
	}
	return curStyle, false
}

func (r *fontResolver) recordUse(res resolvedFont) {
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
	u := &htmlconv.FontUse{
		Family: res.family,
		Style:  res.style,
	}
	if res.file != "" {
		u.Files = []string{res.file}
	}
	if r.opts.AvailableFonts != nil {
		if r.opts.AvailableFonts[k] {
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

func parsePostScriptName(ps string) (family, style string) {
	style = "Regular"
	family = ps
	if i := strings.LastIndexByte(ps, '-'); i >= 0 {
		family = ps[:i]
		s := ps[i+1:]
		style = normalizeStyleName(s)
	} else {
		for _, suf := range []string{"MT", "PS"} {
			family = strings.TrimSuffix(family, suf)
		}
	}
	return family, style
}

func normalizeStyleName(s string) string {
	s = strings.TrimSpace(s)
	for _, suf := range []string{"MT", "PS"} {
		s = strings.TrimSuffix(s, suf)
	}
	switch strings.ToLower(s) {
	case "", "normal", "book", "roman", "regular":
		return "Regular"
	}
	if s != "Italic" && strings.HasSuffix(s, "Italic") && !strings.Contains(s, " ") {
		s = strings.TrimSuffix(s, "Italic") + " Italic"
	}
	if s != "Oblique" && strings.HasSuffix(s, "Oblique") && !strings.Contains(s, " ") {
		s = strings.TrimSuffix(s, "Oblique") + " Oblique"
	}
	return s
}

func splitCamelCase(s string) string {
	if strings.Contains(s, " ") {
		return s
	}
	runes := []rune(s)
	var b strings.Builder
	for i, r := range runes {
		if i > 0 && unicode.IsUpper(r) {
			prev := runes[i-1]
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if unicode.IsLower(prev) || (unicode.IsUpper(prev) && nextLower) {
				b.WriteByte(' ')
			}
		}
		b.WriteRune(r)
	}
	return b.String()
}

func squashName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}
