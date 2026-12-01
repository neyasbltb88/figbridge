package htmlconv

import (
	"fmt"
	"math"
	"reflect"
	"sort"
	"strings"
)

// Components from repeats: a group of copies becomes one master (a component in a "Components"
// frame beside the layout) and an instance per copy. Texts that differ between copies become
// text properties, children only some copies have (a sale badge) become visible properties.
// Copies that differ in anything else — an icon, a picture, a style — stay plain nodes and the
// summary says why.

// ComponentInfo is one built component, for the summary.
type ComponentInfo struct {
	// Key of the master node in the tree (in the Components frame).
	Key  string `json:"key"`
	Name string `json:"name"`
	// Copies is the number of instances placed in the layout.
	Copies int `json:"copies"`
	// Text property names (the texts that differ between copies).
	Texts []string `json:"texts,omitempty"`
	// Boolean property names (children only some copies have).
	Visible []string `json:"visible,omitempty"`
	// Swap property names (icons that differ between copies).
	Swap []string `json:"swap,omitempty"`
}

// SkippedGroup is a repeat that stayed plain copies, with the reason.
type SkippedGroup struct {
	Name   string   `json:"name"`
	Keys   []string `json:"keys"`
	Reason string   `json:"reason"`
}

// placeProps say where a node sits, not what it looks like: copies may differ in them.
var placeProps = map[string]bool{"x": true, "y": true, "layoutPositioning": true}

// sizeProps of containers and texts follow from their content: copies may differ in them.
var sizeProps = map[string]bool{"width": true, "height": true, "layoutSizingHorizontal": true, "layoutSizingVertical": true}

func looseSize(n *Node) bool {
	switch n.Type {
	case "text", "autoLayout", "frame", "instance":
		return true
	}
	return n.spacer
}

// BuildComponents turns the repeat groups of a converted page into components and instances,
// wraps the tree with a root that holds the layout and the Components frame side by side, and
// fills res.Components and res.Skipped. Groups with any of these copy keys stay copies.
func (res *Result) BuildComponents(exclude []string) {
	c := &converter{res: res, keys: map[string]int{}}
	var collect func(n *Node)
	collect = func(n *Node) {
		if n.Key != "" {
			c.keys[n.Key] = 1
		}
		for _, k := range n.Children {
			collect(k)
		}
	}
	collect(res.Root)
	c.buildComponents(exclude)
}

