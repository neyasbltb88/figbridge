// Runtime polyfills — the use_figma conveniences Figma's own runtime adds over the public
// Plugin API: node.set/query/matches/tree/screenshot/placeholder, page.findPlacement,
// figma.createAutoLayout and figma.io.write. Each is installed only where the API lacks it.
//
// Node prototypes are per type and only reachable through instances, so the first install
// creates and removes one node of each common type; nodes met later through the figma proxy
// patch their prototype on sight. Own properties cannot be added to nodes or to `figma`
// itself, hence prototype accessors and a proxy in front of `figma`. The native accessors
// on those prototypes are non-configurable, so writes through them cannot be intercepted.

import { applyProps, type SetEnv } from "./set-props";
import { matchesSelector, querySelectorAll, type SelectorEnv } from "./selector";
import { QueryResult, renderTree } from "./query-result";
import { deferWork, getCallContext, markMutated, writeOutput } from "./call-context";
import { exportWithTimeout } from "./export-utils";
import { hexToPaint, hexToRgba } from "./color";

const patched = new Set<any>();
// Survives across calls, like Figma's shimmer overlay; ids rather than nodes so no node is kept alive.
const placeholderIds = new Set<string>();

export const variableOfHandle = async (handle: any): Promise<Variable> => {
  if (handle && typeof handle.resolveVariable === "function") return handle.resolveVariable();
  const variable = await figma.variables.getVariableByIdAsync(handle.id);
  if (!variable) throw new Error(`Variable not found: ${handle.id}`);
  return variable;
};

export const figmaSetEnv = (defer: (work: () => Promise<void>) => void = deferWork): SetEnv => ({
  defer,
  styleIdOf: (handle: any) => handle.id,
  variableOf: variableOfHandle,
  hexToPaint,
  hexToRgba,
  bindPaint: (paint, variable) => figma.variables.setBoundVariableForPaint(paint, "color", variable),
  bindEffect: (effect, field, variable) => figma.variables.setBoundVariableForEffect(effect, field as any, variable),
  bindGrid: (grid, field, variable) => figma.variables.setBoundVariableForLayoutGrid(grid, field as any, variable),
  loadFont: (font) => figma.loadFontAsync(font as FontName),
  setVariableMode: async (node, collectionId, modeId) => {
    const col = await figma.variables.getVariableCollectionByIdAsync(collectionId);
    if (!col) throw new Error(`Variable collection not found: ${collectionId}`);
    try {
      node.setExplicitVariableModeForCollection(col, modeId);
    } catch (err: any) {
      const msg = err && err.message ? err.message : String(err);
      if (/plan|starter|limit|mode|upgrade|permission|paid/i.test(msg)) {
        throw new Error(
          `Cannot set variable mode on "${node.name}" for collection "${col.name}": ` +
            `Figma Starter plan limits variable collections to 1 mode (${msg}).`,
        );
      }
      throw new Error(`Cannot set variable mode on "${node.name}" for collection "${col.name}": ${msg}`);
    }
  },
});

export const selectorEnv: SelectorEnv = {
  mainComponentOf: (node: any) => {
    const ctx = getCallContext();
    if (ctx && ctx.mainComponents.has(node.id)) return ctx.mainComponents.get(node.id);
    try {
      return node.mainComponent;
    } catch {
      throw new Error(
        "[mainComponent…] selectors need the instances' main components, which were not preloaded for this node. " +
          "Mention mainComponent in the script text (it triggers the preload) or use await node.getMainComponentAsync().",
      );
    }
  },
};

const round = (v: number) => Math.round(v);

export const screenshotName = (node: any) => {
  const box = node.absoluteBoundingBox || { x: node.x || 0, y: node.y || 0 };
  return `${node.name} (${round(node.width)}x${round(node.height)} at ${round(box.x)},${round(box.y)}).png`;
};

// Default scale 0.5, capped so the larger side stays within 1024 px; an explicit scale lifts the cap.
export const screenshotNode = async (node: any, opts: any, defaultContentsOnly: boolean) => {
  if (!getCallContext()) throw new Error("screenshot() is only available inside use_figma");
  const o = opts || {};
  let scale = o.scale;
  if (scale == null) {
    const largest = Math.max(node.width || 0, node.height || 0);
    scale = largest > 0 ? Math.min(0.5, 1024 / largest) : 0.5;
  }
  const contentsOnly = o.contentsOnly != null ? !!o.contentsOnly : defaultContentsOnly;
  const bytes = await exportWithTimeout(node, {
    format: "PNG",
    contentsOnly,
    constraint: { type: "SCALE", value: scale },
  });
  writeOutput(screenshotName(node), bytes);
};

