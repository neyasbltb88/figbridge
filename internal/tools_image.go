package internal

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"os"
	"sort"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// inspect_image measures a reference picture on the server, so a model gets sizes, section bands,
// colours and text lines as numbers instead of writing image scripts and reading crops.

const inspectImageDescription = `Measure a reference picture (PNG/JPG on disk) — instead of writing image scripts or looking at many crops.

mode "measure" (default) returns numbers in pixels of the original:
- width, height;
- bands: horizontal stripes of one background colour, top to bottom — section boundaries and their backgrounds;
- palette: the main colours with their share;
- with region [x, y, width, height]: lines — every line of text or other ink in that region: top y, height, baseline, left/right edge, colour. lineHeight = the distance between the baselines of two lines of one paragraph. Font size ≈ height ÷ 0.93 for a line with capitals and descenders (у, р, g, p), height ÷ 0.72 for capitals and digits only. Measure one region per kind of text (a heading, a paragraph, a label) rather than the whole page.

mode "crop" cuts region out:
- without outputPath the crop comes back as an image, scaled down to maxSide (default 1000) — to look closer at a part;
- with outputPath it is saved as PNG at full size — a photo for import_image (filePath). erase: [[x, y, width, height], …] paints over boxes inside the region with the surrounding colours, to remove text, logos or UI that lie on top of a photo.`

type inkLine struct {
	Y      int `json:"y"`
	Height int `json:"height"`
	// Baseline: the last dense row (descenders are sparse) — the distance between the baselines
	// of two lines of a paragraph is its line height.
	Baseline int    `json:"baseline"`
	X0       int    `json:"x0"`
	X1       int    `json:"x1"`
	Color    string `json:"color"`
	rows     []int
}

type band struct {
	Y          int    `json:"y"`
	Height     int    `json:"height"`
	Background string `json:"background"`
}

type swatch struct {
	Color string  `json:"color"`
	Share float64 `json:"share"`
}

func hex(c color.RGBA) string { return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B) }

func rgbaAt(img image.Image, x, y int) color.RGBA {
	r, g, b, _ := img.At(x, y).RGBA()
	return color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), 255}
}

// quantize groups near colours: 5 bits per channel, the bucket's centre as its colour.
func quantize(c color.RGBA) color.RGBA {
	q := func(v uint8) uint8 { return v&0xF8 | 0x04 }
	return color.RGBA{q(c.R), q(c.G), q(c.B), 255}
}

func lum(c color.RGBA) float64 { return 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B) }

func distance(a, b color.RGBA) float64 {
	d := func(x, y uint8) float64 { v := float64(x) - float64(y); return v * v }
	return d(a.R, b.R) + d(a.G, b.G) + d(a.B, b.B)
}

// dominant is the most frequent quantized colour of a set of pixels.
func dominant(img image.Image, r image.Rectangle, step int) color.RGBA {
	counts := map[color.RGBA]int{}
	for y := r.Min.Y; y < r.Max.Y; y += step {
		for x := r.Min.X; x < r.Max.X; x += step {
			counts[quantize(rgbaAt(img, x, y))]++
		}
	}
	var best color.RGBA
	n := -1
	for c, k := range counts {
		if k > n || (k == n && hex(c) < hex(best)) {
			best, n = c, k
		}
	}
	return best
}

// mixed marks rows (and stripes) without one background: photos, gradients, illustrations.
const mixed = "mixed (photo or graphics)"

// rowBackground is a row's dominant colour, or mixed when it covers less than half of the row.
func rowBackground(img image.Image, b image.Rectangle, y int) string {
	counts := map[color.RGBA]int{}
	total := 0
	for x := b.Min.X; x < b.Max.X; x += 2 {
		counts[quantize(rgbaAt(img, x, y))]++
		total++
	}
	var best color.RGBA
	n := -1
	for c, k := range counts {
		if k > n || (k == n && hex(c) < hex(best)) {
			best, n = c, k
		}
	}
	if float64(n) < 0.5*float64(total) {
		return mixed
	}
	return hex(best)
}

