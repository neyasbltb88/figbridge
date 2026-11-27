package htmlconv

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tdewolff/font"
)

// Resources of a converted page, written next to tree.json: icons/ (one .svg per distinct
// icon), images/ (PNG/JPG/GIF — what Figma imports), fonts/ (a TTF per web font style to
// install, with the page's own woff/woff2 files beside it).

// Fetcher gets bytes the way the page sees them; the browser does it for blob: URLs and
// converts images Figma cannot import.
type Fetcher interface {
	// Fetch returns the bytes of a URL as the document with the given index loads it.
	Fetch(ctx context.Context, doc int, rawURL string) ([]byte, error)
	// ToPNG redraws an image the browser can decode (WebP, AVIF, SVG, …) as PNG.
	ToPNG(ctx context.Context, data []byte, mime string) ([]byte, error)
}

// Assets writes what the tree refers to under outDir and fills in each font's files and status.
type Assets struct {
	Fetch Fetcher
	// GoogleCSS is the Google Fonts CSS API (overridable in tests).
	GoogleCSS string
	HTTP      *http.Client
	// Faces are the @font-face rules of all documents.
	Faces []*FontFace
}

const googleCSS = "https://fonts.googleapis.com/css2"

// Write saves icons, images and fonts; problems become warnings, not errors, except for the
// output folder itself.
func (a *Assets) Write(ctx context.Context, res *Result, outDir string) error {
	for _, d := range []string{"icons", "images", "fonts"} {
		if err := os.MkdirAll(filepath.Join(outDir, d), 0755); err != nil {
			return err
		}
	}
	for _, ic := range res.Icons {
		if err := os.WriteFile(filepath.Join(outDir, filepath.FromSlash(ic.Path)), []byte(ic.Markup), 0644); err != nil {
			return err
		}
	}
	for _, img := range res.Images {
		if err := a.image(ctx, img, outDir); err != nil {
			for _, n := range img.Nodes {
				placeholder(n)
			}
			res.Warnings = append(res.Warnings, Warning{Key: firstKey(img.Nodes), Message: fmt.Sprintf("image %s: %v — a gray placeholder instead", truncate(img.Src, 80), err)})
		}
	}
	fetched := map[string]string{} // source URL → saved file, shared across styles
	for _, f := range res.Fonts {
		if !f.Web {
			f.Status = "system"
			f.Note = "an installed font: Figma has it if this computer does"
			continue
		}
		a.font(ctx, res, f, outDir, fetched)
	}
	return nil
}

func firstKey(nodes []*Node) string {
	if len(nodes) > 0 {
		return nodes[0].Key
	}
	return ""
}

// placeholder turns an image whose bytes are missing into a gray rectangle of its size.
func placeholder(n *Node) {
	n.Type = "rectangle"
	delete(n.Props, "filePath")
	delete(n.Props, "scaleMode")
	n.Props["fillColor"] = "#D9D9D9"
}

// ── Images ───────────────────────────────────────────────────────────────────

var imageExt = map[string]string{"png": ".png", "jpg": ".jpg", "gif": ".gif"}

func sniffImage(b []byte) string {
	for kind, magic := range map[string][]byte{"png": {0x89, 'P', 'N', 'G'}, "jpg": {0xFF, 0xD8, 0xFF}, "gif": []byte("GIF8")} {
		if bytes.HasPrefix(b, magic) {
			return kind
		}
	}
	return ""
}

func (a *Assets) image(ctx context.Context, img *ImageRef, outDir string) error {
	data, mime, err := a.get(ctx, img.Doc, img.Src, "")
	if err != nil {
		return err
	}
	kind := sniffImage(data)
	if kind == "" {
		if a.Fetch == nil {
			return fmt.Errorf("%s is not PNG/JPG/GIF and there is no browser to convert it", mimeOr(mime, "the format"))
		}
		png, err := a.Fetch.ToPNG(ctx, data, mime)
		if err != nil {
			return fmt.Errorf("convert to PNG: %v", err)
		}
		data, kind = png, "png"
	}
	img.Path = strings.TrimSuffix(img.Path, filepath.Ext(img.Path)) + imageExt[kind]
	for _, n := range img.Nodes {
		n.Props["filePath"] = img.Path
	}
	return os.WriteFile(filepath.Join(outDir, filepath.FromSlash(img.Path)), data, 0644)
}

func mimeOr(m, def string) string {
	if m != "" {
		return m
	}
	return def
}

