package internal

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"os"

	"github.com/neyasbltb88/figbridge/internal/imgmeasure"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// inspect_image measures a reference picture on the server, so a model gets sizes, section bands,
// colours and text lines as numbers instead of writing image scripts and reading crops.

const inspectImageDescription = `Measure a reference picture (PNG/JPG on disk) — the picture the user asks to lay out — instead of writing image scripts or looking at many crops. A picture that is only material for a layout (a logo, a photo to put in) goes straight to import_image.

mode "measure" (default) returns numbers in pixels of the original:
- width, height;
- bands: horizontal stripes of one background colour, top to bottom — section boundaries and their backgrounds;
- palette: the main colours with their share;
- with region [x, y, width, height]: lines — every line of text or other ink in that region: top y, height, baseline, left/right edge, colour. lineHeight = the distance between the baselines of two lines of one paragraph. Font size ≈ height ÷ 0.93 for a line with capitals and descenders (у, р, g, p), height ÷ 0.72 for capitals and digits only. Measure one region per kind of text (a heading, a paragraph, a label) rather than the whole page.

mode "crop" cuts region out:
- without outputPath the crop comes back as an image, scaled down to maxSide (default 1000) — to look closer at a part;
- with outputPath it is saved as PNG at full size — a photo for import_image (filePath). erase: [[x, y, width, height], …] paints over boxes inside the region with the surrounding colours, to remove text, logos or UI that lie on top of a photo.`

// erase paints each box with colours interpolated, row by row, between its left and right edges.
func erase(img *image.RGBA, boxes []image.Rectangle) {
	b := img.Bounds()
	for _, box := range boxes {
		box = box.Intersect(b)
		if box.Empty() {
			continue
		}
		left, right := box.Min.X-1, box.Max.X
		if left < b.Min.X {
			left = box.Max.X
		}
		if right >= b.Max.X {
			right = box.Min.X - 1
		}
		for y := box.Min.Y; y < box.Max.Y; y++ {
			a, c := img.RGBAAt(imgmeasure.Clamp(left, b.Min.X, b.Max.X-1), y), img.RGBAAt(imgmeasure.Clamp(right, b.Min.X, b.Max.X-1), y)
			for x := box.Min.X; x < box.Max.X; x++ {
				t := float64(x-box.Min.X) / float64(box.Dx())
				mix := func(p, q uint8) uint8 { return uint8(float64(p)*(1-t) + float64(q)*t) }
				img.SetRGBA(x, y, color.RGBA{mix(a.R, c.R), mix(a.G, c.G), mix(a.B, c.B), 255})
			}
		}
	}
}

func rectArg(v interface{}, name string) (image.Rectangle, error) {
	arr, ok := v.([]interface{})
	if !ok || len(arr) != 4 {
		return image.Rectangle{}, fmt.Errorf("%s must be [x, y, width, height]", name)
	}
	n := make([]int, 4)
	for i, e := range arr {
		f, ok := e.(float64)
		if !ok {
			return image.Rectangle{}, fmt.Errorf("%s must be [x, y, width, height] numbers", name)
		}
		n[i] = int(f)
	}
	return image.Rect(n[0], n[1], n[0]+n[2], n[1]+n[3]), nil
}

