package pptxconv

import (
	"archive/zip"
	"bytes"
	"testing"
)

func buildTestZIP(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create zip entry %s: %v", name, err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatalf("write zip entry %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

func TestParsePresentationAndRels(t *testing.T) {
	data := buildTestZIP(t, map[string]string{
		"ppt/presentation.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:presentation xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:sldMasterIdLst><p:sldMasterId id="2147483648" r:id="rId1"/></p:sldMasterIdLst>
  <p:sldIdLst>
    <p:sldId id="256" r:id="rId3"/>
    <p:sldId id="257" r:id="rId4"/>
  </p:sldIdLst>
  <p:sldSz cx="18288000" cy="13004800" type="custom"/>
  <p:embeddedFontLst>
    <p:embeddedFont>
      <p:font typeface="MiSans"/>
      <p:regular r:id="rId5"/>
    </p:embeddedFont>
  </p:embeddedFontLst>
</p:presentation>`,
		"ppt/_rels/presentation.xml.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideMaster" Target="slideMasters/slideMaster1.xml"/>
  <Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/theme" Target="theme/theme1.xml"/>
  <Relationship Id="rId3" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="slides/slide1.xml"/>
  <Relationship Id="rId4" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="slides/slide2.xml"/>
  <Relationship Id="rId5" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/font" Target="fonts/font1.fntdata"/>
</Relationships>`,
		"ppt/slides/_rels/slide1.xml.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideLayout" Target="../slideLayouts/slideLayout1.xml"/>
  <Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="../media/image1.png"/>
</Relationships>`,
	})

	pkg, err := OpenBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	defer pkg.Close()

	pres, err := pkg.ParsePresentation()
	if err != nil {
		t.Fatal(err)
	}
	if pres.SlideSize.CX != 18288000 || pres.SlideSize.CY != 13004800 {
		t.Fatalf("unexpected slide size: %+v", pres.SlideSize)
	}
	if len(pres.SlidePaths) != 2 || pres.SlidePaths[0] != "ppt/slides/slide1.xml" || pres.SlidePaths[1] != "ppt/slides/slide2.xml" {
		t.Fatalf("unexpected slide paths: %v", pres.SlidePaths)
	}
	if len(pres.MasterPaths) != 1 || pres.MasterPaths[0] != "ppt/slideMasters/slideMaster1.xml" {
		t.Fatalf("unexpected master paths: %v", pres.MasterPaths)
	}
	if len(pres.ThemePaths) != 1 || pres.ThemePaths[0] != "ppt/theme/theme1.xml" {
		t.Fatalf("unexpected theme paths: %v", pres.ThemePaths)
	}
	if len(pres.EmbeddedFonts) != 1 || pres.EmbeddedFonts[0].Typeface != "MiSans" || pres.EmbeddedFonts[0].Regular != "ppt/fonts/font1.fntdata" {
		t.Fatalf("unexpected embedded fonts: %+v", pres.EmbeddedFonts)
	}

	slideRels, err := pkg.ReadRels("ppt/slides/slide1.xml")
	if err != nil {
		t.Fatal(err)
	}
	if slideRels["rId1"].Target != "ppt/slideLayouts/slideLayout1.xml" {
		t.Fatalf("unexpected slideLayout rel: %+v", slideRels["rId1"])
	}
	if slideRels["rId2"].Target != "ppt/media/image1.png" {
		t.Fatalf("unexpected media rel: %+v", slideRels["rId2"])
	}
}

func TestParseThemeAndResolveColor(t *testing.T) {
	themeXML := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<a:theme xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" name="TestTheme">
  <a:themeElements>
    <a:clrScheme name="Test">
      <a:dk1><a:srgbClr val="112233"/></a:dk1>
      <a:lt1><a:srgbClr val="FFFFFF"/></a:lt1>
      <a:dk2><a:srgbClr val="1F2937"/></a:dk2>
      <a:lt2><a:srgbClr val="F3F4F6"/></a:lt2>
      <a:accent1><a:srgbClr val="4472C4"/></a:accent1>
      <a:accent2><a:srgbClr val="ED7D31"/></a:accent2>
      <a:accent3><a:srgbClr val="A5A5A5"/></a:accent3>
      <a:accent4><a:srgbClr val="FFC000"/></a:accent4>
      <a:accent5><a:srgbClr val="5B9BD5"/></a:accent5>
      <a:accent6><a:srgbClr val="70AD47"/></a:accent6>
      <a:hlink><a:srgbClr val="0563C1"/></a:hlink>
      <a:folHlink><a:srgbClr val="954F72"/></a:folHlink>
    </a:clrScheme>
    <a:fontScheme name="TestFonts">
      <a:majorFont><a:latin typeface="Golos Text"/><a:ea typeface="Golos Text"/></a:majorFont>
      <a:minorFont><a:latin typeface="Manrope"/><a:ea typeface="Manrope"/></a:minorFont>
    </a:fontScheme>
  </a:themeElements>
</a:theme>`

	theme, err := ParseTheme([]byte(themeXML))
	if err != nil {
		t.Fatal(err)
	}
	if theme.FontScheme.MajorLatin != "Golos Text" || theme.FontScheme.MinorLatin != "Manrope" {
		t.Fatalf("unexpected font scheme: %+v", theme.FontScheme)
	}

	clrMap := DefaultClrMap()
	col, ok := ResolveColor(&ColorSpec{
		Kind: "scheme",
		Val:  "tx1",
		Mods: []ColorMod{{Name: "alpha", Val: 0.5}},
	}, theme, clrMap)
	if !ok {
		t.Fatal("expected tx1 to resolve")
	}
	if col != (RGBA{0x11, 0x22, 0x33, 128}) {
		t.Fatalf("unexpected resolved color: %v", col)
	}

	// Test tint and shade
	tinted, ok := ResolveColor(&ColorSpec{
		Kind: "srgb",
		Val:  "000000",
		Mods: []ColorMod{{Name: "tint", Val: 0.5}},
	}, theme, clrMap)
	if !ok || tinted != (RGBA{128, 128, 128, 255}) {
		t.Fatalf("unexpected tinted color: %v (ok=%v)", tinted, ok)
	}

	shaded, ok := ResolveColor(&ColorSpec{
		Kind: "srgb",
		Val:  "FFFFFF",
		Mods: []ColorMod{{Name: "shade", Val: 0.5}},
	}, theme, clrMap)
	if !ok || shaded != (RGBA{128, 128, 128, 255}) {
		t.Fatalf("unexpected shaded color: %v (ok=%v)", shaded, ok)
	}

	// Test lumMod + lumOff on accent1
	lumCol, ok := ResolveColor(&ColorSpec{
		Kind: "scheme",
		Val:  "accent1",
		Mods: []ColorMod{{Name: "lumMod", Val: 0.5}, {Name: "lumOff", Val: 0.5}},
	}, theme, clrMap)
	if !ok || lumCol[0] <= 0x44 {
		t.Fatalf("expected lighter color from lumMod+lumOff, got %v (ok=%v)", lumCol, ok)
	}
}