// bandsOf splits the picture into horizontal stripes by each row's background; stripes thinner
// than minHeight are merged into the one above.
func bandsOf(img image.Image, minHeight int) []band {
	b := img.Bounds()
	var out []band
	for y := b.Min.Y; y < b.Max.Y; y++ {
		c := rowBackground(img, b, y)
		if len(out) > 0 && out[len(out)-1].Background == c {
			out[len(out)-1].Height++
			continue
		}
		out = append(out, band{Y: y, Height: 1, Background: c})
	}
	var merged []band
	for _, s := range out {
		if len(merged) > 0 && (s.Height < minHeight || merged[len(merged)-1].Background == s.Background) {
			merged[len(merged)-1].Height += s.Height
			continue
		}
		merged = append(merged, s)
	}
	return merged
}

func paletteOf(img image.Image, r image.Rectangle, top int) []swatch {
	counts := map[color.RGBA]int{}
	total := 0
	for y := r.Min.Y; y < r.Max.Y; y += 2 {
		for x := r.Min.X; x < r.Max.X; x += 2 {
			counts[quantize(rgbaAt(img, x, y))]++
			total++
		}
	}
	type kv struct {
		c color.RGBA
		n int
	}
	var list []kv
	for c, n := range counts {
		list = append(list, kv{c, n})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].n != list[j].n {
			return list[i].n > list[j].n
		}
		return hex(list[i].c) < hex(list[j].c)
	})
	var out []swatch
	for _, e := range list {
		if len(out) == top || float64(e.n)/float64(total) < 0.002 {
			break
		}
		out = append(out, swatch{Color: hex(e.c), Share: float64(int(float64(e.n)/float64(total)*1000)) / 1000})
	}
	return out
}

