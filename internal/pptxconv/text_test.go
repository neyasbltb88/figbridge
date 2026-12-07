package pptxconv

import "testing"

func TestConvertTextBodyRangesBulletsAndInsets(t *testing.T) {
	data := buildTestZIPBytes(t, map[string][]byte{
		"ppt/presentation.xml": []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:presentation xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:sldIdLst><p:sldId id="256" r:id="rId1"/></p:sldIdLst>
  <p:sldSz cx="18288000" cy="13004800" type="custom"/>
</p:presentation>`),
		"ppt/_rels/presentation.xml.rels": []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="slides/slide1.xml"/>
</Relationships>`),
		"ppt/slides/slide1.xml": []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:sld xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:cSld>
    <p:spTree>
      <p:sp>
        <p:nvSpPr><p:cNvPr id="2" name="TitleBox"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr>
        <p:spPr>
          <a:xfrm><a:off x="127000" y="127000"/><a:ext cx="2540000" cy="1270000"/></a:xfrm>
          <a:prstGeom prst="rect"/>
          <a:noFill/>
        </p:spPr>
        <p:txBody>
          <a:bodyPr lIns="127000" tIns="63500" rIns="127000" bIns="63500" anchor="ctr" wrap="none"/>
          <a:lstStyle/>
          <a:p>
            <a:pPr algn="ctr"><a:lnSpc><a:spcPct val="120000"/></a:lnSpc></a:pPr>
            <a:r><a:rPr sz="2000" b="1"><a:solidFill><a:srgbClr val="111111"/></a:solidFill><a:latin typeface="MiSans"/></a:rPr><a:t>Hello beautiful </a:t></a:r>
            <a:r><a:rPr sz="1600"><a:solidFill><a:srgbClr val="FF0000"/></a:solidFill><a:latin typeface="MiSans"/></a:rPr><a:t>World</a:t></a:r>
          </a:p>
          <a:p>
            <a:pPr algn="l"><a:buAutoNum type="arabicPeriod" startAt="1"/></a:pPr>
            <a:r><a:rPr sz="1400"><a:solidFill><a:srgbClr val="111111"/></a:solidFill><a:latin typeface="MiSans"/></a:rPr><a:t>First item</a:t></a:r>
          </a:p>
        </p:txBody>
      </p:sp>
    </p:spTree>
  </p:cSld>
</p:sld>`),
	})

	pkg, err := OpenBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	defer pkg.Close()

	res, err := Convert(pkg, Options{FontDirs: []string{"/nonexistent"}})
	if err != nil {
		t.Fatal(err)
	}
	slide := res.Result.Root.Children[0]
	if len(slide.Children) != 1 {
		t.Fatalf("expected 1 text node, got %d", len(slide.Children))
	}
	txt := slide.Children[0]
	if txt.Type != "text" {
		t.Fatalf("expected standalone text node, got %s", txt.Type)
	}
	// x = 10 + 10 (lIns) = 20, y = 10 + 5 (tIns) = 15
	if txt.Props["x"] != 20.0 || txt.Props["y"] != 15.0 {
		t.Fatalf("unexpected inset position: x=%v y=%v", txt.Props["x"], txt.Props["y"])
	}
	if txt.Props["text"] != "Hello beautiful World\n1. First item" {
		t.Fatalf("unexpected text: %q", txt.Props["text"])
	}
	if txt.Props["textAlignHorizontal"] != "CENTER" || txt.Props["textAlignVertical"] != "CENTER" {
		t.Fatalf("unexpected alignment: %v / %v", txt.Props["textAlignHorizontal"], txt.Props["textAlignVertical"])
	}
	if txt.Props["textAutoResize"] != "NONE" {
		t.Fatalf("expected NONE, got %v", txt.Props["textAutoResize"])
	}
	if txt.Props["lineHeight"] != "144%" {
		t.Fatalf("expected lineHeight 144%%, got %v", txt.Props["lineHeight"])
	}
	if _, ok := txt.Props["ranges"]; !ok {
		t.Fatal("expected ranges for mixed-style runs")
	}
}


func TestWrapNonePreservesExactBox(t *testing.T) {
	data := buildTestZIPBytes(t, map[string][]byte{
		"ppt/presentation.xml": []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:presentation xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:sldIdLst><p:sldId id="256" r:id="rId1"/></p:sldIdLst>
  <p:sldSz cx="18288000" cy="13004800" type="custom"/>
</p:presentation>`),
		"ppt/_rels/presentation.xml.rels": []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="slides/slide1.xml"/>
</Relationships>`),
		"ppt/slides/slide1.xml": []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:sld xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:cSld>
    <p:spTree>
      <p:sp>
        <p:nvSpPr><p:cNvPr id="2" name="CenteredBox"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr>
        <p:spPr>
          <a:xfrm><a:off x="1905000" y="8788400"/><a:ext cx="14478000" cy="279400"/></a:xfrm>
          <a:prstGeom prst="rect"/>
          <a:noFill/>
        </p:spPr>
        <p:txBody>
          <a:bodyPr lIns="0" tIns="0" rIns="0" bIns="0" anchor="ctr" wrap="none"/>
          <a:lstStyle/>
          <a:p>
            <a:pPr algn="ctr"/>
            <a:r><a:rPr sz="1300"/><a:t>Centered note</a:t></a:r>
          </a:p>
        </p:txBody>
      </p:sp>
      <p:sp>
        <p:nvSpPr><p:cNvPr id="3" name="RightBox"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr>
        <p:spPr>
          <a:xfrm><a:off x="11684000" y="1295400"/><a:ext cx="2413000" cy="508000"/></a:xfrm>
          <a:prstGeom prst="rect"/>
          <a:noFill/>
        </p:spPr>
        <p:txBody>
          <a:bodyPr lIns="0" tIns="0" rIns="0" bIns="0" anchor="ctr" wrap="none"/>
          <a:lstStyle/>
          <a:p>
            <a:pPr algn="r"/>
            <a:r><a:rPr sz="1400"/><a:t>8 800 555-35-35</a:t></a:r>
          </a:p>
        </p:txBody>
      </p:sp>
    </p:spTree>
  </p:cSld>
</p:sld>`),
	})

	pkg, err := OpenBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	defer pkg.Close()

	res, err := Convert(pkg, Options{FontDirs: []string{"/nonexistent"}})
	if err != nil {
		t.Fatal(err)
	}
	slide := res.Result.Root.Children[0]
	if len(slide.Children) != 2 {
		t.Fatalf("expected 2 text nodes, got %d", len(slide.Children))
	}
	c := slide.Children[0]
	if c.Props["textAutoResize"] != "NONE" || c.Props["x"] != 150.0 || c.Props["width"] != 1140.0 || c.Props["height"] != 22.0 {
		t.Fatalf("centered box mismatch: %+v", c.Props)
	}
	r := slide.Children[1]
	if r.Props["textAutoResize"] != "NONE" || r.Props["x"] != 920.0 || r.Props["width"] != 190.0 || r.Props["height"] != 40.0 || r.Props["textAlignHorizontal"] != "RIGHT" {
		t.Fatalf("right box mismatch: %+v", r.Props)
	}
}


