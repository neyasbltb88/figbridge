package internal

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"

	"golang.org/x/image/draw"
)

// Figma refuses images with a side over 4096px ("Image is too large").
const maxImageSide = 4096

// prepareImportImage reads the image of import_image's args (filePath from disk, or the
// base64 imageData) and rewrites the args with what the plugin takes: imageData within the
// 4096px limit, tiles + the frame's width/height for an oversized new image, scaled-down
// imageData for an oversized fill. Returns the note for the answer ("" — nothing to say).
func prepareImportImage(args map[string]interface{}) (string, error) {
	var data []byte
	if fp, ok := args["filePath"].(string); ok && fp != "" {
		b, err := readImageBytes(fp)
		if err != nil {
			return "", err
		}
		data = b
		delete(args, "filePath")
	} else if b64, ok := args["imageData"].(string); ok && b64 != "" {
		b, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return "", fmt.Errorf("imageData is not valid base64: %v", err)
		}
		data = b
	} else {
		return "", nil // the schema check names the missing param
	}
	prep, err := prepareImage(data, args)
	if err != nil {
		return "", err
	}
	if prep.tiles != nil {
		delete(args, "imageData")
		// []interface{}, the shape the args have after JSON: ValidateRPC checks them before
		// they are sent.
		tiles := make([]interface{}, len(prep.tiles))
		for i, t := range prep.tiles {
			tiles[i] = t
		}
		args["tiles"] = tiles
		args["width"], args["height"] = prep.width, prep.height
	} else {
		args["imageData"] = prep.imageData
	}
	return prep.note, nil
}

// preparedImage is what prepareImage makes of the bytes: imageData to send, or tiles for an
// oversized new image, plus a note for the answer when the image was changed.
type preparedImage struct {
	imageData string
	tiles     []map[string]interface{}
	width     float64 // the frame's canvas size, tiles only
	height    float64
	note      string
}

// prepareImage turns image bytes into the import_image params the plugin takes: an image
// within the 4096px limit passes through as imageData; a bigger one is cut into tiles (a new
// image — the plugin lays them edge to edge in a frame sized width×height) or, for a fill of
// an existing node (nodeId), scaled down to the limit.
func prepareImage(data []byte, args map[string]interface{}) (preparedImage, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		// Not decodable here: pass the bytes through, Figma decides.
		return preparedImage{imageData: base64.StdEncoding.EncodeToString(data)}, nil
	}
	if cfg.Width <= maxImageSide && cfg.Height <= maxImageSide {
		return preparedImage{imageData: base64.StdEncoding.EncodeToString(data)}, nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return preparedImage{}, fmt.Errorf("the image is %dx%d and does not decode here: %v", cfg.Width, cfg.Height, err)
	}
	if _, fill := args["nodeId"].(string); fill {
		scaled, err := scaleDown(img)
		if err != nil {
			return preparedImage{}, err
		}
		b := scaled.Bounds()
		var buf bytes.Buffer
		if err := png.Encode(&buf, scaled); err != nil {
			return preparedImage{}, err
		}
		return preparedImage{
			imageData: base64.StdEncoding.EncodeToString(buf.Bytes()),
			note:      fmt.Sprintf("The image is %d×%d px; Figma takes at most %d px a side, so it was scaled down to %d×%d.", cfg.Width, cfg.Height, maxImageSide, b.Dx(), b.Dy()),
		}, nil
	}
	tiles, err := cutTiles(img)
	if err != nil {
		return preparedImage{}, err
	}
	// The frame on the canvas is width×height (the image's own size unless the caller gave a
	// size); the tiles' canvas rectangles are their pixel rectangles at that scale.
	dispW, dispH := float64(cfg.Width), float64(cfg.Height)
	if v, ok := args["width"].(float64); ok && v > 0 {
		dispW = v
	}
	if v, ok := args["height"].(float64); ok && v > 0 {
		dispH = v
	}
	sx, sy := dispW/float64(cfg.Width), dispH/float64(cfg.Height)
	var out []map[string]interface{}
	for _, t := range tiles {
		out = append(out, map[string]interface{}{
			"x":         float64(t.rect.Min.X) * sx,
			"y":         float64(t.rect.Min.Y) * sy,
			"width":     float64(t.rect.Dx()) * sx,
			"height":    float64(t.rect.Dy()) * sy,
			"imageData": t.data,
		})
	}
	return preparedImage{tiles: out, width: dispW, height: dispH, note: fmt.Sprintf("The image is %d×%d px; Figma takes at most %d px a side, so it came in as %d tiles in one frame.", cfg.Width, cfg.Height, maxImageSide, len(out))}, nil
}

type tile struct {
	rect image.Rectangle
	data string
}

// cutTiles splits an image into PNG tiles of at most maxImageSide px, row by row.
func cutTiles(img image.Image) ([]tile, error) {
	b := img.Bounds()
	var tiles []tile
	for y := b.Min.Y; y < b.Max.Y; y += maxImageSide {
		for x := b.Min.X; x < b.Max.X; x += maxImageSide {
			r := image.Rect(x, y, min(x+maxImageSide, b.Max.X), min(y+maxImageSide, b.Max.Y))
			var buf bytes.Buffer
			if err := png.Encode(&buf, crop(img, r)); err != nil {
				return nil, err
			}
			tiles = append(tiles, tile{rect: r.Sub(b.Min), data: base64.StdEncoding.EncodeToString(buf.Bytes())})
		}
	}
	return tiles, nil
}

// crop cuts a rectangle out of an image, keeping it a SubImage when the format allows.
func crop(img image.Image, r image.Rectangle) image.Image {
	if sub, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	}); ok {
		return sub.SubImage(r)
	}
	dst := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(dst, dst.Bounds(), img, r.Min, draw.Src)
	return dst
}

// scaleDown shrinks an image to fit the 4096px limit, keeping the aspect ratio.
func scaleDown(img image.Image) (image.Image, error) {
	b := img.Bounds()
	scale := float64(maxImageSide) / float64(max(b.Dx(), b.Dy()))
	w, h := max(1, int(float64(b.Dx())*scale+0.5)), max(1, int(float64(b.Dy())*scale+0.5))
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
	return dst, nil
}