// linesOf finds rows of ink (pixels far from the region's background) and groups them into lines.
func linesOf(img image.Image, r image.Rectangle) []inkLine {
	bg := dominant(img, r, 2)
	ink := func(c color.RGBA) bool { return distance(c, bg) > 60*60 }
	var out []inkLine
	var cur *inkLine
	// The ink colour is the pixel farthest from the background: anti-aliasing (coloured fringes of
	// subpixel rendering included) only adds pixels between the two.
	var far color.RGBA
	farD := -1.0
	flush := func() {
		if cur == nil {
			return
		}
		cur.Color = hex(far)
		farD = -1
		peak := 0
		for _, n := range cur.rows {
			if n > peak {
				peak = n
			}
		}
		for i, n := range cur.rows {
			if float64(n) >= 0.35*float64(peak) {
				cur.Baseline = cur.Y + i
			}
		}
		out = append(out, *cur)
		cur = nil
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		x0, x1, count := -1, -1, 0
		for x := r.Min.X; x < r.Max.X; x++ {
			c := rgbaAt(img, x, y)
			if ink(c) {
				if x0 < 0 {
					x0 = x
				}
				x1 = x
				count++
				if d := distance(c, bg); d > farD {
					far, farD = c, d
				}
			}
		}
		if x0 < 0 {
			flush()
			continue
		}
		if cur == nil {
			cur = &inkLine{Y: y, X0: x0, X1: x1}
		}
		cur.rows = append(cur.rows, count)
		cur.Height = y - cur.Y + 1
		if x0 < cur.X0 {
			cur.X0 = x0
		}
		if x1 > cur.X1 {
			cur.X1 = x1
		}
	}
	flush()
	// A short mark just above a line (a breve, a dot, an accent) belongs to that line.
	var joined []inkLine
	for i := 0; i < len(out); i++ {
		l := out[i]
		if i+1 < len(out) && l.Height <= 6 && out[i+1].Y-(l.Y+l.Height) <= 3 && l.X1-l.X0 < (out[i+1].X1-out[i+1].X0)/2 {
			next := out[i+1]
			next.Height += next.Y - l.Y
			next.Y = l.Y
			out[i+1] = next
			continue
		}
		joined = append(joined, l)
	}
	return joined
}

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
			a, c := img.RGBAAt(clamp(left, b.Min.X, b.Max.X-1), y), img.RGBAAt(clamp(right, b.Min.X, b.Max.X-1), y)
			for x := box.Min.X; x < box.Max.X; x++ {
				t := float64(x-box.Min.X) / float64(box.Dx())
				mix := func(p, q uint8) uint8 { return uint8(float64(p)*(1-t) + float64(q)*t) }
				img.SetRGBA(x, y, color.RGBA{mix(a.R, c.R), mix(a.G, c.G), mix(a.B, c.B), 255})
			}
		}
	}
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// scaleDown shrinks an image (nearest neighbour over box averages) so its longer side is at most max.
func scaleDown(src image.Image, max int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	side := w
	if h > side {
		side = h
	}
	if max <= 0 || side <= max {
		return src
	}
	k := float64(side) / float64(max)
	nw, nh := int(float64(w)/k), int(float64(h)/k)
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		for x := 0; x < nw; x++ {
			x0, y0 := b.Min.X+int(float64(x)*k), b.Min.Y+int(float64(y)*k)
			x1, y1 := b.Min.X+int(float64(x+1)*k), b.Min.Y+int(float64(y+1)*k)
			var r, g, bl, n uint32
			for yy := y0; yy < y1 && yy < b.Max.Y; yy++ {
				for xx := x0; xx < x1 && xx < b.Max.X; xx++ {
					c := rgbaAt(src, xx, yy)
					r, g, bl, n = r+uint32(c.R), g+uint32(c.G), bl+uint32(c.B), n+1
				}
			}
			if n == 0 {
				n = 1
			}
			dst.SetRGBA(x, y, color.RGBA{uint8(r / n), uint8(g / n), uint8(bl / n), 255})
		}
	}
	return dst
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
			out["bands"] = bandsOf(img, 6)
			out["palette"] = paletteOf(img, full, 12)
		} else {
			out["region"] = []int{region.Min.X - full.Min.X, region.Min.Y - full.Min.Y, region.Dx(), region.Dy()}
			out["background"] = hex(dominant(img, region, 2))
			out["palette"] = paletteOf(img, region, 8)
			lines := linesOf(img, region)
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
			if _, err := writeBase64(base64.StdEncoding.EncodeToString(buf.Bytes()), resolved); err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			return mcp.NewToolResultText(fmt.Sprintf(`{"outputPath":%q,"width":%d,"height":%d}`, resolved, region.Dx(), region.Dy())), nil
		}
		max := 1000
		if v, ok := args["maxSide"].(float64); ok && v > 0 {
			max = int(v)
		}
		view := scaleDown(crop, max)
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
		mcp.WithString("filePath", mcp.Required(), mcp.Description("PNG/JPG on disk (absolute, or relative to the server's working directory)")),
		mcp.WithString("mode", mcp.Description(`"measure" (default) or "crop"`), mcp.Enum("measure", "crop")),
		mcp.WithArray("region", mcp.Description("[x, y, width, height] in pixels of the original; default: the whole picture"), mcp.WithNumberItems()),
		mcp.WithString("outputPath", mcp.Description("crop: save the crop here as PNG at full size (inside the working directory); a new file — an existing one is refused, so a redone crop takes another name")),
		mcp.WithNumber("maxSide", mcp.Description("crop without outputPath: longest side of the returned image (default 1000)")),
		mcp.WithArray("erase", mcp.Description("crop: boxes [[x, y, width, height], …] in pixels of the original to paint over with the surrounding colours"), mcp.Items(map[string]any{"type": "array"})),
		mcp.WithReadOnlyHintAnnotation(false),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		workDir, err := os.Getwd()
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("getwd: %v", err)), nil
		}
		return inspectImage(req.GetArguments(), workDir)
	})
}
