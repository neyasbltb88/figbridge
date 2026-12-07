package pptxconv

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
)

// Rel represents one OOXML relationship entry from a .rels file.
type Rel struct {
	ID         string
	Type       string
	Target     string
	TargetMode string
}

// Package provides read access to the parts and relationships inside a .pptx ZIP archive.
type Package struct {
	zr     *zip.Reader
	closer io.Closer
	files  map[string]*zip.File
}

// OpenFile opens a .pptx file on disk as a Package.
func OpenFile(filePath string) (*Package, error) {
	rc, err := zip.OpenReader(filePath)
	if err != nil {
		return nil, fmt.Errorf("open pptx %s: %w", filePath, err)
	}
	return newPackage(&rc.Reader, rc), nil
}

// OpenBytes opens an in-memory .pptx archive as a Package.
func OpenBytes(data []byte) (*Package, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("open pptx bytes: %w", err)
	}
	return newPackage(zr, nil), nil
}

func newPackage(zr *zip.Reader, closer io.Closer) *Package {
	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		files[normalizePartPath(f.Name)] = f
	}
	return &Package{zr: zr, closer: closer, files: files}
}

// Close closes the underlying file handle if opened via OpenFile.
func (p *Package) Close() error {
	if p.closer != nil {
		return p.closer.Close()
	}
	return nil
}

func normalizePartPath(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = strings.TrimPrefix(name, "/")
	return path.Clean(name)
}

// Exists reports whether the normalized part path exists in the archive.
func (p *Package) Exists(name string) bool {
	_, ok := p.files[normalizePartPath(name)]
	return ok
}

// ReadFile reads the raw bytes of a part inside the archive.
func (p *Package) ReadFile(name string) ([]byte, error) {
	norm := normalizePartPath(name)
	f, ok := p.files[norm]
	if !ok {
		return nil, fmt.Errorf("%w: %s", os.ErrNotExist, norm)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

// ReadRels reads and resolves relationships for partPath (e.g. "ppt/slides/slide1.xml").
// If no .rels file exists for partPath, an empty map and nil error are returned.
func (p *Package) ReadRels(partPath string) (map[string]Rel, error) {
	norm := normalizePartPath(partPath)
	dir := path.Dir(norm)
	base := path.Base(norm)
	var relsPath string
	if dir == "." || dir == "" {
		relsPath = "_rels/" + base + ".rels"
	} else {
		relsPath = dir + "/_rels/" + base + ".rels"
	}

	data, err := p.ReadFile(relsPath)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]Rel{}, nil
		}
		return nil, err
	}

	var doc struct {
		Rels []struct {
			ID         string `xml:"Id,attr"`
			Type       string `xml:"Type,attr"`
			Target     string `xml:"Target,attr"`
			TargetMode string `xml:"TargetMode,attr"`
		} `xml:"Relationship"`
	}
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse rels %s: %w", relsPath, err)
	}

	out := make(map[string]Rel, len(doc.Rels))
	for _, r := range doc.Rels {
		target := strings.ReplaceAll(r.Target, "\\", "/")
		if !strings.EqualFold(r.TargetMode, "External") && target != "" {
			if strings.HasPrefix(target, "/") {
				target = normalizePartPath(target)
			} else if dir == "." || dir == "" {
				target = normalizePartPath(target)
			} else {
				target = normalizePartPath(path.Join(dir, target))
			}
		}
		out[r.ID] = Rel{
			ID:         r.ID,
			Type:       r.Type,
			Target:     target,
			TargetMode: r.TargetMode,
		}
	}
	return out, nil
}

// SlideSize stores presentation slide dimensions in EMU.
type SlideSize struct {
	CX   int64
	CY   int64
	Type string
}

// EmbeddedFontRef describes one embedded font entry from presentation.xml.
type EmbeddedFontRef struct {
	Typeface   string
	Regular    string // resolved part path in archive
	Bold       string
	Italic     string
	BoldItalic string
}

// Presentation holds top-level metadata from ppt/presentation.xml.
type Presentation struct {
	SlideSize     SlideSize
	SlidePaths    []string
	MasterPaths   []string
	ThemePaths    []string
	EmbeddedFonts []EmbeddedFontRef
}

