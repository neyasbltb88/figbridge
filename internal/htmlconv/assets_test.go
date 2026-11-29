package htmlconv

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/tdewolff/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

func woff2Of(t *testing.T, ttf []byte) []byte {
	t.Helper()
	s, err := font.ParseSFNT(ttf, 0)
	if err != nil {
		t.Fatal(err)
	}
	w, err := s.WriteWOFF2()
	if err != nil {
		t.Fatal(err)
	}
	return w
}

type stubFetcher struct {
	files map[string][]byte
	png   []byte
}

func (s *stubFetcher) Fetch(_ context.Context, _ int, u string) ([]byte, error) {
	if b, ok := s.files[u]; ok {
		return b, nil
	}
	return nil, fmt.Errorf("not found: %s", u)
}

func (s *stubFetcher) ToPNG(_ context.Context, _ []byte, _ string) ([]byte, error) {
	if s.png == nil {
		return nil, fmt.Errorf("cannot decode")
	}
	return s.png, nil
}

// slice cuts a font to the characters below or from a code point, like a unicode-range piece;
// both halves keep the space, as real pieces share a few characters.
func slice(t *testing.T, ttf []byte, low bool, at rune) []byte {
	t.Helper()
	s, _ := font.ParseSFNT(ttf, 0)
	drop := map[rune]bool{}
	for g := uint16(1); g < s.NumGlyphs(); g++ {
		for _, r := range s.Cmap.ToUnicode(g) {
			if r != ' ' && (r < at) != low {
				drop[r] = true
			}
		}
	}
	sub, err := withoutChars(s, drop)
	if err != nil {
		t.Fatal(err)
	}
	return sub.Write()
}

func TestMergePiecesFromWOFF2(t *testing.T) {
	a, b := woff2Of(t, slice(t, goregular.TTF, true, 0x80)), woff2Of(t, slice(t, goregular.TTF, false, 0x80))
	ttf, note, err := mergePieces([][]byte{a, b})
	if err != nil {
		t.Fatal(err)
	}
	s, err := font.ParseSFNT(ttf, 0)
	if err != nil {
		t.Fatalf("merged font does not parse: %v", err)
	}
	for _, r := range []rune{'A', ' ', 'é', 'Ж'} {
		if s.GlyphIndex(r) == 0 {
			t.Errorf("%q has no glyph in the merged font", r)
		}
	}
	if note == "" || !bytes.Contains([]byte(note), []byte("incomplete")) {
		t.Errorf("note = %q", note)
	}
	if fam, style := fontNames(ttf); fam != "Go" || style != "Regular" {
		t.Errorf("names = %q %q", fam, style)
	}
}

func TestPickSource(t *testing.T) {
	src := `url("a.ttf") format("truetype"), url("a.woff2") format("woff2"), url(a.woff) format("woff")`
	if got := pickSource(src); got != "a.woff2" {
		t.Errorf("pickSource = %q", got)
	}
	if got := pickSource(`url(blob:abc)`); got != "blob:abc" {
		t.Errorf("pickSource = %q", got)
	}
}

// fontResult: a tree with one text in a web font, as Convert gives it.
func fontResult(family, style string, weight int) (*Result, *FontUse) {
	text := &Node{Type: "text", Key: "t", Props: map[string]interface{}{"text": "Hi", "fontFamily": family, "fontStyle": style}}
	f := &FontUse{Family: family, Style: style, Weight: weight, Web: true}
	return &Result{Root: &Node{Type: "autoLayout", Key: "root", Props: map[string]interface{}{}, Children: []*Node{text}}, Fonts: []*FontUse{f}}, f
}

func TestFontFromGoogleWithPageSources(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/css2":
			if r.URL.Query().Get("family") != "Go Sans:ital,wght@0,400" {
				http.NotFound(w, r)
				return
			}
			fmt.Fprintf(w, "@font-face { src: url(http://%s/go.ttf) format('truetype'); }", r.Host)
		case "/go.ttf":
			w.Write(goregular.TTF)
		}
	}))
	defer srv.Close()
	res, f := fontResult("Go Sans", "Regular", 400)
	out := t.TempDir()
	a := &Assets{
		Fetch:     &stubFetcher{files: map[string][]byte{"blob:one": woff2Of(t, goregular.TTF)}},
		GoogleCSS: srv.URL + "/css2",
		Faces:     []*FontFace{{Family: "Go Sans", Weight: "100 900", Style: "normal", Src: `url("blob:one") format("woff2")`}},
	}
	if err := a.Write(context.Background(), res, out); err != nil {
		t.Fatal(err)
	}
	if f.Status != "install" || len(f.Files) != 2 || f.Files[0] != "fonts/GoSans-400-normal.ttf" || f.Files[1] != "fonts/GoSans-400-normal.1.woff2" {
		t.Fatalf("font = %+v", f)
	}
	for _, name := range f.Files {
		if _, err := os.Stat(filepath.Join(out, name)); err != nil {
			t.Error(err)
		}
	}
	// The file says it is "Go" "Regular": the tree follows the file.
	if got := res.Root.Children[0].Props["fontFamily"]; got != "Go" || f.Family != "Go" {
		t.Errorf("family in tree = %v, font = %v", got, f.Family)
	}
}

