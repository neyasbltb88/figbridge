// node.set(props) semantics shared by the polyfill and the $fig materializer.
// Pure module: Figma-specific work (variables, style ids, paints) goes through SetEnv,
// so the ordering rules are unit-tested with stub nodes.
//
// Order: layoutMode → width/height via resize() → fontName → the rest in key order.
// Style handles ({_type: "style"}) in fills/strokes/effects/layoutGrids/textStyle route to the
// async *StyleId setters; variable handles ({_type: "variable"}) route to setBoundVariable*.

export type StyleHandle = { _type: "style"; id: string };
export type VariableHandle = { _type: "variable"; id: string };

export type SetEnv = {
  // Async follow-up work (style ids, variable bindings) — awaited before the call ends.
  defer(work: () => Promise<void>): void;
  // A style or variable handle → its real id (plan ids resolve after materialization).
  styleIdOf(handle: StyleHandle): string;
  variableOf(handle: VariableHandle): Promise<any>;
  hexToPaint(hex: string): any;
  hexToRgba(hex: string): { r: number; g: number; b: number; a: number };
  bindPaint?(paint: any, variable: any): any;
  bindEffect?(effect: any, field: string, variable: any): any;
  bindGrid?(grid: any, field: string, variable: any): any;
};

export const isStyleHandle = (v: any): v is StyleHandle => !!v && typeof v === "object" && v._type === "style";
export const isVariableHandle = (v: any): v is VariableHandle =>
  !!v && typeof v === "object" && v._type === "variable";

const STYLE_SETTERS: Record<string, string> = {
  fills: "setFillStyleIdAsync",
  strokes: "setStrokeStyleIdAsync",
  effects: "setEffectStyleIdAsync",
  layoutGrids: "setGridStyleIdAsync",
  textStyle: "setTextStyleIdAsync",
  fillStyleId: "setFillStyleIdAsync",
  strokeStyleId: "setStrokeStyleIdAsync",
  effectStyleId: "setEffectStyleIdAsync",
  gridStyleId: "setGridStyleIdAsync",
  textStyleId: "setTextStyleIdAsync",
};

const CORNERS = ["topLeftRadius", "topRightRadius", "bottomLeftRadius", "bottomRightRadius"];

const describe = (node: any) => `${node.type} "${node.name}"`;

const assign = (node: any, key: string, value: any) => {
  try {
    node[key] = value;
  } catch (err: any) {
    const msg = err && err.message ? err.message : String(err);
    throw new Error(`set(): cannot set "${key}" on ${describe(node)}: ${msg}`);
  }
};

// {r,g,b,a} → {r,g,b} + opacity, hex strings → colors: Figma rejects both inside SOLID paints.
const normalizeColorPaint = (paint: any, env: SetEnv) => {
  if (!paint || typeof paint !== "object" || paint.type !== "SOLID") return paint;
  const color = paint.color;
  if (typeof color === "string") {
    const { r, g, b, a } = env.hexToRgba(color);
    const out: any = Object.assign({}, paint, { color: { r, g, b } });
    if (a !== 1 && paint.opacity === undefined) out.opacity = a;
    return out;
  }
  if (color && typeof color === "object" && !isVariableHandle(color) && "a" in color) {
    const out: any = Object.assign({}, paint, { color: { r: color.r, g: color.g, b: color.b } });
    if (paint.opacity === undefined) out.opacity = color.a;
    return out;
  }
  return paint;
};

const PLACEHOLDER_COLOR = { r: 0, g: 0, b: 0 };

const applyPaints = (node: any, key: string, value: any, env: SetEnv) => {
  const list = typeof value === "string" ? [value] : value;
  if (!Array.isArray(list)) return assign(node, key, value);
  const paints = list.map((p: any) => normalizeColorPaint(typeof p === "string" ? env.hexToPaint(p) : p, env));
  const bound = paints.filter((p: any) => p && isVariableHandle(p.color));
  if (bound.length === 0) return assign(node, key, paints);
  const plain = paints.map((p: any) => (p && isVariableHandle(p.color) ? Object.assign({}, p, { color: PLACEHOLDER_COLOR }) : p));
  assign(node, key, plain);
  env.defer(async () => {
    const out: any[] = [];
    for (let i = 0; i < paints.length; i++) {
      const p = paints[i];
      out.push(p && isVariableHandle(p.color) ? env.bindPaint!(plain[i], await env.variableOf(p.color)) : plain[i]);
    }
    assign(node, key, out);
  });
};

// Effects and layout grids: variable handles in any field bind through the matching API.
const applyBindableList = (
  node: any,
  key: string,
  list: any[],
  env: SetEnv,
  bind: ((item: any, field: string, variable: any) => any) | undefined,
) => {
  const fields = (item: any) => Object.keys(item || {}).filter((f) => isVariableHandle(item[f]));
  const offsetFields = (item: any) =>
    item && item.offset && typeof item.offset === "object"
      ? ["x", "y"].filter((axis) => isVariableHandle(item.offset[axis]))
      : [];
  const hasBindings = list.some((item) => fields(item).length > 0 || offsetFields(item).length > 0);
  const strip = (item: any) => {
    const out: any = Object.assign({}, item);
    for (const f of fields(item)) out[f] = f === "color" ? Object.assign({ a: 1 }, PLACEHOLDER_COLOR) : 0;
    if (offsetFields(item).length) {
      out.offset = Object.assign({}, item.offset);
      for (const axis of offsetFields(item)) out.offset[axis] = 0;
    }
    return out;
  };
  if (!hasBindings) return assign(node, key, list);
  const plain = list.map(strip);
  assign(node, key, plain);
  env.defer(async () => {
    const out: any[] = [];
    for (let i = 0; i < list.length; i++) {
      let item = plain[i];
      for (const f of fields(list[i])) item = bind!(item, f, await env.variableOf(list[i][f]));
      for (const axis of offsetFields(list[i]))
        item = bind!(item, axis === "x" ? "offsetX" : "offsetY", await env.variableOf(list[i].offset[axis]));
      out.push(item);
    }
    assign(node, key, out);
  });
};

