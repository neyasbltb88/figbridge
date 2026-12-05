// $fig materialization engine — turns a PlanBuilder's plan into Figma nodes in one pass:
// 1. load every font the plan uses in one batch;
// 2. create styles, variable collections and variables;
// 3. build plan trees top-down: create → own props (layoutMode first) → append to the parent →
//    parent-dependent props (FILL, absolute positioning) → children;
// 4. apply queued operations on real nodes, in script order;
// 5. component properties, then instance property values;
// 6. screenshots, after everything else.
// Kept apart from the JS facade so the typed create_tree tool can feed it a JSON plan.

import { applyProps, splitParentDependent, isStyleHandle, splitVariantProps, findMatchingVariant, applyNestedProps } from "../set-props";
import { toRgba } from "../color";
import { figmaSetEnv, screenshotNode, ensurePatched } from "../runtime-polyfills";
import { markMutated, getCallContext } from "../call-context";
import { tickProgress, yieldToUI } from "../progress";
import {
  PlanBuilder,
  PlanNode,
  PlanStyle,
  PlanVariable,
  PlanVarCollection,
  validatePlan,
  type FigDoneResult,
} from "./plan.ts";

const DEFAULT_FONT: FontName = { family: "Inter", style: "Regular" };

const fontKey = (f: FontName) => `${f.family}\u0000${f.style}`;

const describe = (n: PlanNode) => `"${n.name}" (${n.nodeType})`;

type Flush = {
  builder: PlanBuilder;
  deferred: Promise<void>[];
  propTasks: { layer: any; component: PlanNode; kind: string; name: string }[];
  instanceProps: { node: any; props: Record<string, any> }[];
  nestedProps: { node: any; nestedProps: Record<string, any> }[];
  // Nodes created so far, for progress updates.
  built: number;
};

const flushEnv = (flush: Flush) =>
  figmaSetEnv((work) => {
    const p = work();
    p.catch(() => {}); // reported after the flush
    flush.deferred.push(p);
  });

const realOf = async (flush: Flush, n: PlanNode): Promise<any> => {
  if (n.realId === null) throw new Error(`${describe(n)} is not materialized`);
  const known = n.node;
  if (known) return known;
  const real = await figma.getNodeByIdAsync(n.realId);
  if (!real) throw new Error(`Node not found: ${n.realId}`);
  flush.builder.realNodes.set(real.id, real);
  return ensurePatched(real);
};

const register = (flush: Flush, n: PlanNode, real: any) => {
  ensurePatched(real);
  n.realId = real.id;
  flush.builder.realNodes.set(real.id, real);
  flush.builder.result.created[real.id] = real.name;
  const ctx = getCallContext();
  if (ctx) ctx.nodes.set(real.id, real);
  flush.built++;
};

// Reports the build's progress to a waiting typed request; yields when an update went out so it
// leaves before the build goes on.
const reportProgress = async (flush: Flush) => {
  const total = flush.builder.created.length;
  if (tickProgress(flush.built, `built ${flush.built} of ${total} nodes`, total)) await yieldToUI();
};

// ── Fonts ───────────────────────────────────────────────────────────────────

