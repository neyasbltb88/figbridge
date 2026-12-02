package internal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"time"
)

var leaderLogger = log.New(os.Stderr, "[leader] ", 0)

// Leader owns the WebSocket bridge to the Figma plugin and exposes
// HTTP endpoints for health checks and follower RPC proxying.
//
// Endpoints:
//
//	/ws   — WebSocket upgrade for the Figma plugin
//	/ping — Health check (GET)
//	/rpc  — JSON RPC for follower tool calls (POST)
type Leader struct {
	port    int
	bridge  *Bridge
	server  *http.Server
	version string
}

// NewLeader creates a Leader. Call Start() to bind the port.
func NewLeader(port int, version string) *Leader {
	return &Leader{
		port:    port,
		bridge:  NewBridge(version),
		version: version,
	}
}

// GetBridge returns the underlying Bridge so Node can use it directly.
func (l *Leader) GetBridge() *Bridge {
	return l.bridge
}

// Start binds the port and begins serving loopback clients only. Returns an error immediately
// if the port is already in use (EADDRINUSE → caller detects another leader).
func (l *Leader) Start() error {
	// The wildcard address, not 127.0.0.1: on Windows a 127.0.0.1 bind and a wildcard bind of the
	// same port coexist, so builds that bound the wildcard would not see this leader and vice versa.
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", l.port))
	if err != nil {
		return err // includes EADDRINUSE
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/ping", l.handlePing)
	mux.HandleFunc("/rpc", l.handleRPC)
	mux.HandleFunc("/ws", l.handleWS)

	srv := &http.Server{Handler: loopbackOnly(mux)}
	l.server = srv

	// srv, not l.server: Stop may clear the field before this goroutine runs.
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			leaderLogger.Printf("serve error: %v", err)
		}
	}()

	leaderLogger.Printf("listening on :%d (loopback clients only)", l.port)
	return nil
}

// loopbackOnly refuses requests that do not come from this machine.
func loopbackOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if ip := net.ParseIP(host); err != nil || ip == nil || !ip.IsLoopback() {
			leaderLogger.Printf("refused %s %s from %s: not loopback", r.Method, r.URL.Path, r.RemoteAddr)
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Stop closes the bridge, then shuts down the HTTP server. The bridge goes first: it rejects the
// pending requests, so /rpc handlers waiting on the plugin return and Shutdown need not wait them out.
func (l *Leader) Stop() {
	l.bridge.Close()
	if l.server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := l.server.Shutdown(ctx); err != nil {
			leaderLogger.Printf("shutdown: %v", err)
		}
		l.server = nil
	}
}

// handlePing responds to health checks from followers.
func (l *Leader) handlePing(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	err := json.NewEncoder(w).Encode(map[string]string{
		"status":  "ok",
		"version": l.version,
	})
	if err != nil {
		leaderLogger.Printf("encode ping response error: %v", err)
	}
}

// handleWS upgrades the connection to WebSocket for the Figma plugin.
func (l *Leader) handleWS(w http.ResponseWriter, r *http.Request) {
	l.bridge.HandleUpgrade(w, r)
}

// handleRPC handles JSON RPC calls from follower processes.
func (l *Leader) handleRPC(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// A web page can POST to localhost without a CORS preflight only as a "simple" request
	// (text/plain, form) and, through DNS rebinding, under a foreign Host: refuse both.
	if !l.allowedHost(r.Host) {
		http.Error(w, "forbidden host", http.StatusForbidden)
		return
	}
	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
		http.Error(w, "Content-Type must be application/json", http.StatusUnsupportedMediaType)
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		l.sendJSON(w, http.StatusBadRequest, RPCResponse{Error: "failed to read body"})
		return
	}

	var req RPCRequest
	if err := json.Unmarshal(body, &req); err != nil {
		l.sendJSON(w, http.StatusBadRequest, RPCResponse{Error: "invalid JSON"})
		return
	}

	leaderLogger.Printf("rpc %s nodeIDs=%v from %s", req.Tool, req.NodeIDs, r.RemoteAddr)

	if validationErr := ValidateRPC(req.Tool, req.NodeIDs, req.Params); validationErr != "" {
		leaderLogger.Printf("rpc %s validation error: %s", req.Tool, validationErr)
		l.sendJSON(w, http.StatusBadRequest, RPCResponse{Error: validationErr})
		return
	}

	timeout := min(time.Duration(req.TimeoutMs)*time.Millisecond, MaxRequestTimeout)
	resp, err := l.bridge.SendWithTimeout(r.Context(), req.Tool, req.NodeIDs, req.Params, timeout)
	if err != nil {
		leaderLogger.Printf("rpc %s bridge error: %v", req.Tool, err)
		l.sendJSON(w, http.StatusOK, RPCResponse{Error: err.Error()})
		return
	}

	if resp.Error != "" {
		leaderLogger.Printf("rpc %s plugin error: %s", req.Tool, resp.Error)
		l.sendJSON(w, http.StatusOK, RPCResponse{Error: resp.Error})
		return
	}

	l.sendJSON(w, http.StatusOK, RPCResponse{Data: resp.Data})
}

// allowedHost reports whether a request's Host header names this leader on the loopback.
func (l *Leader) allowedHost(host string) bool {
	switch host {
	case fmt.Sprintf("localhost:%d", l.port), fmt.Sprintf("127.0.0.1:%d", l.port), fmt.Sprintf("[::1]:%d", l.port):
		return true
	}
	return false
}

func (l *Leader) sendJSON(w http.ResponseWriter, status int, body RPCResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		leaderLogger.Printf("encode response error: %v", err)
	}
}
