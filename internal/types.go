package internal

// BridgeRequest is sent from the Go server to the Figma plugin over WebSocket.
type BridgeRequest struct {
	Type      string                 `json:"type"`
	RequestID string                 `json:"requestId"`
	NodeIDs   []string               `json:"nodeIds,omitempty"`
	Params    map[string]interface{} `json:"params,omitempty"`
	// TimeoutMs is the request's effective inactivity timeout: the plugin refuses a request that
	// arrives while the call ahead of it has outlived its own.
	TimeoutMs int64 `json:"timeoutMs,omitempty"`
}

// BridgeResponse is received from the Figma plugin over WebSocket.
type BridgeResponse struct {
	Type      string      `json:"type"`
	RequestID string      `json:"requestId"`
	Data      interface{} `json:"data,omitempty"`
	Error     string      `json:"error,omitempty"`
	// Progress fields — sent mid-operation for long-running commands
	Progress int    `json:"progress,omitempty"`
	Message  string `json:"message,omitempty"`
	// Version is the plugin's build, in its answer to the server's hello.
	Version string `json:"version,omitempty"`
}

// RPCRequest is the wire format for follower → leader /rpc calls.
type RPCRequest struct {
	Tool    string                 `json:"tool"`
	NodeIDs []string               `json:"nodeIds,omitempty"`
	Params  map[string]interface{} `json:"params,omitempty"`
	// TimeoutMs overrides the bridge timeout for this request; zero keeps the default.
	TimeoutMs int64 `json:"timeoutMs,omitempty"`
}

// RPCResponse is returned by the leader /rpc endpoint.
type RPCResponse struct {
	Data  interface{} `json:"data,omitempty"`
	Error string      `json:"error,omitempty"`
}

// Role represents the current role of this server process.
type Role int

const (
	RoleUnknown  Role = 0
	RoleLeader   Role = 1
	RoleFollower Role = 2
)