const collectFonts = async (flush: Flush) => {
  const b = flush.builder;
  const fonts = new Map<string, FontName>();
  const add = (f: any) => {
    if (f && typeof f === "object" && typeof f.family === "string" && typeof f.style === "string")
      fonts.set(fontKey(f), { family: f.family, style: f.style });
  };
  const addStyleFont = (v: any) => {
    if (!isStyleHandle(v)) return;
    const s = v as any as PlanStyle;
    if (s.styleType !== "TEXT") return;
    if (s.realId === null) add(s.opts.fontName || DEFAULT_FONT);
    else if (s.style) add(s.style.fontName);
  };
  const scanProps = (props: Record<string, any>) => {
    add(props.fontName);
    addStyleFont(props.textStyle);
    if (Array.isArray(props.ranges)) for (const r of props.ranges) add(r && r.fontName);
  };
  for (const n of b.created) {
    if (n.removed || n.materialized) continue;
    if (n.nodeType === "TEXT") add(n.opts.fontName || DEFAULT_FONT);
    scanProps(n.opts);
  }
  for (const s of b.styles) if (s.styleType === "TEXT" && s.realId === null && !s.removed) add(s.opts.fontName || DEFAULT_FONT);
  for (const op of b.ops) {
    if (op.op === "set" || op.op === "clone") {
      scanProps(op.props);
      // Editing existing text needs the fonts it already uses.
      const target = op.op === "set" ? op.target : op.target;
      if (target.realId !== null) {
        const real = await realOf(flush, target).catch(() => null);
        if (real && real.type === "TEXT" && real.characters.length > 0) {
          const used = real.getRangeAllFontNames(0, real.characters.length);
          used.forEach(add);
        } else if (real && real.type === "TEXT") {
          add(real.fontName);
        }
      }
    }
    if (op.op === "styleSet" && typeof op.props === "object") add(op.props.fontName);
  }
  const list = Array.from(fonts.values());
  const failed: string[] = [];
  await Promise.all(
    list.map((f) =>
      figma.loadFontAsync(f).catch(() => {
        failed.push(`${f.family} ${f.style}`);
      }),
    ),
  );
  if (failed.length)
    throw new Error(
      `Fonts not available: ${failed.join(", ")}. Use fonts installed in Figma (get_fonts lists those in the file).`,
    );
};

// ── Styles & variables ──────────────────────────────────────────────────────

const applyStyleOpts = (style: any, opts: Record<string, any>) => {
  for (const key of Object.keys(opts)) {
    const value = opts[key];
    if (value === undefined) continue;
    try {
      style[key] = value;
    } catch (err: any) {
      throw new Error(`style "${style.name}": cannot set "${key}": ${err && err.message}`);
    }
  }
};

const createStyles = (flush: Flush) => {
  for (const s of flush.builder.styles) {
    if (s.realId !== null || s.removed) continue;
    const style =
      s.styleType === "PAINT"
        ? figma.createPaintStyle()
        : s.styleType === "TEXT"
          ? figma.createTextStyle()
          : s.styleType === "EFFECT"
            ? figma.createEffectStyle()
            : figma.createGridStyle();
    const opts = Object.assign({}, s.opts);
    if (s.styleType === "TEXT" && !opts.fontName) opts.fontName = DEFAULT_FONT;
    // fontName before the size/spacing fields that depend on it.
    if (opts.fontName) {
      (style as any).fontName = opts.fontName;
      delete opts.fontName;
    }
    if (opts.paints) opts.paints = opts.paints.map((p: any) => (typeof p === "string" ? hexPaint(p) : p));
    applyStyleOpts(style, opts);
    s.realId = style.id;
    flush.builder.realStyles.set(style.id, style);
  }
};

const hexPaint = (hex: string) => {
  const { r, g, b, a } = toRgba(hex);
  const paint: any = { type: "SOLID", color: { r, g, b } };
  if (a !== 1) paint.opacity = a;
  return paint;
};

const modeIdOf = (collection: any, mode: string) => {
  const found = collection.modes.find((m: any) => m.name === mode || m.modeId === mode);
  if (!found)
    throw new Error(
      `Collection "${collection.name}" has no mode "${mode}" (modes: ${collection.modes.map((m: any) => m.name).join(", ")})`,
    );
  return found.modeId;
};

const variableValue = (v: PlanVariable, value: any) => {
  if (value instanceof PlanVariable) {
    const target = value.variable;
    if (!target) throw new Error(`Alias target "${value.opts.name}" is not created`);
    return figma.variables.createVariableAlias(target);
  }
  if (v.resolvedType === "COLOR") {
    if (value && typeof value === "object" && "color" in value) {
      const c = toRgba(value.color);
      const opacity = typeof value.opacity === "number" ? value.opacity / 100 : c.a;
      return { r: c.r, g: c.g, b: c.b, a: opacity };
    }
    return toRgba(value);
  }
  return value;
};