func (c *converter) buildComponents(exclude []string) {
	excluded := map[string]bool{}
	for _, e := range exclude {
		excluded[e] = true
	}
	skipped := map[string]SkippedGroup{}
	excludedSeen := map[string]bool{}
	var masters []*Node
	for {
		repeats := FindRepeats(c.res.Root)
		if len(repeats) == 0 {
			break
		}
		byKey, parents, depth := indexTree(c.res.Root)
		// Outermost groups first: a card converts with its texts and badges as properties,
		// instead of the rows inside it becoming components whose differing props would keep
		// the card itself from ever matching.
		sort.SliceStable(repeats, func(i, j int) bool { return depth[repeats[i].Keys[0]] < depth[repeats[j].Keys[0]] })
		progress := false
		for _, r := range repeats {
			isExcluded := false
			for _, k := range r.Keys {
				if excluded[k] {
					isExcluded = true
				}
			}
			if isExcluded {
				if !excludedSeen[r.Keys[0]] {
					excludedSeen[r.Keys[0]] = true
					skipped[r.Keys[0]] = SkippedGroup{Name: r.Name, Keys: r.Keys, Reason: "excluded (excludeComponents)"}
				}
				continue
			}
			master, info, rejected, ok := c.tryGroup(r, byKey, parents)
			if !ok {
				skipped[r.Keys[0]] = SkippedGroup{Name: r.Name, Keys: r.Keys, Reason: rejected}
				continue
			}
			delete(skipped, r.Keys[0])
			masters = append(masters, master)
			c.res.Components = append(c.res.Components, *info)
			progress = true
			break // the group list is stale after a conversion: find repeats again
		}
		if !progress {
			break
		}
	}
	for _, k := range sortedKeys(skipped) {
		c.res.Skipped = append(c.res.Skipped, skipped[k])
	}
	if len(masters) == 0 && len(c.iconCompList) == 0 {
		return
	}
	fontFam, fontStyle := dominantFont(c.res.Root)
	var sections []*Node
	compsW, compsH := 80.0, 80.0
	if len(masters) > 0 {
		listW, listH := 0.0, 0.0
		for i, m := range masters {
			listW = math.Max(listW, m.w)
			listH += m.h
			if i > 0 {
				listH += 40
			}
		}
		list := &Node{Type: "autoLayout", Name: "Компоненты", Key: c.key("components-list"), hugW: true, hugH: true,
			Props: map[string]interface{}{"layoutMode": "VERTICAL", "itemSpacing": 40.0, "fillColor": "none"},
			Children: masters, w: listW, h: listH}
		sec := c.componentSection("Компоненты", fontFam, fontStyle, list)
		sections = append(sections, sec)
		compsW = math.Max(compsW, sec.w+80)
		compsH += sec.h
	}
	if len(c.iconCompList) > 0 {
		const gridW = 600.0
		grid := &Node{Type: "autoLayout", Name: "Иконки", Key: c.key("icons-grid"), hugH: true,
			Props: map[string]interface{}{
				"layoutMode": "HORIZONTAL", "layoutWrap": "WRAP",
				"itemSpacing": 24.0, "counterAxisSpacing": 24.0,
				"width": gridW, "fillColor": "none",
			},
			Children: c.iconCompList, w: gridW, h: gridHeight(c.iconCompList, gridW, 24, 24)}
		sec := c.componentSection("Иконки", fontFam, fontStyle, grid)
		if len(sections) > 0 {
			compsH += 40
		}
		sections = append(sections, sec)
		compsW = math.Max(compsW, sec.w+80)
		compsH += sec.h
	}
	comps := &Node{Type: "autoLayout", Name: "Components", Key: c.key("components"), hugW: true, hugH: true,
		Props: map[string]interface{}{"layoutMode": "VERTICAL", "itemSpacing": 40.0, "padding": 40.0, "fillColor": "none"},
		Children: sections, w: compsW, h: compsH}
	old := c.res.Root
	wrap := &Node{Type: "autoLayout", Name: old.Name, Key: c.key("layout"), hugW: true, hugH: true,
		Props: map[string]interface{}{"layoutMode": "HORIZONTAL", "itemSpacing": 160.0, "fillColor": "none", "unwrap": true},
		w: old.w + 160 + comps.w, h: math.Max(old.h, comps.h)}
	wrap.Children = []*Node{old, comps}
	c.res.Root = wrap
	c.res.Screen = old.Key
	c.res.ComponentsKey = comps.Key
}

func (c *converter) componentSection(title, fontFam, fontStyle string, body *Node) *Node {
	lbl := &Node{Type: "text", Name: title, Key: c.key("section-label"), hugW: true, hugH: true,
		Props: map[string]interface{}{
			"text": title, "fontFamily": fontFam, "fontStyle": fontStyle,
			"fontSize": 20.0, "fillColor": "#666666", "textAutoResize": "WIDTH_AND_HEIGHT",
		}, w: float64(len([]rune(title))) * 12, h: 24}
	return &Node{Type: "autoLayout", Name: title, Key: c.key("section"), hugW: true, hugH: true,
		Props: map[string]interface{}{"layoutMode": "VERTICAL", "itemSpacing": 16.0, "fillColor": "none"},
		Children: []*Node{lbl, body}, w: math.Max(lbl.w, body.w), h: lbl.h + 16 + body.h}
}

func gridHeight(items []*Node, maxW, gapX, gapY float64) float64 {
	x, y, rowH := 0.0, 0.0, 0.0
	for _, it := range items {
		if x > 0 && x+it.w > maxW {
			y += rowH + gapY
			x, rowH = 0, 0
		}
		x += it.w + gapX
		rowH = math.Max(rowH, it.h)
	}
	return y + rowH
}

