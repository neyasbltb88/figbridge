package htmlconv

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// TestLiveBrowser renders a small page in the installed browser; it runs only with
// HTMLCONV_LIVE=1, since CI has no Chrome or Edge.
func TestLiveBrowser(t *testing.T) {
	if os.Getenv("HTMLCONV_LIVE") != "1" {
		t.Skip("set HTMLCONV_LIVE=1 to render in the installed browser")
	}
	exe, err := FindBrowser()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	page := filepath.Join(dir, "page.html")
	os.WriteFile(page, []byte(`<!doctype html><body style="margin:0"><div id="a" style="width:120px;height:40px">Hi</div></body>`), 0644)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	b, err := Launch(ctx, exe, filepath.Join(dir, "profile"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if err := b.Open(ctx, fileURL(page), 800, 600); err != nil {
		t.Fatal(err)
	}
	var w float64
	if err := b.Eval(ctx, `document.getElementById('a').getBoundingClientRect().width`, &w); err != nil {
		t.Fatal(err)
	}
	if w != 120 {
		t.Fatalf("width = %v, want 120", w)
	}
}

// TestLiveCollect dumps the walker's raw boxes of HTMLCONV_PAGE to HTMLCONV_DUMP, to inspect what
// a real page gives (HTMLCONV_WIDTH, HTMLCONV_HEIGHT set the viewport).
func TestLiveCollect(t *testing.T) {
	page, dump := os.Getenv("HTMLCONV_PAGE"), os.Getenv("HTMLCONV_DUMP")
	if os.Getenv("HTMLCONV_LIVE") != "1" || page == "" || dump == "" {
		t.Skip("set HTMLCONV_LIVE=1, HTMLCONV_PAGE and HTMLCONV_DUMP")
	}
	exe, err := FindBrowser()
	if err != nil {
		t.Fatal(err)
	}
	width, height := envInt("HTMLCONV_WIDTH", 1280), envInt("HTMLCONV_HEIGHT", 900)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	b, err := Launch(ctx, exe, filepath.Join(t.TempDir(), "profile"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if err := b.Open(ctx, fileURL(page), width, height); err != nil {
		t.Fatal(err)
	}
	doc, err := collect(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.MarshalIndent(doc, "", " ")
	if err := os.WriteFile(dump, data, 0644); err != nil {
		t.Fatal(err)
	}
}

func envInt(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil {
		return v
	}
	return def
}
