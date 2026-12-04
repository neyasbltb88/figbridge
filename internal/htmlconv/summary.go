package htmlconv

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// The answer of a conversion: what the model reads instead of the tree — its outline down to a
// depth, the warnings by key, the fonts to install, the repeats, the counts. The details of a
// node come from the tree by its key (Subtree).

// Summary is summary.json; Text renders it for the terminal.
type Summary struct {
	Source string `json:"source"`
	Tree   string `json:"tree,omitempty"`
	// Reference is the browser screenshot of the page (reference.png) — the picture to import
	// as Reference and to score against. ReferenceW/H are its pixel size.
	Reference     string        `json:"reference,omitempty"`
	ReferenceW    int           `json:"referenceW,omitempty"`
	ReferenceH    int           `json:"referenceH,omitempty"`
	ReferenceWhat string        `json:"referenceWhat,omitempty"`
	Root       OutlineNode   `json:"root"`
	Outline    []OutlineNode `json:"outline"`
	Depth      int           `json:"depth"`
	Warnings   []Warning     `json:"warnings,omitempty"`
	Fonts      []*FontUse    `json:"fonts,omitempty"`
	// Components built from the repeats, and the repeat groups left as plain copies.
	Components []ComponentInfo `json:"components,omitempty"`
	Skipped    []SkippedGroup  `json:"skipped,omitempty"`
	// Screen is the key of the frame to check and screenshot (differs from the root key when a
	// Components frame wraps the layout); ComponentsKey is that frame's key.
	Screen        string   `json:"screen,omitempty"`
	ComponentsKey string   `json:"componentsKey,omitempty"`
	Frames        []string `json:"frames,omitempty"`
	// FrameRefs are the board's frames with their reference screenshots (frames/NN-<slug>.png).
	FrameRefs []FrameRef `json:"frameRefs,omitempty"`
	Counts    Counts     `json:"counts"`
}

// OutlineNode is one line of the outline.
type OutlineNode struct {
	Depth  int     `json:"depth"`
	Key    string  `json:"key"`
	Type   string  `json:"type"`
	Layout string  `json:"layout,omitempty"` // H, V, WRAP; ABS for an absolute child
	Name   string  `json:"name"`
	W      float64 `json:"w"`
	H      float64 `json:"h"`
	// Children below the depth limit.
	Hidden int `json:"hidden,omitempty"`
}

// Counts of nodes by kind.
type Counts struct {
	Nodes      int `json:"nodes"`
	AutoLayout int `json:"autoLayout"`
	Frames     int `json:"frames"`
	Absolute   int `json:"absolute"`
	Texts      int `json:"texts"`
	Icons      int `json:"icons"`
	Images     int `json:"images"`
	Shapes     int `json:"shapes"`
	Spacers    int `json:"spacers"`
	// Distinct icon and image files.
	IconFiles  int `json:"iconFiles"`
	ImageFiles int `json:"imageFiles"`
}

// Summarize builds the summary of a converted page, the outline down to depth.
func Summarize(res *Result, source, treePath string, depth int) *Summary {
	s := &Summary{Source: source, Tree: treePath, Depth: depth, Warnings: res.Warnings, Fonts: res.Fonts,
		Components: res.Components, Skipped: res.Skipped, Frames: res.Frames, FrameRefs: res.FrameRefs, Screen: res.Screen, ComponentsKey: res.ComponentsKey}
	s.Root = outlineOf(res.Root, 0)
	var walk func(n *Node, d int)
	walk = func(n *Node, d int) {
		s.Counts.Nodes++
		switch {
		case n.spacer:
			s.Counts.Spacers++
		case n.Type == "autoLayout":
			s.Counts.AutoLayout++
		case n.Type == "frame":
			s.Counts.Frames++
		case n.Type == "text":
			s.Counts.Texts++
		case n.Type == "svg":
			s.Counts.Icons++
		case n.Type == "image":
			s.Counts.Images++
		default:
			s.Counts.Shapes++
		}
		if n.Props["layoutPositioning"] == "ABSOLUTE" {
			s.Counts.Absolute++
		}
		if d <= depth {
			line := outlineOf(n, d)
			if d == depth {
				line.Hidden = len(n.Children)
			}
			s.Outline = append(s.Outline, line)
		}
		for _, k := range n.Children {
			walk(k, d+1)
		}
	}
	walk(res.Root, 0)
	s.Counts.IconFiles = len(res.Icons)
	s.Counts.ImageFiles = len(res.Images)
	return s
}

