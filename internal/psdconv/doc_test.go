package psdconv

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadGoldenDoc(t *testing.T, name string) *PsdDoc {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name+".json"))
	if err != nil {
		t.Fatalf("read %s.json: %v", name, err)
	}
	var doc PsdDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("unmarshal %s.json: %v", name, err)
	}
	return &doc
}

func TestGoldenDocsDecode(t *testing.T) {
	entries, err := os.ReadDir("testdata")
	if err != nil {
		t.Fatalf("readdir testdata: %v", err)
	}
	count := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".json")
		doc := loadGoldenDoc(t, name)
		if doc.Width <= 0 || doc.Height <= 0 {
			t.Errorf("%s: invalid dimensions %dx%d", name, doc.Width, doc.Height)
		}
		if len(doc.Layers) == 0 {
			t.Errorf("%s: expected layers", name)
		}
		count++
	}
	if count < 10 {
		t.Fatalf("expected at least 10 golden JSON files, got %d", count)
	}
}
