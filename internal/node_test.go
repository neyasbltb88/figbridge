package internal

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// followerNode is a Node in the follower role whose leader answers every /rpc with rpcErr.
func followerNode(t *testing.T, version, rpcErr string) *Node {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(RPCResponse{Error: rpcErr})
	}))
	t.Cleanup(srv.Close)
	n := NewNode(1994, version)
	n.follower = NewFollower(srv.URL)
	n.role = RoleFollower
	return n
}

func TestVersionHintOnProxiedError(t *testing.T) {
	const hint = "the leader on port 1994 is figma-mcp-go 1.0.0, this process is dev+abc1234: close the client that runs the other build"

	n := followerNode(t, "dev+abc1234", "unknown tool")
	n.setLeaderVersion("1.0.0")
	resp, err := n.Send(context.Background(), "get_pages", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Error != "unknown tool ("+hint+")" {
		t.Errorf("error %q, want the hint appended", resp.Error)
	}

	n.setLeaderVersion("")
	resp, _ = n.Send(context.Background(), "get_pages", nil, nil)
	if !strings.Contains(resp.Error, "an older figma-mcp-go build without a version") {
		t.Errorf("error %q, want the hint about a build without a version", resp.Error)
	}

	n.setLeaderVersion("dev+abc1234")
	resp, _ = n.Send(context.Background(), "get_pages", nil, nil)
	if resp.Error != "unknown tool" {
		t.Errorf("same version: error %q, want it unchanged", resp.Error)
	}
}

func TestVersionHintOnTransportError(t *testing.T) {
	n := NewNode(1994, "2.0.0")
	n.follower = NewFollower("http://127.0.0.1:1") // nothing listens there
	n.role = RoleFollower
	n.setLeaderVersion("1.0.0")
	_, err := n.Send(context.Background(), "get_pages", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "figma-mcp-go 1.0.0, this process is 2.0.0") {
		t.Errorf("err %v, want the version hint", err)
	}
}

func TestNoVersionHintBeforeLeaderSeen(t *testing.T) {
	n := followerNode(t, "2.0.0", "boom")
	resp, _ := n.Send(context.Background(), "get_pages", nil, nil)
	if resp.Error != "boom" {
		t.Errorf("error %q, want it unchanged while the leader's version is unknown", resp.Error)
	}
}
