package internal

import (
	"strings"
	"testing"
)

func TestSummarizeParams(t *testing.T) {
	params := map[string]interface{}{
		"nodeId": "1:2",
		"code":   strings.Repeat("x", 1229),
		"tree":   map[string]interface{}{"image": strings.Repeat("A", 3*1024*1024+400*1024)},
		"depth":  float64(3),
		"strict": true,
		"ids":    []interface{}{"1:2", "1:3"},
		"empty":  nil,
	}
	want := `{code: 1.2 KiB, depth: 3, empty: null, ids: ["1:2","1:3"], nodeId: "1:2", strict: true, tree: 3.4 MiB}`
	if got := summarizeParams(params); got != want {
		t.Errorf("summarizeParams =\n%s\nwant\n%s", got, want)
	}
	if got := summarizeParams(nil); got != "{}" {
		t.Errorf("summarizeParams(nil) = %q", got)
	}
	if got := summarizeParams(map[string]interface{}{"s": strings.Repeat("y", 100)}); got != "{s: 100 B}" {
		t.Errorf("long string = %q, want its size", got)
	}
}
