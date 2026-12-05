// node.set(props) semantics shared by the polyfill and the $fig materializer.
// Pure module: Figma-specific work (variables, style ids, paints) goes through SetEnv,
// so the ordering rules are unit-tested with stub nodes.
//
// Order: layoutMode → width/height via resize() → fontName → the rest in key order → ranges,
// texts. Style handles ({_type: "style"}) in fills/strokes/effects/layoutGrids/textStyle route to the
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
  // Loads a font before `texts` edits text it did not create.
  loadFont?(font: { family: string; style: string }): Promise<void>;
  // Sets an explicit variable mode on a container node.
  setVariableMode?(node: any, collectionId: string, modeId: string): Promise<void>;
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
export const splitVariantProps = (
  props: Record<string, any> | undefined,
  componentProperties: Record<string, any> | undefined,
) => {
  const variantProps: Record<string, any> = {};
  const otherProps: Record<string, any> = {};
  if (!props || typeof props !== "object") return { variantProps, otherProps };
  const defs = componentProperties || {};
  const keys = Object.keys(defs);
  for (const name of Object.keys(props)) {
    const key = keys.indexOf(name) >= 0 ? name : keys.find((k) => k.split("#")[0] === name);
    if (key && defs[key] && defs[key].type === "VARIANT") variantProps[name] = props[name];
    else otherProps[name] = props[name];
  }
  return { variantProps, otherProps };
};

export const findMatchingVariant = (componentSet: any, props: Record<string, any> | undefined) => {
  const fallback = componentSet.defaultVariant || (Array.isArray(componentSet.children) ? componentSet.children[0] : null);
  if (!props || typeof props !== "object" || !Array.isArray(componentSet.children)) return fallback;
  const defs = componentSet.componentPropertyDefinitions || {};
  const { variantProps } = splitVariantProps(props, defs);
  const axes = Object.keys(variantProps);
  if (axes.length === 0) return fallback;

  const defaultVp = (fallback && fallback.variantProperties) || {};
  const desired: Record<string, string> = Object.assign({}, defaultVp);
  for (const axis of axes) desired[axis] = String(variantProps[axis]);

  const exact = componentSet.children.find((v: any) => {
    const vp = v.variantProperties || {};
    return Object.keys(desired).every((k) => vp[k] === desired[k]);
  });
  if (exact) return exact;

  const partial = componentSet.children.find((v: any) => {
    const vp = v.variantProperties || {};
    return axes.every((k) => vp[k] === String(variantProps[k]));
  });
  if (partial) return partial;

  const available = componentSet.children.map((v: any) => v.name).slice(0, 15).join(", ");
  throw new Error(
    `No variant in "${componentSet.name}" matching ${axes.map((k) => `${k}=${variantProps[k]}`).join(", ")} ` +
      `(available: ${available || "none"})`,
  );
};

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

export const applyNestedProps = (node: any, nestedProps: Record<string, any>, env: SetEnv) => {
  if (node.type !== "INSTANCE") throw new Error(`set(): "nestedProps" applies to instances, got ${describe(node)}`);
  if (!nestedProps || typeof nestedProps !== "object" || Array.isArray(nestedProps))
    throw new Error('set(): "nestedProps" expects an object {"Nested instance name": {props?, texts?}}');

  const exposed: any[] = Array.isArray(node.exposedInstances) ? node.exposedInstances : [];
  const allNested: any[] = findDescendants(node, (n: any) => n.type === "INSTANCE");

  for (const targetName of Object.keys(nestedProps)) {
    const spec = nestedProps[targetName];
    if (!spec || typeof spec !== "object" || Array.isArray(spec))
      throw new Error(`set(): nestedProps["${targetName}"] must be an object {props?, texts?}`);

    let targets = exposed.filter((n) => n.name === targetName);
    if (targets.length === 0) targets = allNested.filter((n) => n.name === targetName);
    if (targets.length === 0) {
      const available = Array.from(new Set([...exposed.map((n) => n.name), ...allNested.map((n) => n.name)]));
      throw new Error(
        `set(): no nested instance named "${targetName}" in ${describe(node)} ` +
          `(available: ${available.slice(0, 20).join(", ") || "none"})`,
      );
    }

    for (const target of targets) {
      if (spec.props) {
        const { variantProps, otherProps } = splitVariantProps(spec.props, target.componentProperties);
        if (Object.keys(variantProps).length) applyInstanceProps(target, variantProps);
        if (Object.keys(otherProps).length) applyInstanceProps(target, otherProps);
      }
      if (spec.texts) applyTexts(target, spec.texts, env);
    }
  }
};

