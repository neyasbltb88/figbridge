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
}

// NewNode creates a Node in the Unknown role.
func NewNode(port int) *Node {
	return &Node{
		port:     port,
		role:     RoleUnknown,
		follower: NewFollower(fmt.Sprintf("http://localhost:%d", port)),
	}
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
	return n.follower.SendWithTimeout(ctx, tool, nodeIDs, params, timeout)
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