func TestVerticalTextBodyVert(t *testing.T) {
	data := buildTestZIPBytes(t, map[string][]byte{
		"ppt/presentation.xml": []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:presentation xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:sldIdLst><p:sldId id="256" r:id="rId1"/></p:sldIdLst>
  <p:sldSz cx="18288000" cy="13004800" type="custom"/>
</p:presentation>`),
		"ppt/_rels/presentation.xml.rels": []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="slides/slide1.xml"/>
</Relationships>`),
		"ppt/slides/slide1.xml": []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:sld xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:cSld>
    <p:spTree>
      <p:sp>
        <p:nvSpPr><p:cNvPr id="2" name="SpineCW"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr>
        <p:spPr>
          <a:xfrm><a:off x="5130800" y="1676400"/><a:ext cx="660400" cy="3810000"/></a:xfrm>
          <a:prstGeom prst="rect"/>
          <a:noFill/>
        </p:spPr>
        <p:txBody>
          <a:bodyPr lIns="0" tIns="0" rIns="0" bIns="0" vert="vert" anchor="ctr"/>
          <a:lstStyle/>
          <a:p><a:pPr algn="ctr"/><a:r><a:rPr sz="1600"/><a:t>ЗооОптТорг.рф</a:t></a:r></a:p>
        </p:txBody>
      </p:sp>
      <p:sp>
        <p:nvSpPr><p:cNvPr id="3" name="SpineCCW"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr>
        <p:spPr>
          <a:xfrm><a:off x="6096000" y="1676400"/><a:ext cx="660400" cy="3810000"/></a:xfrm>
          <a:prstGeom prst="rect"/>
          <a:noFill/>
        </p:spPr>
        <p:txBody>
          <a:bodyPr lIns="0" tIns="0" rIns="0" bIns="0" vert="vert270" anchor="ctr"/>
          <a:lstStyle/>
          <a:p><a:pPr algn="ctr"/><a:r><a:rPr sz="1600"/><a:t>ЗооОптТорг.рф</a:t></a:r></a:p>
        </p:txBody>
      </p:sp>
    </p:spTree>
  </p:cSld>
</p:sld>`),
	})

	pkg, err := OpenBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	defer pkg.Close()

	res, err := Convert(pkg, Options{FontDirs: []string{"/nonexistent"}})
	if err != nil {
		t.Fatal(err)
	}
	slide := res.Result.Root.Children[0]
	if len(slide.Children) != 2 {
		t.Fatalf("expected 2 text nodes, got %d", len(slide.Children))
	}
	cw := slide.Children[0]
	if cw.Props["rotation"] != -90.0 || cw.Props["width"] != 300.0 || cw.Props["height"] != 52.0 || cw.Props["x"] != 456.0 || cw.Props["y"] != 132.0 {
		t.Fatalf("vert=vert mismatch: %+v", cw.Props)
	}
	ccw := slide.Children[1]
	if ccw.Props["rotation"] != 90.0 || ccw.Props["width"] != 300.0 || ccw.Props["height"] != 52.0 || ccw.Props["x"] != 480.0 || ccw.Props["y"] != 432.0 {
		t.Fatalf("vert=vert270 mismatch: %+v", ccw.Props)
	}
}


func TestPercentLineHeightScaledByFontMetric(t *testing.T) {
	data := buildTestZIPBytes(t, map[string][]byte{
		"ppt/presentation.xml": []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:presentation xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:sldIdLst><p:sldId id="256" r:id="rId1"/></p:sldIdLst>
  <p:sldSz cx="18288000" cy="13004800" type="custom"/>
</p:presentation>`),
		"ppt/_rels/presentation.xml.rels": []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="slides/slide1.xml"/>
</Relationships>`),
		"ppt/slides/slide1.xml": []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:sld xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:cSld>
    <p:spTree>
      <p:sp>
        <p:nvSpPr><p:cNvPr id="2" name="Body"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr>
        <p:spPr>
          <a:xfrm><a:off x="0" y="0"/><a:ext cx="7366000" cy="584200"/></a:xfrm>
          <a:prstGeom prst="rect"/>
          <a:noFill/>
        </p:spPr>
        <p:txBody>
          <a:bodyPr lIns="0" tIns="0" rIns="0" bIns="0"/>
          <a:lstStyle/>
          <a:p>
            <a:pPr><a:lnSpc><a:spcPct val="140000"/></a:lnSpc></a:pPr>
            <a:r><a:rPr sz="1600"><a:latin typeface="NonExistentFont"/></a:rPr><a:t>Body line</a:t></a:r>
          </a:p>
        </p:txBody>
      </p:sp>
    </p:spTree>
  </p:cSld>
</p:sld>`),
	})

	pkg, err := OpenBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	defer pkg.Close()

	res, err := Convert(pkg, Options{FontDirs: []string{"/nonexistent"}})
	if err != nil {
		t.Fatal(err)
	}
	txt := res.Result.Root.Children[0].Children[0]
	if txt.Props["lineHeight"] != "168%" {
		t.Fatalf("expected 168%% (140%% * 1.20), got %v", txt.Props["lineHeight"])
	}
}