func inspectImage(args map[string]interface{}, workDir string) (*mcp.CallToolResult, error) {
	if msg := ResolveFilePathAlias(args); msg != "" {
		return mcp.NewToolResultError(msg), nil
	}
	coerceNumericStrings(args, "maxSide")
	path, _ := args["filePath"].(string)
	if path == "" {
		return mcp.NewToolResultError("filePath is required: a PNG or JPG on disk"), nil
	}
	data, err := readAsset(path)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("%s: not a PNG/JPG/GIF image: %v", path, err)), nil
	}
	full := img.Bounds()
	region := full
	if v, ok := args["region"]; ok && v != nil {
		if region, err = rectArg(v, "region"); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		region = region.Add(full.Min).Intersect(full)
		if region.Empty() {
			return mcp.NewToolResultError(fmt.Sprintf("region lies outside the %dx%d picture", full.Dx(), full.Dy())), nil
		}
	}
	mode, _ := args["mode"].(string)
	switch mode {
	case "", "measure":
		out := map[string]interface{}{"width": full.Dx(), "height": full.Dy()}
		if region == full {
			out["bands"] = imgmeasure.BandsOf(img, 6)
			out["palette"] = imgmeasure.PaletteOf(img, full, 12)
		} else {
			out["region"] = []int{region.Min.X - full.Min.X, region.Min.Y - full.Min.Y, region.Dx(), region.Dy()}
			out["background"] = imgmeasure.Hex(imgmeasure.Dominant(img, region, 2))
			out["palette"] = imgmeasure.PaletteOf(img, region, 8)
			lines := imgmeasure.LinesOf(img, region)
			if len(lines) > 120 {
				out["note"] = fmt.Sprintf("%d lines, the first 120 shown — measure a smaller region", len(lines))
				lines = lines[:120]
			}
			out["lines"] = lines
		}
		b, _ := json.Marshal(out)
		return mcp.NewToolResultText(string(b)), nil
	case "crop":
		crop := image.NewRGBA(image.Rect(0, 0, region.Dx(), region.Dy()))
		draw.Draw(crop, crop.Bounds(), img, region.Min, draw.Src)
		if raw, ok := args["erase"].([]interface{}); ok {
			var boxes []image.Rectangle
			for i, e := range raw {
				r, err := rectArg(e, fmt.Sprintf("erase[%d]", i))
				if err != nil {
					return mcp.NewToolResultError(err.Error()), nil
				}
				boxes = append(boxes, r.Sub(region.Min.Sub(full.Min)))
			}
			erase(crop, boxes)
		}
		if outPath, _ := args["outputPath"].(string); outPath != "" {
			resolved, err := resolveOutputPath(outPath, workDir)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			var buf bytes.Buffer
			if err := png.Encode(&buf, crop); err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if _, err := writeBase64(base64.StdEncoding.EncodeToString(buf.Bytes()), resolved, false); err != nil {
				if errors.Is(err, errOutputExists) {
					return mcp.NewToolResultError(err.Error() + " — save the crop under another name"), nil
				}
				return mcp.NewToolResultError(err.Error()), nil
			}
			return mcp.NewToolResultText(fmt.Sprintf(`{"outputPath":%q,"width":%d,"height":%d}`, resolved, region.Dx(), region.Dy())), nil
		}
		max := 1000
		if v, ok := args["maxSide"].(float64); ok && v > 0 {
			max = int(v)
		}
		view := imgmeasure.ScaleDown(crop, max)
		var buf bytes.Buffer
		if err := png.Encode(&buf, view); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		caption := fmt.Sprintf("region [%d, %d, %d, %d] shown at %dx%d", region.Min.X-full.Min.X, region.Min.Y-full.Min.Y, region.Dx(), region.Dy(), view.Bounds().Dx(), view.Bounds().Dy())
		return &mcp.CallToolResult{Content: []mcp.Content{mcp.NewTextContent(caption), mcp.NewImageContent(base64.StdEncoding.EncodeToString(buf.Bytes()), "image/png")}}, nil
	}
	return mcp.NewToolResultError(`mode must be "measure" or "crop"`), nil
}

func registerImageTools(s *server.MCPServer) {
	s.AddTool(mcp.NewTool("inspect_image",
		mcp.WithDescription(inspectImageDescription),
		mcp.WithString("filePath", mcp.Description("PNG/JPG on disk (absolute, or relative to the server's working directory); alias: path")),
		mcp.WithString("path", mcp.Description("Alias for filePath")),
		mcp.WithString("mode", mcp.Description(`"measure" (default) or "crop"`), mcp.Enum("measure", "crop")),
		mcp.WithArray("region", mcp.Description("[x, y, width, height] in pixels of the original; default: the whole picture"), mcp.WithNumberItems()),
		mcp.WithString("outputPath", mcp.Description("crop: save the crop here as PNG at full size (inside the working directory); a new file — an existing one is refused, so a redone crop takes another name")),
		mcp.WithNumber("maxSide", mcp.Description("crop without outputPath: longest side of the returned image (default 1000)")),
		mcp.WithArray("erase", mcp.Description("crop: boxes [[x, y, width, height], …] in pixels of the original to paint over with the surrounding colours"), mcp.Items(map[string]any{"type": "array", "items": map[string]any{"type": "number"}})),
		mcp.WithReadOnlyHintAnnotation(false),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		workDir, err := os.Getwd()
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("getwd: %v", err)), nil
		}
		return inspectImage(req.GetArguments(), workDir)
	})
}
