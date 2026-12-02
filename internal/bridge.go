package internal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

var bridgeLogger = log.New(os.Stderr, "[bridge] ", 0)

// pendingEntry holds the response channel and inactivity timer for an in-flight request.
type pendingEntry struct {
	ch      chan BridgeResponse
	timer   *time.Timer
	timeout time.Duration
	once    sync.Once // guards channel close/send — prevents panic on concurrent timeout + response
}

// DefaultRequestTimeout bounds a plugin request when the caller sets no timeout of its own.
const DefaultRequestTimeout = 30 * time.Second

// closeReplaced closes a plugin connection that another one took over; the plugin window shows
// it and does not reconnect on its own.
const closeReplaced websocket.StatusCode = 4001

// progressTimeout is the minimum inactivity window after a progress update.
const progressTimeout = 60 * time.Second

// defaultTimeoutFor returns the built-in timeout for a request type.
func defaultTimeoutFor(requestType string) time.Duration {
	// Large files, font loading and image decoding take longer; give them more headroom.
	switch requestType {
	case "get_document", "create_tree", "create_component", "create_instance", "import_image", "import_svg", "lint_layout":
		return 60 * time.Second
	}
	return DefaultRequestTimeout
}

// Bridge manages the single WebSocket connection from the Figma plugin
// and matches responses to pending requests via request IDs.
type Bridge struct {
	mu      sync.RWMutex
	conn    *websocket.Conn
	pending map[string]*pendingEntry
	counter atomic.Int64
	// version is this server's build; pluginVersion the one the connected plugin answered hello
	// with, once pluginHello — a plugin of an older build never answers.
	version       string
	pluginVersion string
	pluginHello   bool
}

// NewBridge creates a ready-to-use Bridge; version is this server's build, sent to the plugin.
func NewBridge(version string) *Bridge {
	return &Bridge{
		pending: make(map[string]*pendingEntry),
		version: version,
	}
}

// helloMessage is the server's greeting to a new plugin connection and the plugin's answer.
type helloMessage struct {
	Type    string `json:"type"`
	Version string `json:"version"`
}

// helloTimeout bounds how long a second connection may wait to answer hello before it is closed.
const helloTimeout = 10 * time.Second

// closeRefused closes a second connection that did not answer hello while another plugin is connected.
const closeRefused websocket.StatusCode = 4002

// HandleUpgrade upgrades an HTTP request to a WebSocket connection and greets it with hello.
// Only one plugin connection is kept. The first one is used at once (a plugin of an older build
// never answers hello); while one is connected, a new one takes over only after answering hello,
// so a page that merely opens a socket through a sandboxed iframe ("null" origin) does not push
// the plugin out. A page that speaks the protocol can still answer hello and take over: the
// plugin taken over shows it and does not reconnect on its own. The connection taken over is
// closed with closeReplaced.
func (b *Bridge) HandleUpgrade(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	if !allowedOrigin(origin) {
		bridgeLogger.Printf("upgrade refused: origin %q from %s", origin, r.RemoteAddr)
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		// The origin is checked above; the library's own check would refuse the plugin's "null".
		InsecureSkipVerify: true,
	})
	if err != nil {
		bridgeLogger.Printf("upgrade error: %v", err)
		return
	}

	// Raise the read limit to 100 MB — Figma documents can be large.
	// Default is 32 KiB which causes "read limited at 32769 bytes" disconnects.
	conn.SetReadLimit(100 * 1024 * 1024)

	b.mu.Lock()
	first := b.conn == nil
	if first {
		b.conn = conn
		b.pluginVersion, b.pluginHello = "", false
	}
	b.mu.Unlock()

	if first {
		bridgeLogger.Printf("plugin connected from %s", r.RemoteAddr)
	} else {
		bridgeLogger.Printf("second plugin connection from %s: waiting for its hello before it takes over", r.RemoteAddr)
		time.AfterFunc(helloTimeout, func() {
			b.mu.RLock()
			active := b.conn == conn
			b.mu.RUnlock()
			if !active {
				bridgeLogger.Printf("second plugin connection from %s did not answer hello in %s — closed", r.RemoteAddr, helloTimeout)
				conn.Close(closeRefused, "another plugin is connected")
			}
		})
	}
	go b.readLoop(conn)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := wsjson.Write(ctx, conn, helloMessage{Type: "hello", Version: b.version}); err != nil {
		bridgeLogger.Printf("send hello: %v", err)
	}
}

