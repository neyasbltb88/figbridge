package internal

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"time"
)

var followerLogger = log.New(os.Stderr, "[follower] ", 0)

// Follower proxies MCP tool calls to the leader via HTTP /rpc.
type Follower struct {
	leaderURL string
	client    *http.Client
}

// NewFollower creates a Follower pointed at the given leader base URL.
func NewFollower(leaderURL string) *Follower {
	return &Follower{
		leaderURL: leaderURL,
		// No client-wide timeout: each call gets followerDeadline.
		client: &http.Client{},
	}
}

// leaderGrace lets the leader's bridge time out first and report why.
const leaderGrace = 5 * time.Second

// followerDeadline only guards against a hung leader. The request's own timeout is kept by the
// leader's bridge, which restarts it on every progress update — a long create_tree keeps going
// past the tool's default — and answers with the reason when it runs out.
const followerDeadline = MaxRequestTimeout + leaderGrace

// Send proxies a tool call to the leader with the default timeout.
func (f *Follower) Send(ctx context.Context, tool string, nodeIDs []string, params map[string]interface{}) (BridgeResponse, error) {
	return f.SendWithTimeout(ctx, tool, nodeIDs, params, 0)
}

// SendWithTimeout proxies a tool call to the leader; zero timeout means the tool's default.
func (f *Follower) SendWithTimeout(ctx context.Context, tool string, nodeIDs []string, params map[string]interface{}, timeout time.Duration) (BridgeResponse, error) {
	followerLogger.Printf("proxy %s nodeIDs=%v params=%s → %s/rpc", tool, nodeIDs, summarizeParams(params), f.leaderURL)
	start := time.Now()

	ctx, cancel := context.WithTimeout(ctx, followerDeadline)
	defer cancel()

	rpcReq := RPCRequest{
		Tool:      tool,
		NodeIDs:   nodeIDs,
		Params:    params,
		TimeoutMs: timeout.Milliseconds(),
	}

	body, err := json.Marshal(rpcReq)
	if err != nil {
		return BridgeResponse{}, fmt.Errorf("marshal: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.leaderURL+"/rpc", bytes.NewReader(body))
	if err != nil {
		return BridgeResponse{}, fmt.Errorf("new request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := f.client.Do(req)
	if err != nil {
		followerLogger.Printf("proxy %s rpc error: %v", tool, err)
		return BridgeResponse{}, fmt.Errorf("rpc call: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return BridgeResponse{}, fmt.Errorf("read response: %w", err)
	}

	var rpcResp RPCResponse
	if err := json.Unmarshal(respBody, &rpcResp); err != nil {
		return BridgeResponse{}, fmt.Errorf("unmarshal: %w", err)
	}

	if rpcResp.Error != "" {
		followerLogger.Printf("proxy %s error from leader in %dms: %s", tool, time.Since(start).Milliseconds(), rpcResp.Error)
		return BridgeResponse{Error: rpcResp.Error}, nil
	}

	followerLogger.Printf("proxy %s ok in %dms", tool, time.Since(start).Milliseconds())
	return BridgeResponse{
		Type: tool,
		Data: rpcResp.Data,
	}, nil
}

// Ping checks if the leader is alive. Returns its version ("" from an older build) and whether
// it is healthy.
func (f *Follower) Ping(ctx context.Context) (string, bool) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.leaderURL+"/ping", nil)
	if err != nil {
		followerLogger.Printf("ping new request error: %v", err)
		return "", false
	}

	resp, err := f.client.Do(req)
	if err != nil {
		followerLogger.Printf("ping %s failed: %v", f.leaderURL, err)
		return "", false
	}
	defer resp.Body.Close()
	ok := resp.StatusCode == http.StatusOK
	var body struct {
		Version string `json:"version"`
	}
	if ok {
		if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&body); err != nil {
			followerLogger.Printf("ping %s: decode body: %v", f.leaderURL, err)
		}
	}
	followerLogger.Printf("ping %s → %d (healthy=%v, version=%q)", f.leaderURL, resp.StatusCode, ok, body.Version)
	return body.Version, ok
}
