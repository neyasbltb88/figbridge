package pptxconv

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neyasbltb88/figbridge/internal/htmlconv"
)

func buildSyntheticEOT(ttf []byte, version, flags uint32) []byte {
	hdr := make([]byte, 82)
	eotSize := uint32(len(hdr) + len(ttf))
	binary.LittleEndian.PutUint32(hdr[0:4], eotSize)
	binary.LittleEndian.PutUint32(hdr[4:8], uint32(len(ttf)))
	binary.LittleEndian.PutUint32(hdr[8:12], version)
	binary.LittleEndian.PutUint32(hdr[12:16], flags)
	return append(hdr, ttf...)
}

func findAnySystemTTF(t *testing.T) []byte {
	t.Helper()
	for _, dir := range htmlconv.SystemFontDirs() {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".ttf") {
				continue
			}
			data, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err == nil && len(data) > 1000 {
				return data
			}
		}
	}
	t.Skip("no system .ttf font available for EOT extraction test")
	return nil
}

func TestExtractEOT(t *testing.T) {
	ttf := findAnySystemTTF(t)

	eot := buildSyntheticEOT(ttf, 0x00020001, 0)
	got, err := ExtractEOT(eot)
	if err != nil {
		t.Fatalf("ExtractEOT failed: %v", err)
	}
	if len(got) != len(ttf) {
		t.Fatalf("expected %d bytes, got %d", len(ttf), len(got))
	}

	compressed := buildSyntheticEOT(ttf, 0x00020001, 0x01)
	if _, err := ExtractEOT(compressed); err == nil {
		t.Fatal("expected error for compressed EOT (flags != 0)")
	}
}

func TestFontResolverThemeAndStatus(t *testing.T) {
	theme := &Theme{
		FontScheme: FontScheme{
			MajorLatin: "Golos Text",
			MinorLatin: "Manrope",
		},
	}
	avail := map[string]bool{
		htmlconv.FontKey("Golos Text", "Bold"): true,
	}
	figmaFonts := map[string][]string{
		"Golos Text": {"Regular", "Bold"},
	}
	embedded := []ExtractedFont{
		{
			Family:  "Manrope",
			Style:   "Regular",
			RelPath: "fonts/manrope-regular.ttf",
			OutPath: "/tmp/out/fonts/manrope-regular.ttf",
		},
	}
	r := newFontResolver(theme, avail, figmaFonts, embedded, []string{"/nonexistent"})

	maj := r.resolve("+mj-lt", true, false)
	if maj.family != "Golos Text" || maj.style != "Bold" {
		t.Fatalf("unexpected major font: %+v", maj)
	}
	mn := r.resolve("+mn-lt", false, false)
	if mn.family != "Manrope" || mn.style != "Regular" {
		t.Fatalf("unexpected minor font: %+v", mn)
	}

	if len(r.order) != 2 {
		t.Fatalf("expected 2 font uses, got %d", len(r.order))
	}
	if r.order[0].Figma != "yes" {
		t.Fatalf("expected Golos Text Bold Figma=yes, got %+v", r.order[0])
	}
	if r.order[1].Figma != "no" || r.order[1].Status != "install" || len(r.order[1].Files) != 1 {
		t.Fatalf("expected Manrope Regular Figma=no Status=install with file, got %+v", r.order[1])
	}
}

func TestFontResolverFauxBoldFallback(t *testing.T) {
	avail := map[string]bool{
		htmlconv.FontKey("Golos Text", "Regular"): true,
		htmlconv.FontKey("MiSans", "Normal"):      true,
	}
	figmaFonts := map[string][]string{
		"Golos Text": {"Regular"},
		"MiSans":     {"Normal"},
	}
	r := newFontResolver(nil, avail, figmaFonts, nil, []string{"/nonexistent"})

	g := r.resolve("Golos Text", true, false)
	if g.style != "Regular" {
		t.Fatalf("expected Golos Text Bold fallback to Regular, got %q", g.style)
	}
	m := r.resolve("MiSans", true, false)
	if m.style != "Normal" {
		t.Fatalf("expected MiSans Bold fallback to Normal, got %q", m.style)
	}
	if len(r.warnings) != 2 {
		t.Fatalf("expected 2 fallback warnings, got %v", r.warnings)
	}
	for _, u := range r.order {
		if u.Figma != "yes" {
			t.Fatalf("expected Figma=yes after fallback, got %+v", u)
		}
	}
}


func TestFontLineHeightRatio(t *testing.T) {
	r := newFontResolver(nil, nil, nil, nil, []string{"/nonexistent"})
	if got := r.lineHeightRatio(resolvedFont{family: "Missing", style: "Regular"}); got != 1.20 {
		t.Fatalf("expected fallback 1.20, got %v", got)
	}

	ttf := findAnySystemTTF(t)
	ratio, ok := fontLineHeightRatio(ttf)
	if !ok || ratio < 1.0 || ratio > 1.6 {
		t.Fatalf("unexpected TTF line height ratio: ok=%v ratio=%v", ok, ratio)
	}
	r2 := newFontResolver(nil, nil, nil, []ExtractedFont{{
		Family: "TestTTF",
		Style:  "Regular",
		Data:   ttf,
	}}, []string{"/nonexistent"})
	if got := r2.lineHeightRatio(resolvedFont{family: "TestTTF", style: "Regular"}); got != ratio {
		t.Fatalf("expected cached ratio %v, got %v", ratio, got)
	}
}
