package htmlconv

import "testing"

// card: a column with a title, a price and, when on sale, a badge.
func card(i int, title, price string, badge bool) *Box {
	x := float64(i) * 220
	kids := []*Box{
		el("title", x, 0, 200, 20, nil, txt(title, x, 2, 80, 16, 1)),
		el("price", x, 30, 200, 20, nil, txt(price, x, 32, 50, 16, 1)),
	}
	if badge {
		kids = append(kids, el("badge", x+150, 0, 40, 20, map[string]string{"position": "absolute", "backgroundColor": "rgb(255, 0, 0)"},
			txt("−20%", x+154, 2, 30, 16, 1)))
	}
	return el("card", x, 0, 200, 50, map[string]string{"display": "flex", "flexDirection": "column", "rowGap": "10px",
		"backgroundColor": "rgb(250, 250, 250)"}, kids...)
}

func TestRepeatsGroupVariants(t *testing.T) {
	row := el("list", 0, 0, 640, 50, map[string]string{"display": "flex", "columnGap": "20px"},
		card(0, "One", "10 ₽", true), card(1, "Two", "20 ₽", false), card(2, "Three", "30 ₽", false))
	res := Convert(page(el("", 0, 0, 640, 50, nil, row)), Options{})
	reps := FindRepeats(res.Root)
	if len(reps) == 0 {
		t.Fatal("no repeats")
	}
	r := reps[0]
	if r.Name != "Card" || len(r.Keys) != 3 || r.Variants != 2 || r.Inside != "" {
		t.Fatalf("first group = %+v", r)
	}
	var title *TextDiff
	for i := range r.Texts {
		if r.Texts[i].Path == "title" {
			title = &r.Texts[i]
		}
	}
	if title == nil || title.Values[0] != "One" || title.Values[2] != "Three" {
		t.Errorf("texts = %+v", r.Texts)
	}
}

func TestRepeatsNeedTwoCopies(t *testing.T) {
	res := Convert(page(el("", 0, 0, 640, 50, nil, card(0, "Only", "1 ₽", false))), Options{})
	for _, r := range FindRepeats(res.Root) {
		if r.Name == "Card" {
			t.Errorf("a single card is not a repeat: %+v", r)
		}
	}
}