const NODE_METHODS: Record<string, any> = {
  set(this: any, props: Record<string, any>) {
    markMutated();
    applyProps(this, props, figmaSetEnv());
    return this;
  },
  query(this: any, selector: string) {
    return new QueryResult(querySelectorAll(this, selector, selectorEnv).map(ensurePatched), selectorEnv);
  },
  matches(this: any, selector: string) {
    return matchesSelector(this, selector, selectorEnv);
  },
  tree(this: any, options?: any) {
    return renderTree(this, options || {});
  },
  screenshot(this: any, settings?: any) {
    return screenshotNode(this, settings, true);
  },
};

const PLACEHOLDER = {
  configurable: true,
  get(this: any) {
    return placeholderIds.has(this.id);
  },
  set(this: any, value: any) {
    if (value) {
      placeholderIds.add(this.id);
      const ctx = getCallContext();
      if (ctx) ctx.placeholders.add(this);
    } else {
      placeholderIds.delete(this.id);
    }
  },
};

// Free spot for a new top-level node: right of everything on the page, top-aligned.
function findPlacement(this: PageNode, size: { width: number; height: number }) {
  if (this.id !== figma.currentPage.id) throw new Error("findPlacement() can only be called on the current page");
  if (!size || typeof size.width !== "number" || typeof size.height !== "number")
    throw new Error("findPlacement() expects { width, height }");
  const GAP = 100;
  let right = -Infinity;
  let top = Infinity;
  for (const child of this.children) {
    right = Math.max(right, child.x + child.width);
    top = Math.min(top, child.y);
  }
  if (right === -Infinity) return { x: 0, y: 0, width: size.width, height: size.height };
  return { x: Math.round(right + GAP), y: Math.round(top), width: size.width, height: size.height };
}

const define = (proto: any, key: string, descriptor: PropertyDescriptor) => {
  if (key in proto) return; // Figma's own implementation wins
  Object.defineProperty(proto, key, Object.assign({ configurable: true }, descriptor));
};

const isNode = (v: any) => typeof v.type === "string" && "parent" in v;

export function ensurePatched<T>(node: T): T {
  if (!node || typeof node !== "object") return node;
  const proto = Object.getPrototypeOf(node);
  if (!proto || proto === Object.prototype || patched.has(proto)) return node;
  if (!isNode(node)) return node;
  const type = (node as any).type;
  if (type === "DOCUMENT") return node;
  patched.add(proto);
  for (const key of Object.keys(NODE_METHODS)) define(proto, key, { value: NODE_METHODS[key], writable: true });
  if (type === "PAGE") define(proto, "findPlacement", { value: findPlacement, writable: true });
  else define(proto, "placeholder", PLACEHOLDER);
  return node;
}

const ensureDeep = (value: any): any => {
  if (Array.isArray(value)) value.forEach(ensurePatched);
  else ensurePatched(value);
  return value;
};

// One node of each creatable type, created and removed straight away, to reach the prototypes.
const SAMPLES: (() => any[])[] = [
  () => [figma.createFrame()],
  () => [figma.createRectangle()],
  () => [figma.createEllipse()],
  () => [figma.createPolygon()],
  () => [figma.createStar()],
  () => [figma.createLine()],
  () => [figma.createVector()],
  () => [figma.createText()],
  () => [figma.createSection()],
  () => [figma.createSlice()],
  () => {
    const c = figma.createComponent();
    return [c.createInstance(), c];
  },
  () => {
    const r = figma.createRectangle();
    return [figma.group([r], figma.currentPage)];
  },
  () => {
    const r = figma.createRectangle();
    return [figma.union([r], figma.currentPage)];
  },
  () => {
    const c = figma.createComponent();
    c.name = "Variant=A";
    return [figma.combineAsVariants([c], figma.currentPage)];
  },
];

let installed = false;

// Returns true when it had to create sample nodes (their change events are still in flight).
export const installPolyfills = () => {
  ensurePatched(figma.currentPage);
  if (installed) {
    if (samplesFailed) patchByWalking();
    return false;
  }
  installed = true;
  let created = 0;
  for (const make of SAMPLES) {
    let made: any[] = [];
    try {
      made = make();
      made.forEach(ensurePatched);
      created += made.length;
    } catch {
      // Not creatable here (e.g. Dev Mode)
    }
    for (const n of made) {
      try {
        if (!n.removed) n.remove();
      } catch {
        // already gone with its parent
      }
    }
  }
  if (created === 0) {
    samplesFailed = true;
    patchByWalking();
  }
  return created > 0;
};

// Where nodes cannot be created (Dev Mode), prototypes are reached by walking the current page —
// children/parent/findAll return nodes past the figma proxy, so on-sight patching misses them.
let samplesFailed = false;
const walkedPages = new Set<string>();
const MAX_WALKED_NODES = 5000;

const patchByWalking = () => {
  const page = figma.currentPage;
  if (walkedPages.has(page.id)) return;
  walkedPages.add(page.id);
  let seen = 0;
  const walk = (n: any) => {
    if (seen++ >= MAX_WALKED_NODES) return;
    ensurePatched(n);
    if ("children" in n) for (const c of n.children) walk(c);
  };
  walk(page);
};

