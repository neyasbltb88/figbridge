package internal

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// maxLoggedValue is the longest value summarizeParams prints in full; a longer one is logged by size.
const maxLoggedValue = 64

// summarizeParams renders request params for a log line: keys in order, short values in full,
// long ones (code, trees, base64 images) by size — {code: 1.2 KiB, nodeId: "1:2"}.
func summarizeParams(params map[string]interface{}) string {
	if len(params) == 0 {
		return "{}"
	}
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+": "+summarizeValue(params[k]))
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

func summarizeValue(v interface{}) string {
	if s, ok := v.(string); ok {
		if len(s) <= maxLoggedValue {
			return strconv.Quote(s)
		}
		return formatSize(len(s))
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%T", v)
	}
	if len(b) <= maxLoggedValue {
		return string(b)
	}
	return formatSize(len(b))
}

// formatSize renders a byte count as B, KiB or MiB.
func formatSize(n int) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KiB", float64(n)/1024)
	default:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1024*1024))
	}
}
