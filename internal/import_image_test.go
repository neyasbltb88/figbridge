package internal

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{uint8(x % 256), uint8(y % 256), 128, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestPrepareImageSmallPassesThrough(t *testing.T) {
	data := pngBytes(t, 100, 60)
	prep, err := prepareImage(data, map[string]interface{}{})
	if err != nil {
		t.Fatal(err)
	}
	if prep.tiles != nil || prep.note != "" || prep.imageData != base64.StdEncoding.EncodeToString(data) {
		t.Fatalf("a small image goes through as is: %+v", prep)
	}
}

func TestPrepareImageTiles(t *testing.T) {
	prep, err := prepareImage(pngBytes(t, 5000, 300), map[string]interface{}{})
	if err != nil {
		t.Fatal(err)
	}
	if len(prep.tiles) != 2 {
		t.Fatalf("tiles = %d, want 2", len(prep.tiles))
	}
	// The frame keeps the image's own size; tiles cover it edge to edge.
	if prep.width != 5000 || prep.height != 300 {
		t.Errorf("frame = %v×%v", prep.width, prep.height)
	}
	first, second := prep.tiles[0], prep.tiles[1]
	if first["x"].(float64) != 0 || first["width"].(float64) != 4096 {
		t.Errorf("first tile = %v", first)
	}
	if second["x"].(float64) != 4096 || second["width"].(float64) != 904 {
		t.Errorf("second tile = %v", second)
	}
	for _, tile := range prep.tiles {
		raw, err := base64.StdEncoding.DecodeString(tile["imageData"].(string))
		if err != nil {
			t.Fatal(err)
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
		if err != nil || cfg.Width > maxImageSide || cfg.Height > maxImageSide {
			t.Errorf("tile %dx%d: %v", cfg.Width, cfg.Height, err)
		}
	}
	// A given display size scales the tiles' canvas rectangles.
	prep, err = prepareImage(pngBytes(t, 5000, 300), map[string]interface{}{"width": 2500.0, "height": 150.0})
	if err != nil {
		t.Fatal(err)
	}
	if prep.width != 2500 || prep.tiles[1]["x"].(float64) != 2048 || prep.tiles[1]["width"].(float64) != 452 {
		t.Errorf("scaled tiles = %v×%v %v", prep.width, prep.height, prep.tiles[1])
	}
}

func TestPrepareImageTallGrid(t *testing.T) {
	// 1968×9314 (the Nitro reference): one column, three rows.
	prep, err := prepareImage(pngBytes(t, 1968, 9314), map[string]interface{}{})
	if err != nil {
		t.Fatal(err)
	}
	if len(prep.tiles) != 3 {
		t.Fatalf("tiles = %d, want 3", len(prep.tiles))
	}
	last := prep.tiles[2]
	if last["y"].(float64) != 8192 || last["height"].(float64) != 1122 {
		t.Errorf("last tile = %v", last)
	}
}

func TestPrepareImageFillScalesDown(t *testing.T) {
	prep, err := prepareImage(pngBytes(t, 100, 5000), map[string]interface{}{"nodeId": "1:2"})
	if err != nil {
		t.Fatal(err)
	}
	if prep.tiles != nil || !strings.Contains(prep.note, "scaled down") {
		t.Fatalf("a fill is scaled, not tiled: %+v", prep)
	}
	raw, _ := base64.StdEncoding.DecodeString(prep.imageData)
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Height != maxImageSide || cfg.Width >= 100 {
		t.Errorf("scaled to %dx%d: %v", cfg.Width, cfg.Height, err)
	}
}

// The args prepareImportImage writes pass the check sendTyped runs before sending them.
func TestPrepareImportImageArgsValidate(t *testing.T) {
	args := map[string]interface{}{"imageData": base64.StdEncoding.EncodeToString(pngBytes(t, 1968, 9314)), "name": "Reference", "locked": true, "replace": true}
	note, err := prepareImportImage(args)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(note, "3 tiles") || args["imageData"] != nil {
		t.Fatalf("note = %q, args = %v", note, args["width"])
	}
	if msg := ValidateRPC("import_image", nil, args); msg != "" {
		t.Errorf("ValidateRPC = %q", msg)
	}
}
