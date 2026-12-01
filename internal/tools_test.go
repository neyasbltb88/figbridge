package internal

import (
	"strings"
	"testing"
)

func TestRenderResponseLimit(t *testing.T) {
	r, _ := renderResponse(BridgeResponse{Data: map[string]interface{}{"name": "Page 1"}}, nil)
	if r.IsError || texts(r)[0] != `{"name":"Page 1"}` {
		t.Fatalf("small answer: %q", texts(r))
	}

	big := map[string]interface{}{"children": strings.Repeat("x", maxToolResultBytes)}
	r, _ = renderResponse(BridgeResponse{Data: big}, nil)
	if !r.IsError {
		t.Fatal("an answer over the limit is not an error")
	}
	msg := texts(r)[0]
	for _, want := range []string{"256.0 KiB, over the 256 KiB limit", "get_metadata or get_design_context with nodeId and depth", "search_nodes with limit"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q lacks %q", msg, want)
		}
	}
}