func dominantFont(root *Node) (string, string) {
	famCount := map[string]int{}
	styleCount := map[string]map[string]int{}
	var walk func(n *Node)
	walk = func(n *Node) {
		if n.Type == "text" {
			if fam, _ := n.Props["fontFamily"].(string); fam != "" {
				famCount[fam]++
				st, _ := n.Props["fontStyle"].(string)
				if st == "" {
					st = "Regular"
				}
				if styleCount[fam] == nil {
					styleCount[fam] = map[string]int{}
				}
				styleCount[fam][st]++
			}
		}
		for _, ch := range n.Children {
			walk(ch)
		}
	}
	walk(root)
	bestFam, bestN := "Inter", 0
	for fam, cnt := range famCount {
		if cnt > bestN || (cnt == bestN && fam < bestFam) {
			bestFam, bestN = fam, cnt
		}
	}
	bestStyle, bestSN := "Regular", 0
	for st, cnt := range styleCount[bestFam] {
		if cnt > bestSN || (cnt == bestSN && st < bestStyle) {
			bestStyle, bestSN = st, cnt
		}
	}
	return bestFam, bestStyle
}

// indexTree maps keys to nodes, nodes to parents, keys to depths.
func indexTree(root *Node) (byKey map[string]*Node, parents map[*Node]*Node, depth map[string]int) {
	byKey, parents, depth = map[string]*Node{}, map[*Node]*Node{}, map[string]int{}
	var walk func(n, p *Node, d int)
	walk = func(n, p *Node, d int) {
		if n.Key != "" {
			byKey[n.Key] = n
			depth[n.Key] = d
		}
		if p != nil {
			parents[n] = p
		}
		for _, k := range n.Children {
			walk(k, n, d+1)
		}
	}
	walk(root, nil, 0)
	return byKey, parents, depth
}

func nodeCount(n *Node) int {
	c := 1
	for _, k := range n.Children {
		c += nodeCount(k)
	}
	return c
}

// copyDiff is how one copy differs from the master: the text of each differing text node, the
// icon file of each differing icon, and the master children the copy lacks (they become
// visible properties).
type copyDiff struct {
	texts   map[*Node]string
	icons   map[*Node]string
	missing []*Node
}

