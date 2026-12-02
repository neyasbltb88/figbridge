<script lang="ts">
  import { onMount } from "svelte";
  import iconSvg from "../../assets/icon.svg?raw";

  type Call = { type: string; requestId: string; startedAt: number; activeAt?: number; timeoutMs?: number };
  type Finished = { type: string; durationMs: number; ok: boolean; error?: string };

  // "taken": another Figma file's plugin took the connection over — no reconnecting on our own.
  let status: "connecting" | "connected" | "disconnected" | "taken" = "connecting";
  let fileName = "—";
  let selectionCount = 0;
  let execEnabled = true;
  let serverVersion: string | null = null;
  const pluginVersion = __PLUGIN_VERSION__;

  let current: Call | null = null;
  let oldest: Call | null = null;
  let waiting = 0;
  let recent: Finished[] = [];
  let now = Date.now();

  const WS_URL = "ws://localhost:1994/ws";
  const RECONNECT_DELAY_MS = 1500;
  // The server closes a connection another plugin took over with this code.
  const CLOSE_REPLACED = 4001;

  let socket: WebSocket | null = null;
  let reconnectTimer: ReturnType<typeof setTimeout> | null = null;

  const post = (pluginMessage: any) => parent.postMessage({ pluginMessage }, "*");

  function scheduleReconnect() {
    if (reconnectTimer !== null) return;
    reconnectTimer = setTimeout(() => {
      reconnectTimer = null;
      connect();
    }, RECONNECT_DELAY_MS);
  }

  function connect() {
    if (reconnectTimer !== null) {
      clearTimeout(reconnectTimer);
      reconnectTimer = null;
    }
    const previous = socket;
    socket = null;
    if (previous) previous.close();
    // A retry while the server is down stays "disconnected", so the badge and the hint do not flicker.
    if (status !== "disconnected") status = "connecting";
    const ws = new WebSocket(WS_URL);
    socket = ws;

    ws.onopen = () => {
      if (socket !== ws) return;
      status = "connected";
      post({ type: "ui-ready" });
    };

    ws.onclose = (event) => {
      if (socket !== ws) return;
      socket = null;
      serverVersion = null;
      if (event.code === CLOSE_REPLACED) {
        status = "taken";
        return;
      }
      status = "disconnected";
      scheduleReconnect();
    };

    ws.onmessage = (event) => {
      let payload: any;
      try {
        payload = JSON.parse(event.data);
      } catch {
        return; // ignore malformed frames
      }
      // The server's greeting: answer with this build; a request carries a requestId.
      if (payload && payload.type === "hello" && !("requestId" in payload)) {
        serverVersion = typeof payload.version === "string" ? payload.version : "";
        ws.send(JSON.stringify({ type: "hello", version: pluginVersion }));
        return;
      }
      post({ type: "server-request", payload });
    };
  }

  function handleMessage(event: MessageEvent) {
    const msg = event.data?.pluginMessage;
    if (!msg) return;

    if (msg.type === "plugin-status") {
      fileName = msg.payload.fileName;
      selectionCount = msg.payload.selectionCount;
      execEnabled = msg.payload.execEnabled !== false;
      return;
    }

    if (msg.type === "queue-status") {
      current = msg.payload.current;
      oldest = msg.payload.oldest;
      waiting = msg.payload.waiting || 0;
      recent = msg.payload.recent || [];
      now = Date.now();
      return;
    }

    if ("requestId" in msg && socket?.readyState === WebSocket.OPEN) {
      socket.send(JSON.stringify(msg));
    }
  }

  function toggleExec(event: Event) {
    execEnabled = (event.currentTarget as HTMLInputElement).checked;
    post({ type: "set-exec-enabled", enabled: execEnabled });
  }

  function stopQueue() {
    post({ type: "reset-queue" });
  }

  const formatDuration = (ms: number) => (ms < 1000 ? `${ms} ms` : `${(ms / 1000).toFixed(1)} s`);

  $: running = current ?? oldest;
  $: runningSeconds = running ? Math.max(0, Math.round((now - running.startedAt) / 1000)) : 0;
  // Mirrors CallQueue.isStuck: the queued call went past the server's timeout without a sign of life.
  $: stuck =
    !!current && !!current.timeoutMs && now - (current.activeAt ?? current.startedAt) > current.timeoutMs;
  $: versionMismatch = serverVersion !== null && serverVersion !== pluginVersion;

  onMount(() => {
    window.addEventListener("message", handleMessage);
    connect();
    const clock = setInterval(() => (now = Date.now()), 1000);

    return () => {
      window.removeEventListener("message", handleMessage);
      clearInterval(clock);
      if (reconnectTimer !== null) clearTimeout(reconnectTimer);
      const ws = socket;
      socket = null;
      if (ws) ws.close();
    };
  });
