// Package htmlconv turns a rendered HTML page into a create_tree tree plus the fonts, icons and
// images it uses. The page is rendered by an installed Chrome or Edge (headless) driven over the
// DevTools protocol; a thin walker script (walker.js) collects the boxes, and everything after
// that — layout, repeats, the summary — is plain Go.
package htmlconv

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// BrowserEnv names the environment variable that points at a browser executable of one's own.
const BrowserEnv = "FIGMA_MCP_BROWSER"

// FindBrowser returns the browser to render with: FIGMA_MCP_BROWSER, else Chrome, else Edge at
// their standard install paths.
func FindBrowser() (string, error) {
	if p := strings.TrimSpace(os.Getenv(BrowserEnv)); p != "" {
		if _, err := os.Stat(p); err != nil {
			return "", fmt.Errorf("%s=%s: %v", BrowserEnv, p, err)
		}
		return p, nil
	}
	var candidates []string
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "LocalAppData"} {
		if dir := os.Getenv(env); dir != "" {
			candidates = append(candidates, filepath.Join(dir, `Google\Chrome\Application\chrome.exe`))
		}
	}
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
		if dir := os.Getenv(env); dir != "" {
			candidates = append(candidates, filepath.Join(dir, `Microsoft\Edge\Application\msedge.exe`))
		}
	}
	candidates = append(candidates,
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		"/usr/bin/google-chrome", "/usr/bin/google-chrome-stable", "/usr/bin/chromium", "/usr/bin/chromium-browser",
		"/usr/bin/microsoft-edge",
	)
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, nil
		}
	}
	return "", fmt.Errorf("no Chrome or Edge found; install one or set %s to the browser executable", BrowserEnv)
}

// Browser is one headless browser process with a CDP connection to its page.
type Browser struct {
	cmd     *exec.Cmd
	profile string
	conn    *websocket.Conn
	exited  chan struct{}

	nextID  atomic.Int64
	mu      sync.Mutex
	pending map[int64]chan cdpReply
	// Network requests in flight, for the quiet-network wait.
	inflight  atomic.Int64
	lastNet   atomic.Int64 // unix nanos of the last request start or end
	loadFired chan struct{}
	loadOnce  sync.Once
}