const RANGE_SETTERS: Record<string, string> = {
  fills: "setRangeFills",
  fontName: "setRangeFontName",
  fontSize: "setRangeFontSize",
  textCase: "setRangeTextCase",
  textDecoration: "setRangeTextDecoration",
  letterSpacing: "setRangeLetterSpacing",
  lineHeight: "setRangeLineHeight",
};

// ranges: [{start, end, fills?, fontName?, fontSize?, …}] — character-range styling of a TEXT
// node; applied after characters. Fonts must be loaded already (the $fig flush loads them).
const applyRanges = (node: any, ranges: any, env: SetEnv) => {
  if (node.type !== "TEXT") throw new Error(`set(): "ranges" applies to TEXT nodes, got ${describe(node)}`);
  if (!Array.isArray(ranges)) throw new Error('set(): "ranges" expects an array of {start, end, …}');
  const length = node.characters.length;
  ranges.forEach((r: any, i: number) => {
    if (!r || typeof r !== "object") throw new Error(`set(): ranges[${i}] must be an object`);
    const { start, end } = r;
    if (typeof start !== "number" || typeof end !== "number" || start < 0 || end > length || start >= end)
      throw new Error(
        `set(): ranges[${i}] needs 0 ≤ start < end ≤ ${length} (the text length), got start=${start}, end=${end}`,
      );
    for (const key of Object.keys(r)) {
      if (key === "start" || key === "end" || r[key] === undefined) continue;
      const setter = RANGE_SETTERS[key];
      if (!setter)
        throw new Error(`set(): ranges[${i}].${key} is not supported (use ${Object.keys(RANGE_SETTERS).join(", ")})`);
      let value = r[key];
      if (key === "fills") {
        const list = typeof value === "string" ? [value] : value;
        value = list.map((p: any) => normalizeColorPaint(typeof p === "string" ? env.hexToPaint(p) : p, env));
      }
      try {
        node[setter](start, end, value);
      } catch (err: any) {
        throw new Error(`set(): ranges[${i}].${key} on ${describe(node)}: ${err && err.message}`);
      }
    }
  });
};

const findDescendants = (node: any, pred: (n: any) => boolean): any[] => {
  if (typeof node.findAll === "function") return node.findAll(pred);
  const out: any[] = [];
  const walk = (n: any) => {
    if (!Array.isArray(n.children)) return;
    for (const c of n.children) {
      if (pred(c)) out.push(c);
      walk(c);
    }
  };
  walk(node);
  return out;
};

const textLayers = (node: any): any[] => {
  if (node.type === "TEXT") return [node];
  return findDescendants(node, (n: any) => n.type === "TEXT");
};

