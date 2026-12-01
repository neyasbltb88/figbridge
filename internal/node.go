package internal

import (
	"context"
	"fmt"
	"log"
	"os"
	"sync"
	"time"
)

var nodeLogger = log.New(os.Stderr, "[node] ", 0)

// Node dynamically routes MCP tool calls to either the Leader bridge
// or the Follower HTTP proxy, depending on the current role.
type Node struct {
	mu       sync.RWMutex
	role     Role
	port     int
	leader   *Leader
	follower *Follower
	version  string
	// leaderVersion is the version the leader's /ping reported, once leaderSeen; an older build
	// reports none.
	leaderVersion string
	leaderSeen    bool
}

// NewNode creates a Node in the Unknown role; version is this build's, reported on /ping.
func NewNode(port int, version string) *Node {
	return &Node{
		port:     port,
		role:     RoleUnknown,
		follower: NewFollower(fmt.Sprintf("http://127.0.0.1:%d", port)),
		version:  version,
	}
}

// setLeaderVersion records the version the leader reported on /ping.
func (n *Node) setLeaderVersion(v string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.leaderSeen || n.leaderVersion != v {
		nodeLogger.Printf("leader version %q (this process %q)", v, n.version)
	}
	n.leaderVersion, n.leaderSeen = v, true
}

// versionHint explains a failed proxied call when the leader runs another build: its tools,
// validation and plugin protocol are the ones that answered. Empty when the versions match.
func (n *Node) versionHint() string {
	n.mu.RLock()
	defer n.mu.RUnlock()
	if !n.leaderSeen || n.leaderVersion == n.version {
		return ""
	}
	leader := "figma-mcp-go " + n.leaderVersion
	if n.leaderVersion == "" {
		leader = "an older figma-mcp-go build without a version"
	}
	return fmt.Sprintf("the leader on port %d is %s, this process is %s: close the client that runs the other build", n.port, leader, n.version)
}

// Role returns the current role.
func (n *Node) Role() Role {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.role
}

// RoleName returns a human-readable role string.
func (n *Node) RoleName() string {
	switch n.Role() {
	case RoleLeader:
		return "LEADER"
	case RoleFollower:
		return "FOLLOWER"
	default:
		return "UNKNOWN"
	}
}

// MaxRequestTimeout caps any per-request timeout a caller asks for.
const MaxRequestTimeout = 10 * time.Minute

// Send routes a request to the appropriate backend with the tool's default timeout.
func (n *Node) Send(ctx context.Context, tool string, nodeIDs []string, params map[string]interface{}) (BridgeResponse, error) {
	return n.SendWithTimeout(ctx, tool, nodeIDs, params, 0)
}

// SendWithTimeout routes a request with an explicit timeout; zero means the tool's default.
func (n *Node) SendWithTimeout(ctx context.Context, tool string, nodeIDs []string, params map[string]interface{}, timeout time.Duration) (BridgeResponse, error) {
	timeout = min(timeout, MaxRequestTimeout)
	n.mu.RLock()
	role := n.role
	leader := n.leader
	n.mu.RUnlock()

	// Normalize hyphen-format node IDs that LLMs sometimes produce.
	for i, id := range nodeIDs {
		nodeIDs[i] = NormalizeNodeID(id)
	}
	// Normalize common param keys that contain node IDs.
	for _, key := range []string{"nodeId", "parentId"} {
		if v, ok := params[key].(string); ok {
			params[key] = NormalizeNodeID(v)
		}
	}

	nodeLogger.Printf("tool=%s role=%s nodeIDs=%v", tool, n.RoleName(), nodeIDs)

	if role == RoleLeader && leader != nil {
		return leader.GetBridge().SendWithTimeout(ctx, tool, nodeIDs, params, timeout)
	}
	resp, err := n.follower.SendWithTimeout(ctx, tool, nodeIDs, params, timeout)
	if err == nil && resp.Error == "" {
		return resp, nil
	}
	if hint := n.versionHint(); hint != "" {
		if err != nil {
			err = fmt.Errorf("%w (%s)", err, hint)
		} else {
			resp.Error = fmt.Sprintf("%s (%s)", resp.Error, hint)
		}
	}
	return resp, err
}

// BecomeLeader attempts to bind the port and transition to Leader role.
// Returns an error if the port is already in use.
func (n *Node) BecomeLeader() error {
	n.mu.Lock()
	defer n.mu.Unlock()

	if n.role == RoleLeader {
		return nil
	}

	leader := NewLeader(n.port, n.version)
	if err := leader.Start(); err != nil {
		return err
	}

	n.leader = leader
	n.role = RoleLeader
	nodeLogger.Printf("became LEADER")
	return nil
}

// BecomeFollower transitions to Follower role, stopping the leader if running.
func (n *Node) BecomeFollower() {
	n.mu.Lock()
	defer n.mu.Unlock()

	if n.role == RoleFollower {
		return
	}

	if n.leader != nil {
		n.leader.Stop()
		n.leader = nil
	}

	n.role = RoleFollower
	nodeLogger.Printf("became FOLLOWER")
}

// Stop shuts down the node regardless of role.
func (n *Node) Stop() {
	n.mu.Lock()
	defer n.mu.Unlock()

	if n.leader != nil {
		n.leader.Stop()
		n.leader = nil
	}
	n.role = RoleUnknown
}

// WaitReady waits until requests can reach the plugin: a follower is ready at once (its leader
// answers), a leader once the plugin has connected to it.
func (n *Node) WaitReady(ctx context.Context, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		n.mu.RLock()
		role, leader := n.role, n.leader
		n.mu.RUnlock()
		if role == RoleFollower || (role == RoleLeader && leader != nil && leader.GetBridge().IsConnected()) {
			return nil
		}
		if time.Now().After(deadline) {
			if role == RoleLeader {
				return fmt.Errorf("the Figma plugin did not connect within %v: open the file and run the figma-mcp-go plugin", timeout)
			}
			return fmt.Errorf("no figma-mcp-go server answers on port %d", n.port)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}
