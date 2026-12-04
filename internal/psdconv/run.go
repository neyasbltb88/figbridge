package psdconv

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vkhanhqui/figma-mcp-go/internal/htmlconv"
)

// RunOptions control one conversion of a PSD/PSB file.
type RunOptions struct {
	File           string
	Out            string
	Scale          float64
	Hidden         bool
	Artboards      []string
	Depth          int
	AvailableFonts map[string]bool
	FigmaFonts     map[string][]string // family -> list of exact Figma style names
	Timeout        time.Duration
}

// Options control Convert(doc, opts).
type Options struct {
	Scale          float64
	Hidden         bool
	Artboards      []string
	PsdDir         string
	AvailableFonts map[string]bool
	FigmaFonts     map[string][]string
	FontDirs       []string
}

// ImageRequest describes one image to extract from the PSD via window.__psd.image(id, variant).
type ImageRequest struct {
	ID      int
	Variant string // "layer" | "mask" | "raw"
	Slug    string
	Node    *htmlconv.Node
}

// SVGRequest describes one SVG icon to write to icons/.
type SVGRequest struct {
	Slug string
	Data []byte
	Node *htmlconv.Node
}

// ConvertResult holds the converted tree and pending image/SVG assets.
type ConvertResult struct {
	Result       *htmlconv.Result
	Scale        float64
	Images       []ImageRequest
	SVGs         []SVGRequest
	ArtboardRect map[string]Rect // FrameRef.Key -> doc px rect for cropping reference.png
}

// OutDir returns <file without extension>.figma unless out is given.
func OutDir(file, out string) string {
	return htmlconv.OutDir(file, out)
}

// ConvertFile opens the PSD in a headless browser, converts it, and writes tree.json, summary.json and assets.
func ConvertFile(ctx context.Context, o RunOptions) (*htmlconv.Summary, error) {
	ext := strings.ToLower(filepath.Ext(o.File))
	if ext != ".psd" && ext != ".psb" {
		return nil, fmt.Errorf("expected a .psd or .psb file, got %q", o.File)
	}
	abs, err := filepath.Abs(o.File)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, fmt.Errorf("%s is a folder, not a PSD file", o.File)
	}

	if o.Depth <= 0 {
		o.Depth = 3
	}
	if o.Timeout <= 0 {
		o.Timeout = 5 * time.Minute
	}

	out, err := filepath.Abs(OutDir(abs, o.Out))
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		return nil, err
	}

	exe, err := htmlconv.FindBrowser()
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	b, err := htmlconv.Launch(ctx, exe, filepath.Join(out, ".browser-profile"))
	if err != nil {
		return nil, wrapTimeout(ctx, err)
	}
	defer b.Close()

	dummyPath := filepath.Join(out, ".psd-reader.html")
	if err := os.WriteFile(dummyPath, []byte("<!doctype html><html><body></body></html>"), 0644); err != nil {
		return nil, err
	}
	defer os.Remove(dummyPath)

	if err := b.Open(ctx, fileURL(dummyPath), 800, 600); err != nil {
		return nil, wrapTimeout(ctx, err)
	}
	if err := b.Eval(ctx, readerJS, nil); err != nil {
		return nil, wrapTimeout(ctx, err)
	}
	var openRes struct {
		OK bool `json:"ok"`
	}
	if err := b.Eval(ctx, fmt.Sprintf("__psd.open(%q)", fileURL(abs)), &openRes); err != nil {
		return nil, wrapTimeout(ctx, err)
	}
	var doc PsdDoc
	if err := b.Eval(ctx, "__psd.doc()", &doc); err != nil {
		return nil, wrapTimeout(ctx, err)
	}

	conv := Convert(&doc, Options{
		Scale:          o.Scale,
		Hidden:         o.Hidden,
		Artboards:      o.Artboards,
		PsdDir:         filepath.Dir(abs),
		AvailableFonts: o.AvailableFonts,
		FigmaFonts:     o.FigmaFonts,
	})
	res := conv.Result

	if len(o.Artboards) > 0 && len(res.FrameRefs) == 0 {
		return nil, fmt.Errorf("--artboards %s matched no artboard in the PSD", strings.Join(o.Artboards, ","))
	}

	if err := writeImages(ctx, b, out, conv); err != nil {
		return nil, wrapTimeout(ctx, err)
	}
	if err := writeSVGs(out, conv); err != nil {
		return nil, err
	}

	reference := ""
	var refW, refH int
	if !doc.HasComposite {
		res.Warnings = append(res.Warnings, htmlconv.Warning{
			Key:     res.Root.Key,
			Message: "PSD has no composite image — re-save with Maximize Compatibility to get reference.png",
		})
	} else {
		var compB64 string
		if err := b.Eval(ctx, "__psd.composite()", &compB64); err == nil && compB64 != "" {
			if raw, err := base64.StdEncoding.DecodeString(compB64); err == nil {
				refPath := filepath.Join(out, "reference.png")
				if err := os.WriteFile(refPath, raw, 0644); err == nil {
					reference = refPath
					if cfg, _, err := image.DecodeConfig(bytes.NewReader(raw)); err == nil {
						refW, refH = cfg.Width, cfg.Height
					}
					cropArtboards(out, raw, res, conv.ArtboardRect)
				}
			}
		}
	}

	treePath := filepath.Join(out, "tree.json")
	treeData, err := json.MarshalIndent(res.Root, "", " ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(treePath, treeData, 0644); err != nil {
		return nil, err
	}

	s := htmlconv.Summarize(res, abs, treePath, o.Depth)
	s.Reference = reference
	s.ReferenceW = refW
	s.ReferenceH = refH
	if len(res.FrameRefs) > 0 {
		s.ReferenceWhat = "the PSD composite — each artboard is scored against its own frames/ file"
	} else {
		s.ReferenceWhat = "the PSD composite — the reference to score against"
	}

	sumData, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(out, "summary.json"), sumData, 0644); err != nil {
		return nil, err
	}
	return s, nil
}

