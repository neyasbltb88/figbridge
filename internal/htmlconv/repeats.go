package htmlconv

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Repeats: subtrees that occur two or more times — the candidates for components. A group is
// formed by the node's own look and the kinds of its direct children (so cards with and without
// a badge still group); within it, copies with the same full structure and styles are one
// variant. Texts, positions, text sizes and icon files are left out of the comparison: they are
// what copies differ in.

// Repeat is one group of copies.
type Repeat struct {
	Name     string   `json:"name"`
	Keys     []string `json:"keys"`
	Variants int      `json:"variants"`
	// Texts that differ between copies, by their place in the copy ("img/badge/text").
	Texts []TextDiff `json:"texts,omitempty"`
	// Icons differ between copies (a swap property).
	Icons bool `json:"icons,omitempty"`
	// Group of the copy that holds this one, when repeats nest (a button in a card).
	Inside string `json:"inside,omitempty"`
}

// TextDiff is a text place and its value in each copy ("" where the copy has no such text).
type TextDiff struct {
	Path   string   `json:"path"`
	Values []string `json:"values"`
}

var keySuffix = regexp.MustCompile(`-\d+$`)

func keyBaseOf(k string) string { return keySuffix.ReplaceAllString(k, "") }

// signature keys: what a copy's look is made of.
var skipProps = map[string]bool{"text": true, "x": true, "y": true, "filePath": true, "ranges": true}

func ownLook(n *Node) string {
	keys := make([]string, 0, len(n.Props))
	for k := range n.Props {
		if skipProps[k] {
			continue
		}
		if (k == "width" || k == "height") && (n.Type == "text" || n.Type == "autoLayout" || n.Type == "frame") {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(n.Type)
	b.WriteByte('|')
	b.WriteString(keyBaseOf(n.Key))
	for _, k := range keys {
		v, _ := json.Marshal(n.Props[k])
		fmt.Fprintf(&b, "|%s=%s", k, v)
	}
	return b.String()
}

func fullSignature(n *Node) string {
	var b strings.Builder
	b.WriteString(ownLook(n))
	b.WriteByte('[')
	for _, k := range n.Children {
		b.WriteString(fullSignature(k))
		b.WriteByte(',')
	}
	b.WriteByte(']')
	return b.String()
}

// groupSignature: the node's look and the distinct kinds of its children in the flow, in order
// (an overlay such as a sale badge makes a variant, not another group).
func groupSignature(n *Node) string {
	var kinds []string
	seen := map[string]bool{}
	for _, k := range n.Children {
		if k.abs {
			continue
		}
		kind := k.Type + ":" + keyBaseOf(k.Key)
		if !seen[kind] {
			seen[kind] = true
			kinds = append(kinds, kind)
		}
	}
	return ownLook(n) + "{" + strings.Join(kinds, ",") + "}"
}

// FindRepeats lists the groups of frames that occur at least twice. A frame counts with two
// children or more, or with one when it draws a box of its own (a button); a lone text or icon is
// not a component.
func FindRepeats(root *Node) []Repeat {
	groups := map[string][]*Node{}
	var order []string
	var visit func(n *Node)
	visit = func(n *Node) {
		if (n.Type == "autoLayout" || n.Type == "frame") && !n.spacer && (len(n.Children) >= 2 || len(n.Children) == 1 && drawn(n)) {
			sig := groupSignature(n)
			if _, ok := groups[sig]; !ok {
				order = append(order, sig)
			}
			groups[sig] = append(groups[sig], n)
		}
		for _, k := range n.Children {
			visit(k)
		}
	}
	visit(root)

	// Which group each repeated node belongs to, to tell nested repeats.
	groupOf := map[*Node]int{}
	var kept []string
	for _, sig := range order {
		if len(groups[sig]) >= 2 {
			for _, n := range groups[sig] {
				groupOf[n] = len(kept)
			}
			kept = append(kept, sig)
		}
	}
	parents := map[*Node]*Node{}
	var mark func(n, holder *Node)
	mark = func(n, holder *Node) {
		if holder != nil {
			parents[n] = holder
		}
		next := holder
		if _, ok := groupOf[n]; ok {
			next = n
		}
		for _, k := range n.Children {
			mark(k, next)
		}
	}
	mark(root, nil)

	out := make([]Repeat, len(kept))
	for gi, sig := range kept {
		copies := groups[sig]
		r := Repeat{Name: copies[0].Name}
		variants := map[string]bool{}
		icons := map[string]bool{}
		for _, n := range copies {
			r.Keys = append(r.Keys, n.Key)
			variants[fullSignature(n)] = true
			collectIcons(n, icons)
		}
		r.Variants = len(variants)
		r.Icons = len(icons) > 1 && len(icons) <= len(copies)*4
		r.Texts = textDiffs(copies)
		if p, ok := parents[copies[0]]; ok {
			r.Inside = out[groupOf[p]].Name
			if r.Inside == "" {
				r.Inside = p.Name
			}
		}
		out[gi] = r
	}
	// Outer groups first, then by size.
	sort.SliceStable(out, func(i, j int) bool {
		if (out[i].Inside == "") != (out[j].Inside == "") {
			return out[i].Inside == ""
		}
		return len(out[i].Keys) > len(out[j].Keys)
	})
	return out
}

func collectIcons(n *Node, set map[string]bool) {
	if n.Type == "svg" {
		if fp, ok := n.Props["filePath"].(string); ok {
			set[fp] = true
		}
	}
	for _, k := range n.Children {
		collectIcons(k, set)
	}
}

// textDiffs: per text place (the key bases on the way down), the values in each copy, where
// they are not all the same.
func textDiffs(copies []*Node) []TextDiff {
	values := map[string][]string{}
	var order []string
	for ci, n := range copies {
		count := map[string]int{}
		var walk func(m *Node, path string)
		walk = func(m *Node, path string) {
			for _, k := range m.Children {
				p := path + "/" + keyBaseOf(k.Key)
				if path == "" {
					p = keyBaseOf(k.Key)
				}
				if k.Type == "text" {
					count[p]++
					place := p
					if count[p] > 1 {
						place = fmt.Sprintf("%s#%d", p, count[p])
					}
					if _, ok := values[place]; !ok {
						order = append(order, place)
						values[place] = make([]string, len(copies))
					}
					values[place][ci], _ = k.Props["text"].(string)
				}
				walk(k, p)
			}
		}
		walk(n, "")
	}
	var out []TextDiff
	for _, p := range order {
		v := values[p]
		same := true
		for _, s := range v {
			if s != v[0] {
				same = false
			}
		}
		if !same {
			out = append(out, TextDiff{Path: p, Values: v})
		}
	}
	return out
}
