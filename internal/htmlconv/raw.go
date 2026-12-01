package htmlconv

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"strconv"
)

//go:embed walker.js
var walkerJS string

// Box is one raw box the walker collected; T says which kind (see walker.js).
type Box struct {
	T     string            `json:"t"`
	Tag   string            `json:"tag,omitempty"`
	ID    string            `json:"id,omitempty"`
	Cls   string            `json:"cls,omitempty"`
	Role  string            `json:"role,omitempty"`
	Label string            `json:"label,omitempty"`
	X     float64           `json:"x"`
	Y     float64           `json:"y"`
	W     float64           `json:"w"`
	H     float64           `json:"h"`
	S     map[string]string `json:"s,omitempty"`
	Kids  []*Box            `json:"kids,omitempty"`
	// The untransformed size of a box with a transform.
	OW float64 `json:"ow,omitempty"`
	OH float64 `json:"oh,omitempty"`

	// text, pseudo with content
	Text  string `json:"text,omitempty"`
	Lines int    `json:"lines,omitempty"`
	Runs  []*Run `json:"runs,omitempty"`
	// The text of a form field (value or placeholder), laid over its content area.
	Field bool `json:"field,omitempty"`
	// svg
	SVG       string         `json:"svg,omitempty"`
	TextPaths []TextPathInfo `json:"textPaths,omitempty"`
	// img: the document it lives in (for blob: URLs), its source and natural size
	DocIndex int     `json:"di,omitempty"`
	Src      string  `json:"src,omitempty"`
	NW       float64 `json:"nw,omitempty"`
	NH       float64 `json:"nh,omitempty"`
	// iframe: the nested document, coordinates local to it
	Title string `json:"title,omitempty"`
	Inner *Doc   `json:"doc,omitempty"`
	// pseudo: which one and the mark of its host element
	Which string `json:"which,omitempty"`
	Host  int    `json:"host,omitempty"`
	// document root: the page background
	PageBg string `json:"pageBg,omitempty"`
}

// TextPathInfo is one <textPath> inside an SVG with per-character browser positions.
type TextPathInfo struct {
	Text       string         `json:"text"`
	FontFamily string         `json:"fontFamily,omitempty"`
	FontSize   float64        `json:"fontSize,omitempty"`
	FontWeight string         `json:"fontWeight,omitempty"`
	Fill       string         `json:"fill,omitempty"`
	Chars      []TextPathChar `json:"chars,omitempty"`
}

// TextPathChar is one character along a <textPath>.
type TextPathChar struct {
	C   string  `json:"c"`
	X   float64 `json:"x"`
	Y   float64 `json:"y"`
	Rot float64 `json:"rot"`
}

// Run is a styled piece of a text box; N marks the element its text sits in.
type Run struct {
	Start int               `json:"start"`
	End   int               `json:"end"`
	N     int               `json:"n,omitempty"`
	S     map[string]string `json:"s,omitempty"`
	// The font the browser actually drew the run with (CSS.getPlatformFontsForNode).
	Font       string `json:"font,omitempty"`
	PostScript string `json:"ps,omitempty"`
	Custom     bool   `json:"custom,omitempty"`
}

// Doc is one rendered document: the page or the content of an iframe.
type Doc struct {
	Index int         `json:"index"`
	Title string      `json:"title"`
	Root  *Box        `json:"root"`
	Fonts []*FontFace `json:"fonts,omitempty"`
	// Families the document loaded (document.fonts) — readable even for cross-origin
	// stylesheets whose @font-face rules are not.
	Families []string `json:"families,omitempty"`
}

// FontFace is an @font-face rule as the walker found it.
type FontFace struct {
	Family string `json:"family"`
	Weight string `json:"weight"`
	Style  string `json:"style"`
	Src    string `json:"src"`
	Range  string `json:"range"`
	Base   string `json:"base"`
	// Doc is the index of the document the rule lives in.
	Doc int `json:"doc"`
}