// ParsePresentation parses ppt/presentation.xml and its relationships.
func (p *Package) ParsePresentation() (*Presentation, error) {
	data, err := p.ReadFile("ppt/presentation.xml")
	if err != nil {
		return nil, fmt.Errorf("read presentation.xml: %w", err)
	}
	rels, err := p.ReadRels("ppt/presentation.xml")
	if err != nil {
		return nil, err
	}

	var raw struct {
		SldSz struct {
			CX   int64  `xml:"cx,attr"`
			CY   int64  `xml:"cy,attr"`
			Type string `xml:"type,attr"`
		} `xml:"sldSz"`
	}
	if err := xml.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse presentation.xml: %w", err)
	}

	pres := &Presentation{
		SlideSize: SlideSize{
			CX:   raw.SldSz.CX,
			CY:   raw.SldSz.CY,
			Type: raw.SldSz.Type,
		},
	}
	if pres.SlideSize.CX <= 0 {
		pres.SlideSize.CX = 9144000
	}
	if pres.SlideSize.CY <= 0 {
		pres.SlideSize.CY = 6858000
	}

	slideRIDs, masterRIDs, fontRefs, err := parsePresentationRIDs(data)
	if err != nil {
		return nil, err
	}
	for _, rid := range slideRIDs {
		if rel, ok := rels[rid]; ok && rel.Target != "" {
			pres.SlidePaths = append(pres.SlidePaths, rel.Target)
		}
	}
	for _, rid := range masterRIDs {
		if rel, ok := rels[rid]; ok && rel.Target != "" {
			pres.MasterPaths = append(pres.MasterPaths, rel.Target)
		}
	}
	for _, rel := range rels {
		if strings.HasSuffix(rel.Type, "/theme") && rel.Target != "" {
			pres.ThemePaths = append(pres.ThemePaths, rel.Target)
		}
	}
	for _, fr := range fontRefs {
		ef := EmbeddedFontRef{Typeface: fr.Typeface}
		if fr.Regular != "" {
			if rel, ok := rels[fr.Regular]; ok {
				ef.Regular = rel.Target
			}
		}
		if fr.Bold != "" {
			if rel, ok := rels[fr.Bold]; ok {
				ef.Bold = rel.Target
			}
		}
		if fr.Italic != "" {
			if rel, ok := rels[fr.Italic]; ok {
				ef.Italic = rel.Target
			}
		}
		if fr.BoldItalic != "" {
			if rel, ok := rels[fr.BoldItalic]; ok {
				ef.BoldItalic = rel.Target
			}
		}
		if ef.Typeface != "" {
			pres.EmbeddedFonts = append(pres.EmbeddedFonts, ef)
		}
	}
	return pres, nil
}

type rawEmbeddedFontRef struct {
	Typeface   string
	Regular    string
	Bold       string
	Italic     string
	BoldItalic string
}

const relNS = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"

func attrVal(attrs []xml.Attr, local string) string {
	for _, a := range attrs {
		if a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

func relAttrVal(attrs []xml.Attr) string {
	for _, a := range attrs {
		if a.Name.Local == "id" && (a.Name.Space == relNS || a.Name.Space == "r") {
			return a.Value
		}
	}
	for _, a := range attrs {
		if a.Name.Local == "id" && strings.HasPrefix(a.Value, "rId") {
			return a.Value
		}
	}
	return ""
}

func parsePresentationRIDs(data []byte) (slideRIDs, masterRIDs []string, fonts []rawEmbeddedFontRef, err error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var curFont *rawEmbeddedFontRef
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "sldId":
				if rid := relAttrVal(t.Attr); rid != "" {
					slideRIDs = append(slideRIDs, rid)
				}
			case "sldMasterId":
				if rid := relAttrVal(t.Attr); rid != "" {
					masterRIDs = append(masterRIDs, rid)
				}
			case "embeddedFont":
				curFont = &rawEmbeddedFontRef{}
			case "font":
				if curFont != nil {
					curFont.Typeface = attrVal(t.Attr, "typeface")
				}
			case "regular":
				if curFont != nil {
					curFont.Regular = relAttrVal(t.Attr)
				}
			case "bold":
				if curFont != nil {
					curFont.Bold = relAttrVal(t.Attr)
				}
			case "italic":
				if curFont != nil {
					curFont.Italic = relAttrVal(t.Attr)
				}
			case "boldItalic":
				if curFont != nil {
					curFont.BoldItalic = relAttrVal(t.Attr)
				}
			}
		case xml.EndElement:
			if t.Name.Local == "embeddedFont" && curFont != nil {
				fonts = append(fonts, *curFont)
				curFont = nil
			}
		}
	}
	return slideRIDs, masterRIDs, fonts, nil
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