const setVariableValues = (v: PlanVariable, real: any, collection: any, values: Record<string, any>) => {
  for (const mode of Object.keys(values)) {
    try {
      real.setValueForMode(modeIdOf(collection, mode), variableValue(v, values[mode]));
    } catch (err: any) {
      throw new Error(`variable "${real.name}", mode "${mode}": ${err && err.message}`);
    }
  }
};

const applyVariableOpts = (real: any, opts: Record<string, any>) => {
  for (const key of Object.keys(opts)) {
    const value = opts[key];
    if (value === undefined || key === "values") continue;
    if (key === "codeSyntax") {
      for (const platform of Object.keys(value)) real.setVariableCodeSyntax(platform, value[platform]);
      continue;
    }
    real[key] = value;
  }
};

const collectionReal = async (flush: Flush, c: PlanVarCollection) => {
  const known = flush.builder.realVariables.get(c.id);
  if (known) return known;
  const real = await figma.variables.getVariableCollectionByIdAsync(c.id);
  if (!real) throw new Error(`Variable collection not found: ${c.id}`);
  flush.builder.realVariables.set(c.id, real);
  return real;
};

const createVariables = async (flush: Flush) => {
  const b = flush.builder;
  for (const c of b.collections) {
    if (c.realId !== null || c.removed) continue;
    const real = figma.variables.createVariableCollection(c.opts.name);
    const modes: string[] = c.opts.modes;
    real.renameMode(real.modes[0].modeId, modes[0]);
    for (let i = 1; i < modes.length; i++) {
      try {
        real.addMode(modes[i]);
      } catch (err: any) {
        throw new Error(`collection "${c.opts.name}": cannot add mode "${modes[i]}": ${err && err.message}`);
      }
    }
    for (const key of Object.keys(c.opts)) if (key !== "name" && key !== "modes") (real as any)[key] = c.opts[key];
    c.realId = real.id;
    b.realVariables.set(real.id, real);
  }
  // Create first, then fill values — aliases may point at variables later in the list.
  const fresh: PlanVariable[] = [];
  for (const v of b.variables) {
    if (v.realId !== null || v.removed) continue;
    if (!v.collection) throw new Error(`Variable "${v.opts.name}" has no collection`);
    const coll = await collectionReal(flush, v.collection);
    const real = figma.variables.createVariable(v.opts.name, coll, v.resolvedType as VariableResolvedDataType);
    v.realId = real.id;
    b.realVariables.set(real.id, real);
    fresh.push(v);
  }
  for (const v of fresh) {
    const real = b.realVariables.get(v.realId!);
    const coll = await collectionReal(flush, v.collection!);
    if (v.opts.values) setVariableValues(v, real, coll, v.opts.values);
    applyVariableOpts(real, Object.assign({}, v.opts, { name: undefined }));
  }
};

// ── Nodes ───────────────────────────────────────────────────────────────────

const createBare = (n: PlanNode): any => {
  if (n.svgSource !== null) {
    const frame = figma.createNodeFromSvg(n.svgSource);
    return n.isSvgComponent ? figma.createComponentFromNode(frame) : frame;
  }
  switch (n.nodeType) {
    case "FRAME":
      return figma.createFrame();
    case "RECTANGLE":
      return figma.createRectangle();
    case "ELLIPSE":
      return figma.createEllipse();
    case "REGULAR_POLYGON":
      return figma.createPolygon();
    case "STAR":
      return figma.createStar();
    case "LINE":
      return figma.createLine();
    case "VECTOR":
      return figma.createVector();
    case "TEXT":
      return figma.createText();
    case "SECTION":
      return figma.createSection();
    case "SLICE":
      return figma.createSlice();
    case "COMPONENT":
      return figma.createComponent();
    case "PAGE":
      return figma.createPage();
  }
  throw new Error(`Cannot create ${n.nodeType}`);
};

