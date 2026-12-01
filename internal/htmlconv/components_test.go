package htmlconv

import (
	"fmt"
	"strings"
	"testing"
)

// catalog: three cards, the first on sale (a badge), titles and prices differ.
func catalogResult(t *testing.T, exclude []string) *Result {
	t.Helper()
	row := el("list", 0, 0, 640, 50, map[string]string{"display": "flex", "columnGap": "20px"},
		card(0, "One", "10 ₽", true), card(1, "Two", "20 ₽", false), card(2, "Three", "30 ₽", false))
	res := Convert(page(el("", 0, 0, 640, 50, nil, row)), Options{Name: "Catalog"})
	res.BuildComponents(exclude)
	return res
}

func TestComponentsFromCards(t *testing.T) {
	res := catalogResult(t, nil)
	if len(res.Components) != 1 {
		t.Fatalf("components = %+v (skipped: %+v)", res.Components, res.Skipped)
	}
	cp := res.Components[0]
	if cp.Copies != 3 || cp.Name != "Card" {
		t.Errorf("component = %+v", cp)
	}
	if strings.Join(cp.Texts, ",") != "Title,Price" || strings.Join(cp.Visible, ",") != "Badge" {
		t.Errorf("properties = %+v", cp)
	}

	// The tree is wrapped with unwrap: true: the page and the Components frame side by side.
	root := res.Root
	if root.Type != "autoLayout" || root.Props["unwrap"] != true || len(root.Children) != 2 || root.Children[1].Name != "Components" {
		t.Fatalf("root = %s %q unwrap=%v, %d children", root.Type, root.Name, root.Props["unwrap"], len(root.Children))
	}
	comps := root.Children[1]
	if len(comps.Children) != 1 || comps.Children[0].Name != "Компоненты" {
		t.Fatalf("components sections = %+v", comps.Children)
	}
	sec := comps.Children[0]
	if len(sec.Children) != 2 || sec.Children[0].Type != "text" || sec.Children[0].Props["text"] != "Компоненты" {
		t.Fatalf("section header = %+v", sec.Children)
	}
	listFrame := sec.Children[1]
	if len(listFrame.Children) != 1 || listFrame.Children[0].Type != "component" || listFrame.Children[0].Key != cp.Key {
		t.Fatalf("components list = %+v", listFrame.Children)
	}
	master := listFrame.Children[0]
	if got := find(master, "title").Props["textProperty"]; got != "Title" {
		t.Errorf("title textProperty = %v", got)
	}
	if got := find(master, "badge").Props["visibleProperty"]; got != "Badge" {
		t.Errorf("badge visibleProperty = %v", got)
	}

	// The copies are instances in place, with the differing texts and the missing badge as props.
	list := find(root.Children[0], "list")
	if list == nil || len(list.Children) != 3 {
		t.Fatalf("list = %+v", list)
	}
	first, second := list.Children[0], list.Children[1]
	if first.Type != "instance" || first.Key != "card" || first.Props["componentKey"] != cp.Key {
		t.Errorf("first copy = %s %v", first.Type, first.Props)
	}
	if _, ok := first.Props["props"]; ok {
		t.Errorf("the master source needs no props: %v", first.Props["props"])
	}
	props, _ := second.Props["props"].(map[string]interface{})
	if props["Title"] != "Two" || props["Price"] != "20 ₽" || props["Badge"] != false {
		t.Errorf("second copy props = %v", props)
	}
}

