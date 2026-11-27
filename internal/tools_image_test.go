package internal

import (
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vkhanhqui/figma-mcp-go/internal/imgmeasure"
)

func measure(t *testing.T, args map[string]interface{}) map[string]interface{} {
	t.Helper()
	r, _ := inspectImage(args, t.TempDir())
	if r.IsError {
		t.Fatalf("error: %v", r.Content)
	}
	var out map[string]interface{}
	if err := json.Unmarshal([]byte(texts(r)[0]), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestInspectImageOnReference(t *testing.T) {
	ref, _ := filepath.Abs("imgmeasure/testdata/catalog-reference.png")
	full := measure(t, map[string]interface{}{"filePath": ref})
	if full["width"].(float64) != 1280 || full["height"].(float64) != 1316 {
		t.Fatalf("size %v x %v", full["width"], full["height"])
	}
	bands := full["bands"].([]interface{})
	last := bands[len(bands)-1].(map[string]interface{})
	// The dark footer (#1d1d1f) starts at 1135 in the reference.
	if last["background"] != "#1C1C1C" || last["y"].(float64) < 1130 || last["y"].(float64) > 1140 {
		t.Fatalf("footer band %v (bands %v)", last, bands)
	}
	// The name of the first card: Arial 15px, line-height 20px, two lines.
	names := measure(t, map[string]interface{}{"filePath": ref, "region": []interface{}{320.0, 440.0, 210.0, 50.0}})
	lines := names["lines"].([]interface{})
	if len(lines) != 2 {
		t.Fatalf("lines %v", lines)
	}
	a, b := lines[0].(map[string]interface{}), lines[1].(map[string]interface{})
	if pitch := b["baseline"].(float64) - a["baseline"].(float64); pitch < 19 || pitch > 21 {
		t.Fatalf("line pitch %v, want ~20", pitch)
	}
	t.Logf("name lines %v", lines)
	title := measure(t, map[string]interface{}{"filePath": ref, "region": []interface{}{48.0, 140.0, 190.0, 40.0}})
	// "Наушники", Arial bold 36px #1d1d1f: capitals and a descender → height ≈ 0.93 × 36.
	tl := title["lines"].([]interface{})[0].(map[string]interface{})
	if h := tl["height"].(float64); h < 32 || h > 35 || tl["color"] != "#1D1D1F" || b["color"] != "#1D1D1F" {
		t.Fatalf("title %v, name line %v", tl, b)
	}
}

func TestInspectImageLandingBands(t *testing.T) {
	ref, _ := filepath.Abs("imgmeasure/testdata/landing-bank-reference.png")
	full := measure(t, map[string]interface{}{"filePath": ref})
	var stats, photo bool
	for _, raw := range full["bands"].([]interface{}) {
		b := raw.(map[string]interface{})
		// The turquoise "2 500" section: y 1516, 534px tall.
		if b["y"].(float64) == 1516 && b["height"].(float64) == 534 {
			stats = true
		}
		// The hero photo is one mixed band, not dozens of sky colours.
		if b["background"] == imgmeasure.Mixed && b["height"].(float64) > 700 {
			photo = true
		}
	}
	if !stats || !photo || len(full["bands"].([]interface{})) > 20 {
		t.Fatalf("bands %v", full["bands"])
	}
	// The benefits list: «Вывод средств…» second line has a breve (й) above it — still one line.
	list := measure(t, map[string]interface{}{"filePath": ref, "region": []interface{}{60.0, 2760.0, 560.0, 40.0}})
	lines := list["lines"].([]interface{})
	if len(lines) != 1 || lines[0].(map[string]interface{})["height"].(float64) < 20 {
		t.Fatalf("lines %v", lines)
	}
}

func TestInspectImageCropAndErase(t *testing.T) {
	dir := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 40; x++ {
			img.SetRGBA(x, y, color.RGBA{uint8(x * 6), 100, 100, 255})
		}
	}
	for y := 5; y < 15; y++ {
		for x := 10; x < 20; x++ {
			img.SetRGBA(x, y, color.RGBA{255, 255, 255, 255}) // a "logo" over the photo
		}
	}
	src := filepath.Join(dir, "src.png")
	f, _ := os.Create(src)
	png.Encode(f, img)
	f.Close()

	r, _ := inspectImage(map[string]interface{}{
		"filePath": src, "mode": "crop", "region": []interface{}{5.0, 0.0, 30.0, 20.0},
		"erase": []interface{}{[]interface{}{10.0, 5.0, 10.0, 10.0}}, "outputPath": "out.png",
	}, dir)
	if r.IsError || !strings.Contains(texts(r)[0], `"width":30`) {
		t.Fatalf("%v", texts(r))
	}
	f, _ = os.Open(filepath.Join(dir, "out.png"))
	out, _ := png.Decode(f)
	f.Close()
	// Inside the erased box the colour runs between its edges instead of staying white.
	if c := imgmeasure.RGBAAt(out, 10, 10); c.R == 255 || c.G != 100 {
		t.Fatalf("erased pixel %v", c)
	}
	if out.Bounds().Dx() != 30 {
		t.Fatalf("crop width %d", out.Bounds().Dx())
	}

	view, _ := inspectImage(map[string]interface{}{"filePath": src, "mode": "crop", "maxSide": 20.0}, dir)
	if len(view.Content) != 2 || !strings.Contains(texts(view)[0], "shown at 20x10") {
		t.Fatalf("%v", texts(view))
	}

	if bad, _ := inspectImage(map[string]interface{}{"filePath": src, "region": []interface{}{100.0, 100.0, 5.0, 5.0}}, dir); !bad.IsError {
		t.Fatal("expected a region error")
	}
}

func TestResolveOutputPathAbsoluteInsideWorkDir(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "shots", "a.png")
	if got, err := resolveOutputPath(in, dir); err != nil || got != in {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := resolveOutputPath(filepath.Join(filepath.Dir(dir), "elsewhere.png"), dir); err == nil {
		t.Fatal("a path outside the working directory must be refused")
	}
	if _, err := resolveOutputPath("../x.png", dir); err == nil {
		t.Fatal("../ must be refused")
	}
}
