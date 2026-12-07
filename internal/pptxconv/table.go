package pptxconv

import (
	"fmt"
	"math"

	"github.com/neyasbltb88/figbridge/internal/htmlconv"
)

func (c *converter) convertTable(el *Element, x, y, w, h float64, clrMap map[string]string) *htmlconv.Node {
	key := c.allocKey(el.Name)
	if el.Name == "" {
		key = c.allocKey("table")
	}
	name := el.Name
	if name == "" {
		name = "Table"
	}

	props := map[string]interface{}{
		"x":            x,
		"y":            y,
		"width":        math.Max(1, w),
		"height":       math.Max(1, h),
		"clipsContent": true,
	}
	if el.Hidden {
		props["visible"] = false
	}

	tbl := el.Table
	if tbl == nil || len(tbl.Rows) == 0 {
		n := &htmlconv.Node{Type: "frame", Key: key, Name: name, Props: props}
		n.SetBox(x, y, w, h)
		return n
	}

	// Compute column widths and row heights in px.
	colW := make([]float64, len(tbl.ColWidths))
	for i, cw := range tbl.ColWidths {
		colW[i] = float64(cw) / c.emuPerPx
	}
	if len(colW) == 0 && len(tbl.Rows[0].Cells) > 0 {
		each := w / float64(len(tbl.Rows[0].Cells))
		for range tbl.Rows[0].Cells {
			colW = append(colW, each)
		}
	}
	colX := make([]float64, len(colW)+1)
	for i, cw := range colW {
		colX[i+1] = colX[i] + cw
	}

	rowH := make([]float64, len(tbl.Rows))
	for i, r := range tbl.Rows {
		rh := float64(r.HeightEMU) / c.emuPerPx
		if rh <= 0 {
			rh = h / float64(len(tbl.Rows))
		}
		rowH[i] = rh
	}
	rowY := make([]float64, len(rowH)+1)
	for i, rh := range rowH {
		rowY[i+1] = rowY[i] + rh
	}

	var children []*htmlconv.Node
	for ri, row := range tbl.Rows {
		for ci, cell := range row.Cells {
			if cell.HMerge || cell.VMerge || ci >= len(colW) {
				continue
			}
			endCol := ci + cell.GridSpan
			if endCol > len(colW) {
				endCol = len(colW)
			}
			endRow := ri + cell.RowSpan
			if endRow > len(rowH) {
				endRow = len(rowH)
			}
			cx := round2(colX[ci])
			cy := round2(rowY[ri])
			cw := math.Max(1, round2(colX[endCol]-colX[ci]))
			ch := math.Max(1, round2(rowY[endRow]-rowY[ri]))

			cellKey := c.allocKey(fmt.Sprintf("%s-r%dc%d", key, ri+1, ci+1))
			cProps := map[string]interface{}{
				"x":            cx,
				"y":            cy,
				"width":        cw,
				"height":       ch,
				"clipsContent": true,
			}
			c.applyFillProps(cell.Fill, clrMap, cellKey, cProps)

			// Apply uniform border if any border is set.
			for _, ln := range []*Stroke{cell.LnT, cell.LnB, cell.LnL, cell.LnR} {
				if ln != nil && !ln.IsNone && ln.Fill.Kind == "solid" {
					c.applyStrokeProps(ln, clrMap, cellKey, cProps)
					break
				}
			}

			cellNode := &htmlconv.Node{
				Type:  "frame",
				Key:   cellKey,
				Name:  fmt.Sprintf("Cell %d:%d", ri+1, ci+1),
				Props: cProps,
			}
			cellNode.SetBox(cx, cy, cw, ch)

			if cell.Text != nil {
				tb := *cell.Text
				if cell.Anchor != "" {
					tb.Anchor = cell.Anchor
				}
				if cell.MarL > 0 {
					tb.LIns, tb.HasLIns = cell.MarL, true
				}
				if cell.MarR > 0 {
					tb.RIns, tb.HasRIns = cell.MarR, true
				}
				if cell.MarT > 0 {
					tb.TIns, tb.HasTIns = cell.MarT, true
				}
				if cell.MarB > 0 {
					tb.BIns, tb.HasBIns = cell.MarB, true
				}
				if txtNode := c.buildTextNode(&tb, cellKey+"-txt", "Text", 0, 0, cw, ch, clrMap, nil); txtNode != nil {
					cellNode.Children = append(cellNode.Children, txtNode)
				}
			}
			children = append(children, cellNode)
		}
	}

	frame := &htmlconv.Node{
		Type:     "frame",
		Key:      key,
		Name:     name,
		Props:    props,
		Children: children,
	}
	frame.SetBox(x, y, w, h)
	return frame
}
