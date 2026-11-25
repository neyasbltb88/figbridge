// QueryResult — what node.query() returns: an iterable, chainable list of nodes.
// Pure module; `set` delegates to the node's own set() so it shares the polyfill's rules.

import { querySelectorAll, type SelectorEnv } from "./selector.ts";

// Reads a dot-path ("fills.0.type", "absoluteBoundingBox.width") off a value; symbols read as "mixed".
export const readPath = (value: any, path: string): any => {
  let v = value;
  for (const seg of path.split(".")) {
    if (v == null) return undefined;
    try {
      v = v[seg];
    } catch {
      return undefined;
    }
  }
  return typeof v === "symbol" ? "mixed" : v;
};

export class QueryResult<T = any> {
  private readonly nodes: T[];
  private readonly env: SelectorEnv;

  constructor(nodes: T[], env: SelectorEnv = {}) {
    this.nodes = nodes;
    this.env = env;
  }

  get length() {
    return this.nodes.length;
  }

  first(): T | null {
    return this.nodes.length ? this.nodes[0] : null;
  }

  last(): T | null {
    return this.nodes.length ? this.nodes[this.nodes.length - 1] : null;
  }

  toArray(): T[] {
    return this.nodes.slice();
  }

  each(fn: (node: T, index: number) => void) {
    this.nodes.forEach((n, i) => fn(n, i));
    return this;
  }

  map<R>(fn: (node: T, index: number) => R): R[] {
    return this.nodes.map((n, i) => fn(n, i));
  }

  filter(fn: (node: T, index: number) => boolean) {
    return new QueryResult(this.nodes.filter((n, i) => fn(n, i)), this.env);
  }

  values(keys: string[]) {
    if (!Array.isArray(keys)) throw new Error("values() expects an array of keys");
    return this.nodes.map((n) => {
      const row: Record<string, any> = {};
      for (const k of keys) row[k] = readPath(n, k);
      return row;
    });
  }

  set(props: Record<string, any>) {
    for (const n of this.nodes) (n as any).set(props);
    return this;
  }

  // Matches inside every node of this result, without duplicates, in result order.
  query(selector: string) {
    const seen = new Set<any>();
    const out: any[] = [];
    for (const n of this.nodes) {
      for (const m of querySelectorAll(n as any, selector, this.env)) {
        if (!seen.has(m)) {
          seen.add(m);
          out.push(m);
        }
      }
    }
    return new QueryResult(out, this.env);
  }

  [Symbol.iterator]() {
    return this.nodes[Symbol.iterator]();
  }

  toJSON() {
    return this.nodes;
  }
}

// node.tree() — an indented outline of the subtree, one node per line.
export type TreeOptions = { maxDepth?: number; maxChildren?: number; fields?: string[] };

const formatValue = (v: any): string => {
  if (v === undefined) return "undefined";
  if (typeof v === "number") return String(Math.round(v * 100) / 100);
  if (typeof v === "string") return JSON.stringify(v);
  try {
    return JSON.stringify(v, (_k, x) => (typeof x === "symbol" ? "mixed" : x));
  } catch {
    return String(v);
  }
};

export const renderTree = (root: any, options: TreeOptions = {}) => {
  const maxDepth = options.maxDepth != null ? options.maxDepth : 6;
  const maxChildren = options.maxChildren != null ? options.maxChildren : 50;
  const fields = options.fields || [];
  const lines: string[] = [];
  const line = (node: any, depth: number) => {
    let text = `${"  ".repeat(depth)}${node.type} "${node.name}" ${node.id}`;
    if (typeof node.width === "number" && typeof node.height === "number")
      text += ` ${formatValue(node.width)}x${formatValue(node.height)}`;
    for (const f of fields) text += ` ${f}=${formatValue(readPath(node, f))}`;
    lines.push(text);
  };
  const walk = (node: any, depth: number) => {
    line(node, depth);
    const kids = node.children;
    if (!kids || kids.length === 0) return;
    if (depth >= maxDepth) {
      lines.push(`${"  ".repeat(depth + 1)}… ${kids.length} children (maxDepth ${maxDepth})`);
      return;
    }
    const shown = Math.min(kids.length, maxChildren);
    for (let i = 0; i < shown; i++) walk(kids[i], depth + 1);
    if (kids.length > shown) lines.push(`${"  ".repeat(depth + 1)}… ${kids.length - shown} more`);
  };
  walk(root, 0);
  return lines.join("\n");
};