func outlineOf(n *Node, d int) OutlineNode {
	o := OutlineNode{Depth: d, Key: n.Key, Type: n.Type, Name: n.Name, W: round2(n.w), H: round2(n.h)}
	switch {
	case n.Props["layoutPositioning"] == "ABSOLUTE":
		o.Layout = "ABS"
	case n.Props["layoutWrap"] == "WRAP":
		o.Layout = "WRAP"
	case n.Props["layoutMode"] == "HORIZONTAL":
		o.Layout = "H"
	case n.Props["layoutMode"] == "VERTICAL":
		o.Layout = "V"
	}
	return o
}

// Text writes the summary as the terminal answer.
func (s *Summary) Text(w io.Writer) {
	c := s.Counts
	if s.Tree != "" {
		fmt.Fprintf(w, "tree: %s\n", s.Tree)
	} else {
		fmt.Fprintf(w, "tree: not written (--assets-only)\n")
	}
	if s.Reference != "" {
		dim := ""
		if s.ReferenceW > 0 && s.ReferenceH > 0 {
			dim = fmt.Sprintf(" (%d×%d)", s.ReferenceW, s.ReferenceH)
		}
		// Placing the references is html_to_tree's part: it places them or prints the calls.
		what := s.ReferenceWhat
		if what == "" {
			what = "the browser's screenshot — the reference to score against"
			if len(s.FrameRefs) > 0 {
				what = "the browser's screenshot of the whole board — each frame is scored against its own frames/ file"
			}
		}
		fmt.Fprintf(w, "reference: %s%s (%s)\n", s.Reference, dim, what)
	}
	fmt.Fprintf(w, "root: %s %q %s — %d nodes: %d auto-layout, %d frames, %d absolute, %d texts, %d icons (%d files), %d images (%d files), %d shapes, %d spacers\n",
		s.Root.Key, s.Root.Name, size(s.Root.W, s.Root.H), c.Nodes, c.AutoLayout, c.Frames, c.Absolute, c.Texts, c.Icons, c.IconFiles, c.Images, c.ImageFiles, c.Shapes, c.Spacers)
	if len(s.FrameRefs) > 0 {
		fmt.Fprintf(w, "frames (%d) — each is scored against its own reference:\n", len(s.FrameRefs))
		for _, fr := range s.FrameRefs {
			line := fmt.Sprintf("  %s %q %s", fr.Key, truncate(fr.Title, 40), size(fr.W, fr.H))
			if fr.File != "" {
				line += " → " + fr.File
			}
			fmt.Fprintln(w, line)
		}
	} else if len(s.Frames) > 0 {
		fmt.Fprintf(w, "frames (%d): %s\n", len(s.Frames), strings.Join(s.Frames, "; "))
	}
	if s.Screen != "" {
		fmt.Fprintf(w, "screen: %s (lint_layout, score_layout and screenshots go to this frame, not the root)\n", s.Screen)
	}

	fmt.Fprintf(w, "\noutline (depth %d; key type layout \"name\" size):\n", s.Depth)
	for _, o := range s.Outline {
		layout := ""
		if o.Layout != "" {
			layout = " " + o.Layout
		}
		more := ""
		if o.Hidden > 0 {
			more = fmt.Sprintf(" (+%d inside)", o.Hidden)
		}
		fmt.Fprintf(w, "%s%s %s%s %q %s%s\n", strings.Repeat("  ", o.Depth), o.Key, o.Type, layout, truncate(o.Name, 40), size(o.W, o.H), more)
	}

	if len(s.Warnings) > 0 {
		fmt.Fprintf(w, "\nwarnings (%d):\n", len(s.Warnings))
		for _, wn := range s.Warnings {
			if wn.Key != "" {
				fmt.Fprintf(w, "  %s: %s\n", wn.Key, wn.Message)
			} else {
				fmt.Fprintf(w, "  %s\n", wn.Message)
			}
		}
	}

	if len(s.Fonts) > 0 {
		fmt.Fprintf(w, "\nfonts:\n")
		for _, f := range s.Fonts {
			status := f.Status
			if status == "" {
				status = "?"
			}
			line := fmt.Sprintf("  %-8s %s %s", status, f.Family, f.Style)
			if len(f.Files) > 0 {
				line += " — " + f.Files[0]
				if len(f.Files) > 1 {
					line += fmt.Sprintf(" (+%d page files)", len(f.Files)-1)
				}
			}
			if f.Note != "" {
				line += " — " + f.Note
			}
			switch f.Figma {
			case "yes":
				line += " — in Figma"
			case "no":
				if f.Status == "install" && len(f.Files) > 0 {
					line += " — NOT in Figma: install " + f.Files[0] + " and restart Figma"
				} else {
					line += " — NOT in Figma"
				}
			default:
				line += " — Figma not checked"
			}
			fmt.Fprintln(w, line)
		}
	}

	if len(s.Components) > 0 {
		fmt.Fprintf(w, "\ncomponents (masters in the Components frame; copies are instances):\n")
		for _, cp := range s.Components {
			line := fmt.Sprintf("  %q ×%d (key %s)", truncate(cp.Name, 30), cp.Copies, cp.Key)
			if len(cp.Texts) > 0 {
				line += " — texts: " + strings.Join(cp.Texts, ", ")
			}
			if len(cp.Visible) > 0 {
				line += " — visible: " + strings.Join(cp.Visible, ", ")
			}
			if len(cp.Swap) > 0 {
				line += " — swap: " + strings.Join(cp.Swap, ", ")
			}
			fmt.Fprintln(w, line)
		}
	}

	if len(s.Skipped) > 0 {
		fmt.Fprintf(w, "\nrepeats left as copies:\n")
		for _, sk := range s.Skipped {
			keys := sk.Keys
			list := strings.Join(keys, ", ")
			if len(keys) > 4 {
				list = strings.Join(keys[:3], ", ") + ", …, " + keys[len(keys)-1]
			}
			fmt.Fprintf(w, "  %q ×%d (%s): %s\n", truncate(sk.Name, 30), len(keys), list, sk.Reason)
		}
	}
}

