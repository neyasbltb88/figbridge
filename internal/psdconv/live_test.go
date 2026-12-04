package psdconv

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func verifyLivePSD(t *testing.T, psdPath string) {
	t.Helper()
	outDir := filepath.Join(t.TempDir(), "out.figma")
	s, err := ConvertFile(context.Background(), RunOptions{
		File:   psdPath,
		Out:    outDir,
		Hidden: true,
	})
	if err != nil {
		t.Fatalf("ConvertFile(%s): %v", psdPath, err)
	}
	if s.Tree == "" {
		t.Fatalf("%s: empty Tree path", psdPath)
	}
	treeBytes, err := os.ReadFile(s.Tree)
	if err != nil {
		t.Fatalf("%s: read tree.json: %v", psdPath, err)
	}
	var root map[string]interface{}
	if err := json.Unmarshal(treeBytes, &root); err != nil {
		t.Fatalf("%s: unmarshal tree.json: %v", psdPath, err)
	}
	if s.Reference != "" {
		if _, err := os.Stat(s.Reference); err != nil {
			t.Fatalf("%s: reference.png missing: %v", psdPath, err)
		}
		if s.ReferenceW <= 0 || s.ReferenceH <= 0 {
			t.Fatalf("%s: invalid reference dimensions %dx%d", psdPath, s.ReferenceW, s.ReferenceH)
		}
	}

	var checkPaths func(node map[string]interface{})
	checkPaths = func(node map[string]interface{}) {
		if fp, ok := node["filePath"].(string); ok && fp != "" {
			full := filepath.Join(outDir, filepath.FromSlash(fp))
			if _, err := os.Stat(full); err != nil {
				t.Errorf("%s: missing referenced file %s: %v", psdPath, fp, err)
			}
		}
		if ch, ok := node["children"].([]interface{}); ok {
			for _, item := range ch {
				if m, ok := item.(map[string]interface{}); ok {
					checkPaths(m)
				}
			}
		}
	}
	checkPaths(root)
}

func TestLiveBrowserPSD(t *testing.T) {
	if os.Getenv("PSDCONV_LIVE") != "1" {
		t.Skip("set PSDCONV_LIVE=1 to run live browser PSD tests")
	}

	fixturesRoot := filepath.Join("..", "..", "plugin", "test", "fixtures", "psd")
	entries, err := os.ReadDir(fixturesRoot)
	if err != nil {
		t.Fatalf("readdir %s: %v", fixturesRoot, err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		t.Run("fixture/"+name, func(t *testing.T) {
			verifyLivePSD(t, filepath.Join(fixturesRoot, name, "src.psd"))
		})
	}

	if extra := strings.TrimSpace(os.Getenv("PSDCONV_EXTRA")); extra != "" {
		extraEntries, err := os.ReadDir(extra)
		if err != nil {
			t.Fatalf("readdir PSDCONV_EXTRA %s: %v", extra, err)
		}
		for _, e := range extraEntries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if ext != ".psd" && ext != ".psb" {
				continue
			}
			name := e.Name()
			t.Run("extra/"+name, func(t *testing.T) {
				verifyLivePSD(t, filepath.Join(extra, name))
			})
		}
	}
}