// tryGroup compares the copies of a repeat group with a master (the copy with the most nodes)
// and, when at least two match but for texts and optional children, replaces them with
// instances of a new component. On failure it returns the reason.
func (c *converter) tryGroup(r Repeat, byKey map[string]*Node, parents map[*Node]*Node) (*Node, *ComponentInfo, string, bool) {
	var copies []*Node
	for _, k := range r.Keys {
		if n := byKey[k]; n != nil && (n.Type == "autoLayout" || n.Type == "frame") {
			copies = append(copies, n)
		}
	}
	if len(copies) < 2 {
		return nil, nil, "fewer than two copies left", false
	}
	src := copies[0]
	for _, n := range copies[1:] {
		if nodeCount(n) > nodeCount(src) {
			src = n
		}
	}
	type accepted struct {
		n *Node
		d *copyDiff
	}
	var acc []accepted
	reasons := map[string]int{}
	var firstReason string
	for _, n := range copies {
		d := &copyDiff{texts: map[*Node]string{}, icons: map[*Node]string{}}
		if reason := compareCopy(src, n, "", d); reason != "" {
			reasons[reason]++
			if firstReason == "" {
				firstReason = reason
			}
			continue
		}
		acc = append(acc, accepted{n, d})
	}
	if len(acc) < 2 {
		if firstReason == "" {
			firstReason = "copies differ"
		}
		return nil, nil, firstReason, false
	}

	// The master: a copy of src with property marks, living in the Components frame.
	copiesOf := map[*Node]*Node{}
	master := deepCopy(src, copiesOf)
	master.Type = "component"
	master.Key = c.key(keyBaseOf(src.Key) + "-master")
	delete(master.Props, "x")
	delete(master.Props, "y")
	delete(master.Props, "layoutPositioning")
	if master.Props["layoutSizingHorizontal"] == "FILL" {
		master.Props["width"] = round2(src.w)
	}
	if master.Props["layoutSizingVertical"] == "FILL" {
		master.Props["height"] = round2(src.h)
	}
	delete(master.Props, "layoutSizingHorizontal")
	delete(master.Props, "layoutSizingVertical")
	master.abs = false

	used := map[string]int{}
	propName := func(base string) string {
		name := propBaseName(base)
		used[name]++
		if used[name] > 1 {
			name = fmt.Sprintf("%s %d", name, used[name])
		}
		return name
	}
	// srcParents names a text after the frame that holds it when its own key is generic
	// ("text-21" inside "badge" → "Badge").
	srcParents := map[*Node]*Node{}
	var markParents func(n *Node)
	markParents = func(n *Node) {
		for _, k := range n.Children {
			srcParents[k] = n
			markParents(k)
		}
	}
	markParents(src)

	// Text properties: every master text some copy reads differently.
	var textNodes []*Node
	var collectTexts func(n *Node)
	collectTexts = func(n *Node) {
		if n.Type == "text" {
			textNodes = append(textNodes, n)
		}
		for _, k := range n.Children {
			collectTexts(k)
		}
	}
	collectTexts(src)
	info := &ComponentInfo{Key: master.Key, Name: src.Name, Copies: len(acc)}
	textProp := map[*Node]string{} // src text node → property name
	for _, tn := range textNodes {
		differs := false
		for _, a := range acc {
			if _, ok := a.d.texts[tn]; ok {
				differs = true
			}
		}
		if !differs {
			continue
		}
		base := keyBaseOf(tn.Key)
		if genericName(propBaseName(base)) {
			if p := srcParents[tn]; p != nil {
				base = keyBaseOf(p.Key)
			}
		}
		name := propName(base)
		textProp[tn] = name
		info.Texts = append(info.Texts, name)
		m := copiesOf[tn]
		m.Props["textProperty"] = name
		m.Name = name
	}

	// Visible properties: master children (of the root) some copy lacks.
	visibleProp := map[*Node]string{}
	for _, a := range acc {
		for _, mc := range a.d.missing {
			if _, ok := visibleProp[mc]; ok {
				continue
			}
			name := propName(keyBaseOf(mc.Key))
			visibleProp[mc] = name
			info.Visible = append(info.Visible, name)
			copiesOf[mc].Props["visibleProperty"] = name
		}
	}

	// Swap properties: icon places where copies use different icons. Every distinct icon file
	// gets a small component of its own; the master's icon becomes an instance with
	// swapProperty, and each copy picks its icon by the component's key.
	iconProp := map[*Node]string{} // src icon node → property name
	var iconNodes []*Node
	var collectIcons func(n *Node)
	collectIcons = func(n *Node) {
		if n.Type == "svg" {
			iconNodes = append(iconNodes, n)
		}
		for _, k := range n.Children {
			collectIcons(k)
		}
	}
	collectIcons(src)
	for _, ic := range iconNodes {
		files := map[string]bool{}
		for _, a := range acc {
			if f, ok := a.d.icons[ic]; ok {
				files[f] = true
			}
		}
		if len(files) == 0 {
			continue
		}
		name := propName(keyBaseOf(ic.Key))
		iconProp[ic] = name
		info.Swap = append(info.Swap, name)
		// The master's own icon is the default of the swap.
		mf, _ := ic.Props["filePath"].(string)
		def := c.iconComponent(mf, ic)
		inst := &Node{Type: "instance", Key: copiesOf[ic].Key, Name: copiesOf[ic].Name,
			Props: map[string]interface{}{"componentKey": def.Key, "swapProperty": name},
			x: ic.x, y: ic.y, w: ic.w, h: ic.h}
		for _, p := range []string{"width", "height", "x", "y", "opacity"} {
			if v, ok := copiesOf[ic].Props[p]; ok {
				inst.Props[p] = v
			}
		}
		replaceChild(master, copiesOf[ic], inst)
	}

	// One instance per accepted copy, in the copy's place.
	for _, a := range acc {
		if parents[a.n] == nil {
			return nil, nil, "a copy is the tree root", false
		}
	}
	for _, a := range acc {
		inst := &Node{Type: "instance", Key: a.n.Key, Name: a.n.Name, Props: map[string]interface{}{"componentKey": master.Key},
			x: a.n.x, y: a.n.y, w: a.n.w, h: a.n.h, abs: a.n.abs}
		for _, p := range []string{"width", "height", "layoutSizingHorizontal", "layoutSizingVertical", "x", "y", "layoutPositioning", "opacity"} {
			if v, ok := a.n.Props[p]; ok {
				inst.Props[p] = v
			}
		}
		values := map[string]interface{}{}
		for tn, prop := range textProp {
			if v, ok := a.d.texts[tn]; ok {
				values[prop] = v
			}
		}
		for ic, prop := range iconProp {
			if f, ok := a.d.icons[ic]; ok {
				values[prop] = c.iconComponent(f, ic).Key
			}
		}
		for mc, prop := range visibleProp {
			missing := false
			for _, m := range a.d.missing {
				if m == mc {
					missing = true
				}
			}
			if missing {
				values[prop] = false
			}
		}
		if len(values) > 0 {
			inst.Props["props"] = values
		}
		parent := parents[a.n]
		for i, k := range parent.Children {
			if k == a.n {
				parent.Children[i] = inst
			}
		}
	}
	// Copies that did not match stay plain; the summary says why.
	var rejectedKeys []string
	for _, n := range copies {
		matched := false
		for _, a := range acc {
			if a.n == n {
				matched = true
			}
		}
		if !matched {
			rejectedKeys = append(rejectedKeys, n.Key)
		}
	}
	if len(rejectedKeys) > 0 {
		var why []string
		for reason, n := range reasons {
			why = append(why, fmt.Sprintf("%s (%d)", reason, n))
		}
		sort.Strings(why)
		c.res.Skipped = append(c.res.Skipped, SkippedGroup{Name: src.Name, Keys: rejectedKeys,
			Reason: "left as copies of " + master.Key + ": " + strings.Join(why, "; ")})
	}
	return master, info, "", true
}