// figma.createAutoLayout(direction?, props?) — props may also come first.
const createAutoLayout = (a?: any, b?: any) => {
  let direction = "HORIZONTAL";
  let props = b;
  if (typeof a === "string") direction = a.toUpperCase();
  else props = a;
  if (direction !== "HORIZONTAL" && direction !== "VERTICAL")
    throw new Error(`createAutoLayout: direction must be "HORIZONTAL" or "VERTICAL", got "${a}"`);
  markMutated();
  const frame = ensurePatched(figma.createFrame());
  frame.layoutMode = direction as any;
  frame.primaryAxisSizingMode = "AUTO";
  frame.counterAxisSizingMode = "AUTO";
  if (props) applyProps(frame, props, figmaSetEnv());
  return frame;
};

const io = Object.freeze({ write: writeOutput });


// figma-level calls that change the document; setCurrentPageAsync and the pure
// setBoundVariableFor* helpers do not.
const FIGMA_MUTATING = /^(create|group|ungroup|union|subtract|intersect|exclude|flatten|combineAsVariants|import|transformGroup|moveNodes)/;
const VARIABLES_MUTATING = /^(create|import)/;

// A proxy over an empty target — proxying `figma` itself breaks on its non-configurable
// properties. Functions are bound to the real object, note mutations, and patch the nodes they
// return. `additions` fill in what the API lacks; `overrides` replace what it has.
const apiProxy = (target: any, mutating: RegExp, additions: Record<string, any>, overrides: Record<string, any>) => {
  const bound = new Map<PropertyKey, any>();
  return new Proxy({} as any, {
    get(_t, key) {
      if (typeof key === "string") {
        if (key in overrides) return overrides[key];
        if (key in additions && !(key in target)) return additions[key];
      }
      const value = target[key];
      if (typeof value !== "function") return ensureDeep(value);
      let fn = bound.get(key);
      if (!fn) {
        const marks = typeof key === "string" && mutating.test(key);
        fn = (...args: any[]) => {
          if (marks) markMutated();
          const out = value.apply(target, args);
          return out && typeof out.then === "function" ? out.then(ensureDeep) : ensureDeep(out);
        };
        bound.set(key, fn);
      }
      return fn;
    },
    set(_t, key, value) {
      target[key] = value;
      return true;
    },
    has(_t, key) {
      return (typeof key === "string" && (key in additions || key in overrides)) || key in target;
    },
  });
};

// Sync lookups the skills still use; under dynamic-page Figma only has the *Async forms, so
// they answer from what the call preloaded (id literals in the script, local styles).
const preloadedNode = (id: string) => {
  const ctx = getCallContext();
  const node = ctx && ctx.nodes.has(id) ? ctx.nodes.get(id) : undefined;
  if (node === undefined)
    throw new Error(
      `figma.getNodeById("${id}"): this plugin loads pages on demand, so only ids written literally in the script resolve synchronously — use await figma.getNodeByIdAsync(id)`,
    );
  return node ? ensurePatched(node) : null;
};

const preloadedStyles = (type: StyleType | null, sync: string) => () => {
  const ctx = getCallContext();
  if (!ctx || !ctx.styles) throw new Error(`figma.${sync}() is unavailable here — use await figma.${sync}Async()`);
  return ctx.styles.filter((st) => type === null || st.type === type);
};

const preloadedStyle = (id: string) => {
  const ctx = getCallContext();
  if (!ctx || !ctx.styles) throw new Error("figma.getStyleById() is unavailable here — use await figma.getStyleByIdAsync(id)");
  return ctx.styles.find((st) => st.id === id) || null;
};

// The plugin window carries the server connection: replacing it, closing it or taking over its
// messages would cut the plugin off from the server.
const UI_BLOCKED = "figma.showUI / figma.ui are not available in use_figma: the plugin window carries the server connection";
const blockedUi = new Proxy({} as any, {
  get() {
    throw new Error(UI_BLOCKED);
  },
  set() {
    throw new Error(UI_BLOCKED);
  },
});

// What the script sees as `figma`: the real API plus the conveniences.
export const makeFigmaProxy = (): PluginAPI =>
  apiProxy(
    figma,
    FIGMA_MUTATING,
    { createAutoLayout, io },
    {
      closePlugin: () => {
        throw new Error("figma.closePlugin() is not available in use_figma: the script ends on its own");
      },
      showUI: () => {
        throw new Error(UI_BLOCKED);
      },
      ui: blockedUi,
      getNodeById: preloadedNode,
      getStyleById: preloadedStyle,
      getLocalPaintStyles: preloadedStyles("PAINT", "getLocalPaintStyles"),
      getLocalTextStyles: preloadedStyles("TEXT", "getLocalTextStyles"),
      getLocalEffectStyles: preloadedStyles("EFFECT", "getLocalEffectStyles"),
      getLocalGridStyles: preloadedStyles("GRID", "getLocalGridStyles"),
      variables: apiProxy(figma.variables, VARIABLES_MUTATING, {}, {}),
    },
  );