// acceptHello records the plugin's answer to hello; a connection waiting to take over becomes
// the plugin connection, and the previous one is closed.
func (b *Bridge) acceptHello(conn *websocket.Conn, version string) {
	b.mu.Lock()
	previous := b.conn
	b.conn = conn
	b.pluginVersion, b.pluginHello = version, true
	b.mu.Unlock()

	if previous != nil && previous != conn {
		bridgeLogger.Printf("plugin %s took over the connection", version)
		// Close waits for the peer's close frame: not under the lock.
		go func() {
			if err := previous.Close(closeReplaced, "replaced"); err != nil {
				bridgeLogger.Printf("close previous connection error: %v", err)
			}
		}()
	} else {
		bridgeLogger.Printf("plugin version %s (server %s)", version, b.version)
	}
}

// versionHint explains an unknown request type: a plugin of another build than the server. Empty
// when the versions match.
func versionHint(pluginVersion string, pluginHello bool, serverVersion string) string {
	if pluginHello && pluginVersion == serverVersion {
		return ""
	}
	plugin := "plugin " + pluginVersion
	if !pluginHello {
		plugin = "plugin of an older build without a version"
	}
	return fmt.Sprintf(" (%s, server %s: update the plugin)", plugin, serverVersion)
}

// allowedOrigin reports whether a WebSocket handshake may come from origin: none (a non-browser
// client), "null" (the plugin's sandboxed UI iframe) or a figma.com page. It refuses direct
// connections from other http(s) pages only: "null" is any opaque-origin document, so a page can
// still connect through a sandboxed iframe.
func allowedOrigin(origin string) bool {
	if origin == "" || origin == "null" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Port() != "" || u.Path != "" || u.User != nil {
		return false
	}
	host := u.Hostname()
	return host == "figma.com" || strings.HasSuffix(host, ".figma.com")
}

// readLoop reads messages from the plugin and resolves pending requests.
func (b *Bridge) readLoop(conn *websocket.Conn) {
	defer func() {
		b.mu.Lock()
		active := b.conn == conn
		if active {
			b.conn = nil
			b.pluginVersion, b.pluginHello = "", false
		}
		b.mu.Unlock()
		if active {
			bridgeLogger.Printf("plugin disconnected")
		}
	}()

	ctx := context.Background()
	for {
		var resp BridgeResponse
		if err := wsjson.Read(ctx, conn, &resp); err != nil {
			if !errors.Is(err, context.Canceled) {
				bridgeLogger.Printf("read error: %v", err)
			}
			return
		}

		// An error reply is an older plugin answering "hello" as an unknown request: not a hello.
		if resp.Type == "hello" && resp.RequestID == "" && resp.Error == "" {
			b.acceptHello(conn, resp.Version)
			continue
		}

		// Only the plugin connection answers requests; one waiting to take over has none to answer.
		b.mu.RLock()
		active := b.conn == conn
		b.mu.RUnlock()
		if !active {
			bridgeLogger.Printf("message from a connection that has not answered hello — ignored")
			continue
		}

		// Handle progress updates — extend timeout, do not resolve.
		if resp.Progress > 0 && resp.RequestID != "" {
			b.mu.RLock()
			entry, ok := b.pending[resp.RequestID]
			b.mu.RUnlock()
			if ok {
				// Stop before Reset to avoid the AfterFunc firing during Reset.
				entry.timer.Stop()
				entry.timer.Reset(max(progressTimeout, entry.timeout))
				bridgeLogger.Printf("progress %s: %d%% %s", resp.RequestID, resp.Progress, resp.Message)
			} else {
				bridgeLogger.Printf("progress %s: %d%% %s (no pending entry — already resolved or timed out)", resp.RequestID, resp.Progress, resp.Message)
			}
			continue
		}

		if resp.RequestID == "" {
			bridgeLogger.Printf("received message with empty requestID — ignored")
			continue
		}

		b.mu.Lock()
		entry, ok := b.pending[resp.RequestID]
		if ok {
			delete(b.pending, resp.RequestID)
		}
		b.mu.Unlock()

		if ok {
			if resp.Error != "" {
				bridgeLogger.Printf("← %s error: %s", resp.RequestID, resp.Error)
			} else {
				bridgeLogger.Printf("← %s ok", resp.RequestID)
			}
			entry.timer.Stop()
			// Use once to prevent sending on a channel already closed by timeout.
			entry.once.Do(func() { entry.ch <- resp })
		} else {
			bridgeLogger.Printf("← %s received but no pending entry (timed out?)", resp.RequestID)
		}
	}
}

// Send sends a request to the plugin and waits for the response, with the request type's default timeout.
func (b *Bridge) Send(ctx context.Context, requestType string, nodeIDs []string, params map[string]interface{}) (BridgeResponse, error) {
	return b.SendWithTimeout(ctx, requestType, nodeIDs, params, 0)
}

