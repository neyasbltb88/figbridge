package pptxconv

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/neyasbltb88/figbridge/internal/htmlconv"
)

func makeTestPNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{255, 0, 0, 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func buildTestZIPBytes(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create zip entry %s: %v", name, err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatalf("write zip entry %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

func TestDefaultDPIAndScale(t *testing.T) {
	if got := DefaultDPI(12192000, 6858000); got != 96.0 {
		t.Fatalf("expected 96 DPI for 16:9 widescreen, got %g", got)
	}
	if got := DefaultDPI(9144000, 6858000); got != 96.0 {
		t.Fatalf("expected 96 DPI for 4:3, got %g", got)
	}
	if got := DefaultDPI(18288000, 13004800); got != 72.0 {
		t.Fatalf("expected 72 DPI for 1440x1024 custom, got %g", got)
	}
}

func TestConvertShapesGroupsPicsTablesAndWarnings(t *testing.T) {
	pngBytes := makeTestPNG(100, 100)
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
		"ppt/slides/_rels/slide1.xml.rels": []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rIdImg" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="../media/photo.png"/>
</Relationships>`),
		"ppt/media/photo.png": pngBytes,
		"ppt/slides/slide1.xml": []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:sld xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart">
  <p:cSld name="Hero">
    <p:bg><p:bgPr><a:solidFill><a:srgbClr val="EDE7DB"/></a:solidFill></p:bgPr></p:bg>
    <p:spTree>
      <p:sp>
        <p:nvSpPr><p:cNvPr id="2" name="Card"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr>
        <p:spPr>
          <a:xfrm><a:off x="127000" y="254000"/><a:ext cx="1270000" cy="635000"/></a:xfrm>
          <a:prstGeom prst="roundRect"><a:avLst><a:gd name="adj" fmla="val 20000"/></a:avLst></a:prstGeom>
          <a:solidFill><a:srgbClr val="FFFFFF"/></a:solidFill>
          <a:effectLst><a:outerShdw blurRad="127000" dist="50800" dir="5400000"><a:srgbClr val="000000"><a:alpha val="20000"/></a:srgbClr></a:outerShdw></a:effectLst>
        </p:spPr>
      </p:sp>
      <p:sp>
        <p:nvSpPr><p:cNvPr id="3" name="CustomIcon"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr>
        <p:spPr>
          <a:xfrm><a:off x="0" y="0"/><a:ext cx="304800" cy="304800"/></a:xfrm>
          <a:custGeom><a:pathLst><a:path w="24" h="24"><a:moveTo><a:pt x="0" y="0"/></a:moveTo><a:lnTo><a:pt x="24" y="0"/></a:lnTo><a:lnTo><a:pt x="12" y="24"/></a:lnTo><a:close/></a:path></a:pathLst></a:custGeom>
          <a:solidFill><a:srgbClr val="FF5500"/></a:solidFill>
        </p:spPr>
      </p:sp>
      <p:pic>
        <p:nvPicPr><p:cNvPr id="4" name="CroppedPhoto"/><p:cNvPicPr/><p:nvPr/></p:nvPicPr>
        <p:blipFill><a:blip r:embed="rIdImg"/><a:srcRect l="10000" t="10000" r="10000" b="10000"/></p:blipFill>
        <p:spPr><a:xfrm><a:off x="1270000" y="1270000"/><a:ext cx="1270000" cy="1270000"/></a:xfrm><a:prstGeom prst="roundRect"><a:avLst><a:gd name="adj" fmla="val 10000"/></a:avLst></a:prstGeom></p:spPr>
      </p:pic>
      <p:grpSp>
        <p:nvGrpSpPr><p:cNvPr id="5" name="BadgeGroup"/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr>
        <p:grpSpPr><a:xfrm><a:off x="127000" y="127000"/><a:ext cx="1270000" cy="1270000"/><a:chOff x="127000" y="127000"/><a:chExt cx="635000" cy="635000"/></a:xfrm></p:grpSpPr>
        <p:sp>
          <p:nvSpPr><p:cNvPr id="6" name="Dot"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr>
          <p:spPr><a:xfrm><a:off x="254000" y="254000"/><a:ext cx="127000" cy="127000"/></a:xfrm><a:prstGeom prst="ellipse"/><a:solidFill><a:srgbClr val="00FF00"/></a:solidFill></p:spPr>
        </p:sp>
      </p:grpSp>
      <p:graphicFrame>
        <p:nvGraphicFramePr><p:cNvPr id="7" name="StatsTable"/><p:cNvGraphicFramePr/><p:nvPr/></p:nvGraphicFramePr>
        <p:xfrm><a:off x="0" y="2540000"/><a:ext cx="2540000" cy="635000"/></p:xfrm>
        <a:graphic><a:graphicData><a:tbl>
          <a:tblGrid><a:gridCol w="1270000"/><a:gridCol w="1270000"/></a:tblGrid>
          <a:tr h="635000">
            <a:tc gridSpan="2"><a:txBody><a:bodyPr/><a:p><a:r><a:t>Merged</a:t></a:r></a:p></a:txBody><a:tcPr><a:solidFill><a:srgbClr val="EEEEEE"/></a:solidFill></a:tcPr></a:tc>
            <a:tc hMerge="1"/>
          </a:tr>
        </a:tbl></a:graphicData></a:graphic>
      </p:graphicFrame>
      <p:graphicFrame>
        <p:nvGraphicFramePr><p:cNvPr id="8" name="SalesChart"/><p:cNvGraphicFramePr/><p:nvPr/></p:nvGraphicFramePr>
        <p:xfrm><a:off x="0" y="3810000"/><a:ext cx="1270000" cy="1270000"/></p:xfrm>
        <a:graphic><a:graphicData><c:chart r:id="rIdChart"/></a:graphicData></a:graphic>
      </p:graphicFrame>
    </p:spTree>
  </p:cSld>
</p:sld>`),
	})

	pkg, err := OpenBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	defer pkg.Close()

	res, err := Convert(pkg, Options{Hidden: true, FontDirs: []string{"/nonexistent"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.DPI != 72.0 {
		t.Fatalf("expected 72 DPI, got %g", res.DPI)
	}
	slide := res.Result.Root.Children[0]
	if slide.Props["width"] != 1440.0 || slide.Props["height"] != 1024.0 {
		t.Fatalf("expected 1440x1024 slide, got %v x %v", slide.Props["width"], slide.Props["height"])
	}
	if slide.Props["fillColor"] != "#EDE7DB" {
		t.Fatalf("expected #EDE7DB background, got %v", slide.Props["fillColor"])
	}
	if len(slide.Children) != 6 {
		t.Fatalf("expected 6 children on slide, got %d", len(slide.Children))
	}

	// Card roundRect + outerShdw
	card := slide.Children[0]
	if card.Type != "rectangle" || card.Props["cornerRadius"] != 10.0 {
		t.Fatalf("unexpected card: %+v", card.Props)
	}
	if _, ok := card.Props["effects"]; !ok {
		t.Fatal("expected outerShdw effects on card")
	}

	// custGeom -> svg
	if len(res.SVGs) != 1 || !bytes.Contains(res.SVGs[0].Data, []byte(`viewBox="0 0 24 24"`)) {
		t.Fatalf("expected 1 custGeom SVG with viewBox 0 0 24 24, got %d", len(res.SVGs))
	}

	// Cropped photo: 100x100 cropped 10% each side -> 80x80
	if len(res.Images) != 1 {
		t.Fatalf("expected 1 image, got %d", len(res.Images))
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(res.Images[0].Data))
	if err != nil || cfg.Width != 80 || cfg.Height != 80 {
		t.Fatalf("expected 80x80 cropped image, got %dx%d (err=%v)", cfg.Width, cfg.Height, err)
	}

	// Group coordinate scaling: chOff=127000, chExt=635000, ext=1270000 (2x) -> Dot at (254000-127000)*2/12700 = 20px, size 127000*2/12700 = 20px
	grp := slide.Children[3]
	if grp.Type != "frame" || len(grp.Children) != 1 {
		t.Fatalf("unexpected group: %+v", grp)
	}
	dot := grp.Children[0]
	if dot.Type != "ellipse" || dot.Props["x"] != 20.0 || dot.Props["width"] != 20.0 {
		t.Fatalf("unexpected scaled group child: %+v", dot.Props)
	}

	// Table with gridSpan=2 -> 1 cell width 200px
	tbl := slide.Children[4]
	if tbl.Type != "frame" || len(tbl.Children) != 1 || tbl.Children[0].Props["width"] != 200.0 {
		t.Fatalf("unexpected table: %+v", tbl)
	}

	// Chart warning
	if len(res.Result.Warnings) == 0 {
		t.Fatal("expected warning for unsupported chart")
	}
}

func TestRound2SameRectCornerRadius(t *testing.T) {
	props := map[string]interface{}{}
	applyPresetCornerRadii(&ShapeGeom{
		Kind:   "prst",
		Preset: "round2SameRect",
		Guides: map[string]float64{"adj1": 25000, "adj2": 0},
	}, 200, 40, props)

	if _, bad := props["topLeftRadius"]; bad {
		t.Fatal("should not emit topLeftRadius")
	}
	cr, ok := props["cornerRadius"].([]float64)
	if !ok || len(cr) != 4 || cr[0] != 10 || cr[1] != 10 || cr[2] != 0 || cr[3] != 0 {
		t.Fatalf("unexpected cornerRadius: %#v", props["cornerRadius"])
	}
}


func TestGroupSlideContainers(t *testing.T) {
	btnRect := &htmlconv.Node{
		Type:  "rectangle",
		Key:   "btn-bg",
		Name:  "btn",
		Props: map[string]interface{}{"x": 100.0, "y": 200.0, "width": 180.0, "height": 48.0, "fillColor": "#F7A61F", "cornerRadius": 24.0},
	}
	btnRect.SetBox(100, 200, 180, 48)
	btnTxt := &htmlconv.Node{
		Type:  "text",
		Key:   "btn-txt",
		Name:  "btntext",
		Props: map[string]interface{}{"x": 100.0, "y": 200.0, "width": 180.0, "height": 48.0, "textAlignHorizontal": "CENTER"},
	}
	btnTxt.SetBox(100, 200, 180, 48)

	pillRect := &htmlconv.Node{
		Type:  "rectangle",
		Key:   "pill-bg",
		Name:  "vetpill",
		Props: map[string]interface{}{"x": 186.0, "y": 524.0, "width": 148.0, "height": 28.0, "fillColor": "#5B9BD5", "cornerRadius": 14.0},
	}
	pillRect.SetBox(186, 524, 148, 28)
	pillIcon := &htmlconv.Node{
		Type:  "svg",
		Key:   "pill-icon",
		Name:  "veticon",
		Props: map[string]interface{}{"x": 200.0, "y": 531.0, "width": 14.0, "height": 14.0},
	}
	pillIcon.SetBox(200, 531, 14, 14)
	pillTxt := &htmlconv.Node{
		Type:  "text",
		Key:   "pill-txt",
		Name:  "vetpilltext",
		Props: map[string]interface{}{"x": 222.0, "y": 524.0, "width": 106.0, "height": 28.0},
	}
	pillTxt.SetBox(222, 524, 106, 28)

	hdrRect := &htmlconv.Node{
		Type:  "rectangle",
		Key:   "hdr-bg",
		Name:  "header",
		Props: map[string]interface{}{"x": 60.0, "y": 88.0, "width": 1320.0, "height": 64.0, "fillColor": "#FFFFFF"},
	}
	hdrRect.SetBox(60, 88, 1320, 64)
	hdrLogo := &htmlconv.Node{
		Type:  "text",
		Key:   "hdr-logo",
		Name:  "wordmark",
		Props: map[string]interface{}{"x": 146.0, "y": 102.0, "width": 240.0, "height": 36.0},
	}
	hdrLogo.SetBox(146, 102, 240, 36)
	hdrPhone := &htmlconv.Node{
		Type:  "text",
		Key:   "hdr-phone",
		Name:  "headphone",
		Props: map[string]interface{}{"x": 920.0, "y": 102.0, "width": 190.0, "height": 40.0},
	}
	hdrPhone.SetBox(920, 102, 190, 40)

	// Z-order safety: blocker sits between cardRect and cardText, overlapping cardText.
	cardRect := &htmlconv.Node{
		Type:  "rectangle",
		Key:   "card-bg",
		Name:  "card",
		Props: map[string]interface{}{"x": 500.0, "y": 700.0, "width": 200.0, "height": 100.0, "fillColor": "#EEEEEE"},
	}
	cardRect.SetBox(500, 700, 200, 100)
	blocker := &htmlconv.Node{
		Type:  "rectangle",
		Key:   "blocker",
		Name:  "blocker",
		Props: map[string]interface{}{"x": 450.0, "y": 720.0, "width": 300.0, "height": 40.0, "fillColor": "#000000"},
	}
	blocker.SetBox(450, 720, 300, 40)
	cardTxt := &htmlconv.Node{
		Type:  "text",
		Key:   "card-txt",
		Name:  "cardtxt",
		Props: map[string]interface{}{"x": 520.0, "y": 730.0, "width": 100.0, "height": 20.0},
	}
	cardTxt.SetBox(520, 730, 100, 20)

	// Hidden rectangle must not absorb visible text above it.
	hiddenRect := &htmlconv.Node{
		Type:  "rectangle",
		Key:   "hidden-bg",
		Name:  "hidden-bg",
		Props: map[string]interface{}{"x": 50.0, "y": 820.0, "width": 200.0, "height": 50.0, "fillColor": "#CCCCCC", "visible": false},
	}
	hiddenRect.SetBox(50, 820, 200, 50)
	visTxt := &htmlconv.Node{
		Type:  "text",
		Key:   "vis-txt",
		Name:  "vistxt",
		Props: map[string]interface{}{"x": 70.0, "y": 830.0, "width": 120.0, "height": 20.0},
	}
	visTxt.SetBox(70, 830, 120, 20)

	slide := &htmlconv.Node{
		Type:     "frame",
		Key:      "slide-1",
		Name:     "Slide 1",
		Children: []*htmlconv.Node{btnRect, btnTxt, pillRect, pillIcon, pillTxt, hdrRect, hdrLogo, hdrPhone, cardRect, blocker, cardTxt, hiddenRect, visTxt},
	}
	slide.SetBox(0, 0, 1440, 1024)

	groupSlideContainers(slide)

	if btnRect.Type != "autoLayout" || len(btnRect.Children) != 1 || btnRect.Props["primaryAxisAlignItems"] != "CENTER" {
		t.Fatalf("expected btn to become centered autoLayout, got type=%s children=%d props=%+v", btnRect.Type, len(btnRect.Children), btnRect.Props)
	}
	if pillRect.Type != "autoLayout" || len(pillRect.Children) != 2 || pillRect.Props["itemSpacing"] != 8.0 {
		t.Fatalf("expected pill to become horizontal autoLayout with itemSpacing=8, got type=%s children=%d props=%+v", pillRect.Type, len(pillRect.Children), pillRect.Props)
	}
	if hdrRect.Type != "frame" || len(hdrRect.Children) != 2 {
		t.Fatalf("expected header to become frame with 2 children, got type=%s children=%d", hdrRect.Type, len(hdrRect.Children))
	}
	if hdrLogo.Props["x"] != 86.0 || hdrLogo.Props["y"] != 14.0 {
		t.Fatalf("expected local coords (86, 14) inside header, got (%v, %v)", hdrLogo.Props["x"], hdrLogo.Props["y"])
	}
	if cardRect.Type != "rectangle" || len(cardRect.Children) != 0 {
		t.Fatalf("expected cardRect to stay rectangle due to z-order blocker, got type=%s children=%d", cardRect.Type, len(cardRect.Children))
	}
	if hiddenRect.Type != "rectangle" || len(hiddenRect.Children) != 0 {
		t.Fatalf("expected hiddenRect to stay rectangle without absorbing visible text, got type=%s children=%d", hiddenRect.Type, len(hiddenRect.Children))
	}
}
