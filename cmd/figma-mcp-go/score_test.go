package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestScoreFlagValidation(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := runScore([]string{"--help"}, &out, &errBuf); code != 0 || !strings.Contains(errBuf.String(), "-name") {
		t.Fatalf("--help: code=%d stderr=%q", code, errBuf.String())
	}

	bad := [][]string{
		{},
		{"--page", "Bench"},
		{"--name", "Hero"},
		{"--ref", "ref.png"},
		{"--node", "1:2", "--page", "Bench", "--ref", "ref.png"},
		{"--node", "1:2", "--name", "Hero", "--ref", "ref.png"},
		{"--unknown"},
	}
	for _, args := range bad {
		out.Reset()
		errBuf.Reset()
		if code := runScore(args, &out, &errBuf); code != 2 {
			t.Errorf("args %v: got exit %d, want 2", args, code)
		}
	}
}