// get reads a URL: data: and file: here, http(s) over the network, anything else (blob:)
// through the page.
func (a *Assets) get(ctx context.Context, doc int, raw, base string) ([]byte, string, error) {
	if base != "" {
		if b, err := url.Parse(base); err == nil {
			if u, err := b.Parse(raw); err == nil && !strings.HasPrefix(raw, "blob:") && !strings.HasPrefix(raw, "data:") {
				raw = u.String()
			}
		}
	}
	switch {
	case strings.HasPrefix(raw, "data:"):
		return decodeDataURL(raw)
	case strings.HasPrefix(raw, "file:"):
		u, err := url.Parse(raw)
		if err != nil {
			return nil, "", err
		}
		p := u.Path
		if len(p) > 2 && p[0] == '/' && p[2] == ':' {
			p = p[1:] // /C:/… on Windows
		}
		b, err := os.ReadFile(filepath.FromSlash(p))
		return b, "", err
	case strings.HasPrefix(raw, "http:"), strings.HasPrefix(raw, "https:"):
		return a.download(ctx, raw)
	}
	if a.Fetch == nil {
		return nil, "", fmt.Errorf("no browser to fetch %s", truncate(raw, 40))
	}
	b, err := a.Fetch.Fetch(ctx, doc, raw)
	return b, "", err
}

func (a *Assets) download(ctx context.Context, raw string) ([]byte, string, error) {
	client := a.HTTP
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, "GET", raw, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	return b, resp.Header.Get("Content-Type"), err
}

func decodeDataURL(s string) ([]byte, string, error) {
	comma := strings.IndexByte(s, ',')
	if comma < 0 {
		return nil, "", fmt.Errorf("bad data: URL")
	}
	meta, payload := s[5:comma], s[comma+1:]
	mime := strings.Split(meta, ";")[0]
	if strings.HasSuffix(meta, ";base64") {
		b, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			b, err = base64.RawStdEncoding.DecodeString(payload)
		}
		return b, mime, err
	}
	text, err := url.PathUnescape(payload)
	return []byte(text), mime, err
}

// ── Fonts ────────────────────────────────────────────────────────────────────

var cssURL = regexp.MustCompile(`url\(\s*["']?([^"')]+)["']?\s*\)`)

// fontBase: the file name of a style without extension, "Manrope-600-normal".
func fontBase(f *FontUse) string {
	style := "normal"
	if f.Italic {
		style = "italic"
	}
	return strings.ReplaceAll(f.Family, " ", "") + "-" + strconv.Itoa(f.Weight) + "-" + style
}

// font writes a TTF to install for one web font style and the page's own files beside it:
// the full font from Google Fonts when the family is there, else the page's woff/woff2 turned
// into TTF, their unicode-range pieces merged into one font.
func (a *Assets) font(ctx context.Context, res *Result, f *FontUse, outDir string, fetched map[string]string) {
	base := fontBase(f)
	faces := a.facesOf(f)
	var pieces [][]byte
	n := 0
	for _, face := range faces {
		src := pickSource(face.Src)
		if src == "" {
			continue
		}
		data, _, err := a.get(ctx, face.Doc, src, face.Base)
		if err != nil {
			res.Warnings = append(res.Warnings, Warning{Message: fmt.Sprintf("font %s %s: %s: %v", f.Family, f.Style, truncate(src, 60), err)})
			continue
		}
		pieces = append(pieces, data)
		key := face.Base + "|" + src
		if name, ok := fetched[key]; ok {
			f.Files = appendUnique(f.Files, name)
			continue
		}
		n++
		name := fmt.Sprintf("fonts/%s.%d%s", base, n, sourceExt(data))
		if err := os.WriteFile(filepath.Join(outDir, filepath.FromSlash(name)), data, 0644); err == nil {
			fetched[key] = name
			f.Files = append(f.Files, name)
		}
	}

	ttfName := "fonts/" + base + ".ttf"
	// Google Fonts gives one whole static TTF per style when asked by a client that is not a
	// browser: css2?family=Manrope:ital,wght@0,600 answers with a single
	// src: url(…/xn7_….ttf) format('truetype') and no unicode-range slices.
	if ttf, err := a.google(ctx, f); err == nil {
		if err := os.WriteFile(filepath.Join(outDir, filepath.FromSlash(ttfName)), ttf, 0644); err == nil {
			f.Files = append([]string{ttfName}, f.Files...)
			f.Status, f.Note = "install", "from Google Fonts"
			renameStyle(res, f, ttf)
			return
		}
	}
	if len(pieces) == 0 {
		f.Status, f.Note = "missing", "no font file found on the page or in Google Fonts"
		return
	}
	ttf, note, err := mergePieces(pieces)
	if err != nil {
		f.Status, f.Note = "manual", err.Error()+" — the page's files are beside it"
		return
	}
	if err := os.WriteFile(filepath.Join(outDir, filepath.FromSlash(ttfName)), ttf, 0644); err != nil {
		f.Status, f.Note = "manual", err.Error()
		return
	}
	f.Files = append([]string{ttfName}, f.Files...)
	f.Status, f.Note = "install", note
	renameStyle(res, f, ttf)
}

