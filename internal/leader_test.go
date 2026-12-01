package internal

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPingReportsVersion(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(NewLeader(1994, "1.2.3").handlePing))
	defer srv.Close()
	version, ok := NewFollower(srv.URL).Ping(context.Background())
	if !ok || version != "1.2.3" {
		t.Errorf("Ping = %q, %v; want \"1.2.3\", true", version, ok)
	}
}

func TestLoopbackOnly(t *testing.T) {
	h := loopbackOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	cases := map[string]int{
		"127.0.0.1:50000":        http.StatusOK,
		"[::1]:50000":            http.StatusOK,
		"[::ffff:127.0.0.1]:500": http.StatusOK,
		"192.168.1.5:50000":      http.StatusForbidden,
		"[fe80::1]:50000":        http.StatusForbidden,
		"garbage":                http.StatusForbidden,
	}
	for addr, status := range cases {
		r := httptest.NewRequest(http.MethodGet, "/ping", nil)
		r.RemoteAddr = addr
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Errorf("%s: status %d, want %d", addr, w.Code, status)
		}
	}
}

func TestSecondLeaderOnPortFails(t *testing.T) {
	probe, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	port := probe.Addr().(*net.TCPAddr).Port
	probe.Close()

	first := NewLeader(port, "a")
	if err := first.Start(); err != nil {
		t.Fatal(err)
	}
	defer first.Stop()
	second := NewLeader(port, "b")
	if err := second.Start(); err == nil {
		second.Stop()
		t.Fatal("a second leader bound the same port")
	}
}

func rpcRequest(host, contentType string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/rpc", strings.NewReader(`{"tool":"get_pages"}`))
	r.Host = host
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	return r
}

func TestHandleRPCRejectsForeignRequests(t *testing.T) {
	l := NewLeader(1994, "test")
	cases := []struct {
		name, host, contentType string
		status                  int
	}{
		{"simple text/plain POST", "localhost:1994", "text/plain", http.StatusUnsupportedMediaType},
		{"form POST", "127.0.0.1:1994", "application/x-www-form-urlencoded", http.StatusUnsupportedMediaType},
		{"no Content-Type", "127.0.0.1:1994", "", http.StatusUnsupportedMediaType},
		{"foreign Host", "evil.com", "application/json", http.StatusForbidden},
		{"foreign Host on the port", "evil.com:1994", "application/json", http.StatusForbidden},
		{"loopback on another port", "localhost:8080", "application/json", http.StatusForbidden},
	}
	for _, c := range cases {
		w := httptest.NewRecorder()
		l.handleRPC(w, rpcRequest(c.host, c.contentType))
		if w.Code != c.status {
			t.Errorf("%s: status %d, want %d", c.name, w.Code, c.status)
		}
	}
}

func TestHandleRPCPassesLocalJSONToBridge(t *testing.T) {
	l := NewLeader(1994, "test")
	for _, host := range []string{"localhost:1994", "127.0.0.1:1994", "[::1]:1994"} {
		w := httptest.NewRecorder()
		l.handleRPC(w, rpcRequest(host, "application/json; charset=utf-8"))
		if w.Code != http.StatusOK {
			t.Fatalf("%s: status %d, want 200 (body %s)", host, w.Code, w.Body)
		}
		var resp RPCResponse
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("%s: decode: %v", host, err)
		}
		// No plugin is connected: reaching the bridge is what proves the request got through.
		if resp.Error != "plugin not connected" {
			t.Errorf("%s: error %q, want the bridge's \"plugin not connected\"", host, resp.Error)
		}
	}
}
