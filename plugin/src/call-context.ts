// Call context — per-use_figma-call state shared by the exec runtime, polyfills and $fig:
// output files, console lines, warnings, whether the document changed, pending async
// follow-ups, and what was preloaded for sync APIs that dynamic-page forbids.

export type OutputFile = { name: string; mimeType: string; base64?: string; text?: string };

export type CallContext = {
  // Keyed by file name: a second write under the same name replaces the first.
  files: Map<string, OutputFile>;
  logs: string[];
  warnings: string[];
  mutated: boolean;
  placeholders: Set<SceneNode>;
  // Async follow-ups of sync APIs (style ids, variable bindings), awaited before the call ends.
  pending: Promise<void>[];
  // Preloaded by id literals found in the code — $fig.get and planNode.node read them synchronously.
  nodes: Map<string, BaseNode>;
  // Instance id → main component (or null), for [mainComponent=…] selectors.
  mainComponents: Map<string, ComponentNode | null>;
  styles: BaseStyle[] | null;
  collections: VariableCollection[] | null;
  variables: Variable[] | null;
};

export const newCallContext = (): CallContext => ({
  files: new Map(),
  logs: [],
  warnings: [],
  mutated: false,
  placeholders: new Set(),
  pending: [],
  nodes: new Map(),
  mainComponents: new Map(),
  styles: null,
  collections: null,
  variables: null,
});

let current: CallContext | null = null;

export const getCallContext = () => current;
export const setCallContext = (ctx: CallContext | null) => {
  current = ctx;
};

export const markMutated = () => {
  if (current) current.mutated = true;
};

// Runs follow-up work now; inside a call its failure fails the call, outside it is logged.
export const deferWork = (work: () => Promise<void>) => {
  const p = work();
  if (current) {
    current.pending.push(p);
    p.catch(() => {}); // reported by settlePending
  } else {
    p.catch((err) => console.error(err));
  }
};

// Waits for every follow-up, including ones queued while waiting; throws the first failure.
export const settlePending = async (ctx: CallContext) => {
  while (ctx.pending.length) {
    const batch = ctx.pending.splice(0, ctx.pending.length);
    const results = await Promise.all(batch.map((p) => p.then(() => null, (err) => err || new Error("failed"))));
    const failure = results.find((r) => r !== null);
    if (failure) throw failure;
  }
};

const MIME_BY_EXT: Record<string, string> = {
  png: "image/png",
  jpg: "image/jpeg",
  jpeg: "image/jpeg",
  gif: "image/gif",
  webp: "image/webp",
  svg: "image/svg+xml",
  pdf: "application/pdf",
  json: "application/json",
  txt: "text/plain",
  md: "text/markdown",
  html: "text/html",
  css: "text/css",
};

export const mimeTypeFor = (name: string, data: Uint8Array | string) => {
  const ext = name.split(".").pop()!.toLowerCase();
  return MIME_BY_EXT[ext] || (typeof data === "string" ? "text/plain" : "application/octet-stream");
};

// figma.io.write — outside a use_figma call there is nowhere to write to.
export const writeOutput = (name: string, data: Uint8Array | string) => {
  if (!current) throw new Error("figma.io.write is only available inside use_figma");
  if (typeof name !== "string" || name === "") throw new Error("figma.io.write: path must be a non-empty string");
  if (typeof data !== "string" && !(data instanceof Uint8Array))
    throw new Error("figma.io.write: data must be a Uint8Array or a string");
  const mimeType = mimeTypeFor(name, data);
  const file: OutputFile =
    typeof data === "string" ? { name, mimeType, text: data } : { name, mimeType, base64: figma.base64Encode(data) };
  current.files.set(name, file);
};