func appendUnique(list []string, s string) []string {
	for _, v := range list {
		if v == s {
			return list
		}
	}
	return append(list, s)
}

// facesOf: the @font-face rules that draw this style — same family, the weight in their range,
// the same italic.
func (a *Assets) facesOf(f *FontUse) []*FontFace {
	var out []*FontFace
	for _, face := range a.Faces {
		if !strings.EqualFold(face.Family, f.Family) {
			continue
		}
		italic := face.Style == "italic" || strings.HasPrefix(face.Style, "oblique")
		if italic != f.Italic {
			continue
		}
		lo, hi := weightRange(face.Weight)
		if f.Weight < lo || f.Weight > hi {
			continue
		}
		out = append(out, face)
	}
	return out
}

func weightRange(s string) (int, int) {
	parts := strings.Fields(s)
	if len(parts) == 0 {
		return 400, 400
	}
	lo := weightOf(parts[0])
	hi := lo
	if len(parts) > 1 {
		hi = weightOf(parts[1])
	}
	return lo, hi
}

// pickSource takes the first url() of an src list, preferring woff2, then woff, then TTF/OTF.
func pickSource(src string) string {
	var urls []string
	for _, part := range splitTop(src, ',') {
		if m := cssURL.FindStringSubmatch(part); m != nil {
			urls = append(urls, m[1])
		}
	}
	for _, want := range []string{"woff2", "woff", "truetype", "opentype", ""} {
		for i, part := range splitTop(src, ',') {
			if i < len(urls) && (want == "" || strings.Contains(part, "format(\""+want) || strings.Contains(part, "format('"+want) || strings.Contains(part, "."+want)) {
				return urls[i]
			}
		}
	}
	if len(urls) > 0 {
		return urls[0]
	}
	return ""
}

func sourceExt(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("wOF2")):
		return ".woff2"
	case bytes.HasPrefix(b, []byte("wOFF")):
		return ".woff"
	case bytes.HasPrefix(b, []byte("OTTO")):
		return ".otf"
	}
	return ".ttf"
}