// A web font whose @font-face rules were not readable (a cross-origin Google Fonts link):
// no page files, the TTF comes from Google Fonts alone.
func TestWebFontWithoutFacesFromGoogle(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/css2":
			if r.URL.Query().Get("family") != "Manrope:ital,wght@0,400" {
				http.NotFound(w, r)
				return
			}
			fmt.Fprintf(w, "@font-face { src: url(http://%s/m.ttf) format('truetype'); }", r.Host)
		case "/m.ttf":
			w.Write(goregular.TTF)
		}
	}))
	defer srv.Close()
	res, f := fontResult("Manrope", "Regular", 400)
	a := &Assets{GoogleCSS: srv.URL + "/css2"} // no Faces at all
	if err := a.Write(context.Background(), res, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if f.Status != "install" || len(f.Files) != 1 || f.Files[0] != "fonts/Manrope-400-normal.ttf" {
		t.Fatalf("font = %+v", f)
	}
}

func TestFontFromPageWhenNotOnGoogle(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	res, f := fontResult("Go", "Regular", 400)
	a := &Assets{
		Fetch:     &stubFetcher{files: map[string][]byte{"blob:a": woff2Of(t, goregular.TTF), "blob:b": woff2Of(t, gobold.TTF)}},
		GoogleCSS: srv.URL + "/css2",
		Faces: []*FontFace{
			{Family: "Go", Weight: "400", Style: "normal", Src: `url("blob:a") format("woff2")`, Range: "U+0000-00FF"},
			{Family: "Go", Weight: "400", Style: "normal", Src: `url("blob:b") format("woff2")`, Range: "U+0400-04FF"},
			{Family: "Go", Weight: "700", Style: "normal", Src: `url("blob:c") format("woff2")`},
		},
	}
	if err := a.Write(context.Background(), res, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if f.Status != "install" || len(f.Files) != 3 || !bytes.Contains([]byte(f.Note), []byte("incomplete")) {
		t.Fatalf("font = %+v", f)
	}
}

func TestFontsCheckedAgainstFigma(t *testing.T) {
	res, f := fontResult("Go", "Regular", 400)
	system := &FontUse{Family: "Arial", Style: "Regular", Weight: 400}
	res.Fonts = append(res.Fonts, system)
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	a := &Assets{GoogleCSS: srv.URL + "/css2", Available: map[string]bool{FontKey("arial", "Regular"): true}}
	if err := a.Write(context.Background(), res, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if f.Figma != "no" {
		t.Errorf("Go Regular is not in Figma: %+v", f)
	}
	if system.Figma != "yes" {
		t.Errorf("Arial Regular is in Figma (space- and case-blind): %+v", system)
	}
	// No plugin connected: the check does not run.
	res2, f2 := fontResult("Go", "Regular", 400)
	a2 := &Assets{GoogleCSS: srv.URL + "/css2"}
	if err := a2.Write(context.Background(), res2, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if f2.Figma != "" {
		t.Errorf("not checked → no verdict: %+v", f2)
	}
}

func TestImagesWrittenConvertedOrReplaced(t *testing.T) {
	png := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
	webp := []byte("RIFF....WEBP")
	mk := func(src string) (*ImageRef, *Node) {
		n := &Node{Type: "image", Key: "img-" + src[:4], Props: map[string]interface{}{"filePath": "images/x.png", "scaleMode": "FILL"}}
		return &ImageRef{Src: src, Path: "images/" + shortHash(src) + ".png", Nodes: []*Node{n}}, n
	}
	pngRef, _ := mk("data:image/png;base64," + base64.StdEncoding.EncodeToString(png))
	webpRef, webpNode := mk("blob:webp")
	badRef, badNode := mk("blob:missing")
	res := &Result{Root: &Node{Type: "frame", Props: map[string]interface{}{}}, Images: []*ImageRef{pngRef, webpRef, badRef}}
	out := t.TempDir()
	a := &Assets{Fetch: &stubFetcher{files: map[string][]byte{"blob:webp": webp}, png: png}}
	if err := a.Write(context.Background(), res, out); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []*ImageRef{pngRef, webpRef} {
		if _, err := os.Stat(filepath.Join(out, ref.Path)); err != nil {
			t.Error(err)
		}
	}
	if webpNode.Props["filePath"] != webpRef.Path {
		t.Errorf("converted image path = %v", webpNode.Props["filePath"])
	}
	if badNode.Type != "rectangle" || badNode.Props["filePath"] != nil || len(res.Warnings) != 1 {
		t.Errorf("missing image: %s %v, warnings %v", badNode.Type, badNode.Props, res.Warnings)
	}
}