// texts: {"Layer name": "new text"} — replaces the text of TEXT layers by name, inside the node
// (instances included). On an instance, a TEXT component property of that name wins.
const applyTexts = (node: any, texts: any, env: SetEnv) => {
  if (!texts || typeof texts !== "object" || Array.isArray(texts))
    throw new Error('set(): "texts" expects an object {"Layer name": "text"}');
  const names = Object.keys(texts);
  const viaProps: Record<string, any> = {};
  const viaLayers: string[] = [];
  const defs = node.type === "INSTANCE" ? node.componentProperties || {} : {};
  for (const name of names) {
    const key = Object.keys(defs).find((k) => k.split("#")[0] === name && defs[k].type === "TEXT");
    if (key) viaProps[name] = texts[name];
    else viaLayers.push(name);
  }
  if (Object.keys(viaProps).length) applyInstanceProps(node, viaProps);
  if (!viaLayers.length) return;
  const layers = textLayers(node);
  const targets = viaLayers.map((name) => {
    const found = layers.filter((l) => l.name === name);
    if (!found.length) {
      const known = Array.from(new Set(layers.map((l) => l.name))).slice(0, 20);
      throw new Error(
        `set(): no TEXT layer named "${name}" in ${describe(node)} (text layers: ${known.join(", ") || "none"})`,
      );
    }
    return { found, text: String(texts[name]) };
  });
  env.defer(async () => {
    for (const { found, text } of targets) {
      for (const layer of found) {
        const fonts =
          layer.characters.length > 0 ? layer.getRangeAllFontNames(0, layer.characters.length) : [layer.fontName];
        for (const f of fonts) if (env.loadFont && f && typeof f === "object") await env.loadFont(f);
        assign(layer, "characters", text);
      }
    }
  });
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
  if (key === "variableModes") {
    if (!value || typeof value !== "object" || Array.isArray(value))
      throw new Error('set(): "variableModes" expects an object {"Collection": "Mode"}');
    if (!env.setVariableMode) throw new Error("set(): variableModes is not supported in this environment");
    for (const colId of Object.keys(value)) {
      const modeId = value[colId];
      env.defer(() => env.setVariableMode!(node, colId, modeId));
    }
    return;
  }
  // CSS-like shorthand: 16, [vertical, horizontal] or [top, right, bottom, left].
  if (key === "padding" && !isVariableHandle(value)) {
    const v = typeof value === "number" ? [value] : value;
    if (!Array.isArray(v) || !v.length || v.length === 3 || v.length > 4 || v.some((x: any) => typeof x !== "number"))
      throw new Error("set(): padding expects a number, [vertical, horizontal] or [top, right, bottom, left]");
    const [t, r = t, b = t, l = r] = v;
    for (const [side, px] of [["paddingTop", t], ["paddingRight", r], ["paddingBottom", b], ["paddingLeft", l]] as [string, number][])
      assign(node, side, px);
    return;
  }
  if (isVariableHandle(value)) {
    if (key === "cornerRadius") {
      for (const corner of CORNERS) bindVariable(node, corner, value, env);
      return;
    }
    return bindVariable(node, key, value, env);
  }
  if (key === "fills" || key === "strokes") return applyPaints(node, key, value, env);
  // The typed tools' names, often carried over into scripts: "#hex", or "none" for no paint.
  if (key === "fillColor" || key === "strokeColor")
    return applyPaints(node, key === "fillColor" ? "fills" : "strokes", value === "none" ? [] : value, env);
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

// Keys applied in a fixed order ahead of the rest, and after it.
const LEADING = ["layoutMode", "width", "height", "fontName"];
const TRAILING = ["props", "ranges", "texts", "nestedProps"];

export const applyProps = (node: any, props: Record<string, any>, env: SetEnv) => {
  if (!props || typeof props !== "object") throw new Error("set() expects an object of properties");
  let otherInstanceProps: Record<string, any> | null = null;
  if (props.props !== undefined) {
    if (node.type === "INSTANCE" && ("width" in props || "height" in props || props.texts !== undefined || props.nestedProps !== undefined)) {
      const { variantProps, otherProps } = splitVariantProps(props.props, node.componentProperties);
      if (Object.keys(variantProps).length) {
        applyInstanceProps(node, variantProps);
        if (Object.keys(otherProps).length) otherInstanceProps = otherProps;
      } else {
        otherInstanceProps = props.props;
      }
    } else if (node.type === "INSTANCE") {
      applyInstanceProps(node, props.props);
    } else {
      applyInstanceProps(node, props.props);
    }
  }
  if ("layoutMode" in props) applyOne(node, "layoutMode", props.layoutMode, env);
  if ("width" in props || "height" in props) applySize(node, props.width, props.height, env);
  if ("fontName" in props) applyOne(node, "fontName", props.fontName, env);
  for (const key of Object.keys(props)) {
    if (LEADING.indexOf(key) >= 0 || TRAILING.indexOf(key) >= 0) continue;
    const value = props[key];
    if (value === undefined) continue;
    applyOne(node, key, value, env);
  }
  if (otherInstanceProps) applyInstanceProps(node, otherInstanceProps);
  if (props.ranges !== undefined) applyRanges(node, props.ranges, env);
  if (props.texts !== undefined) applyTexts(node, props.texts, env);
  if (props.nestedProps !== undefined) applyNestedProps(node, props.nestedProps, env);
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