func TestDifferentIconsBecomeSwap(t *testing.T) {
	icon := func(x float64, d string) *Box {
		return &Box{T: "svg", Label: "Icon", X: x, Y: 0, W: 20, H: 20, S: map[string]string{},
			SVG: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20"><path d="` + d + `"/></svg>`}
	}
	item := func(i int, d string) *Box {
		x := float64(i) * 120
		return el("item", x, 0, 100, 40, map[string]string{"display": "flex", "columnGap": "8px", "backgroundColor": "rgb(240, 240, 240)"},
			icon(x, d), txt("Go", x+28, 10, 30, 20, 1))
	}
	res := Convert(page(el("", 0, 0, 400, 40, nil, el("menu", 0, 0, 400, 40, map[string]string{"display": "flex", "columnGap": "20px"},
		item(0, "M0 0h20v20H0z"), item(1, "M0 0L20 20M20 0L0 20")))), Options{})
	res.BuildComponents(nil)
	if len(res.Components) != 1 || strings.Join(res.Components[0].Swap, ",") != "Icon" {
		t.Fatalf("components = %+v (skipped %+v)", res.Components, res.Skipped)
	}
	// The Components frame holds two labelled sections: "Компоненты" (masters) and "Иконки" (icon grid).
	comps := res.Root.Children[1]
	if len(comps.Children) != 2 || comps.Children[0].Name != "Компоненты" || comps.Children[1].Name != "Иконки" {
		t.Fatalf("sections = %+v", comps.Children)
	}
	compGrid := comps.Children[0].Children[1]
	iconGrid := comps.Children[1].Children[1]
	if iconGrid.Props["layoutWrap"] != "WRAP" {
		t.Errorf("icon grid layoutWrap = %v, want WRAP", iconGrid.Props["layoutWrap"])
	}
	var icons, masters int
	for _, m := range compGrid.Children {
		if m.Type != "component" {
			t.Fatalf("not a component in Компоненты: %s", m.Type)
		}
		masters++
		swap := false
		forEachNode(m, func(n *Node) {
			if n.Type == "instance" && n.Props["swapProperty"] == "Icon" {
				swap = true
			}
		})
		if !swap {
			t.Errorf("the master has no swap instance: %s", m.Key)
		}
	}
	for _, m := range iconGrid.Children {
		if m.Type != "component" {
			t.Fatalf("not a component in Иконки: %s", m.Type)
		}
		icons++
	}
	if masters != 1 || icons != 2 {
		t.Errorf("masters %d, icon components %d", masters, icons)
	}
	// Each copy picks its icon by the icon component's key.
	list := find(res.Root.Children[0], "menu")
	second := list.Children[1]
	props, _ := second.Props["props"].(map[string]interface{})
	if props["Icon"] == nil || props["Icon"] == find(comps, "icon-svg") {
		t.Errorf("the second copy swaps the icon: %v", second.Props)
	}
}

func TestDifferentPhotosStayCopies(t *testing.T) {
	photo := func(i int) *Box {
		return &Box{T: "img", Label: "Photo", X: float64(i) * 120, Y: 0, W: 100, H: 60, S: map[string]string{},
			Src: fmt.Sprintf("data:image/png;base64,photo%d", i)}
	}
	item := func(i int) *Box {
		x := float64(i) * 120
		return el("item", x, 0, 100, 100, map[string]string{"display": "flex", "flexDirection": "column", "backgroundColor": "rgb(240, 240, 240)"},
			photo(i), txt("Go", x, 70, 30, 20, 1))
	}
	res := Convert(page(el("", 0, 0, 400, 100, nil, el("list", 0, 0, 400, 100, map[string]string{"display": "flex", "columnGap": "20px"},
		item(0), item(1)))), Options{})
	res.BuildComponents(nil)
	if len(res.Components) != 0 {
		t.Fatalf("different photos must not become one component: %+v", res.Components)
	}
	if len(res.Skipped) == 0 || !strings.Contains(res.Skipped[0].Reason, "filePath") {
		t.Errorf("skipped = %+v", res.Skipped)
	}
	if res.Root.Key == "layout" {
		t.Error("no components — no wrapper root")
	}
}

func TestExcludeComponents(t *testing.T) {
	res := catalogResult(t, []string{"card"})
	if len(res.Components) != 0 {
		t.Fatalf("excluded group was built: %+v", res.Components)
	}
	if len(res.Skipped) != 1 || !strings.Contains(res.Skipped[0].Reason, "excluded") {
		t.Errorf("skipped = %+v", res.Skipped)
	}
	if find(res.Root, "card-2") == nil || find(res.Root, "card-2").Type != "autoLayout" {
		t.Error("the copies stay plain nodes")
	}
}

func TestNestedComponents(t *testing.T) {
	// Every card holds the same button. The card converts first: its master keeps the button
	// as plain layers (a component of its own would put differing props between the copies),
	// and the button, left with a single copy, is no repeat any more.
	cardWithButton := func(i int, title string) *Box {
		x := float64(i) * 220
		return el("card", x, 0, 200, 90, map[string]string{"display": "flex", "flexDirection": "column", "rowGap": "10px",
			"backgroundColor": "rgb(250, 250, 250)"},
			el("title", x, 0, 200, 20, nil, txt(title, x, 2, 80, 16, 1)),
			el("buy", x, 30, 200, 40, map[string]string{"backgroundColor": "rgb(0, 0, 0)", "display": "flex", "justifyContent": "center", "alignItems": "center"},
				txt("Buy", x+85, 40, 30, 20, 1)),
		)
	}
	row := el("list", 0, 0, 640, 90, map[string]string{"display": "flex", "columnGap": "20px"},
		cardWithButton(0, "One"), cardWithButton(1, "Two"), cardWithButton(2, "Three"))
	res := Convert(page(el("", 0, 0, 640, 90, nil, row)), Options{})
	res.BuildComponents(nil)
	if len(res.Components) != 1 || res.Components[0].Name != "Card" {
		t.Fatalf("want the card component only: %+v (skipped %+v)", res.Components, res.Skipped)
	}
	cardMaster := res.Root.Children[1].Children[0].Children[1].Children[0]
	buy := find(cardMaster, "buy")
	if buy == nil || buy.Type != "autoLayout" {
		t.Errorf("the button inside the card master stays plain layers: %+v", buy)
	}
	// A button repeated outside the cards still becomes a component of its own.
	standalone := el("toolbar", 0, 100, 640, 40, map[string]string{"display": "flex", "columnGap": "20px"},
		el("buy", 0, 100, 200, 40, map[string]string{"backgroundColor": "rgb(0, 0, 0)", "display": "flex", "justifyContent": "center", "alignItems": "center"},
			txt("Buy", 85, 110, 30, 20, 1)),
		el("buy", 220, 100, 200, 40, map[string]string{"backgroundColor": "rgb(0, 0, 0)", "display": "flex", "justifyContent": "center", "alignItems": "center"},
			txt("Sell", 305, 110, 30, 20, 1)),
	)
	page2 := page(el("", 0, 0, 640, 200, nil, row, standalone))
	res2 := Convert(page2, Options{})
	res2.BuildComponents(nil)
	names := []string{}
	for _, cp := range res2.Components {
		names = append(names, cp.Name)
	}
	if len(res2.Components) != 2 {
		t.Fatalf("want card and button components, got %v (skipped %+v)", names, res2.Skipped)
	}
}
