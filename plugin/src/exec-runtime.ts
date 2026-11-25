// Exec runtime — runs model-written Plugin API code for the use_figma tool.
// The code is plain JS with top-level await/return, wrapped into an async function.
// Images written through figma.io.write / node.screenshot() travel back in the response.

import { getCallContext, newCallContext, setCallContext, settlePending, type CallContext } from "./call-context";
import { installPolyfills, makeFigmaProxy } from "./runtime-polyfills";
import { createFig } from "./fig-builder";
import { mayMutateBefore } from "./mutation-scan";

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

const ID_LITERAL_RE = /\bI?\d+:\d+(?:;I?\d+:\d+)*/g;
const MAX_PRELOADED_IDS = 500;
const MAX_PRELOADED_INSTANCES = 3000;

// Sync APIs the scripts expect ($fig.get, getStyle, getVar, [mainComponent=…]) are async under
// dynamic-page, so whatever the code text refers to is loaded up front.
const preload = async (ctx: CallContext, code: string) => {
  const ids = Array.from(new Set(code.match(ID_LITERAL_RE) || [])).slice(0, MAX_PRELOADED_IDS);
  await Promise.all(
    ids.map(async (id) => {
      try {
        ctx.nodes.set(id, await figma.getNodeByIdAsync(id));
      } catch {
        ctx.nodes.set(id, null);
      }
    }),
  );
  const jobs: Promise<void>[] = [];
  if (/getStyle(ById)?\s*\(|getLocal\w*Styles\s*\(/.test(code))
    jobs.push(
      (async () => {
        const lists = await Promise.all([
          figma.getLocalPaintStylesAsync(),
          figma.getLocalTextStylesAsync(),
          figma.getLocalEffectStylesAsync(),
          figma.getLocalGridStylesAsync(),
        ]);
        ctx.styles = ([] as BaseStyle[]).concat(...lists);
      })(),
    );
  if (/get(Var|VarCollection)\s*\(/.test(code))
    jobs.push(
      (async () => {
        ctx.collections = await figma.variables.getLocalVariableCollectionsAsync();
        ctx.variables = await figma.variables.getLocalVariablesAsync();
      })(),
    );
  if (/mainComponent/.test(code))
    jobs.push(
      (async () => {
        const instances = figma.currentPage.findAllWithCriteria({ types: ["INSTANCE"] }).slice(0, MAX_PRELOADED_INSTANCES);
        await Promise.all(
          instances.map(async (inst) => {
            ctx.mainComponents.set(inst.id, await inst.getMainComponentAsync().catch(() => null));
          }),
        );
      })(),
    );
  await Promise.all(jobs);
};

// Built from a string so the bundler cannot lower `async` and hand us a plain Function.
const getAsyncFunction = (): any =>
  new Function("return Object.getPrototypeOf(async function () {}).constructor")();

let asyncFunctionCtor: any = null;

export const compileUserCode = (code: string) => {
  if (!asyncFunctionCtor) asyncFunctionCtor = getAsyncFunction();
  return new asyncFunctionCtor("figma", "$fig", "console", code);
};

// Converts a script's return value into plain JSON: nodes become {id, name, type},
// figma.mixed becomes "mixed", bytes become their length, cycles are cut.
export const toPlainJSON = (value: any, seen = new Set<any>()): any => {
  if (value === undefined || typeof value === "function") return undefined;
  if (typeof value === "symbol") return "mixed";
  if (value === null || typeof value !== "object") {
    if (typeof value === "number" && !isFinite(value)) return null;
    return value;
  }
  if (seen.has(value)) return "[Circular]";
  if (value instanceof Uint8Array) return `[Uint8Array ${value.length} bytes]`;
  if (typeof value.toJSON === "function" && !("id" in value && "type" in value)) {
    return toPlainJSON(value.toJSON(), seen);
  }
  // Scene nodes, styles, $fig plan handles.
  if (typeof value.id === "string" && typeof value.type === "string" && "name" in value) {
    return { id: value.id, name: value.name, type: value.type };
  }
  // Variables and collections have no `type`, and their fields are prototype accessors.
  if (typeof value.id === "string" && "name" in value && typeof value.resolvedType === "string") {
    return { id: value.id, name: value.name, type: "VARIABLE", resolvedType: value.resolvedType };
  }
  if (typeof value.id === "string" && "name" in value && Array.isArray(value.modes)) {
    return { id: value.id, name: value.name, type: "VARIABLE_COLLECTION", modes: toPlainJSON(value.modes, seen) };
  }
  seen.add(value);
  try {
    if (Array.isArray(value)) return value.map((v) => {
      const out = toPlainJSON(v, seen);
      return out === undefined ? null : out;
    });
    if (typeof value[Symbol.iterator] === "function" && !(value instanceof Map)) {
      return Array.from(value as Iterable<any>).map((v) => toPlainJSON(v, seen));
    }
    const entries: [string, any][] = value instanceof Map
      ? Array.from(value.entries()).map(([k, v]) => [String(k), v])
      : Object.keys(value).map((k) => [k, value[k]]);
    const out: any = {};
    for (const [k, v] of entries) {
      const plain = toPlainJSON(v, seen);
      if (plain !== undefined) out[k] = plain;
    }
    return out;
  } finally {
    seen.delete(value);
  }
};

const formatLogArg = (v: any) => {
  if (typeof v === "string") return v;
  try {
    return JSON.stringify(toPlainJSON(v));
  } catch {
    return String(v);
  }
};

const makeConsole = (ctx: CallContext) => {
  const log = (level: string) => (...args: any[]) => {
    if (ctx.logs.length >= 200) return;
    const line = args.map(formatLogArg).join(" ");
    ctx.logs.push(level === "log" ? line : `[${level}] ${line}`);
  };
  return { log: log("log"), info: log("info"), warn: log("warn"), error: log("error"), debug: log("debug") };
};

// Tracks whether the document changed during a call: nodechange on every page the
// script touches (documentchange would need loadAllPagesAsync under dynamic-page),
// plus stylechange, plus the runtime's own mutation marks.
const watchMutations = (ctx: CallContext) => {
  const pages = new Set<PageNode>();
  const onChange = () => {
    ctx.mutated = true;
  };
  const watchPage = (page: PageNode) => {
    if (pages.has(page)) return;
    pages.add(page);
    page.on("nodechange", onChange);
  };
  watchPage(figma.currentPage);
  figma.on("stylechange", onChange);
  const onPage = () => watchPage(figma.currentPage);
  figma.on("currentpagechange", onPage);
  return () => {
    pages.forEach((p) => p.off("nodechange", onChange));
    figma.off("stylechange", onChange);
    figma.off("currentpagechange", onPage);
  };
};

// The AsyncFunction source starts with two header lines before the script body.
const WRAPPER_LINES = 2;

// Script line the error was thrown at, when the stack says so.
const errorLine = (err: any): { line: number; column: string } | null => {
  const at = err && typeof err.stack === "string" ? /<input>:(\d+):(\d+)/.exec(err.stack) : null;
  if (!at) return null;
  const line = Number(at[1]) - WRAPPER_LINES;
  return line > 0 ? { line, column: at[2] } : null;
};

const errorMessage = (err: any) => {
  if (!err || typeof err.message !== "string") return typeof err === "string" ? err : formatLogArg(err);
  const at = errorLine(err);
  return at ? `${err.message} (script line ${at.line}:${at.column})` : err.message;
};

// Runtime marks and change events first; otherwise judged by where the script failed.
const mayHaveMutated = (ctx: CallContext, code: string, err: any) => {
  if (ctx.mutated) return true;
  const at = errorLine(err);
  return mayMutateBefore(code, at && at.line);
};

// nodechange arrives ~0.5 s after a change; wait a little longer before trusting its absence.
const NODECHANGE_DELAY_MS = 700;

export type ExecResult = {
  ok: boolean;
  result?: any;
  error?: string;
  safeToRetryWithoutCanvasRead?: boolean;
  files: { name: string; mimeType: string; base64?: string; text?: string }[];
  logs: string[];
  warnings: string[];
};

export const runUserCode = async (code: string): Promise<ExecResult> => {
  // The first install creates sample nodes; let their change events pass before watching.
  if (installPolyfills()) await sleep(NODECHANGE_DELAY_MS);
  let fn: any;
  try {
    fn = compileUserCode(code);
  } catch (err) {
    // Not even started: nothing can have changed.
    return { ok: false, error: errorMessage(err), safeToRetryWithoutCanvasRead: true, files: [], logs: [], warnings: [] };
  }
  const ctx = newCallContext();
  const previous = getCallContext();
  setCallContext(ctx);
  const stopWatching = watchMutations(ctx);
  const fig = createFig(ctx);
  try {
    let value: any;
    try {
      await preload(ctx, code);
      value = await fn(makeFigmaProxy(), fig.fig, makeConsole(ctx));
      const done = await fig.flushIfPending();
      if (value === undefined && done) value = done;
      await settlePending(ctx);
    } catch (err) {
      // nodechange is batched — let pending notifications land before judging retry safety.
      if (!ctx.mutated) await sleep(NODECHANGE_DELAY_MS);
      return {
        ok: false,
        error: errorMessage(err),
        safeToRetryWithoutCanvasRead: !mayHaveMutated(ctx, code, err),
        files: collectFiles(ctx),
        logs: ctx.logs,
        warnings: ctx.warnings,
      };
    }
    ctx.placeholders.forEach((node) => {
      if (!node.removed && (node as any).placeholder === true)
        ctx.warnings.push(`placeholder is still true on "${node.name}" (${node.id}) — set it to false when done`);
    });
    return {
      ok: true,
      result: toPlainJSON(value),
      files: collectFiles(ctx),
      logs: ctx.logs,
      warnings: ctx.warnings,
    };
  } finally {
    stopWatching();
    setCallContext(previous);
    figma.commitUndo();
  }
};

const collectFiles = (ctx: CallContext) => Array.from(ctx.files.values());
