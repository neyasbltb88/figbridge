// Progress of a long typed request (create_tree of a whole page). Each progress_update extends the
// server's timeout, so one goes out at most every PROGRESS_INTERVAL_MS and only when the count of
// built nodes has grown: a build that stopped moving still times out.

export const PROGRESS_INTERVAL_MS = 5000;

type Post = (message: { type: "progress_update"; requestId: string; progress: number; message: string }) => void;

interface Active {
  requestId: string;
  post: Post;
  now: () => number;
  lastAt: number;
  lastCount: number;
}

let active: Active | null = null;

export const beginProgress = (requestId: string, post: Post, now: () => number = Date.now): void => {
  active = { requestId, post, now, lastAt: now(), lastCount: 0 };
};

// Ends the request's progress; a later request's progress is left alone.
export const endProgress = (requestId?: string): void => {
  if (!active || (requestId !== undefined && active.requestId !== requestId)) return;
  active = null;
};

// Reports count built nodes (of total, when known); true when an update went out.
export const tickProgress = (count: number, message: string, total = 0): boolean => {
  const a = active;
  if (!a || count <= a.lastCount) return false;
  const t = a.now();
  if (t - a.lastAt < PROGRESS_INTERVAL_MS) return false;
  a.lastAt = t;
  a.lastCount = count;
  // The server reads progress > 0 as an update; 100 would read as done.
  const progress = total > 0 ? Math.min(99, Math.max(1, Math.round((count / total) * 100))) : 1;
  a.post({ type: "progress_update", requestId: a.requestId, progress, message });
  return true;
};

// Lets the plugin's message queue run, so a progress update leaves during a long build.
export const yieldToUI = (): Promise<void> => new Promise((resolve) => setTimeout(resolve, 0));