const instanceSource = async (flush: Flush, n: PlanNode) => {
  const ref = n.compRef!;
  let comp: any;
  if (ref instanceof PlanNode) {
    if (!ref.materialized) await buildFromTop(flush, ref);
    comp = await realOf(flush, ref);
  } else {
    comp = await figma.getNodeByIdAsync(ref);
    if (!comp) throw new Error(`Component not found: ${ref}`);
  }
  if (comp.type === "COMPONENT_SET") comp = findMatchingVariant(comp, n.opts.props);
  if (comp.type !== "COMPONENT") throw new Error(`${describe(n)}: "${comp.name}" is a ${comp.type}, not a component`);
  return comp;
};

const placeRoot = (real: any, opts: Record<string, any>) => {
  if (opts.x !== undefined || opts.y !== undefined) return;
  const page = figma.currentPage as any;
  if (real.parent !== page) return;
  const others = page.children.filter((c: any) => c !== real);
  if (!others.length) return;
  let right = -Infinity;
  let top = Infinity;
  for (const c of others) {
    right = Math.max(right, c.x + c.width);
    top = Math.min(top, c.y);
  }
  real.x = Math.round(right + 100);
  real.y = Math.round(top);
};

const appendTo = (parentReal: any, real: any, index: number | null) => {
  if (index !== null && index !== undefined && typeof parentReal.insertChild === "function")
    parentReal.insertChild(Math.min(index, parentReal.children.length), real);
  else parentReal.appendChild(real);
};

// A frame or component given a layoutMode but no size along an axis hugs its content there, as
// $fig.autoLayout does — Figma would keep the 100px it was created with.
const hugUnsizedAxes = (real: any, opts: Record<string, any>) => {
  if (!real.layoutMode || real.layoutMode === "NONE" || real.layoutMode === "GRID") return;
  const horizontal = real.layoutMode === "HORIZONTAL";
  const axes: [string, string, string][] = [
    ["width", "layoutSizingHorizontal", horizontal ? "primaryAxisSizingMode" : "counterAxisSizingMode"],
    ["height", "layoutSizingVertical", horizontal ? "counterAxisSizingMode" : "primaryAxisSizingMode"],
  ];
  for (const [size, sizing, mode] of axes)
    if (!(size in opts) && !(sizing in opts) && !(mode in opts)) real[mode] = "AUTO";
};

