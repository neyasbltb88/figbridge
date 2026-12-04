package psdconv

import "github.com/vkhanhqui/figma-mcp-go/internal/htmlconv"

// Convert turns a normalized PsdDoc into a create_tree Result and asset requests.
// Full conversion rules are implemented in item 6+.
func Convert(doc *PsdDoc, opts Options) *ConvertResult {
	scale := opts.Scale
	if scale <= 0 {
		dpi := doc.DPI
		if dpi <= 0 {
			dpi = 72
		}
		scale = 72.0 / dpi
	}
	w := float64(doc.Width) * scale
	h := float64(doc.Height) * scale
	root := &htmlconv.Node{
		Type: "frame",
		Key:  "root",
		Name: "PSD",
		Props: map[string]interface{}{
			"width":        w,
			"height":       h,
			"clipsContent": true,
		},
	}
	root.SetBox(0, 0, w, h)
	return &ConvertResult{
		Result:       &htmlconv.Result{Root: root},
		Scale:        scale,
		ArtboardRect: map[string]Rect{},
	}
}
