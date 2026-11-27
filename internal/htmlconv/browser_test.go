package htmlconv

import (
	"context"
	"os"
	"path/filepath"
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