const buildNode = async (flush: Flush, n: PlanNode, parentReal: any, isRoot: boolean): Promise<any> => {
  // An instance earlier in the tree may have built this node already (buildFromTop): reuse it.
  if (n.materialized) return realOf(flush, n);
  const env = flushEnv(flush);
  const opts = Object.assign({}, n.opts);
  const instanceProps = opts.props;
  const nestedProps = opts.nestedProps;
  delete opts.props;
  delete opts.nestedProps;
  const { own, later } = splitParentDependent(opts);

  // Wrappers: children are built where the wrapper goes, then wrapped.
  if (n.nodeType === "GROUP" || n.nodeType === "BOOLEAN_OPERATION" || n.nodeType === "COMPONENT_SET") {
    const kids: any[] = [];
    for (const c of n.children) kids.push(await buildNode(flush, c, parentReal, false));
    if (!kids.length) throw new Error(`${describe(n)} has no children`);
    let real: any;
    if (n.nodeType === "GROUP") real = figma.group(kids, parentReal);
    else if (n.nodeType === "COMPONENT_SET") real = figma.combineAsVariants(kids, parentReal);
    else if (n.booleanOp === "UNION") real = figma.union(kids, parentReal);
    else if (n.booleanOp === "SUBTRACT") real = figma.subtract(kids, parentReal);
    else if (n.booleanOp === "INTERSECT") real = figma.intersect(kids, parentReal);
    else real = figma.exclude(kids, parentReal);
    applyProps(real, own, env);
    applyProps(real, later, env);
    register(flush, n, real);
    if (isRoot) placeRoot(real, n.opts);
    await reportProgress(flush);
    return real;
  }

  const real = n.nodeType === "INSTANCE" ? (await instanceSource(flush, n)).createInstance() : createBare(n);
  let remainingInstanceProps = instanceProps;
  if (n.nodeType === "INSTANCE" && instanceProps) {
    const { variantProps, otherProps } = splitVariantProps(instanceProps, real.componentProperties);
    if (Object.keys(variantProps).length) applyProps(real, { props: variantProps }, env);
    remainingInstanceProps = Object.keys(otherProps).length ? otherProps : undefined;
  }
  if (n.isAutoLayout) {
    real.layoutMode = own.layoutMode || "HORIZONTAL";
    real.primaryAxisSizingMode = "AUTO";
    real.counterAxisSizingMode = "AUTO";
  }
  const container = n.kind === "create" && !n.svgSource && (n.nodeType === "FRAME" || n.nodeType === "COMPONENT");
  // A frame inside another one is a layout container: no white fill unless one is given (a
  // frame on the page keeps Figma's white background).
  if (container && parentReal.type !== "PAGE" && !("fills" in opts) && !("fillStyleId" in opts)) real.fills = [];
  applyProps(real, own, env);
  if (container && !n.isAutoLayout) hugUnsizedAxes(real, opts);
  if (n.nodeType !== "PAGE") appendTo(parentReal, real, n.index);
  applyProps(real, later, env);
  register(flush, n, real);
  if (isRoot && n.nodeType !== "PAGE") placeRoot(real, n.opts);
  for (const ref of n.propRefs) {
    let p: PlanNode | null = n.parent;
    while (p && p.nodeType !== "COMPONENT") p = p.parent;
    flush.propTasks.push({ layer: real, component: p!, kind: ref.kind, name: ref.name });
  }
  if (remainingInstanceProps) flush.instanceProps.push({ node: real, props: remainingInstanceProps });
  if (nestedProps) flush.nestedProps.push({ node: real, nestedProps });
  await reportProgress(flush);
  for (const c of n.children) await buildNode(flush, c, real, false);
  return real;
};

// Builds n's topmost unbuilt ancestor (and so n) under its built parent or the page.
const buildFromTop = async (flush: Flush, n: PlanNode) => {
  let top = n;
  while (top.parent && !top.parent.materialized) top = top.parent;
  if (top.materialized) return;
  if (top.removed) throw new Error(`${describe(n)} was removed from the plan`);
  const parent = top.parent;
  if (parent && parent.kind === "clone" && !parent.materialized) return; // after its clone op
  const parentReal = parent ? await realOf(flush, parent) : figma.currentPage;
  await buildNode(flush, top, parentReal, !parent);
};

const buildPending = async (flush: Flush) => {
  const b = flush.builder;
  for (const n of b.created.slice()) {
    if (n.kind !== "create" || n.removed || n.materialized) continue;
    // Unattached roots, and plan children of materialized / existing nodes.
    if (n.parent === null || n.parent.materialized) await buildFromTop(flush, n);
  }
};

// ── Operations ──────────────────────────────────────────────────────────────

const noteUpdated = (flush: Flush, real: any) => {
  if (!(real.id in flush.builder.result.created)) flush.builder.result.updated[real.id] = real.name;
};