// SendWithTimeout is Send with an explicit inactivity timeout; zero means the default for the request type.
func (b *Bridge) SendWithTimeout(ctx context.Context, requestType string, nodeIDs []string, params map[string]interface{}, timeout time.Duration) (BridgeResponse, error) {
	b.mu.RLock()
	conn := b.conn
	b.mu.RUnlock()

	if conn == nil {
		return BridgeResponse{}, errors.New("plugin not connected")
	}

	if timeout <= 0 {
		timeout = defaultTimeoutFor(requestType)
	}
	requestID := b.nextID()
	req := BridgeRequest{
		Type:      requestType,
		RequestID: requestID,
		NodeIDs:   nodeIDs,
		Params:    params,
		TimeoutMs: timeout.Milliseconds(),
	}
	ch := make(chan BridgeResponse, 1)
	entry := &pendingEntry{ch: ch, timeout: timeout}

	// Register before sending to avoid a race where the response
	// arrives before we store the channel.
	entry.timer = time.AfterFunc(timeout, func() {
		bridgeLogger.Printf("→ %s %s timed out after %s", requestID, requestType, timeout)
		b.mu.Lock()
		delete(b.pending, requestID)
		b.mu.Unlock()
		// Use once to prevent closing a channel already consumed by the read goroutine.
		entry.once.Do(func() { close(ch) })
	})

	b.mu.Lock()
	b.pending[requestID] = entry
	b.mu.Unlock()

	bridgeLogger.Printf("→ %s %s nodeIDs=%v params=%s", requestID, requestType, nodeIDs, summarizeParams(params))
	start := time.Now()

	if err := wsjson.Write(ctx, conn, req); err != nil {
		entry.timer.Stop()
		b.mu.Lock()
		delete(b.pending, requestID)
		b.mu.Unlock()
		bridgeLogger.Printf("→ %s %s write error: %v", requestID, requestType, err)
		return BridgeResponse{}, fmt.Errorf("send: %w", err)
	}

	select {
	case resp, ok := <-ch:
		if !ok {
			return BridgeResponse{}, timeoutError(requestType, timeout)
		}
		bridgeLogger.Printf("→ %s %s completed in %dms", requestID, requestType, time.Since(start).Milliseconds())
		if strings.HasPrefix(resp.Error, "Unknown request type") {
			b.mu.RLock()
			resp.Error += versionHint(b.pluginVersion, b.pluginHello, b.version)
			b.mu.RUnlock()
		}
		return resp, nil
	case <-ctx.Done():
		entry.timer.Stop()
		b.mu.Lock()
		delete(b.pending, requestID)
		b.mu.Unlock()
		bridgeLogger.Printf("→ %s %s context cancelled: %v", requestID, requestType, ctx.Err())
		return BridgeResponse{}, ctx.Err()
	}
}

// timeoutError reports a request the plugin did not answer in time. A request that changes the
// file may still be running in the plugin, so calling it again blindly could do the work twice.
func timeoutError(requestType string, timeout time.Duration) error {
	// Seconds, not Duration's "1m0s".
	after := fmt.Sprintf("%gs", timeout.Seconds())
	if isReadRequest(requestType) {
		return fmt.Errorf("request timed out after %s", after)
	}
	return fmt.Errorf("%s timed out after %s; the plugin may still be working on it — read the canvas (get_metadata) before calling again", requestType, after)
}

// isReadRequest reports whether a request type only reads the file.
func isReadRequest(requestType string) bool {
	for _, prefix := range []string{"get_", "search_", "scan_"} {
		if strings.HasPrefix(requestType, prefix) {
			return true
		}
	}
	return requestType == "lint_layout"
}

// Close shuts down the bridge, rejecting all pending requests.
func (b *Bridge) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()

	for id, entry := range b.pending {
		entry.timer.Stop()
		// A timer that already fired closes the channel through the same once.
		entry.once.Do(func() { close(entry.ch) })
		delete(b.pending, id)
	}

	if b.conn != nil {
		if err := b.conn.Close(websocket.StatusNormalClosure, "bridge closed"); err != nil {
			bridgeLogger.Printf("close connection error: %v", err)
		}
		b.conn = nil
	}
}

// nextID generates a request ID in the format req-HHMMSS-N.
func (b *Bridge) nextID() string {
	n := b.counter.Add(1)
	now := time.Now()
	return fmt.Sprintf("req-%02d%02d%02d-%d",
		now.Hour(), now.Minute(), now.Second(), n)
}

// IsConnected reports whether the plugin is currently connected.
func (b *Bridge) IsConnected() bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.conn != nil
}

// MarshalJSON is used when logging — avoid printing full conn object.
func (b *Bridge) MarshalJSON() ([]byte, error) {
	b.mu.RLock()
	connected := b.conn != nil
	pending := len(b.pending)
	b.mu.RUnlock()
	return json.Marshal(map[string]interface{}{
		"connected": connected,
		"pending":   pending,
	})
}