func wrapTimeout(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("PSD conversion timed out: %w", err)
	}
	return err
}

func writeImages(ctx context.Context, b *htmlconv.Browser, out string, conv *ConvertResult) error {
	if len(conv.Images) == 0 {
		return nil
	}
	imgDir := filepath.Join(out, "images")
	if err := os.MkdirAll(imgDir, 0755); err != nil {
		return err
	}
	byHash := make(map[string]string)
	for _, req := range conv.Images {
		var b64 *string
		expr := fmt.Sprintf("__psd.image(%d, %q)", req.ID, req.Variant)
		if err := b.Eval(ctx, expr, &b64); err != nil {
			return err
		}
		if b64 == nil || *b64 == "" {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(*b64)
		if err != nil {
			return fmt.Errorf("decode image %d (%s): %w", req.ID, req.Variant, err)
		}
		sum := sha1.Sum(raw)
		hash := hex.EncodeToString(sum[:])
		rel, ok := byHash[hash]
		if !ok {
			name := fmt.Sprintf("%s-%s.png", slug(req.Slug, "layer"), hash[:8])
			rel = "images/" + name
			if err := os.WriteFile(filepath.Join(imgDir, name), raw, 0644); err != nil {
				return err
			}
			byHash[hash] = rel
			conv.Result.Images = append(conv.Result.Images, &htmlconv.ImageRef{Path: rel})
		}
		req.Node.Props["filePath"] = rel
	}
	return nil
}

func writeSVGs(out string, conv *ConvertResult) error {
	if len(conv.SVGs) == 0 {
		return nil
	}
	iconDir := filepath.Join(out, "icons")
	if err := os.MkdirAll(iconDir, 0755); err != nil {
		return err
	}
	byHash := make(map[string]string)
	for _, req := range conv.SVGs {
		sum := sha1.Sum(req.Data)
		hash := hex.EncodeToString(sum[:])
		rel, ok := byHash[hash]
		if !ok {
			name := fmt.Sprintf("%s-%s.svg", slug(req.Slug, "shape"), hash[:8])
			rel = "icons/" + name
			if err := os.WriteFile(filepath.Join(iconDir, name), req.Data, 0644); err != nil {
				return err
			}
			byHash[hash] = rel
			conv.Result.Icons = append(conv.Result.Icons, &htmlconv.Icon{Hash: hash, Path: rel})
		}
		req.Node.Props["filePath"] = rel
	}
	return nil
}

func cropArtboards(out string, compositePNG []byte, res *htmlconv.Result, rects map[string]Rect) {
	if len(res.FrameRefs) == 0 {
		return
	}
	img, err := png.Decode(bytes.NewReader(compositePNG))
	if err != nil {
		return
	}
	framesDir := filepath.Join(out, "frames")
	if err := os.MkdirAll(framesDir, 0755); err != nil {
		return
	}
	bounds := img.Bounds()
	for i := range res.FrameRefs {
		fr := &res.FrameRefs[i]
		r, ok := rects[fr.Key]
		if !ok {
			continue
		}
		cropRect := image.Rect(int(r.Left+0.5), int(r.Top+0.5), int(r.Right+0.5), int(r.Bottom+0.5)).Intersect(bounds)
		if cropRect.Empty() {
			continue
		}
		dst := image.NewNRGBA(image.Rect(0, 0, cropRect.Dx(), cropRect.Dy()))
		draw.Draw(dst, dst.Bounds(), img, cropRect.Min, draw.Src)
		var buf bytes.Buffer
		if err := png.Encode(&buf, dst); err != nil {
			continue
		}
		name := fmt.Sprintf("frames/%02d-%s.png", i+1, slug(fr.Title, "artboard"))
		if err := os.WriteFile(filepath.Join(out, filepath.FromSlash(name)), buf.Bytes(), 0644); err == nil {
			fr.File = name
		}
	}
}

func fileURL(path string) string {
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	if len(path) >= 2 && path[1] == ':' {
		u.Path = "/" + u.Path
	}
	return u.String()
}

func slug(s, fallback string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			prevDash = false
		case r == '-' || r == '_' || r == ' ' || r == '/':
			if b.Len() > 0 && !prevDash {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return fallback
	}
	if len(out) > 40 {
		out = strings.TrimRight(out[:40], "-")
	}
	return out
}
