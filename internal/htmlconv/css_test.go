package htmlconv

import (
	"math"
	"testing"
)

func TestParseColor(t *testing.T) {
	cases := map[string]string{
		"rgb(255, 90, 31)":       "#FF5A1F",
		"rgba(0, 0, 0, 0.5)":     "#00000080",
		"#abc":                   "#AABBCC",
		"#11223344":              "#11223344",
		"rgb(255 255 255 / 50%)": "#FFFFFF80",
	}
	for in, want := range cases {
		c, ok := parseColor(in)
		if !ok || c.hex() != want {
			t.Errorf("parseColor(%q) = %s, %v; want %s", in, c.hex(), ok, want)
		}
	}
	if _, ok := parseColor("oklch(0.7 0.1 30)"); ok {
		t.Error("oklch should not parse")
	}
}

func TestParseShadows(t *testing.T) {
	got := parseShadows("rgba(0, 0, 0, 0.12) 0px 1px 3px 0px, rgb(255, 0, 0) 2px 4px 8px 2px inset")
	if len(got) != 2 {
		t.Fatalf("got %d effects", len(got))
	}
	a := got[0].(map[string]interface{})
	if a["type"] != "DROP_SHADOW" || a["color"] != "#0000001F" || a["offsetY"] != 1.0 || a["radius"] != 3.0 {
		t.Errorf("first = %v", a)
	}
	b := got[1].(map[string]interface{})
	if b["type"] != "INNER_SHADOW" || b["spread"] != 2.0 {
		t.Errorf("second = %v", b)
	}
	if parseShadows("none") != nil {
		t.Error("none should give nothing")
	}
}

func near4(a, b float64) bool { return math.Abs(a-b) < 1e-3 }

func TestLinearGradientTransform(t *testing.T) {
	// Top to bottom is Figma's [[0, 1, 0], [-1, 0, 1]].
	p := linearGradient("rgb(255, 0, 0), rgb(0, 0, 255)", 100, 100)
	m := p["gradientTransform"].([][]float64)
	want := [][]float64{{0, 1, 0}, {-1, 0, 1}}
	for i := range want {
		for j := range want[i] {
			if !near4(m[i][j], want[i][j]) {
				t.Fatalf("to bottom: %v, want %v", m, want)
			}
		}
	}
	// Left to right on a wide box: the gradient position u runs 0 → 1 across, whatever y.
	p = linearGradient("90deg, rgb(255, 0, 0) 0%, rgb(0, 0, 255) 100%", 200, 50)
	m = p["gradientTransform"].([][]float64)
	u := func(x, y float64) float64 { return m[0][0]*x + m[0][1]*y + m[0][2] }
	for _, y := range []float64{0, 0.5, 1} {
		if !near4(u(0, y), 0) || !near4(u(1, y), 1) || !near4(u(0.5, y), 0.5) {
			t.Fatalf("90deg: u(0,%v)=%v u(1,%v)=%v", y, u(0, y), y, u(1, y))
		}
	}
	stops := p["gradientStops"].([]interface{})
	if len(stops) != 2 || stops[1].(map[string]interface{})["position"] != 1.0 {
		t.Errorf("stops = %v", stops)
	}
}

func TestStopsWithoutPositions(t *testing.T) {
	s := stopsOf([]string{"rgb(0, 0, 0)", "rgb(1, 1, 1)", "rgb(2, 2, 2) 80%", "rgb(3, 3, 3)"}, 100)
	want := []float64{0, 0.4, 0.8, 1}
	for i, st := range s {
		if !near4(st.pos, want[i]) {
			t.Fatalf("positions = %v, want %v", s, want)
		}
	}
}

func TestRadialGradientCentered(t *testing.T) {
	// A circle reaching the sides of a square is Figma's default radial: the identity.
	p := radialGradient("circle closest-side at 50% 50%, rgb(255, 255, 255), rgb(0, 0, 0)", 100, 100)
	m := p["gradientTransform"].([][]float64)
	want := [][]float64{{1, 0, 0}, {0, 1, 0}}
	for i := range want {
		for j := range want[i] {
			if !near4(m[i][j], want[i][j]) {
				t.Fatalf("radial: %v, want %v", m, want)
			}
		}
	}
}

func TestPlatformStyle(t *testing.T) {
	cases := [][4]string{
		{"Segoe UI Semibold", "SegoeUI-Semibold", "Segoe UI", "Semibold"},
		{"Arial", "Arial-BoldMT", "Arial", "Bold"},
		{"Arial", "ArialMT", "Arial", "Regular"},
		{"Arial", "Arial-BoldItalicMT", "Arial", "Bold Italic"},
		{"Segoe UI", "SegoeUI", "Segoe UI", "Regular"},
	}
	for _, c := range cases {
		fam, style := platformStyle(c[0], c[1])
		if fam != c[2] || style != c[3] {
			t.Errorf("platformStyle(%q, %q) = %q, %q; want %q, %q", c[0], c[1], fam, style, c[2], c[3])
		}
	}
}

func TestStripStyleWords(t *testing.T) {
	avail := map[string]bool{FontKey("Manrope", "Regular"): true, FontKey("Cormorant Garamond", "Regular"): true}
	if got := stripStyleWords("Manrope ExtraLight", "Regular", avail); got != "Manrope" {
		t.Errorf("stripStyleWords = %q, want Manrope", got)
	}
	if got := stripStyleWords("Cormorant Garamond Light", "Regular", avail); got != "Cormorant Garamond" {
		t.Errorf("stripStyleWords = %q, want Cormorant Garamond", got)
	}
	// Nothing to strip, or the stripped name is not in Figma either → "".
	if got := stripStyleWords("Manrope", "Regular", avail); got != "" {
		t.Errorf("one word stays: %q", got)
	}
	if got := stripStyleWords("Manrope Light", "Bold", avail); got != "" {
		t.Errorf("Manrope Bold is not available: %q", got)
	}
}

func TestStyleName(t *testing.T) {
	if s := styleName(600, false); s != "SemiBold" {
		t.Error(s)
	}
	if s := styleName(400, true); s != "Italic" {
		t.Error(s)
	}
	if s := styleName(700, true); s != "Bold Italic" {
		t.Error(s)
	}
}

func TestRotationOf(t *testing.T) {
	deg, other := rotationOf("matrix(0.866025, 0.5, -0.5, 0.866025, 0, 0)")
	if math.Abs(deg-30) > 0.01 || other {
		t.Errorf("rotate(30deg) = %v, %v", deg, other)
	}
	if _, other := rotationOf("matrix(2, 0, 0, 2, 0, 0)"); !other {
		t.Error("scale should be reported")
	}
}
