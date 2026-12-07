package pptxconv

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/neyasbltb88/figbridge/internal/htmlconv"
)

// RunOptions control one conversion of a .pptx file.
type RunOptions struct {
	File           string
	Out            string
	Scale          float64
	Hidden         bool
	Slides         []string
	Depth          int
	AvailableFonts map[string]bool
	FigmaFonts     map[string][]string
	Timeout        time.Duration
	SkipRenderRef  bool
}

// OutDir returns <file without extension>.figma unless out is given.
func OutDir(file, out string) string {
	return htmlconv.OutDir(file, out)
}

// ConvertFile opens a .pptx file, converts it, writes tree.json, summary.json, images/, icons/, fonts/,
// and renders slide reference PNGs into frames/ when PowerPoint or LibreOffice is available.
func ConvertFile(ctx context.Context, o RunOptions) (*htmlconv.Summary, error) {
	ext := strings.ToLower(filepath.Ext(o.File))
	if ext != ".pptx" {
		return nil, fmt.Errorf("expected a .pptx file, got %q", o.File)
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
		return nil, fmt.Errorf("%s is a folder, not a PPTX file", o.File)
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

	pkg, err := OpenFile(abs)
	if err != nil {
		return nil, err
	}
	defer pkg.Close()

	conv, err := Convert(pkg, Options{
		Scale:          o.Scale,
		Hidden:         o.Hidden,
		Slides:         o.Slides,
		OutDir:         out,
		AvailableFonts: o.AvailableFonts,
		FigmaFonts:     o.FigmaFonts,
	})
	if err != nil {
		return nil, err
	}
	res := conv.Result

	if len(o.Slides) > 0 && len(res.FrameRefs) == 0 {
		return nil, fmt.Errorf("--slides %s matched no slide in the PPTX", strings.Join(o.Slides, ","))
	}

	if err := writeImages(out, conv); err != nil {
		return nil, err
	}
	if err := writeSVGs(out, conv); err != nil {
		return nil, err
	}
	if err := writeFonts(out, conv); err != nil {
		return nil, err
	}

	rendered := false
	if !o.SkipRenderRef && len(res.FrameRefs) > 0 {
		rCtx, cancel := context.WithTimeout(ctx, o.Timeout)
		defer cancel()
		usedRenderer, warnMsg := renderSlideReferences(rCtx, abs, out, res.FrameRefs, conv.SlideIndices)
		if warnMsg != "" {
			res.Warnings = append(res.Warnings, htmlconv.Warning{
				Key:     res.Root.Key,
				Message: warnMsg,
			})
		}
		rendered = usedRenderer != ""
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
	if rendered && len(s.FrameRefs) > 0 && s.FrameRefs[0].File != "" {
		s.Reference = filepath.Join(out, filepath.FromSlash(s.FrameRefs[0].File))
		s.ReferenceW = int(s.FrameRefs[0].W)
		s.ReferenceH = int(s.FrameRefs[0].H)
		s.ReferenceWhat = fmt.Sprintf("slide renders (%.0f DPI) — each slide is scored against its own frames/ file", conv.DPI)
	} else {
		s.ReferenceWhat = fmt.Sprintf("no slide reference PNGs generated (%.0f DPI)", conv.DPI)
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

func writeImages(out string, conv *ConvertResult) error {
	if len(conv.Images) == 0 {
		return nil
	}
	imgDir := filepath.Join(out, "images")
	if err := os.MkdirAll(imgDir, 0755); err != nil {
		return err
	}
	byHash := make(map[string]string)
	for _, req := range conv.Images {
		sum := sha1.Sum(req.Data)
		hash := hex.EncodeToString(sum[:])
		rel, ok := byHash[hash]
		if !ok {
			ext := req.Ext
			if ext == "" {
				ext = ".png"
			}
			name := fmt.Sprintf("%s-%s%s", slug(req.Slug, "image"), hash[:8], ext)
			rel = "images/" + name
			if err := os.WriteFile(filepath.Join(imgDir, name), req.Data, 0644); err != nil {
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

func writeFonts(out string, conv *ConvertResult) error {
	if len(conv.EmbeddedFonts) == 0 {
		return nil
	}
	fontDir := filepath.Join(out, "fonts")
	if err := os.MkdirAll(fontDir, 0755); err != nil {
		return err
	}
	for _, ef := range conv.EmbeddedFonts {
		dst := filepath.Join(out, filepath.FromSlash(ef.RelPath))
		if err := os.WriteFile(dst, ef.Data, 0644); err != nil {
			return err
		}
	}
	return nil
}