func (a *Assets) google(ctx context.Context, f *FontUse) ([]byte, error) {
	api := a.GoogleCSS
	if api == "" {
		api = googleCSS
	}
	ital := "0"
	if f.Italic {
		ital = "1"
	}
	q := url.Values{"family": {fmt.Sprintf("%s:ital,wght@%s,%d", f.Family, ital, f.Weight)}}
	css, _, err := a.download(ctx, api+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	m := cssURL.FindStringSubmatch(string(css))
	if m == nil {
		return nil, fmt.Errorf("no font in the Google Fonts answer")
	}
	ttf, _, err := a.download(ctx, m[1])
	if err != nil {
		return nil, err
	}
	if _, err := font.ParseSFNT(ttf, 0); err != nil {
		return nil, fmt.Errorf("Google Fonts file: %v", err)
	}
	return ttf, nil
}

var variationTables = []string{"fvar", "gvar", "avar", "HVAR", "VVAR", "MVAR", "cvar", "STAT"}

// mergePieces turns woff/woff2/TTF pieces into one TrueType font: the first piece with the
// glyphs of the others merged in (cmap, glyf, hmtx, kern). GSUB/GPOS stay the first piece's —
// ligatures and kerning of the other pieces are lost, so the result is marked incomplete.
// Variable fonts cannot be merged this way (their glyph variations would not follow).
func mergePieces(pieces [][]byte) ([]byte, string, error) {
	var fonts []*font.SFNT
	for _, p := range pieces {
		sfntBytes, err := font.ToSFNT(p)
		if err != nil {
			return nil, "", fmt.Errorf("convert to TTF: %v", err)
		}
		s, err := font.ParseSFNT(sfntBytes, 0)
		if err != nil {
			return nil, "", fmt.Errorf("read font: %v", err)
		}
		if _, ok := s.Tables["fvar"]; ok {
			return nil, "", fmt.Errorf("a variable font not on Google Fonts: install the family by hand")
		}
		fonts = append(fonts, s)
	}
	merged := fonts[0]
	covered := map[rune]bool{}
	cover := func(s *font.SFNT) {
		for g := uint16(1); g < s.NumGlyphs(); g++ {
			for _, r := range s.Cmap.ToUnicode(g) {
				covered[r] = true
			}
		}
	}
	cover(merged)
	for _, s := range fonts[1:] {
		// Pieces often share characters (space, punctuation): the characters covered already
		// are unmapped in the piece first, or the merged cmap would map one character twice.
		sub, err := withoutChars(s, covered)
		if err != nil {
			return nil, "", fmt.Errorf("merge pieces: %v", err)
		}
		if sub == nil {
			continue
		}
		if err := merged.Merge(sub, font.MergeOptions{}); err != nil {
			return nil, "", fmt.Errorf("merge pieces: %v", err)
		}
		cover(sub)
	}
	note := "converted from the page's file"
	if len(fonts) > 1 {
		note = fmt.Sprintf("incomplete: %d unicode-range pieces merged, GSUB/GPOS only from the first", len(fonts))
	}
	return merged.Write(), note, nil
}

// withoutChars returns the font with the given characters taken out of its cmap (the glyphs
// stay, unmapped), or nil when nothing would be left. The cmap is written as one format 12
// subtable, which the font library reads back.
func withoutChars(s *font.SFNT, drop map[rune]bool) (*font.SFNT, error) {
	type entry struct {
		r rune
		g uint16
	}
	var entries []entry
	seen := map[rune]bool{} // a character can come from several subtables
	for g := uint16(1); g < s.NumGlyphs(); g++ {
		for _, r := range s.Cmap.ToUnicode(g) {
			if !drop[r] && !seen[r] {
				seen[r] = true
				entries = append(entries, entry{r, g})
			}
		}
	}
	if len(entries) == 0 {
		return nil, nil
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].r < entries[j].r })
	type group struct {
		start, end rune
		glyph      uint16
	}
	var groups []group
	for _, e := range entries {
		if n := len(groups); n > 0 && groups[n-1].end+1 == e.r && rune(groups[n-1].glyph)+(e.r-groups[n-1].start) == rune(e.g) {
			groups[n-1].end = e.r
			continue
		}
		groups = append(groups, group{e.r, e.r, e.g})
	}
	var b bytes.Buffer
	be := func(v interface{}) { binary.Write(&b, binary.BigEndian, v) }
	be(uint16(0))  // version
	be(uint16(1))  // one encoding record
	be(uint16(3))  // Windows
	be(uint16(10)) // Unicode full repertoire
	be(uint32(12)) // subtable offset
	be(uint16(12)) // format 12
	be(uint16(0))
	be(uint32(16 + 12*len(groups)))
	be(uint32(0)) // language
	be(uint32(len(groups)))
	for _, g := range groups {
		be(uint32(g.start))
		be(uint32(g.end))
		be(uint32(g.glyph))
	}
	s.Tables["cmap"] = b.Bytes()
	return font.ParseSFNT(s.Write(), 0)
}

// fontNames reads the family and style a font file declares (typographic names first), which is
// what Figma lists it under once installed.
func fontNames(ttf []byte) (string, string) {
	s, err := font.ParseSFNT(ttf, 0)
	if err != nil || s.Name == nil {
		return "", ""
	}
	get := func(ids ...font.NameID) string {
		for _, id := range ids {
			for _, r := range s.Name.Get(id) {
				if v := strings.TrimSpace(r.String()); v != "" {
					return v
				}
			}
		}
		return ""
	}
	return get(font.NamePreferredFamily, font.NameFontFamily), get(font.NamePreferredSubfamily, font.NameFontSubfamily)
}

// renameStyle makes the tree use the family and style the written font file declares, when they
// differ from the guess (Figma would not find the guessed one).
func renameStyle(res *Result, f *FontUse, ttf []byte) {
	fam, style := fontNames(ttf)
	if fam == "" || style == "" || (fam == f.Family && style == f.Style) {
		return
	}
	oldFam, oldStyle := f.Family, f.Style
	f.Family, f.Style = fam, style
	var walk func(n *Node)
	walk = func(n *Node) {
		if n.Type == "text" {
			if n.Props["fontFamily"] == oldFam && n.Props["fontStyle"] == oldStyle {
				n.Props["fontFamily"], n.Props["fontStyle"] = fam, style
			}
			if ranges, ok := n.Props["ranges"].([]interface{}); ok {
				for _, r := range ranges {
					m := r.(map[string]interface{})
					if m["fontStyle"] == oldStyle && (m["fontFamily"] == oldFam || m["fontFamily"] == nil && n.Props["fontFamily"] == fam) {
						m["fontFamily"], m["fontStyle"] = fam, style
					}
				}
			}
		}
		for _, k := range n.Children {
			walk(k)
		}
	}
	walk(res.Root)
}
