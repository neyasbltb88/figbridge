package pptxconv

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestConvertFileAndSlideFilter(t *testing.T) {
	tmp := t.TempDir()
	pptxPath := filepath.Join(tmp, "deck.pptx")

	ttf := findAnySystemTTF(t)
	eot := buildSyntheticEOT(ttf, 0x00020001, 0)
	pngBytes := makeTestPNG(20, 20)

	data := buildTestZIPBytes(t, map[string][]byte{
		"ppt/presentation.xml": []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:presentation xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:sldIdLst>
    <p:sldId id="256" r:id="rId1"/>
    <p:sldId id="257" r:id="rId2"/>
  </p:sldIdLst>
  <p:sldSz cx="12192000" cy="6858000" type="screen16x9"/>
  <p:embeddedFontLst>
    <p:embeddedFont><p:font typeface="TestEmbedded"/><p:regular r:id="rId3"/></p:embeddedFont>
  </p:embeddedFontLst>
</p:presentation>`),
		"ppt/_rels/presentation.xml.rels": []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="slides/slide1.xml"/>
  <Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="slides/slide2.xml"/>
  <Relationship Id="rId3" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/font" Target="fonts/font1.fntdata"/>
</Relationships>`),
		"ppt/fonts/font1.fntdata": eot,
		"ppt/slides/_rels/slide1.xml.rels": []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rIdImg" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="../media/pic.png"/>
</Relationships>`),
		"ppt/media/pic.png": pngBytes,
		"ppt/slides/slide1.xml": []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:sld xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:cSld name="Intro"><p:spTree>
    <p:pic><p:nvPicPr><p:cNvPr id="2" name="Logo"/><p:cNvPicPr/><p:nvPr/></p:nvPicPr><p:blipFill><a:blip r:embed="rIdImg"/></p:blipFill><p:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="952500" cy="952500"/></a:xfrm><a:prstGeom prst="rect"/></p:spPr></p:pic>
  </p:spTree></p:cSld>
</p:sld>`),
		"ppt/slides/slide2.xml": []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:sld xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:cSld name="Outro"><p:spTree>
    <p:sp><p:nvSpPr><p:cNvPr id="2" name="Star"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="952500" cy="952500"/></a:xfrm><a:prstGeom prst="star5"/><a:solidFill><a:srgbClr val="FFCC00"/></a:solidFill></p:spPr></p:sp>
  </p:spTree></p:cSld>
</p:sld>`),
	})
	if err := os.WriteFile(pptxPath, data, 0644); err != nil {
		t.Fatal(err)
	}

	s, err := ConvertFile(context.Background(), RunOptions{
		File:          pptxPath,
		Hidden:        true,
		SkipRenderRef: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.FrameRefs) != 2 {
		t.Fatalf("expected 2 slides, got %d", len(s.FrameRefs))
	}
	if s.FrameRefs[0].W != 1280 || s.FrameRefs[0].H != 720 {
		t.Fatalf("expected 1280x720 at 96 DPI, got %vx%v", s.FrameRefs[0].W, s.FrameRefs[0].H)
	}
	if s.FrameRefs[1].Y != 720+160 {
		t.Fatalf("expected second slide Y=%d, got %v", 720+160, s.FrameRefs[1].Y)
	}

	outDir := OutDir(pptxPath, "")
	for _, rel := range []string{"tree.json", "summary.json"} {
		if _, err := os.Stat(filepath.Join(outDir, rel)); err != nil {
			t.Fatalf("missing %s: %v", rel, err)
		}
	}
	if entries, err := os.ReadDir(filepath.Join(outDir, "images")); err != nil || len(entries) != 1 {
		t.Fatalf("expected 1 image file, got %d (err=%v)", len(entries), err)
	}
	if entries, err := os.ReadDir(filepath.Join(outDir, "icons")); err != nil || len(entries) != 1 {
		t.Fatalf("expected 1 icon file, got %d (err=%v)", len(entries), err)
	}
	if entries, err := os.ReadDir(filepath.Join(outDir, "fonts")); err != nil || len(entries) != 1 {
		t.Fatalf("expected 1 extracted font file, got %d (err=%v)", len(entries), err)
	}

	// Test slides filter
	out2 := filepath.Join(tmp, "filtered")
	s2, err := ConvertFile(context.Background(), RunOptions{
		File:          pptxPath,
		Out:           out2,
		Slides:        []string{"2"},
		SkipRenderRef: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(s2.FrameRefs) != 1 || s2.FrameRefs[0].Title != "Outro" {
		t.Fatalf("unexpected filtered slides: %+v", s2.FrameRefs)
	}
}

func TestConvertSampleZOOOptTorg(t *testing.T) {
	sample := filepath.Join("..", "..", "benchmark", "sources", "ЗооОптТорг.рф — мокапы носителей.pptx")
	if _, err := os.Stat(sample); err != nil {
		t.Skipf("sample pptx not present: %v", err)
	}

	outDir := filepath.Join(t.TempDir(), "zoo.figma")
	s, err := ConvertFile(context.Background(), RunOptions{
		File:          sample,
		Out:           outDir,
		Hidden:        true,
		SkipRenderRef: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.FrameRefs) != 5 {
		t.Fatalf("expected 5 slides, got %d", len(s.FrameRefs))
	}
	for i, fr := range s.FrameRefs {
		if fr.W != 1440 || fr.H != 1024 {
			t.Fatalf("slide %d: expected 1440x1024, got %vx%v", i+1, fr.W, fr.H)
		}
	}
	if s.Counts.ImageFiles == 0 {
		t.Fatal("expected non-zero image files")
	}
	if s.Counts.IconFiles == 0 {
		t.Fatal("expected non-zero icon files (custGeom)")
	}
	fontEntries, err := os.ReadDir(filepath.Join(outDir, "fonts"))
	if err != nil || len(fontEntries) != 3 {
		t.Fatalf("expected 3 extracted fonts in fonts/, got %d (err=%v)", len(fontEntries), err)
	}
	if len(s.Fonts) == 0 {
		t.Fatal("expected resolved fonts in summary")
	}
}
