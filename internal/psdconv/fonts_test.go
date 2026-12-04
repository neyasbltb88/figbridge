package psdconv

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vkhanhqui/figma-mcp-go/internal/htmlconv"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"
)

func TestFontResolverPostScriptAndMetrics(t *testing.T) {
	dir := t.TempDir()
	ttfPath := filepath.Join(dir, "Go-Regular.ttf")
	if err := os.WriteFile(ttfPath, goregular.TTF, 0644); err != nil {
		t.Fatalf("write goregular.TTF: %v", err)
	}

	r := newFontResolver(Options{
		FontDirs: []string{dir},
		AvailableFonts: map[string]bool{
			htmlconv.FontKey("Golos Text", "Regular"): true,
			htmlconv.FontKey("Manrope", "Regular"):    false,
		},
		FigmaFonts: map[string][]string{
			"Golos Text": {"Regular", "Semi Bold"},
			"Manrope":    {"Regular"},
			"MiSans":     {"Regular"},
		},
	})

	var warns []string
	warn := func(m string) { warns = append(warns, m) }

	// GolosText-Regular without file, with Figma family "Golos Text" -> "Golos Text" / "Regular"
	g := r.resolve("GolosText-Regular", false, false, warn)
	if g.family != "Golos Text" || g.style != "Regular" {
		t.Fatalf("GolosText-Regular = %q / %q", g.family, g.style)
	}

	// MiSans-Normal -> MiSans / Regular
	ms := r.resolve("MiSans-Normal", false, false, warn)
	if ms.family != "MiSans" || ms.style != "Regular" {
		t.Fatalf("MiSans-Normal = %q / %q", ms.family, ms.style)
	}

	// Manrope-Regular -> Manrope / Regular
	mr := r.resolve("Manrope-Regular", false, false, warn)
	if mr.family != "Manrope" || mr.style != "Regular" {
		t.Fatalf("Manrope-Regular = %q / %q", mr.family, mr.style)
	}

	// Arial-BoldItalicMT -> Arial / Bold Italic
	ar := r.resolve("Arial-BoldItalicMT", false, false, warn)
	if ar.family != "Arial" || ar.style != "Bold Italic" {
		t.Fatalf("Arial-BoldItalicMT = %q / %q", ar.family, ar.style)
	}

	// Go-Regular from TTF file -> real hhea metrics (not fallback)
	f, err := sfnt.Parse(goregular.TTF)
	if err != nil {
		t.Fatalf("parse goregular: %v", err)
	}
	var sbuf sfnt.Buffer
	ps, _ := f.Name(&sbuf, sfnt.NameIDPostScript)
	gr := r.resolve(ps, false, false, warn)
	if gr.file != ttfPath || gr.metricsFallback {
		t.Fatalf("%s = %+v", ps, gr)
	}
	if gr.metrics.ascent <= 0.5 || gr.metrics.ascent >= 1.2 {
		t.Fatalf("Go-Regular ascent = %v", gr.metrics.ascent)
	}

	// fauxBold with Figma having Semi Bold (no Bold) -> Semi Bold
	fb := r.resolve("GolosText-Regular", true, false, warn)
	if fb.style != "Semi Bold" {
		t.Fatalf("fauxBold Golos Text = %q, want Semi Bold", fb.style)
	}

	// fauxBold without Figma checked -> Bold
	rNoFigma := newFontResolver(Options{FontDirs: []string{dir}})
	fbNo := rNoFigma.resolve("GolosText-Regular", true, false, warn)
	if fbNo.style != "Bold" {
		t.Fatalf("fauxBold without Figma = %q, want Bold", fbNo.style)
	}
}