type cdpReply struct {
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type cdpMessage struct {
	ID     int64           `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	cdpReply
}

// Launch starts the browser headless with a fresh profile in profileDir (removed by Close) and
// connects to its page.
func Launch(ctx context.Context, exe, profileDir string) (*Browser, error) {
	// A profile left by a killed run holds a stale DevToolsActivePort that connect would read.
	os.RemoveAll(profileDir)
	if err := os.MkdirAll(profileDir, 0755); err != nil {
		return nil, err
	}
	cmd := exec.Command(exe,
		"--headless=new",
		"--remote-debugging-port=0",
		"--user-data-dir="+profileDir,
		"--no-first-run", "--no-default-browser-check", "--disable-extensions",
		"--disable-background-networking", "--disable-sync", "--mute-audio",
		"--hide-scrollbars", "--force-device-scale-factor=1",
		"--allow-file-access-from-files",
		"about:blank",
	)
	if err := cmd.Start(); err != nil {
		os.RemoveAll(profileDir)
		return nil, fmt.Errorf("start %s: %v", exe, err)
	}
	b := &Browser{cmd: cmd, profile: profileDir, exited: make(chan struct{}), pending: map[int64]chan cdpReply{}, loadFired: make(chan struct{})}
	go func() {
		cmd.Wait()
		close(b.exited)
	}()
	if err := b.connect(ctx); err != nil {
		b.Close()
		return nil, err
	}
	return b, nil
}

// connect waits for DevToolsActivePort, then attaches to the page target.
func (b *Browser) connect(ctx context.Context) error {
	var port string
	for port == "" {
		data, err := os.ReadFile(filepath.Join(b.profile, "DevToolsActivePort"))
		if err == nil {
			if lines := strings.Split(strings.TrimSpace(string(data)), "\n"); len(lines) > 0 && strings.TrimSpace(lines[0]) != "" {
				port = strings.TrimSpace(lines[0])
				break
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("browser did not open its debugging port: %v", ctx.Err())
		case <-b.exited:
			return errors.New("browser exited on start")
		case <-time.After(50 * time.Millisecond):
		}
	}
	var wsURL string
	for wsURL == "" {
		req, _ := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1:"+port+"/json/list", nil)
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			var targets []struct {
				Type string `json:"type"`
				WS   string `json:"webSocketDebuggerUrl"`
			}
			json.NewDecoder(resp.Body).Decode(&targets)
			resp.Body.Close()
			for _, t := range targets {
				if t.Type == "page" && t.WS != "" {
					wsURL = t.WS
					break
				}
			}
		}
		if wsURL != "" {
			break
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("no page target in the browser: %v", ctx.Err())
		case <-time.After(50 * time.Millisecond):
		}
	}
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		return fmt.Errorf("connect to the browser: %v", err)
	}
	conn.SetReadLimit(512 << 20)
	b.conn = conn
	go b.readLoop()
	return nil
}

func (b *Browser) readLoop() {
	for {
		_, data, err := b.conn.Read(context.Background())
		if err != nil {
			b.mu.Lock()
			for id, ch := range b.pending {
				close(ch)
				delete(b.pending, id)
			}
			b.mu.Unlock()
			return
		}
		var msg cdpMessage
		if json.Unmarshal(data, &msg) != nil {
			continue
		}
		if msg.ID != 0 {
			b.mu.Lock()
			ch := b.pending[msg.ID]
			delete(b.pending, msg.ID)
			b.mu.Unlock()
			if ch != nil {
				ch <- msg.cdpReply
			}
			continue
		}
		switch msg.Method {
		case "Page.loadEventFired":
			b.loadOnce.Do(func() { close(b.loadFired) })
		case "Network.requestWillBeSent":
			b.inflight.Add(1)
			b.lastNet.Store(time.Now().UnixNano())
		case "Network.loadingFinished", "Network.loadingFailed":
			if b.inflight.Add(-1) < 0 {
				b.inflight.Store(0)
			}
			b.lastNet.Store(time.Now().UnixNano())
		}
	}
}

// Call sends one CDP command and decodes its result into out (nil to drop it).
func (b *Browser) Call(ctx context.Context, method string, params interface{}, out interface{}) error {
	id := b.nextID.Add(1)
	ch := make(chan cdpReply, 1)
	b.mu.Lock()
	b.pending[id] = ch
	b.mu.Unlock()
	if params == nil {
		params = struct{}{}
	}
	msg, err := json.Marshal(map[string]interface{}{"id": id, "method": method, "params": params})
	if err != nil {
		return err
	}
	if err := b.conn.Write(ctx, websocket.MessageText, msg); err != nil {
		return fmt.Errorf("%s: %v", method, err)
	}
	select {
	case <-ctx.Done():
		b.mu.Lock()
		delete(b.pending, id)
		b.mu.Unlock()
		return fmt.Errorf("%s: %v", method, ctx.Err())
	case reply, ok := <-ch:
		if !ok {
			return fmt.Errorf("%s: browser connection closed", method)
		}
		if reply.Error != nil {
			return fmt.Errorf("%s: %s", method, reply.Error.Message)
		}
		if out != nil {
			return json.Unmarshal(reply.Result, out)
		}
		return nil
	}
}

// Eval runs a JavaScript expression in the page (promises awaited) and decodes its value.
func (b *Browser) Eval(ctx context.Context, expr string, out interface{}) error {
	var res struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		Exception *struct {
			Text      string `json:"text"`
			Exception *struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	err := b.Call(ctx, "Runtime.evaluate", map[string]interface{}{
		"expression": expr, "returnByValue": true, "awaitPromise": true,
	}, &res)
	if err != nil {
		return err
	}
	if res.Exception != nil {
		msg := res.Exception.Text
		if res.Exception.Exception != nil && res.Exception.Exception.Description != "" {
			msg = res.Exception.Exception.Description
		}
		return fmt.Errorf("page script: %s", msg)
	}
	if out != nil && len(res.Result.Value) > 0 {
		return json.Unmarshal(res.Result.Value, out)
	}
	return nil
}

// Open loads a page at the given viewport size and waits until it settles: the load event, web
// fonts of every document (iframes included), no network requests for a while and a DOM that has
// stopped changing — bundled pages unpack themselves after load.
func (b *Browser) Open(ctx context.Context, pageURL string, width, height int) error {
	for _, m := range []string{"Page.enable", "Network.enable", "DOM.enable", "CSS.enable", "Runtime.enable"} {
		if err := b.Call(ctx, m, nil, nil); err != nil {
			return err
		}
	}
	if err := b.Call(ctx, "Emulation.setDeviceMetricsOverride", map[string]interface{}{
		"width": width, "height": height, "deviceScaleFactor": 1, "mobile": false,
	}, nil); err != nil {
		return err
	}
	var nav struct {
		ErrorText string `json:"errorText"`
	}
	if err := b.Call(ctx, "Page.navigate", map[string]interface{}{"url": pageURL}, &nav); err != nil {
		return err
	}
	if nav.ErrorText != "" {
		return fmt.Errorf("open %s: %s", pageURL, nav.ErrorText)
	}
	select {
	case <-b.loadFired:
	case <-ctx.Done():
		return fmt.Errorf("page did not load: %v", ctx.Err())
	}
	return b.settle(ctx)
}

// settleScript returns a fingerprint of all documents (element counts, iframes' too) once their
// web fonts are ready.
const settleScript = `(async () => {
  const docs = [];
  const walk = (d) => { docs.push(d); for (const f of d.querySelectorAll('iframe')) { try { if (f.contentDocument) walk(f.contentDocument); } catch (e) {} } };
  walk(document);
  await Promise.all(docs.map((d) => d.fonts ? d.fonts.ready : null));
  return docs.map((d) => d.readyState + ':' + d.getElementsByTagName('*').length).join('|');
})()`

const (
	quietNetwork = 500 * time.Millisecond
	stableDOM    = 1000 * time.Millisecond
	stuckNetwork = 5 * time.Second
)

func (b *Browser) settle(ctx context.Context) error {
	last, since := "", time.Now()
	for {
		var fp string
		if err := b.Eval(ctx, settleScript, &fp); err != nil {
			return err
		}
		if fp != last {
			last, since = fp, time.Now()
		}
		quiet := b.inflight.Load() == 0 && time.Since(time.Unix(0, b.lastNet.Load())) >= quietNetwork
		// A request that never ends (a stream, a poll) stops counting once the DOM has been still long enough.
		stable := time.Since(since)
		if (quiet || stable >= stuckNetwork) && stable >= stableDOM && !strings.Contains(fp, "loading") {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("page did not settle (network or DOM kept changing): %v", ctx.Err())
		case <-time.After(150 * time.Millisecond):
		}
	}
}

// Screenshot captures the document as PNG at the given size — the whole page, beyond the
// viewport when it is taller (the reference picture of a conversion).
func (b *Browser) Screenshot(ctx context.Context, width, height int) ([]byte, error) {
	return b.ScreenshotAt(ctx, 0, 0, width, height)
}

// ScreenshotAt captures a clip of the document as PNG — a board frame's reference.
func (b *Browser) ScreenshotAt(ctx context.Context, x, y, width, height int) ([]byte, error) {
	var res struct {
		Data string `json:"data"`
	}
	err := b.Call(ctx, "Page.captureScreenshot", map[string]interface{}{
		"format":                "png",
		"clip":                  map[string]interface{}{"x": x, "y": y, "width": width, "height": height, "scale": 1},
		"captureBeyondViewport": true,
	}, &res)
	if err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(res.Data)
}

// fileURL turns a path on disk into a file:// URL the browser opens.
func fileURL(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
	if !strings.HasPrefix(u.Path, "/") {
		u.Path = "/" + u.Path
	}
	return u.String()
}

// Close shuts the browser down and removes its profile, whatever state it is in.
func (b *Browser) Close() {
	if b.conn != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		b.Call(ctx, "Browser.close", nil, nil)
		cancel()
		b.conn.Close(websocket.StatusNormalClosure, "")
	}
	select {
	case <-b.exited:
	case <-time.After(3 * time.Second):
		if b.cmd.Process != nil {
			b.cmd.Process.Kill()
		}
		<-b.exited
	}
	// The browser's child processes may hold profile files a moment longer on Windows.
	for i := 0; i < 20; i++ {
		if os.RemoveAll(b.profile) == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}