const runOps = async (flush: Flush) => {
  const b = flush.builder;
  const ops = b.ops.splice(0, b.ops.length);
  for (const op of ops) {
    switch (op.op) {
      case "set": {
        const real = await realOf(flush, op.target);
        applyProps(real, op.props, flushEnv(flush));
        noteUpdated(flush, real);
        break;
      }
      case "fn": {
        const real = await realOf(flush, op.target);
        await op.fn(real);
        noteUpdated(flush, real);
        break;
      }
      case "delete": {
        const real = await realOf(flush, op.target);
        const id = real.id;
        const name = real.name;
        real.remove();
        if (id in b.result.created) delete b.result.created[id];
        else b.result.deleted[id] = name;
        delete b.result.updated[id];
        break;
      }
      case "move": {
        const real = await realOf(flush, op.target);
        if (!op.parent.materialized) await buildFromTop(flush, op.parent);
        appendTo(await realOf(flush, op.parent), real, typeof op.index === "number" ? op.index : null);
        noteUpdated(flush, real);
        break;
      }
      case "clone": {
        const src = await realOf(flush, op.target);
        const copy = src.clone();
        applyProps(copy, op.props, flushEnv(flush));
        register(flush, op.result, copy);
        for (const c of op.result.children) if (!c.materialized && !c.removed) await buildNode(flush, c, copy, false);
        break;
      }
      case "replace": {
        const old = await realOf(flush, op.target);
        const parent = old.parent;
        const at = parent.children.indexOf(old);
        let next: any;
        if (op.replacement.materialized) next = await realOf(flush, op.replacement);
        else {
          op.replacement.detach();
          next = await buildNode(flush, op.replacement, parent, false);
        }
        parent.insertChild(at, next);
        const id = old.id;
        b.result.deleted[id] = old.name;
        old.remove();
        break;
      }
      case "reorder": {
        const parent = await realOf(flush, op.target);
        for (let i = 0; i < op.children.length; i++) parent.insertChild(i, await realOf(flush, op.children[i]));
        noteUpdated(flush, parent);
        break;
      }
      case "styleSet": {
        const style = op.target.style;
        if (!style) throw new Error(`Style not found: ${op.target.id}`);
        if (typeof op.props === "function") await op.props(style);
        else applyStyleOpts(style, op.props);
        break;
      }
      case "styleRemove": {
        const style = op.target.style;
        if (style) style.remove();
        break;
      }
      case "collectionSet": {
        const coll = await collectionReal(flush, op.target);
        if (typeof op.props === "function") await op.props(coll);
        else for (const k of Object.keys(op.props)) (coll as any)[k] = op.props[k];
        break;
      }
      case "collectionRemove": {
        (await collectionReal(flush, op.target)).remove();
        break;
      }
      case "variableValues":
      case "variableSet":
      case "variableRemove": {
        const real = op.target.variable || (await figma.variables.getVariableByIdAsync(op.target.id));
        if (!real) throw new Error(`Variable not found: ${op.target.id}`);
        if (op.op === "variableRemove") real.remove();
        else if (op.op === "variableSet") {
          if (typeof op.props === "function") await op.props(real);
          else applyVariableOpts(real, op.props);
        } else if (typeof op.values === "function") await op.values(real);
        else {
          const coll = await figma.variables.getVariableCollectionByIdAsync(real.variableCollectionId);
          setVariableValues(op.target, real, coll, op.values);
        }
        break;
      }
    }
  }
};

// ── Component properties ────────────────────────────────────────────────────

const PROP_FIELD: Record<string, string> = { TEXT: "characters", BOOLEAN: "visible", INSTANCE_SWAP: "mainComponent" };