func size(w, h float64) string {
	return fmt.Sprintf("%s×%s", trimNum(w), trimNum(h))
}

func trimNum(v float64) string {
	s := fmt.Sprintf("%.2f", v)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return s
}

// Subtree returns the node with the given key from a written tree.json, as indented JSON.
func Subtree(treeJSON []byte, key string) ([]byte, error) {
	var root map[string]interface{}
	if err := json.Unmarshal(treeJSON, &root); err != nil {
		return nil, fmt.Errorf("tree.json: %v", err)
	}
	var found map[string]interface{}
	var walk func(n map[string]interface{})
	walk = func(n map[string]interface{}) {
		if found != nil {
			return
		}
		if n["key"] == key {
			found = n
			return
		}
		if kids, ok := n["children"].([]interface{}); ok {
			for _, k := range kids {
				if m, ok := k.(map[string]interface{}); ok {
					walk(m)
				}
			}
		}
	}
	walk(root)
	if found == nil {
		return nil, fmt.Errorf("no node with key %q in the tree", key)
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, orderedNode(found), "", "  "); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// orderedNode writes a tree node as Node.MarshalJSON does: type, key, name, the properties in key
// order, children last.
func orderedNode(n map[string]interface{}) []byte {
	var buf bytes.Buffer
	buf.WriteByte('{')
	first := true
	write := func(k string, raw []byte) {
		if !first {
			buf.WriteByte(',')
		}
		first = false
		kb, _ := json.Marshal(k)
		buf.Write(kb)
		buf.WriteByte(':')
		buf.Write(raw)
	}
	for _, k := range []string{"type", "key", "name"} {
		if v, ok := n[k]; ok {
			b, _ := json.Marshal(v)
			write(k, b)
		}
	}
	for _, k := range sortedKeys(n) {
		if k == "type" || k == "key" || k == "name" || k == "children" {
			continue
		}
		b, _ := json.Marshal(n[k])
		write(k, b)
	}
	if kids, ok := n["children"].([]interface{}); ok {
		var cb bytes.Buffer
		cb.WriteByte('[')
		for i, k := range kids {
			if i > 0 {
				cb.WriteByte(',')
			}
			if m, ok := k.(map[string]interface{}); ok {
				cb.Write(orderedNode(m))
			} else {
				b, _ := json.Marshal(k)
				cb.Write(b)
			}
		}
		cb.WriteByte(']')
		write("children", cb.Bytes())
	}
	buf.WriteByte('}')
	return buf.Bytes()
}