const bindVariable = (node: any, field: string, handle: VariableHandle, env: SetEnv) => {
  env.defer(async () => {
    const variable = await env.variableOf(handle);
    try {
      node.setBoundVariable(field, variable);
    } catch (err: any) {
      throw new Error(`set(): cannot bind a variable to "${field}" on ${describe(node)}: ${err && err.message}`);
    }
  });
};

// Instance property values by their declared names (no #id suffix); a variant axis name
// selects the variant.
const applyInstanceProps = (node: any, values: Record<string, any>) => {
  if (node.type !== "INSTANCE") throw new Error(`set(): "props" applies to instances, got ${describe(node)}`);
  const defs = node.componentProperties || {};
  const keys = Object.keys(defs);
  const mapped: Record<string, any> = {};
  for (const name of Object.keys(values)) {
    const key = keys.indexOf(name) >= 0 ? name : keys.find((k) => k.split("#")[0] === name);
    if (!key) {
      const known = keys.map((k) => k.split("#")[0]).join(", ") || "none";
      throw new Error(`set(): instance ${describe(node)} has no property "${name}" (known: ${known})`);
    }
    mapped[key] = values[name];
  }
  try {
    node.setProperties(mapped);
  } catch (err: any) {
    throw new Error(`set(): setProperties on ${describe(node)} failed: ${err && err.message}`);
  }
};

const applyOne = (node: any, key: string, value: any, env: SetEnv) => {
  if (isStyleHandle(value) || (key in STYLE_SETTERS && key.endsWith("StyleId"))) {
    const setter = STYLE_SETTERS[key];
    if (!setter) throw new Error(`set(): a style handle cannot be assigned to "${key}"`);
    if (typeof node[setter] !== "function") throw new Error(`set(): ${describe(node)} has no ${setter}`);
    env.defer(async () => {
      await node[setter](isStyleHandle(value) ? env.styleIdOf(value) : value);
    });
    return;
  }
  if (key === "textStyle") {
    if (typeof value !== "string") throw new Error("set(): textStyle expects a style handle or a style id");
    env.defer(async () => {
      await node.setTextStyleIdAsync(value);
    });
    return;
  }
  if (key === "props") return applyInstanceProps(node, value);
  if (isVariableHandle(value)) {
    if (key === "cornerRadius") {
      for (const corner of CORNERS) bindVariable(node, corner, value, env);
      return;
    }
    return bindVariable(node, key, value, env);
  }
  if (key === "fills" || key === "strokes") return applyPaints(node, key, value, env);
  if (key === "effects" && Array.isArray(value)) return applyBindableList(node, key, value, env, env.bindEffect);
  if (key === "layoutGrids" && Array.isArray(value)) return applyBindableList(node, key, value, env, env.bindGrid);
  assign(node, key, value);
};

const applySize = (node: any, width: any, height: any, env: SetEnv) => {
  if (isVariableHandle(width)) bindVariable(node, "width", width, env);
  if (isVariableHandle(height)) bindVariable(node, "height", height, env);
  const w = typeof width === "number" ? width : null;
  const h = typeof height === "number" ? height : null;
  if (w === null && h === null) return;
  if (typeof node.resize !== "function") throw new Error(`set(): ${describe(node)} cannot be resized`);
  // Figma rejects sizes below 0.01; a 0 thickness (dividers) is a common intent.
  const clamp = (v: number) => Math.max(0.01, v);
  try {
    node.resize(clamp(w !== null ? w : node.width), clamp(h !== null ? h : node.height));
  } catch (err: any) {
    throw new Error(`set(): resize of ${describe(node)} failed: ${err && err.message}`);
  }
};

// Keys applied in a fixed order ahead of the rest.
const LEADING = ["layoutMode", "width", "height", "fontName"];

export const applyProps = (node: any, props: Record<string, any>, env: SetEnv) => {
  if (!props || typeof props !== "object") throw new Error("set() expects an object of properties");
  if ("layoutMode" in props) applyOne(node, "layoutMode", props.layoutMode, env);
  if ("width" in props || "height" in props) applySize(node, props.width, props.height, env);
  if ("fontName" in props) applyOne(node, "fontName", props.fontName, env);
  for (const key of Object.keys(props)) {
    if (LEADING.indexOf(key) >= 0) continue;
    const value = props[key];
    if (value === undefined) continue;
    applyOne(node, key, value, env);
  }
  return node;
};

// Props that only make sense once the node sits in its parent (auto-layout child sizing).
export const PARENT_DEPENDENT_KEYS = [
  "layoutSizingHorizontal",
  "layoutSizingVertical",
  "layoutAlign",
  "layoutGrow",
  "layoutPositioning",
];

export const splitParentDependent = (props: Record<string, any>) => {
  const own: Record<string, any> = {};
  const later: Record<string, any> = {};
  for (const key of Object.keys(props)) {
    if (PARENT_DEPENDENT_KEYS.indexOf(key) >= 0) later[key] = props[key];
    else own[key] = props[key];
  }
  // Absolute children are positioned after layoutPositioning lands.
  if (later.layoutPositioning === "ABSOLUTE") {
    for (const key of ["x", "y"]) {
      if (key in own) {
        later[key] = own[key];
        delete own[key];
      }
    }
  }
  return { own, later };
};