// compareCopy walks the master and a copy together; a difference that a property cannot express
// returns its reason. A child of the master the copy lacks becomes a visible property (a badge
// only some cards have); a child the master lacks rejects the copy (the master is the superset).
func compareCopy(m, k *Node, path string, d *copyDiff) string {
	if m.Type != k.Type || m.spacer != k.spacer {
		return "different structure at " + orRoot(path)
	}
	textDiffers := false
	if m.Type == "text" {
		mt, _ := m.Props["text"].(string)
		kt, _ := k.Props["text"].(string)
		if mt != kt {
			d.texts[m] = kt
			textDiffers = true
		}
	}
	if m.Type == "svg" {
		// A different icon is a swap property, not a rejection.
		mf, _ := m.Props["filePath"].(string)
		kf, _ := k.Props["filePath"].(string)
		if mf != kf {
			d.icons[m] = kf
		}
	}
	skip := func(key string, n *Node) bool {
		if placeProps[key] {
			return true
		}
		if sizeProps[key] && looseSize(n) {
			return true
		}
		if key == "text" || key == "lines" || key == "ranges" && textDiffers {
			return true
		}
		if key == "filePath" && m.Type == "svg" {
			return true
		}
		return key == "textProperty" || key == "visibleProperty" || key == "swapProperty"
	}
	for key, mv := range m.Props {
		if skip(key, m) {
			continue
		}
		kv, ok := k.Props[key]
		if !ok || !reflect.DeepEqual(mv, kv) {
			return "different " + key + " at " + orRoot(path)
		}
	}
	for key := range k.Props {
		if skip(key, k) {
			continue
		}
		if _, ok := m.Props[key]; !ok {
			return "different " + key + " at " + orRoot(path)
		}
	}
	j := 0
	for _, mc := range m.Children {
		if j < len(k.Children) && sameKind(mc, k.Children[j]) {
			if r := compareCopy(mc, k.Children[j], path+"/"+keyBaseOf(mc.Key), d); r != "" {
				return r
			}
			j++
			continue
		}
		if !hasKind(k.Children[j:], mc) {
			d.missing = append(d.missing, mc)
			continue
		}
		return "different structure at " + orRoot(path+"/"+keyBaseOf(mc.Key))
	}
	if j < len(k.Children) {
		return "a copy has an extra " + k.Children[j].Type + " at " + orRoot(path)
	}
	return ""
}

