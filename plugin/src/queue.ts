// The queue that runs writes and scripts one at a time, and the log of recent calls the plugin
// window shows. No figma.* here: the clock is injected, so both are tested with stub time.

export interface CallInfo {
  type: string;
  requestId: string;
  // The server's timeout for this request; 0 or missing (an older server) — never stuck.
  timeoutMs?: number;
}

export interface CurrentCall extends CallInfo {
  startedAt: number;
  // When the call last showed life: its start or its latest progress update.
  activeAt?: number;
}

export interface FinishedCall {
  type: string;
  requestId: string;
  durationMs: number;
  ok: boolean;
  error?: string;
}

export interface QueueSnapshot {
  current: CurrentCall | null;
  waiting: number;
  stuck: boolean;
}

export const RECENT_CALLS = 5;

const seconds = (ms: number) => Math.round(ms / 1000);

export const stuckMessage = (current: CurrentCall, now: number): string =>
  `The plugin is still busy with ${current.type}, which has run for ${seconds(now - current.startedAt)}s and has gone ` +
  `past its ${seconds(current.timeoutMs)}s timeout, so it is probably stuck. Ask the user to press Stop in the Figma MCP Go ` +
  "plugin window, then call again.";

export const ABANDONED_MESSAGE =
  "Stopped in the Figma MCP Go plugin window; the abandoned call may still change the file — read the canvas before calling again.";

export const STOPPED_MESSAGE ="Cancelled: the queue was stopped in the Figma MCP Go plugin window. Call again.";

interface QueueEntry {
  call: CallInfo;
  job: () => Promise<unknown>;
  resolve: (value: unknown) => void;
  reject: (reason: unknown) => void;
}

export interface QueueOptions {
  now?: () => number;
  onChange?: () => void;
}

export class CallQueue {
  private current: CurrentCall | null = null;
  private currentEntry: QueueEntry | null = null;
  private waiting: QueueEntry[] = [];
  // Bumped by reset(): a job of an older generation no longer moves the queue when it ends.
  private generation = 0;
  private now: () => number;
  private onChange: () => void;

  constructor(options: QueueOptions = {}) {
    this.now = options.now ?? Date.now;
    this.onChange = options.onChange ?? (() => {});
  }

  // The current call has outlived its timeout: the server gave up on it and it may never end.
  isStuck(): boolean {
    const c = this.current;
    return !!c && !!c.timeoutMs && c.timeoutMs > 0 && this.now() - (c.activeAt ?? c.startedAt) > c.timeoutMs;
  }

  // A progress update of the current call: the server restarts its timeout, at least minTimeoutMs.
  touch(requestId: string, minTimeoutMs = 0): void {
    const c = this.current;
    if (!c || c.requestId !== requestId) return;
    c.activeAt = this.now();
    if (c.timeoutMs) c.timeoutMs = Math.max(c.timeoutMs, minTimeoutMs);
  }

  // Runs job after the calls ahead of it; refuses at once while the current call is stuck.
  run<T>(call: CallInfo, job: () => Promise<T>): Promise<T> {
    if (this.isStuck()) return Promise.reject(new Error(stuckMessage(this.current, this.now())));
    return new Promise<T>((resolve, reject) => {
      this.waiting.push({ call, job, resolve, reject });
      this.next();
      this.onChange();
    });
  }

  // Stop in the plugin window: abandons the current call — it fails at once, though its script may
  // still change the file — and cancels the waiting ones, which the server has likely given up on too.
  reset(): void {
    this.generation++;
    const abandoned = this.currentEntry;
    this.current = null;
    this.currentEntry = null;
    if (abandoned) abandoned.reject(new Error(ABANDONED_MESSAGE));
    const cancelled = this.waiting;
    this.waiting = [];
    for (const entry of cancelled) entry.reject(new Error(STOPPED_MESSAGE));
    this.onChange();
  }

  snapshot(): QueueSnapshot {
    return {
      current: this.current ? { ...this.current } : null,
      waiting: this.waiting.length,
      stuck: this.isStuck(),
    };
  }

  private next(): void {
    if (this.current || this.waiting.length === 0) return;
    const entry = this.waiting.shift();
    const generation = this.generation;
    this.current = { ...entry.call, startedAt: this.now() };
    this.currentEntry = entry;
    let run: Promise<unknown>;
    try {
      run = Promise.resolve(entry.job());
    } catch (err) {
      run = Promise.reject(err);
    }
    run
      .then(entry.resolve, entry.reject)
      .then(() => {
        if (generation !== this.generation) return;
        this.current = null;
        this.currentEntry = null;
        this.next();
        this.onChange();
      });
  }
}

// Calls in flight and the last few finished ones, for the plugin window.
export class CallLog {
  private inflight = new Map<string, CurrentCall>();
  private finished: FinishedCall[] = [];
  private now: () => number;

  constructor(now: () => number = Date.now) {
    this.now = now;
  }

  begin(call: CallInfo): void {
    this.inflight.set(call.requestId, { ...call, startedAt: this.now() });
  }

  end(requestId: string, error?: string): void {
    const call = this.inflight.get(requestId);
    if (!call) return;
    this.inflight.delete(requestId);
    const done: FinishedCall = { type: call.type, requestId, durationMs: this.now() - call.startedAt, ok: !error };
    if (error) done.error = error;
    this.finished = [done, ...this.finished].slice(0, RECENT_CALLS);
  }

  // The oldest call still in flight.
  oldest(): CurrentCall | null {
    for (const call of this.inflight.values()) return { ...call };
    return null;
  }

  recent(): FinishedCall[] {
    return this.finished.slice();
  }
}
