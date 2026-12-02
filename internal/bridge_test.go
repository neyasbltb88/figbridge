package internal

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestAllowedOrigin(t *testing.T) {
	allowed := []string{"", "null", "https://www.figma.com", "https://figma.com", "https://staging.figma.com"}
	for _, o := range allowed {
		if !allowedOrigin(o) {
			t.Errorf("allowedOrigin(%q) = false, want true", o)
		}
	}
	refused := []string{
		"https://evil.com",
		"http://www.figma.com",
		"https://evilfigma.com",
		"https://www.figma.com.evil.com",
		"https://www.figma.com:8443",
		"https://user@www.figma.com",
		"http://localhost:3000",
		"file://",
		"chrome-extension://abc",
	}
	for _, o := range refused {
		if allowedOrigin(o) {
			t.Errorf("allowedOrigin(%q) = true, want false", o)
		}
	}
}

func TestCloseAfterTimeoutDoesNotPanic(t *testing.T) {
	b := NewBridge("test")
	entry := &pendingEntry{ch: make(chan BridgeResponse, 1), timer: time.NewTimer(time.Hour)}
	// The timeout fired and closed the channel, but had not removed the entry yet.
	entry.once.Do(func() { close(entry.ch) })
	b.pending["req-1"] = entry
	b.Close()
	if len(b.pending) != 0 {
		t.Errorf("%d pending entries left", len(b.pending))
	}
}

func TestHandleUpgradeRefusesForeignOrigin(t *testing.T) {
	b := NewBridge("test")
	r := httptest.NewRequest(http.MethodGet, "/ws", nil)
	r.Header.Set("Origin", "https://evil.com")
	r.Header.Set("Connection", "Upgrade")
	r.Header.Set("Upgrade", "websocket")
	r.Header.Set("Sec-WebSocket-Version", "13")
	r.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	w := httptest.NewRecorder()
	b.HandleUpgrade(w, r)
	if w.Code != http.StatusForbidden {
		t.Errorf("status %d, want 403", w.Code)
	}
	if b.IsConnected() {
		t.Error("bridge connected to a foreign origin")
	}
}

// pluginServer serves the bridge's /ws through a test server and returns its URL.
func pluginServer(t *testing.T, b *Bridge) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(b.HandleUpgrade))
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
}

// dialPlugin connects a fake plugin and reads the server's hello.
func dialPlugin(t *testing.T, url string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { conn.CloseNow() })
	var hello helloMessage
	if err := wsjson.Read(ctx, conn, &hello); err != nil {
		t.Fatalf("read hello: %v", err)
	}
	if hello.Type != "hello" || hello.Version != "test" {
		t.Fatalf("hello %+v, want the server's version", hello)
	}
	return conn
}

func sayHello(t *testing.T, conn *websocket.Conn, version string) {
	t.Helper()
	if err := wsjson.Write(context.Background(), conn, helloMessage{Type: "hello", Version: version}); err != nil {
		t.Fatalf("write hello: %v", err)
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in 5s")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// readRequest reads the next request the fake plugin gets.
func readRequest(t *testing.T, conn *websocket.Conn) map[string]interface{} {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var req map[string]interface{}
	if err := wsjson.Read(ctx, conn, &req); err != nil {
		t.Fatalf("read: %v", err)
	}
	return req
}

func TestRequestCarriesTimeout(t *testing.T) {
	b := NewBridge("test")
	conn := dialPlugin(t, pluginServer(t, b))
	waitFor(t, b.IsConnected)
	go b.SendWithTimeout(context.Background(), "create_tree", nil, map[string]interface{}{"x": 1}, 90*time.Second)
	if req := readRequest(t, conn); req["type"] != "create_tree" || req["timeoutMs"] != float64(90000) {
		t.Errorf("request %v, want create_tree with timeoutMs 90000", req)
	}
}

func TestSecondConnectionTakesOverOnlyAfterHello(t *testing.T) {
	b := NewBridge("test")
	url := pluginServer(t, b)
	first := dialPlugin(t, url)
	sayHello(t, first, "test")
	waitFor(t, func() bool { b.mu.RLock(); defer b.mu.RUnlock(); return b.pluginHello })

	second := dialPlugin(t, url)
	// A connection that has not answered hello neither takes over nor resolves requests.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan BridgeResponse, 1)
	go func() {
		resp, _ := b.SendWithTimeout(ctx, "get_pages", nil, nil, 5*time.Second)
		done <- resp
	}()
	req := readRequest(t, first)
	if err := wsjson.Write(ctx, second, map[string]interface{}{"type": "get_pages", "requestId": req["requestId"], "data": "forged"}); err != nil {
		t.Fatalf("write forged: %v", err)
	}
	if err := wsjson.Write(ctx, first, map[string]interface{}{"type": "get_pages", "requestId": req["requestId"], "data": "real"}); err != nil {
		t.Fatalf("write real: %v", err)
	}
	if resp := <-done; resp.Data != "real" {
		t.Fatalf("response %v, want the plugin connection's", resp.Data)
	}

	sayHello(t, second, "test")
	var msg map[string]interface{}
	err := wsjson.Read(ctx, first, &msg)
	if websocket.CloseStatus(err) != closeReplaced {
		t.Fatalf("first connection: %v, want close %d", err, closeReplaced)
	}
	go b.SendWithTimeout(context.Background(), "get_pages", nil, nil, 5*time.Second)
	if req := readRequest(t, second); req["type"] != "get_pages" {
		t.Errorf("second connection got %v", req)
	}
}

func TestVersionHint(t *testing.T) {
	if got := versionHint("1.2.0", true, "1.2.0"); got != "" {
		t.Errorf("same version: %q", got)
	}
	if got := versionHint("1.1.0", true, "1.2.0"); got != " (plugin 1.1.0, server 1.2.0: update the plugin)" {
		t.Errorf("other version: %q", got)
	}
	if got := versionHint("", false, "1.2.0"); got != " (plugin of an older build without a version, server 1.2.0: update the plugin)" {
		t.Errorf("no hello: %q", got)
	}
}

func TestTimeoutErrorWarnsAboutWrites(t *testing.T) {
	if got := timeoutError("get_metadata", 30*time.Second).Error(); got != "request timed out after 30s" {
		t.Errorf("read: %q", got)
	}
	got := timeoutError("create_tree", 60*time.Second).Error()
	want := "create_tree timed out after 60s; the plugin may still be working on it — read the canvas (get_metadata) before calling again"
	if got != want {
		t.Errorf("write: %q, want %q", got, want)
	}
}
