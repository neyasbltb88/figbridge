package internal

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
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
	b := NewBridge()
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
	b := NewBridge()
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
