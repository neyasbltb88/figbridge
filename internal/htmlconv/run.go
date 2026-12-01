package htmlconv

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// RunOptions control one conversion of an HTML file.
type RunOptions struct {
	File   string
	Width  int
	Height int
	// Frames picks slides of a board (1-based index or part of the title).
	Frames []string
	Depth  int
	// Out is the output folder; empty → <file without extension>.figma beside the file.
	Out string
	// AssetsOnly stops after the resources: no tree.json.
	AssetsOnly bool
	// NoComponents keeps repeated blocks as plain frames without building a Components frame.
	NoComponents bool
	// ExcludeComponents keeps the repeat groups with these copy keys plain (no components).
	ExcludeComponents []string
	// AvailableFonts is the set of htmlconv.FontKey values Figma has; nil → fonts are not
	// checked against Figma.
	AvailableFonts map[string]bool
	Timeout        time.Duration
}

// OutDir is the output folder for a file: <name>.figma next to it, unless given.
func OutDir(file, out string) string {
	if out != "" {
		return out
	}
	return strings.TrimSuffix(file, filepath.Ext(file)) + ".figma"
}

// ConvertFile renders the file, converts it and writes tree.json, summary.json and the resources.
func ConvertFile(ctx context.Context, o RunOptions) (*Summary, error) {
	if o.Width <= 0 {
		o.Width = 1440
	}
	if o.Height <= 0 {
		o.Height = 900
	}
	if o.Timeout <= 0 {
		o.Timeout = 2 * time.Minute
	}
	if o.Depth < 0 {
		o.Depth = 3
	}
	abs, err := filepath.Abs(o.File)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(abs); err != nil {
		return nil, err
	} else if info.IsDir() {
		return nil, fmt.Errorf("%s is a folder, not an HTML file", o.File)
	}
	out, err := filepath.Abs(OutDir(abs, o.Out))
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		return nil, err
	}
	exe, err := FindBrowser()
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	b, err := Launch(ctx, exe, filepath.Join(out, ".browser-profile"))
	if err != nil {
		return nil, err
	}
	defer b.Close()
	if err := b.Open(ctx, fileURL(abs), o.Width, o.Height); err != nil {
		return nil, err
	}
	doc, err := collect(ctx, b)
	if err != nil {
		return nil, err
	}
	// The reference picture of the conversion: score_layout and the screenshot check compare
	// against it. A failure costs the picture, not the run.
	reference := ""
	if w, h := int(doc.Root.W), int(doc.Root.H+0.5); w > 0 && h > 0 {
		if h > 16000 {
			h = 16000 // Chrome's capture limit
		}
		if shot, err := b.Screenshot(ctx, w, h); err == nil {
			if err := os.WriteFile(filepath.Join(out, "reference.png"), shot, 0644); err == nil {
				reference = filepath.Join(out, "reference.png")
			}
		}
	}
	res := Convert(doc, Options{Frames: o.Frames, Available: o.AvailableFonts, DeferCurvedText: true})
	if len(o.Frames) > 0 && len(res.Frames) == 0 {
		return nil, fmt.Errorf("--frames %s matched no frame of the page", strings.Join(o.Frames, ","))
	}
	// A board: one reference screenshot per frame, for score_layout of that frame. A failed
	// shot costs the picture, not the run.
	for i := range res.FrameRefs {
		fr := &res.FrameRefs[i]
		w, h := int(fr.W+0.5), int(fr.H+0.5)
		if w <= 0 || h <= 0 {
			continue
		}
		shot, err := b.ScreenshotAt(ctx, int(fr.X+0.5), int(fr.Y+0.5), w, h)
		if err != nil {
			continue
		}
		name := fmt.Sprintf("frames/%02d-%s.png", i+1, slug(fr.Title, "frame"))
		if err := os.MkdirAll(filepath.Join(out, "frames"), 0755); err != nil {
			break
		}
		if err := os.WriteFile(filepath.Join(out, filepath.FromSlash(name)), shot, 0644); err == nil {
			fr.File = name
		}
	}
	var faces []*FontFace
	forEachDoc(doc, func(d *Doc) { faces = append(faces, d.Fonts...) })
	assets := &Assets{Fetch: &pageFetcher{b}, Faces: faces, Available: o.AvailableFonts}
	if err := assets.Write(ctx, res, out); err != nil {
		return nil, err
	}
	fontDirs := append([]string{filepath.Join(out, "fonts")}, systemFontDirs()...)
	res.ResolveCurvedText(fontDirs, out)
	if !o.NoComponents {
		res.BuildComponents(o.ExcludeComponents)
	}

	treePath := ""
	if !o.AssetsOnly {
		treePath = filepath.Join(out, "tree.json")
		data, err := json.MarshalIndent(res.Root, "", " ")
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(treePath, data, 0644); err != nil {
			return nil, err
		}
	}
	s := Summarize(res, abs, treePath, o.Depth)
	s.Reference = reference
	if reference != "" {
		if f, err := os.Open(reference); err == nil {
			if cfg, _, err := image.DecodeConfig(f); err == nil {
				s.ReferenceW, s.ReferenceH = cfg.Width, cfg.Height
			}
			f.Close()
		}
	}
	data, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(out, "summary.json"), data, 0644); err != nil {
		return nil, err
	}
	return s, nil
}

// pageFetcher fetches through the page's own documents (blob: URLs live only there).
type pageFetcher struct{ b *Browser }

func (p *pageFetcher) Fetch(ctx context.Context, doc int, rawURL string) ([]byte, error) {
	u, _ := json.Marshal(rawURL)
	var res struct {
		Data string `json:"data"`
	}
	if err := p.b.Eval(ctx, fmt.Sprintf("window.__h2t.fetch(%d, %s)", doc, u), &res); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(res.Data)
}

func (p *pageFetcher) ToPNG(ctx context.Context, data []byte, mime string) ([]byte, error) {
	if mime == "" {
		mime = "image/" + guessImageType(data)
	}
	u, _ := json.Marshal("data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data))
	var png string
	if err := p.b.Eval(ctx, fmt.Sprintf("window.__h2t.toPNG(%s)", u), &png); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(png)
}

func guessImageType(b []byte) string {
	s := string(b[:min(len(b), 64)])
	switch {
	case strings.Contains(s, "WEBP"):
		return "webp"
	case strings.Contains(s, "ftypavif"):
		return "avif"
	case strings.Contains(s, "<svg") || strings.Contains(s, "<?xml"):
		return "svg+xml"
	case strings.HasPrefix(s, "BM"):
		return "bmp"
	}
	return "png"
}