// collect runs the walker in the opened page and completes what only CDP knows: the platform
// font of every text run and the geometry of pseudo-elements.
func collect(ctx context.Context, b *Browser) (*Doc, error) {
	if err := b.Eval(ctx, walkerJS, nil); err != nil {
		return nil, fmt.Errorf("walker: %v", err)
	}
	var raw string
	if err := b.Eval(ctx, "window.__h2t.walk()", &raw); err != nil {
		return nil, fmt.Errorf("walker: %v", err)
	}
	var doc Doc
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return nil, fmt.Errorf("walker output: %v", err)
	}
	forEachDoc(&doc, func(d *Doc) {
		for _, f := range d.Fonts {
			f.Doc = d.Index
		}
	})

	var tree struct {
		Root domNode `json:"root"`
	}
	if err := b.Call(ctx, "DOM.getDocument", map[string]interface{}{"depth": -1, "pierce": true}, &tree); err != nil {
		return nil, err
	}
	marks := map[int]int{}      // data-h2t → nodeId
	hosts := map[int]int{}      // data-h2t-p → host nodeId
	pseudos := map[string]int{} // "<host mark>:before" → nodeId
	var visit func(n *domNode)
	visit = func(n *domNode) {
		if v, ok := n.attr("data-h2t"); ok {
			if m, err := strconv.Atoi(v); err == nil {
				marks[m] = n.NodeID
			}
		}
		if v, ok := n.attr("data-h2t-p"); ok {
			if m, err := strconv.Atoi(v); err == nil {
				hosts[m] = n.NodeID
				for _, p := range n.PseudoElements {
					pseudos[v+":"+p.PseudoType] = p.NodeID
				}
			}
		}
		for _, c := range n.Children {
			visit(c)
		}
		if n.ContentDocument != nil {
			visit(n.ContentDocument)
		}
	}
	visit(&tree.Root)

	fonts := map[int]platformFont{}
	fontOf := func(nodeID int) platformFont {
		var res struct {
			Fonts []platformFont `json:"fonts"`
		}
		if b.Call(ctx, "CSS.getPlatformFontsForNode", map[string]interface{}{"nodeId": nodeID}, &res) != nil {
			return platformFont{}
		}
		best := platformFont{}
		for _, f := range res.Fonts {
			if f.GlyphCount > best.GlyphCount {
				best = f
			}
		}
		return best
	}
	var err error
	forEachBox(doc.Root, func(bx *Box) {
		if err != nil {
			return
		}
		for _, r := range bx.Runs {
			if r.N == 0 {
				continue
			}
			f, ok := fonts[r.N]
			if !ok {
				if id, found := marks[r.N]; found {
					f = fontOf(id)
				}
				fonts[r.N] = f
			}
			r.Font, r.PostScript, r.Custom = f.FamilyName, f.PostScriptName, f.IsCustomFont
		}
		if bx.T == "pseudo" {
			err = placePseudo(ctx, b, bx, hosts, pseudos, fontOf)
		}
	})
	if err != nil {
		return nil, err
	}
	return &doc, nil
}

// placePseudo gives a pseudo box its rectangle: the offset of its box model from its host's,
// added to the host's rectangle from the walker (box models of iframes' nodes are not in the
// iframe's own coordinates).
func placePseudo(ctx context.Context, b *Browser, bx *Box, hosts map[int]int, pseudos map[string]int, fontOf func(int) platformFont) error {
	pid, ok := pseudos[strconv.Itoa(bx.Host)+":"+bx.Which]
	hid := hosts[bx.Host]
	if !ok || hid == 0 {
		return nil
	}
	pq, err1 := borderQuad(ctx, b, pid)
	hq, err2 := borderQuad(ctx, b, hid)
	if err1 != nil || err2 != nil {
		return nil
	}
	bx.X, bx.Y = pq[0]-hq[0], pq[1]-hq[1] // relative to the host for now; tree.go adds the host's origin
	bx.W, bx.H = pq[2]-pq[0], pq[5]-pq[1]
	if len(bx.Runs) > 0 {
		f := fontOf(pid)
		for _, r := range bx.Runs {
			r.Font, r.PostScript, r.Custom = f.FamilyName, f.PostScriptName, f.IsCustomFont
		}
	}
	return nil
}

func borderQuad(ctx context.Context, b *Browser, nodeID int) ([]float64, error) {
	var res struct {
		Model struct {
			Border []float64 `json:"border"`
		} `json:"model"`
	}
	if err := b.Call(ctx, "DOM.getBoxModel", map[string]interface{}{"nodeId": nodeID}, &res); err != nil {
		return nil, err
	}
	if len(res.Model.Border) < 8 {
		return nil, fmt.Errorf("no box model")
	}
	return res.Model.Border, nil
}

type platformFont struct {
	FamilyName     string `json:"familyName"`
	PostScriptName string `json:"postScriptName"`
	IsCustomFont   bool   `json:"isCustomFont"`
	GlyphCount     int    `json:"glyphCount"`
}

type domNode struct {
	NodeID          int        `json:"nodeId"`
	Attributes      []string   `json:"attributes"`
	Children        []*domNode `json:"children"`
	ContentDocument *domNode   `json:"contentDocument"`
	PseudoElements  []*domNode `json:"pseudoElements"`
	PseudoType      string     `json:"pseudoType"`
}

func (n *domNode) attr(name string) (string, bool) {
	for i := 0; i+1 < len(n.Attributes); i += 2 {
		if n.Attributes[i] == name {
			return n.Attributes[i+1], true
		}
	}
	return "", false
}

// forEachBox visits a box and its descendants, iframes' documents included.
func forEachBox(b *Box, fn func(*Box)) {
	if b == nil {
		return
	}
	fn(b)
	for _, k := range b.Kids {
		forEachBox(k, fn)
	}
	if b.Inner != nil {
		forEachBox(b.Inner.Root, fn)
	}
}

// forEachDoc visits a document and the documents of its iframes.
func forEachDoc(d *Doc, fn func(*Doc)) {
	fn(d)
	var visit func(b *Box)
	visit = func(b *Box) {
		if b == nil {
			return
		}
		if b.Inner != nil {
			forEachDoc(b.Inner, fn)
		}
		for _, k := range b.Kids {
			visit(k)
		}
	}
	visit(d.Root)
}