const applyComponentProps = async (flush: Flush) => {
  const keys = new Map<string, string>();
  for (const task of flush.propTasks.splice(0, flush.propTasks.length)) {
    const comp = await realOf(flush, task.component);
    const owner = comp.parent && comp.parent.type === "COMPONENT_SET" ? comp.parent : comp;
    const dedupe = `${owner.id}\u0000${task.kind}\u0000${task.name}`;
    let key = keys.get(dedupe);
    if (!key) {
      const existing = Object.keys(owner.componentPropertyDefinitions || {}).find(
        (k) => k.split("#")[0] === task.name && owner.componentPropertyDefinitions[k].type === task.kind,
      );
      if (existing) key = existing;
      else {
        let defaultValue: any;
        if (task.kind === "TEXT") defaultValue = task.layer.characters;
        else if (task.kind === "BOOLEAN") defaultValue = task.layer.visible;
        else {
          const main = await task.layer.getMainComponentAsync();
          if (!main) throw new Error(`instanceSwapProp("${task.name}"): the instance has no main component`);
          defaultValue = main.id;
        }
        key = owner.addComponentProperty(task.name, task.kind, defaultValue) as string;
      }
      keys.set(dedupe, key!);
    }
    task.layer.componentPropertyReferences = Object.assign({}, task.layer.componentPropertyReferences || {}, {
      [PROP_FIELD[task.kind]]: key,
    });
  }
  const env = flushEnv(flush);
  for (const { node, props } of flush.instanceProps.splice(0, flush.instanceProps.length))
    applyProps(node, { props: await resolveSwapValues(flush, node, props) }, env);
  for (const { node, nestedProps } of flush.nestedProps.splice(0, flush.nestedProps.length))
    applyNestedProps(node, nestedProps, env);
};

// INSTANCE_SWAP values given as components of the plan ($fig.component handles, or create_tree
// keys wrapped as componentRef) become the ids setProperties takes.
const resolveSwapValues = async (flush: Flush, node: any, props: Record<string, any>) => {
  const defs = node.componentProperties || {};
  const typeOf = (name: string) => {
    const key = Object.keys(defs).find((k) => k === name || k.split("#")[0] === name);
    return key ? defs[key].type : undefined;
  };
  const out: Record<string, any> = {};
  for (const name of Object.keys(props)) {
    let v = props[name];
    const wrapped = v && typeof v === "object" && v._type === "componentRef";
    if (wrapped && typeOf(name) !== "INSTANCE_SWAP") v = v.text;
    else if (wrapped || v instanceof PlanNode) {
      const real = await realOf(flush, wrapped ? v.plan : v);
      v = real.type === "COMPONENT_SET" ? real.defaultVariant.id : real.id;
    }
    out[name] = v;
  }
  return out;
};

// ── Flush ───────────────────────────────────────────────────────────────────

const settle = async (flush: Flush) => {
  while (flush.deferred.length) {
    const batch = flush.deferred.splice(0, flush.deferred.length);
    for (const p of batch) await p;
  }
};

export const materialize = async (builder: PlanBuilder): Promise<FigDoneResult> => {
  const warnings = validatePlan(builder);
  const ctx = getCallContext();
  if (ctx) for (const w of warnings) if (ctx.warnings.indexOf(w) < 0) ctx.warnings.push(w);
  const flush: Flush = { builder, deferred: [], propTasks: [], instanceProps: [], nestedProps: [], built: 0 };
  markMutated();
  builder.flushedOnce = true;
  await collectFonts(flush);
  createStyles(flush);
  await createVariables(flush);
  await buildPending(flush);
  await runOps(flush);
  // Children appended to clones or moved under fresh nodes during the ops.
  await buildPending(flush);
  await applyComponentProps(flush);
  await settle(flush);
  const shots = builder.screenshots.splice(0, builder.screenshots.length);
  for (const shot of shots) {
    const real = await realOf(flush, shot.target);
    await screenshotNode(real, shot.opts, false);
  }
  const r = builder.result;
  // Names may have changed after creation (set ops, variants).
  for (const map of [r.created, r.updated]) {
    for (const id of Object.keys(map)) {
      const real = builder.realNodes.get(id);
      if (real && !real.removed) map[id] = real.name;
    }
  }
  return { created: Object.assign({}, r.created), updated: Object.assign({}, r.updated), deleted: Object.assign({}, r.deleted) };
};