func orRoot(path string) string {
	if path == "" {
		return "the component root"
	}
	return strings.TrimPrefix(path, "/")
}

func sameKind(a, b *Node) bool {
	return a.Type == b.Type && a.spacer == b.spacer && keyBaseOf(a.Key) == keyBaseOf(b.Key)
}

func hasKind(list []*Node, n *Node) bool {
	for _, k := range list {
		if sameKind(k, n) {
			return true
		}
	}
	return false
}

// propBaseName turns a key base into a property name: a tag by its meaning ("h4" → "Heading"),
// anything else humanized ("old-price" → "Old price").
func propBaseName(base string) string {
	if t, ok := tagNames[base]; ok {
		return t
	}
	return humanize(base)
}

func genericName(name string) bool {
	switch name {
	case "", "Frame", "Span", "Text", "Node", "Group", "Item", "Link", "Property":
		return true
	}
	return false
}

// replaceChild swaps old for repl among the children of root's subtree.
func replaceChild(root, old, repl *Node) {
	for _, k := range root.Children {
		if k == old {
			for i := range root.Children {
				if root.Children[i] == old {
					root.Children[i] = repl
				}
			}
			return
		}
		replaceChild(k, old, repl)
	}
}

// iconComponent returns the component wrapping one icon file, making it on first use: the
// masters of the swap properties of differing icons.
func (c *converter) iconComponent(filePath string, like *Node) *Node {
	if c.iconComps == nil {
		c.iconComps = map[string]*Node{}
	}
	if comp, ok := c.iconComps[filePath]; ok {
		return comp
	}
	name := "Icon"
	if i := strings.LastIndex(filePath, "/"); i >= 0 {
		base := filePath[i+1:]
		if j := strings.LastIndex(base, "-"); j > 0 {
			base = base[:j]
		}
		if h := humanize(strings.TrimSuffix(base, ".svg")); h != "" {
			name = h
		}
	}
	svg := &Node{Type: "svg", Key: c.key(keyBaseOf(like.Key) + "-svg"), Name: like.Name,
		Props: map[string]interface{}{"filePath": filePath, "width": round2(like.w), "height": round2(like.h)},
		w: like.w, h: like.h}
	comp := &Node{Type: "component", Key: c.key("icon-" + slug(name, "icon")), Name: name,
		Props: map[string]interface{}{"width": round2(like.w), "height": round2(like.h)},
		w: like.w, h: like.h, Children: []*Node{svg}}
	c.iconComps[filePath] = comp
	c.iconCompList = append(c.iconCompList, comp)
	return comp
}

// deepCopy clones a node tree, recording src → clone in into.
func deepCopy(n *Node, into map[*Node]*Node) *Node {
	cp := &Node{Type: n.Type, Key: n.Key, Name: n.Name, x: n.x, y: n.y, w: n.w, h: n.h, abs: n.abs, z: n.z,
		hugW: n.hugW, hugH: n.hugH, fillW: n.fillW, fillH: n.fillH, spacer: n.spacer,
		item: n.item, text: n.text, image: n.image, icon: n.icon,
		Props: map[string]interface{}{}}
	for k, v := range n.Props {
		cp.Props[k] = v
	}
	for _, k := range n.Children {
		cp.Children = append(cp.Children, deepCopy(k, into))
	}
	if into != nil {
		into[n] = cp
	}
	return cp
}