</script>

<div class="container">
  <div class="header">
    <div class="brand">
      <span class="brand-icon" aria-hidden="true">{@html iconSvg}</span>
      <span class="brand-title">Figma MCP Go</span>
    </div>
    <div class="badge {status}">
      <span class="dot"></span>
      <span>
        {status === "connected" ? "Connected" : status === "taken" ? "Taken over" : status === "connecting" ? "Connecting" : "Disconnected"}
      </span>
    </div>
  </div>

  {#if status === "taken"}
    <div class="notice">
      <span>Another Figma file took over the connection.</span>
      <button class="primary" on:click={connect}>Reconnect</button>
    </div>
  {:else if status === "disconnected"}
    <div class="notice">
      <span>No figma-mcp-go server on localhost:1994. Start your MCP client (Claude Code, Cursor, …) with figma-mcp-go — the plugin connects by itself.</span>
    </div>
  {/if}

  {#if versionMismatch}
    <div class="notice warning">
      Plugin {pluginVersion} and server {serverVersion || "(older build)"} differ: update the plugin to the server's version.
    </div>
  {/if}

  <div class="info-section">
    <div class="info-row">
      <span class="info-label">File</span>
      <span class="info-value">{fileName}</span>
    </div>
    <div class="info-row">
      <span class="info-label">Selection</span>
      <span class="info-value">{selectionCount} node(s)</span>
    </div>
    <label class="info-row toggle" title="Lets AI tools run Plugin API scripts through use_figma">
      <span class="info-label">Allow code execution</span>
      <input type="checkbox" checked={execEnabled} on:change={toggleExec} />
    </label>
    <div class="info-row">
      <span class="info-label">Versions</span>
      <span class="info-value small">plugin {pluginVersion} · server {serverVersion ?? "—"}</span>
    </div>
  </div>

  <div class="calls">
    {#if running}
      <div class="running" class:stuck>
        <span>running {running.type}, {runningSeconds} s{waiting ? ` (+${waiting} queued)` : ""}</span>
        {#if stuck}
          <button class="danger" on:click={stopQueue} title="Free the queue; the abandoned call may still change the file">Stop</button>
        {/if}
      </div>
      {#if stuck}
        <div class="hint">Past its timeout. Stop frees the queue for the next calls; the abandoned one may still change the file.</div>
      {/if}
    {/if}
    {#each recent as call}
      <div class="call" title={call.error || ""}>
        <span class="mark" class:failed={!call.ok}>{call.ok ? "✓" : "✕"}</span>
        <span class="call-type">{call.type}</span>
        <span class="call-time">{formatDuration(call.durationMs)}</span>
      </div>
    {/each}
    {#if !running && recent.length === 0}
      <div class="hint">No calls yet.</div>
    {/if}
  </div>

  <div class="footer">
    <a class="author" href="https://github.com/vkhanhqui/figma-mcp-go" target="_blank">
      <img src="https://avatars.githubusercontent.com/u/64468109?v=4" alt="avatar" />
      vkhanhqui
    </a>
  </div>
</div>

<style>
  /* Figma's theme (themeColors: true) sets the --figma-color-* variables; the fallbacks are its dark theme. */
  :global(*) {
    box-sizing: border-box;
    margin: 0;
    padding: 0;
  }

  :global(body) {
    font-family: Inter, -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif;
    font-size: 11px;
    background: var(--figma-color-bg, #2c2c2c);
    color: var(--figma-color-text, #ffffff);
    height: 100vh;
  }

  .container {
    display: flex;
    flex-direction: column;
    height: 100%;
    padding: 12px 16px;
    gap: 10px;
  }

  .header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding-bottom: 8px;
    border-bottom: 1px solid var(--figma-color-border, #444444);
  }

  .brand {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .brand-icon {
    width: 24px;
    height: 24px;
    border-radius: 6px;
    overflow: hidden;
    flex-shrink: 0;
  }

  .brand-icon :global(svg) {
    width: 100%;
    height: 100%;
    display: block;
  }

  .brand-title {
    font-size: 13px;
    font-weight: 600;
  }

  .badge {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 3px 8px;
    border-radius: 10px;
    font-size: 11px;
    font-weight: 600;
    background: var(--figma-color-bg-danger-tertiary, #4d2a28);
    color: var(--figma-color-text-danger, #f24822);
  }

  .badge.connected {
    background: var(--figma-color-bg-success-tertiary, #1d3b2a);
    color: var(--figma-color-text-success, #14ae5c);
  }

  .badge.connecting,
  .badge.taken {
    background: var(--figma-color-bg-warning-tertiary, #4d3d1a);
    color: var(--figma-color-text-warning, #ffc700);
  }

  .dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: currentColor;
  }

  .notice {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 8px;
    border-radius: 6px;
    background: var(--figma-color-bg-secondary, #383838);
    color: var(--figma-color-text-secondary, #b3b3b3);
    line-height: 1.4;
  }

  .notice.warning {
    background: var(--figma-color-bg-warning-tertiary, #4d3d1a);
    color: var(--figma-color-text, #ffffff);
  }

  .info-section {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .info-row {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 8px;
  }

  .toggle {
    cursor: pointer;
  }

  .toggle input {
    cursor: pointer;
    accent-color: var(--figma-color-bg-brand, #0d99ff);
  }

  .info-label {
    color: var(--figma-color-text-secondary, #b3b3b3);
    flex-shrink: 0;
  }

  .info-value {
    font-weight: 500;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .info-value.small {
    font-weight: 400;
    font-size: 10px;
  }

  .calls {
    display: flex;
    flex-direction: column;
    gap: 3px;
    flex: 1;
    min-height: 0;
    overflow: auto;
    padding-top: 8px;
    border-top: 1px solid var(--figma-color-border, #444444);
  }

  .running {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    font-weight: 500;
    color: var(--figma-color-text-brand, #0d99ff);
  }

  .running.stuck {
    color: var(--figma-color-text-danger, #f24822);
  }

  .hint {
    color: var(--figma-color-text-tertiary, #8c8c8c);
    line-height: 1.4;
  }

  .call {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .mark {
    width: 12px;
    color: var(--figma-color-text-success, #14ae5c);
  }

  .mark.failed {
    color: var(--figma-color-text-danger, #f24822);
  }

  .call-type {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .call-time {
    color: var(--figma-color-text-secondary, #b3b3b3);
    font-variant-numeric: tabular-nums;
  }

  button {
    font: inherit;
    font-weight: 500;
    padding: 4px 10px;
    border-radius: 5px;
    border: none;
    cursor: pointer;
    flex-shrink: 0;
  }

  button.primary {
    background: var(--figma-color-bg-brand, #0d99ff);
    color: var(--figma-color-text-onbrand, #ffffff);
  }

  button.danger {
    background: var(--figma-color-bg-danger, #f24822);
    color: var(--figma-color-text-ondanger, #ffffff);
  }

  .footer {
    display: flex;
    align-items: center;
    padding-top: 8px;
    border-top: 1px solid var(--figma-color-border, #444444);
  }

  .author {
    display: flex;
    align-items: center;
    gap: 6px;
    text-decoration: none;
    color: var(--figma-color-text-secondary, #b3b3b3);
    font-size: 11px;
  }

  .author:hover {
    color: var(--figma-color-text, #ffffff);
  }

  .author img {
    width: 18px;
    height: 18px;
    border-radius: 50%;
  }
</style>
