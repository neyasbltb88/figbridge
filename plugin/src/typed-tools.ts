// Typed write tools on the $fig engine: create_tree and the create_* tools built on it, update_node,
// reparenting, components, images/SVG, pages, effects and styles. Props are normalized by
// typed-props.ts; trees go through typed-tree.ts into a plan materialized by fig-builder.
// Every call is one undo step (figma.commitUndo).

import { PlanBuilder, type FigHost } from "./fig-builder/plan.ts";
import { materialize } from "./fig-builder/materialize";
import { newCallContext, setCallContext, settlePending } from "./call-context";
import { applyProps, splitParentDependent } from "./set-props";
import { figmaSetEnv } from "./runtime-polyfills";
import { hexToRgba } from "./color";
import { getBounds } from "./serializers";
import { base64ToBytes, getParentNode } from "./write-helpers";
import {
  normalizeTyped,
  effectsOf,
  fontProblem,
  closest,
  lineHeightOf,
  letterSpacingOf,
  type FontRef,
  type NormalizeEnv,
} from "./typed-props.ts";
import { buildTree, checkFills, imageHashes, type TreeInput, type TreeBuild } from "./typed-tree.ts";
import { checkExpectedLines } from "./text-lines.ts";
import { replaceableReferences, REFERENCE_DATA_KEY, REFERENCE_DATA_VALUE } from "./reference.ts";

// ── Shared ──────────────────────────────────────────────────────────────────

const host: FigHost = {
  lookupNode: () => undefined,
  queryReal: () => {
    throw new Error("selectors are not available in typed tools");
  },
  findStyle: () => null,
  findCollection: () => null,
  findVariable: () => null,
  materialize: (b) => materialize(b),
};

const info = (node: any) => ({ id: node.id, name: node.name, type: node.type, bounds: getBounds(node) });

const nodeById = async (id: string, what = "Node") => {
  if (!id) throw new Error(`${what} id is required`);
  const node = await figma.getNodeByIdAsync(id);
  if (!node) throw new Error(`${what} not found: ${id}`);
  return node as any;
};

const isAutoLayout = (node: any) => !!node && "layoutMode" in node && node.layoutMode !== "NONE";

let availableFonts: Font[] | null = null;

// Loads the fonts up front; a missing one fails with the nearest available names.
export const checkFonts = async (fonts: FontRef[]) => {
  const unique = new Map<string, FontRef>();
  for (const f of fonts) unique.set(`${f.family}\u0000${f.style}`, f);
  const failed: FontRef[] = [];
  await Promise.all(
    Array.from(unique.values()).map((f) => figma.loadFontAsync(f).catch(() => failed.push(f))),
  );
  if (!failed.length) return;
  if (!availableFonts) availableFonts = await figma.listAvailableFontsAsync();
  const list = availableFonts.map((f) => f.fontName);
  throw new Error(failed.map((f) => fontProblem(f, list) || `Font ${f.family} ${f.style} could not be loaded.`).join(" "));
};

const STYLE_GETTERS: Record<string, () => Promise<BaseStyle[]>> = {
  PAINT: () => figma.getLocalPaintStylesAsync(),
  TEXT: () => figma.getLocalTextStylesAsync(),
  EFFECT: () => figma.getLocalEffectStylesAsync(),
};

// Normalize env; local styles, variables and collections are loaded only when the input names one.
const typedEnv = async (input: any): Promise<NormalizeEnv> => {
  const text = JSON.stringify(input || {});
  const styles: Record<string, BaseStyle[]> = {};
  if (/Style"\s*:/.test(text)) for (const kind of Object.keys(STYLE_GETTERS)) styles[kind] = await STYLE_GETTERS[kind]();
  const colorVars: Variable[] = /Variable"\s*:/.test(text) ? await figma.variables.getLocalVariablesAsync("COLOR") : [];
  const collections: VariableCollection[] = /variableModes"\s*:/.test(text)
    ? await figma.variables.getLocalVariableCollectionsAsync()
    : [];
  return {
    hexToRgba,
    resolveStyle: (kind, ref) => {
      const list = styles[kind] || [];
      const found = list.find((s) => s.id === ref) || list.find((s) => s.name === ref);
      if (found) return found.id;
      const names = list.map((s) => s.name);
      const near = closest(ref, names);
      throw new Error(
        `No local ${kind.toLowerCase()} style "${ref}"` +
          (near.length ? ` — did you mean "${near[0]}"?` : "") +
          ` Local ${kind.toLowerCase()} styles: ${names.slice(0, 30).join(", ") || "none"} (create_style makes one).`,
      );
    },
    resolveVariable: (kind, ref) => {
      const found = colorVars.find((v) => v.id === ref) || colorVars.find((v) => v.name === ref);
      if (found) return found.id;
      const names = colorVars.map((v) => v.name);
      const near = closest(ref, names);
      throw new Error(
        `No local ${kind.toLowerCase()} variable "${ref}"` +
          (near.length ? ` — did you mean "${near[0]}"?` : "") +
          ` Local ${kind.toLowerCase()} variables: ${names.slice(0, 30).join(", ") || "none"}.`,
      );
    },
    resolveVariableMode: (collectionRef, modeRef) => {
      const col = collections.find((c) => c.id === collectionRef) || collections.find((c) => c.name === collectionRef);
      if (!col) {
        const names = collections.map((c) => c.name);
        const near = closest(collectionRef, names);
        throw new Error(
          `No local variable collection "${collectionRef}"` +
            (near.length ? ` — did you mean "${near[0]}"?` : "") +
            ` Local collections: ${names.slice(0, 20).join(", ") || "none"}.`,
        );
      }
      const mode = col.modes.find((m) => m.modeId === modeRef) || col.modes.find((m) => m.name === modeRef);
      if (!mode) {
        const modeNames = col.modes.map((m) => m.name);
        const near = closest(modeRef, modeNames);
        throw new Error(
          `Collection "${col.name}" has no mode "${modeRef}"` +
            (near.length ? ` — did you mean "${near[0]}"?` : "") +
            ` Modes: ${modeNames.join(", ") || "none"}.`,
        );
      }
      return { collectionId: col.id, modeId: mode.modeId };
    },
  };
};

// Runs a flush under a call context of its own (warnings, deferred work) and settles it.
const flush = async (builder: PlanBuilder) => {
  const ctx = newCallContext();
  setCallContext(ctx);
  try {
    await materialize(builder);
    await settlePending(ctx);
    return ctx.warnings.slice();
  } finally {
    setCallContext(null);
  }
};

// After a failed build: remove what it had created, so the call can simply be retried.
const rollback = (builder: PlanBuilder) => {
  for (const id of Object.keys(builder.result.created)) {
    const n = builder.realNodes.get(id);
    try {
      if (n && !n.removed) n.remove();
    } catch {
      // gone with its parent
    }
  }
};

const round = (v: number) => Math.round(v * 100) / 100;

// Things that went through but are likely not what was meant.
const postChecks = (builder: PlanBuilder) => {
  const warnings: string[] = [];
  for (const n of builder.created) {
    const real = n.node;
    if (!real) continue;
    const label = `"${real.name}" (${real.id})`;
    if (real.type === "TEXT" && typeof real.fontSize === "number" && real.characters.length > 3 && real.width < real.fontSize * 1.5)
      warnings.push(
        `${label} is only ${round(real.width)}px wide and wraps almost every character — give it a width, ` +
          "or FILL inside a parent with a fixed width",
      );
    const parent = real.parent;
    // Only along the parent's direction: across it, FILL in a hugging parent stretches to the
    // tallest (widest) sibling, which works.
    if (parent && isAutoLayout(parent) && parent.primaryAxisSizingMode === "AUTO") {
      if (parent.layoutMode === "HORIZONTAL" && real.layoutSizingHorizontal === "FILL" && parent.layoutSizingHorizontal !== "FILL")
        warnings.push(`${label} is FILL wide inside "${parent.name}", which hugs its content — give "${parent.name}" a width or FILL`);
      if (parent.layoutMode === "VERTICAL" && real.layoutSizingVertical === "FILL" && parent.layoutSizingVertical !== "FILL")
        warnings.push(`${label} is FILL tall inside "${parent.name}", which hugs its content — give "${parent.name}" a height or FILL`);
    }
    if ((real.type === "FRAME" || real.type === "COMPONENT") && !n.svgSource && real.layoutMode === "NONE" && n.opts.width === undefined && n.opts.height === undefined)
      warnings.push(
        `${label} has neither auto-layout nor a size, so it stays ${round(real.width)}×${round(real.height)} — ` +
          'give it width and height (an icon component: the icon\'s size) or layoutMode to hug its content',
      );
    const sizing = (axis: string) => real[`layoutSizing${axis}`];
    if (typeof n.opts.width === "number" && sizing("Horizontal") !== "FILL" && Math.abs(real.width - n.opts.width) > 1 && real.type !== "TEXT")
      warnings.push(`${label} came out ${round(real.width)}px wide, not the ${n.opts.width} asked for`);
    if (typeof n.opts.height === "number" && sizing("Vertical") !== "FILL" && Math.abs(real.height - n.opts.height) > 1 && real.type !== "TEXT")
      warnings.push(`${label} came out ${round(real.height)}px tall, not the ${n.opts.height} asked for`);
  }
  return warnings;
};

const imageHash = (base64: string) => figma.createImage(base64ToBytes(base64)).hash;

// flat: the trees come from a single-node tool's own params, so errors drop the "tree…" path.
// images: create_tree's table of the pictures its imageRef values name.
type TreeRun = { trees: TreeInput[]; images?: Record<string, unknown>; parentId?: string; index?: number; flat?: boolean };

// Builds one or more trees under one parent in a single flush.
const runTrees = async (run: TreeRun) => {
  const parent: any = run.parentId ? await getParentNode(run.parentId) : figma.currentPage;
  const onCurrentPage = parent === figma.currentPage;
  const nested = parent.type !== "PAGE";
  const env = await typedEnv(run.trees);
  const builder = new PlanBuilder(host);
  const treeEnv = Object.assign(imageHashes(imageHash, run.images), env);
  const builds = run.trees.map((tree, i) => {
    try {
      return buildTree(builder, tree, treeEnv, { nested });
    } catch (err: any) {
      const msg = run.flat ? String(err.message).replace(/^tree( \("[^"]*"\))?: /, "") : err.message;
      throw new Error(run.trees.length > 1 ? `item ${i}: ${msg}` : msg);
    }
  });
  for (const b of builds) checkFills(b, nested ? isAutoLayout(parent) : null);
  await checkFonts(builds.reduce((all, b) => all.concat(b.fonts), [] as FontRef[]));
  const index = typeof run.index === "number" ? run.index : null;
  if (!onCurrentPage || index !== null) {
    const parentPlan = builder.wrapExisting(parent);
    builds.forEach((b, i) => b.root.moveTo(parentPlan, index !== null ? index + i : undefined));
  }
  let warnings: string[];
  try {
    warnings = await flush(builder);
  } catch (err: any) {
    rollback(builder);
    throw new Error(`${err && err.message ? err.message : err} (nothing was created — fix and call again)`);
  }
  const expected = builds.reduce((all, b) => all.concat(b.expectedLines), [] as TreeBuild["expectedLines"]);
  const lineWarnings = checkExpectedLines(expected);
  figma.commitUndo();
  warnings = warnings.concat(lineWarnings, postChecks(builder));
  return { builds, builder, warnings };
};

const keyedIds = (b: TreeBuild) => {
  const ids: Record<string, string> = {};
  b.keys.forEach((n, k) => {
    if (n.realId) ids[k] = n.realId;
  });
  return ids;
};

const withWarnings = (data: any, warnings: string[]) => {
  if (warnings.length) data.warnings = warnings;
  return data;
};

const omit = (p: Record<string, any>, keys: string[]) => {
  const out: Record<string, any> = {};
  for (const k of Object.keys(p || {})) if (keys.indexOf(k) < 0) out[k] = p[k];
  return out;
};

const PLACEMENT = ["parentId", "index"];

// ── create_tree and the single-node creators ───────────────────────────────

const createTree = async (p: any) => {
  if (!p.tree || typeof p.tree !== "object" || Array.isArray(p.tree))
    throw new Error('tree is required: one root node object like {"type": "autoLayout", "children": [...]}');
  const { builds, builder, warnings } = await runTrees({ trees: [p.tree], images: p.images, parentId: p.parentId, index: p.index });
  const b = builds[0];
  let root = b.root.node;
  const ids = keyedIds(b);
  const nodes: Record<string, any> = {};
  b.keys.forEach((n, k) => {
    if (b.unwrap && n === b.root) return;
    const real = n.node;
    if (real) nodes[k] = { id: real.id, type: real.type, width: round(real.width), height: round(real.height) };
  });
  let note: string | undefined;
  if (b.unwrap && root && root.parent) {
    const parent = root.parent;
    const children: any[] = Array.from(root.children || []);
    let idx = parent.children.indexOf(root);
    const parentAuto = isAutoLayout(parent);
    const rx = root.x;
    const ry = root.y;
    for (const ch of children) {
      const cx = rx + ch.x;
      const cy = ry + ch.y;
      if (idx >= 0) {
        parent.insertChild(idx, ch);
        idx += 1;
      } else {
        parent.appendChild(ch);
      }
      if (!parentAuto || ch.layoutPositioning === "ABSOLUTE") {
        ch.x = cx;
        ch.y = cy;
      }
    }
    root.remove();
    figma.commitUndo();
    root = children[0] || root;
    note = `unwrapped root wrapper into ${children.length} top-level node(s)`;
  }
  const out: any = { root: info(root), ids, nodes, createdCount: Object.keys(builder.result.created).length };
  if (note) out.note = note;
  return withWarnings(out, warnings);
};

const createOne = async (type: string, p: any) => {
  const { builds, warnings } = await runTrees({
    trees: [Object.assign({ type }, omit(p, PLACEMENT))],
    parentId: p.parentId,
    index: p.index,
    flat: true,
  });
  return withWarnings(info(builds[0].root.node), warnings);
};

// ── update_node ─────────────────────────────────────────────────────────────

const currentState = (node: any) => ({
  layoutMode: "layoutMode" in node ? node.layoutMode : undefined,
  primaryAxisSizingMode: node.primaryAxisSizingMode,
  counterAxisSizingMode: node.counterAxisSizingMode,
  textAutoResize: node.textAutoResize,
  fontName: node.type === "TEXT" && typeof node.fontName !== "symbol" ? node.fontName : null,
  characters: node.type === "TEXT" ? node.characters : undefined,
  width: node.width,
});

const updateNodes = async (nodeIds: string[], typed: Record<string, any>, only?: string) => {
  if (!nodeIds.length) throw new Error("nodeId is required");
  if (!Object.keys(typed).length) throw new Error("nothing to change: pass at least one property");
  const env = await typedEnv(typed);
  const builder = new PlanBuilder(host);
  const fonts: FontRef[] = [];
  const targets: any[] = [];
  for (const id of nodeIds) {
    const node = await nodeById(id);
    if (only && node.type !== only) throw new Error(`${id} is a ${node.type}, not a ${only}`);
    let props: Record<string, any>;
    try {
      const n = normalizeTyped(typed, { nodeType: node.type, creating: false, current: currentState(node) }, env);
      props = n.props;
      fonts.push(...n.fonts);
    } catch (err: any) {
      throw new Error(`${node.name} (${id}): ${err.message}`);
    }
    const { own, later } = splitParentDependent(props);
    if (later.layoutSizingHorizontal === "FILL" || later.layoutSizingVertical === "FILL")
      if (!isAutoLayout(node.parent)) throw new Error(`${node.name} (${id}): FILL needs an auto-layout parent, and "${node.parent.name}" has none`);
    builder.wrapExisting(node).set(Object.assign({}, own, later));
    targets.push(node);
  }
  await checkFonts(fonts);
  const warnings = await flush(builder);
  figma.commitUndo();
  return withWarnings({ nodes: targets.map(info) }, warnings);
};

// ── Reparenting ─────────────────────────────────────────────────────────────

// Puts node at final position `index` among parent's children. insertChild counts positions
// before taking the node out, so moving it down within the same parent needs one more.
const placeAt = (parent: any, node: any, index: number) => {
  const current = node.parent === parent ? parent.children.indexOf(node) : -1;
  const at = current >= 0 && current < index ? index + 1 : index;
  parent.insertChild(Math.min(at, parent.children.length), node);
};

// applyProps outside a flush: its deferred work (style ids, texts) is awaited and its errors
// reach the caller, as in flush().
const applySettled = async (apply: (env: ReturnType<typeof figmaSetEnv>) => void) => {
  const ctx = newCallContext();
  setCallContext(ctx);
  try {
    apply(figmaSetEnv());
    await settlePending(ctx);
  } finally {
    setCallContext(null);
  }
};

const reparentNodes = async (p: any, nodeIds: string[]) => {
  if (!nodeIds.length) throw new Error("nodeIds is required");
  const parent: any = await getParentNode(p.parentId);
  const results: any[] = [];
  const index = typeof p.index === "number" ? p.index : null;
  let prev: any = null;
  for (const id of nodeIds) {
    const node = await nodeById(id);
    for (let a: any = parent; a; a = a.parent)
      if (a.id === node.id) throw new Error(`cannot move "${node.name}" into itself or its own child "${parent.name}"`);
    if (index === null) parent.appendChild(node);
    // The first lands at `index`, the rest right after the one before (insertChild counts
    // positions before taking the node out, so "after prev" needs no correction).
    else if (prev) parent.insertChild(Math.min(parent.children.indexOf(prev) + 1, parent.children.length), node);
    else placeAt(parent, node, index);
    prev = node;
    results.push({ id: node.id, name: node.name, parentId: parent.id, index: parent.children.indexOf(node) });
  }
  figma.commitUndo();
  return { parent: { id: parent.id, name: parent.name, autoLayout: isAutoLayout(parent) }, results };
};

const box = (n: any) => ({ x: n.x, y: n.y, w: n.width, h: n.height });

// Wraps sibling nodes into a new auto-layout frame at their place; direction and gap are read
// from the current arrangement unless given.
const wrapInAutoLayout = async (p: any, nodeIds: string[]) => {
  if (!nodeIds.length) throw new Error("nodeIds is required");
  const nodes: any[] = [];
  for (const id of nodeIds) nodes.push(await nodeById(id));
  const parent = nodes[0].parent;
  if (!parent || nodes.some((n) => n.parent !== parent))
    throw new Error("all nodes must have the same parent — move them together first with reparent_nodes");
  const boxes = nodes.map(box);
  const minX = Math.min(...boxes.map((b) => b.x));
  const minY = Math.min(...boxes.map((b) => b.y));
  const maxX = Math.max(...boxes.map((b) => b.x + b.w));
  const maxY = Math.max(...boxes.map((b) => b.y + b.h));
  const byY = nodes.slice().sort((a, b) => a.y - b.y);
  const byX = nodes.slice().sort((a, b) => a.x - b.x);
  const stacked = byY.every((n, i) => i === 0 || n.y >= byY[i - 1].y + byY[i - 1].height - 1);
  const layoutMode = p.layoutMode ? String(p.layoutMode).toUpperCase() : stacked ? "VERTICAL" : "HORIZONTAL";
  const ordered = layoutMode === "VERTICAL" ? byY : byX;
  let gap = 0;
  if (ordered.length > 1) {
    const gaps = ordered.slice(1).map((n, i) =>
      layoutMode === "VERTICAL" ? n.y - (ordered[i].y + ordered[i].height) : n.x - (ordered[i].x + ordered[i].width),
    );
    gap = Math.max(0, Math.round(gaps.reduce((a, b) => a + b, 0) / gaps.length));
  }
  const typed = omit(p, ["nodeIds", "nodeId"]);
  typed.layoutMode = layoutMode;
  if (typed.itemSpacing === undefined) typed.itemSpacing = gap;
  if (typed.name === undefined) typed.name = layoutMode === "VERTICAL" ? "Stack" : "Row";
  const env = await typedEnv(typed);
  const { props } = normalizeTyped(typed, { nodeType: "FRAME", creating: true, nested: parent.type !== "PAGE" }, env);
  const { own, later } = splitParentDependent(props);
  const origIndex = new Map<any, number>(nodes.map((n) => [n, parent.children.indexOf(n)]));
  const index = Math.min(...Array.from(origIndex.values()));
  const frame = figma.createFrame();
  try {
    await applySettled((setEnv) => {
      applyProps(frame, own, setEnv);
      parent.insertChild(index, frame);
      if (!isAutoLayout(parent)) {
        frame.x = minX - frame.paddingLeft;
        frame.y = minY - frame.paddingTop;
      }
      for (const n of ordered) frame.appendChild(n);
      applyProps(frame, later, setEnv);
    });
  } catch (err: any) {
    // Put the nodes back in their old order and drop the wrapper.
    if (!frame.removed) {
      nodes
        .slice()
        .sort((a, b) => (origIndex.get(b) as number) - (origIndex.get(a) as number))
        .forEach((n) => {
          if (n.parent === frame) parent.insertChild(Math.min(index, parent.children.length), n);
        });
      frame.remove();
    }
    throw err;
  }
  figma.commitUndo();
  return Object.assign(info(frame), {
    layoutMode,
    itemSpacing: frame.itemSpacing,
    children: ordered.map((n) => ({ id: n.id, name: n.name })),
    note: isAutoLayout(parent) ? undefined : `placed where the nodes were (${round(minX)}, ${round(minY)}, ${round(maxX - minX)}×${round(maxY - minY)})`,
  });
};

// ── Components ──────────────────────────────────────────────────────────────

const addTextProperties = (comp: any, names: string[] | "all") => {
  const texts = comp.findAll((n: any) => n.type === "TEXT");
  const wanted = names === "all" ? Array.from(new Set(texts.map((t: any) => t.name))) as string[] : names;
  const keys: Record<string, string> = {};
  const defs = comp.componentPropertyDefinitions || {};
  for (const name of wanted) {
    const layers = texts.filter((t: any) => t.name === name);
    if (!layers.length) {
      const known = Array.from(new Set(texts.map((t: any) => t.name))).slice(0, 20).join(", ");
      throw new Error(`no TEXT layer named "${name}" in "${comp.name}" (text layers: ${known || "none"})`);
    }
    let key = Object.keys(defs).find((k) => k.split("#")[0] === name && defs[k].type === "TEXT");
    if (!key) key = comp.addComponentProperty(name, "TEXT", layers[0].characters) as string;
    for (const layer of layers)
      layer.componentPropertyReferences = Object.assign({}, layer.componentPropertyReferences || {}, { characters: key });
    keys[name] = key!;
  }
  return keys;
};

// textProperties must name text layers that exist — checked before anything is created.
const checkTextNames = (names: any, available: string[], owner: string) => {
  if (names === undefined || names === "all") return;
  const list: string[] = Array.isArray(names) ? names.map(String) : [String(names)];
  const known = Array.from(new Set(available));
  for (const name of list)
    if (known.indexOf(name) < 0) {
      const near = closest(name, known);
      throw new Error(
        `no TEXT layer named "${name}" in "${owner}"${near.length ? ` — did you mean "${near[0]}"?` : ""} ` +
          `(text layers: ${known.slice(0, 20).join(", ") || "none"}). Nothing was created.`,
      );
    }
};

// Names of the text nodes of a create_tree tree (a text without a name is named by its text).
const treeTextNames = (n: any): string[] => {
  if (!n || typeof n !== "object") return [];
  const own = n.type === "text" ? [String(n.name !== undefined ? n.name : n.text)] : [];
  return own.concat(...(Array.isArray(n.children) ? n.children.map(treeTextNames) : []));
};

const createComponent = async (p: any) => {
  let comp: any;
  let warnings: string[] = [];
  if (p.nodeId) {
    const node = await nodeById(p.nodeId);
    const texts = typeof node.findAll === "function" ? node.findAll((n: any) => n.type === "TEXT") : [];
    checkTextNames(p.textProperties, texts.map((t: any) => t.name), node.name);
    if (node.type === "COMPONENT") {
      // An existing component: only adds text properties.
      if (!p.textProperties) throw new Error(`${p.nodeId} is already a component — pass textProperties to add text properties to it`);
      comp = node;
    } else {
      if (node.type === "PAGE" || node.type === "DOCUMENT") throw new Error("a page cannot become a component");
      for (let a = node.parent; a; a = a.parent)
        if (a.type === "INSTANCE") throw new Error(`"${node.name}" is inside an instance — it cannot become a component`);
      comp = figma.createComponentFromNode(node);
    }
    if (p.name) comp.name = p.name;
  } else if (p.tree) {
    const tree = Object.assign({}, p.tree, { type: "component" }, p.name ? { name: p.name } : {});
    checkTextNames(p.textProperties, treeTextNames(tree), tree.name || "the component");
    const run = await runTrees({ trees: [tree], parentId: p.parentId, index: p.index });
    comp = run.builds[0].root.node;
    warnings = run.warnings;
  } else throw new Error("pass nodeId (a frame to turn into a component) or tree (a new component's content)");
  if (p.textProperties) addTextProperties(comp, p.textProperties);
  figma.commitUndo();
  return withWarnings(Object.assign(info(comp), { properties: propertyKeys(comp) }), warnings);
};

// Every property of a component (textProperty/visibleProperty of a tree included): name → key.
const propertyKeys = (comp: any) => {
  // A variant has no definitions of its own: they live on its set.
  const owner = comp.parent && comp.parent.type === "COMPONENT_SET" ? comp.parent : comp;
  const keys: Record<string, string> = {};
  for (const key of Object.keys(owner.componentPropertyDefinitions || {})) keys[key.split("#")[0]] = key;
  return keys;
};

const INSTANCE_FIELDS = ["name", "x", "y", "texts", "props", "nestedProps", "layoutSizingHorizontal", "layoutSizingVertical", "layoutPositioning", "width", "height", "visible"];

const createInstances = async (p: any) => {
  if (!p.componentId) throw new Error("componentId is required");
  const comp = await nodeById(p.componentId, "Component");
  if (comp.type !== "COMPONENT" && comp.type !== "COMPONENT_SET")
    throw new Error(`${p.componentId} is a ${comp.type}, not a component — create_component turns a frame into one`);
  const base: any = { type: "instance", componentId: comp.id };
  for (const k of INSTANCE_FIELDS) if (p[k] !== undefined) base[k] = p[k];
  const items: any[] = Array.isArray(p.items) && p.items.length ? p.items : [{}];
  const trees = items.map((item, i) => {
    if (!item || typeof item !== "object") throw new Error(`items[${i}] must be an object`);
    const t = Object.assign({}, base, omit(item, ["type", "componentId"]));
    if (item.texts && base.texts) t.texts = Object.assign({}, base.texts, item.texts);
    if (item.props && base.props) t.props = Object.assign({}, base.props, item.props);
    if (item.nestedProps && base.nestedProps) t.nestedProps = Object.assign({}, base.nestedProps, item.nestedProps);
    return t;
  });
  const { builds, warnings } = await runTrees({ trees, parentId: p.parentId, index: p.index, flat: true });
  const nodes = builds.map((b) => info(b.root.node));
  return withWarnings(nodes.length === 1 ? nodes[0] : { instances: nodes }, warnings);
};

const combineAsVariants = async (p: any, ids: string[]) => {
  if (ids.length < 2) throw new Error("componentIds needs at least two components");
  const comps: any[] = [];
  for (const id of ids) {
    const c = await nodeById(id, "Component");
    if (c.type !== "COMPONENT") throw new Error(`${id} ("${c.name}") is a ${c.type}, not a component`);
    comps.push(c);
  }
  if (p.variantNames !== undefined) {
    if (!Array.isArray(p.variantNames) || p.variantNames.length !== comps.length)
      throw new Error("variantNames must list one name per component, in the same order");
    comps.forEach((c, i) => (c.name = String(p.variantNames[i])));
  }
  const bad = comps.filter((c) => c.name.indexOf("=") < 0);
  if (bad.length)
    throw new Error(
      `variant names must look like "Property=Value" (e.g. "State=Hover, Size=Large"); ${bad.map((c) => `"${c.name}"`).join(", ")} do not — pass variantNames`,
    );
  const parent: any = p.parentId ? await getParentNode(p.parentId) : comps[0].parent;
  const set = figma.combineAsVariants(comps, parent);
  if (p.name) set.name = p.name;
  // Figma leaves the variants on top of each other; lay them out.
  const env = await typedEnv({});
  const typed = {
    layoutMode: p.layoutMode || "HORIZONTAL",
    itemSpacing: p.itemSpacing !== undefined ? p.itemSpacing : 24,
    padding: p.padding !== undefined ? p.padding : 24,
  };
  const layout = normalizeTyped(typed, { nodeType: "FRAME", creating: true }, env).props;
  await applySettled((setEnv) => applyProps(set, layout, setEnv));
  figma.commitUndo();
  return Object.assign(info(set), {
    variants: set.children.map((c: any) => ({ id: c.id, name: c.name })),
    properties: Object.keys(set.componentPropertyDefinitions || {}),
  });
};

// ── Images and SVG ──────────────────────────────────────────────────────────

const importImage = async (p: any) => {
  const scaleMode = p.scaleMode ? String(p.scaleMode).toUpperCase() : "FILL";
  if (p.nodeId) {
    if (!p.imageData) throw new Error("imageData (base64) or filePath is required");
    const node = await nodeById(p.nodeId);
    if (!("fills" in node)) throw new Error(`${node.type} "${node.name}" has no fills to put an image in`);
    const hash = imageHash(p.imageData);
    node.fills = [{ type: "IMAGE", imageHash: hash, scaleMode }];
    if (p.locked !== undefined) node.locked = !!p.locked;
    figma.commitUndo();
    return Object.assign(info(node), { imageHash: hash });
  }
  // Re-importing a named picture (a Reference) replaces the earlier reference with that name where
  // the new one goes — removed once the new one exists, so a failed import loses nothing.
  let replaced: any[] = [];
  if (p.replace && p.name) {
    const parent: any = p.parentId ? await getParentNode(p.parentId) : figma.currentPage;
    replaced = replaceableReferences(parent, p.name);
  }
  const markReference = (node: any) => {
    if (!p.replace) return;
    node.setPluginData(REFERENCE_DATA_KEY, REFERENCE_DATA_VALUE);
    for (const old of replaced) if (old !== node && !old.removed) old.remove();
    figma.commitUndo();
  };
  // An image over Figma's 4096px limit arrives cut into tiles: one frame with a rectangle
  // per tile, each with its own image hash.
  if (Array.isArray(p.tiles) && p.tiles.length) {
    const kids = p.tiles.map((t: any, i: number) =>
      Object.assign({ type: "image", name: `Tile ${i + 1}`, x: t.x, y: t.y, width: t.width, height: t.height, imageData: t.imageData },
        p.scaleMode ? { scaleMode } : {}),
    );
    const tree = Object.assign(
      { type: "frame", name: p.name || "Image", width: p.width || 200, height: p.height || 200, clipsContent: true, children: kids },
      omit(p, PLACEMENT.concat(["nodeId", "filePath", "tiles", "width", "height", "scaleMode", "replace"])),
    );
    const { builds, warnings } = await runTrees({ trees: [tree], parentId: p.parentId, index: p.index, flat: true });
    const node = builds[0].root.node;
    markReference(node);
    const tiles = (node.children || []).map((c: any) => {
      const paint = (c.fills || []).find((f: any) => f.type === "IMAGE");
      return { id: c.id, imageHash: paint ? paint.imageHash : undefined };
    });
    return withWarnings(Object.assign(info(node), { tiles }), warnings);
  }
  if (!p.imageData) throw new Error("imageData (base64) or filePath is required");
  const tree = Object.assign({ type: "image", width: 200, height: 200 }, omit(p, PLACEMENT.concat(["nodeId", "filePath", "replace"])));
  const { builds, warnings } = await runTrees({ trees: [tree], parentId: p.parentId, index: p.index, flat: true });
  const node = builds[0].root.node;
  markReference(node);
  // The hash lets use_figma scripts and create_tree (imageHash) reuse the image without re-reading the file.
  const paint = (node.fills || []).find((f: any) => f.type === "IMAGE");
  return withWarnings(Object.assign(info(node), { imageHash: paint ? paint.imageHash : undefined }), warnings);
};

const importSvg = async (p: any) => {
  if (!p.svg) throw new Error("svg (markup) or filePath is required");
  const tree = Object.assign({ type: "svg" }, omit(p, PLACEMENT.concat(["filePath"])));
  const { builds, warnings } = await runTrees({ trees: [tree], parentId: p.parentId, index: p.index, flat: true });
  return withWarnings(info(builds[0].root.node), warnings);
};

// ── Clone with a map of the copy's descendants ─────────────────────────────

const MAX_DESCENDANTS = 300;

const cloneNode = async (p: any, nodeId: string) => {
  const node = await nodeById(nodeId);
  const clone = node.clone();
  if (p.parentId) {
    const parent: any = await getParentNode(p.parentId);
    if (typeof p.index === "number") placeAt(parent, clone, p.index);
    else parent.appendChild(clone);
  } else if (typeof p.index === "number" && clone.parent) {
    placeAt(clone.parent, clone, p.index);
  }
  if (p.x != null) clone.x = p.x;
  if (p.y != null) clone.y = p.y;
  if (p.name) clone.name = p.name;
  const descendants: any[] = [];
  let truncated = false;
  const walk = (src: any, copy: any) => {
    if (!("children" in src) || !("children" in copy)) return;
    const n = Math.min(src.children.length, copy.children.length);
    for (let i = 0; i < n; i++) {
      if (descendants.length >= MAX_DESCENDANTS) {
        truncated = true;
        return;
      }
      const s = src.children[i];
      const c = copy.children[i];
      descendants.push({ sourceId: s.id, id: c.id, name: c.name, type: c.type });
      walk(s, c);
    }
  };
  walk(node, clone);
  figma.commitUndo();
  const out: any = Object.assign(info(clone), { descendants });
  if (truncated) out.truncated = true;
  return out;
};

// ── Pages ───────────────────────────────────────────────────────────────────

const createPage = async (p: any) => {
  const page = figma.createPage();
  if (p.name) page.name = p.name;
  if (p.background) {
    const { r, g, b } = hexToRgba(p.background);
    page.backgrounds = [{ type: "SOLID", color: { r, g, b } }];
  }
  if (p.switchTo !== false) await figma.setCurrentPageAsync(page);
  figma.commitUndo();
  return { id: page.id, name: page.name, current: figma.currentPage.id === page.id };
};

const setCurrentPage = async (p: any) => {
  const pages = figma.root.children;
  const page = pages.find((pg) => pg.id === p.pageId) || pages.find((pg) => pg.name === p.name || pg.name === p.pageId);
  if (!page) {
    const names = pages.map((pg) => `"${pg.name}" (${pg.id})`).join(", ");
    throw new Error(`Page not found: ${p.pageId || p.name}. Pages: ${names}`);
  }
  await figma.setCurrentPageAsync(page);
  return { id: page.id, name: page.name };
};

// ── Effects and styles ──────────────────────────────────────────────────────

const setEffects = async (p: any, nodeIds: string[]) => {
  if (!nodeIds.length) throw new Error("nodeIds is required");
  const effects = effectsOf(p.effects, { hexToRgba });
  const results: any[] = [];
  for (const id of nodeIds) {
    const node = await nodeById(id);
    if (!("effects" in node)) {
      results.push({ nodeId: id, error: `${node.type} has no effects` });
      continue;
    }
    node.effects = effects;
    results.push({ nodeId: id, name: node.name, effects: effects.length });
  }
  figma.commitUndo();
  return { results };
};

const createStyle = async (p: any) => {
  const kind = String(p.styleType || "").toUpperCase();
  if (!p.name) throw new Error("name is required");
  let style: any;
  if (kind === "PAINT") {
    if (!p.color && !p.fills) throw new Error('a PAINT style needs color, e.g. "#1A1A1A"');
    style = figma.createPaintStyle();
    style.paints = normalizeTyped({ fillColor: p.color, fills: p.fills }, { nodeType: "RECTANGLE", creating: false }, { hexToRgba }).props.fills;
  } else if (kind === "TEXT") {
    const font = { family: p.fontFamily || "Inter", style: p.fontStyle || "Regular" };
    await checkFonts([font]);
    style = figma.createTextStyle();
    style.fontName = font;
    if (p.fontSize !== undefined) style.fontSize = p.fontSize;
    if (p.lineHeight !== undefined) style.lineHeight = lineHeightOf(p.lineHeight);
    if (p.letterSpacing !== undefined) style.letterSpacing = letterSpacingOf(p.letterSpacing);
    if (p.textCase !== undefined) style.textCase = String(p.textCase).toUpperCase();
    if (p.textDecoration !== undefined) style.textDecoration = String(p.textDecoration).toUpperCase();
  } else if (kind === "EFFECT") {
    style = figma.createEffectStyle();
    style.effects = effectsOf(p.effects, { hexToRgba });
  } else throw new Error(`styleType must be PAINT, TEXT or EFFECT, got: ${p.styleType}`);
  style.name = p.name;
  if (p.description) style.description = p.description;
  figma.commitUndo();
  return { id: style.id, name: style.name, type: style.type };
};

// ── Dispatch ────────────────────────────────────────────────────────────────

const ids = (request: any) => (request.nodeIds || []).filter((x: any) => typeof x === "string" && x);

export const handleTypedRequest = async (request: any): Promise<any | null> => {
  const p = request.params || {};
  let data: any;
  switch (request.type) {
    case "create_tree":
      data = await createTree(p);
      break;
    case "create_frame":
      data = await createOne("frame", p);
      break;
    case "create_rectangle":
      data = await createOne("rectangle", p);
      break;
    case "create_ellipse":
      data = await createOne("ellipse", p);
      break;
    case "create_text":
      data = await createOne("text", p);
      break;
    case "update_node":
      data = await updateNodes(ids(request), omit(p, ["nodeId", "nodeIds"]));
      break;
    case "set_instance_properties": {
      const typed: any = {};
      if (p.props !== undefined) typed.props = p.props;
      if (p.texts !== undefined) typed.texts = p.texts;
      if (p.nestedProps !== undefined) typed.nestedProps = p.nestedProps;
      data = await updateNodes(ids(request), typed, "INSTANCE");
      break;
    }
    case "reparent_nodes":
      data = await reparentNodes(p, ids(request));
      break;
    case "wrap_in_auto_layout":
      data = await wrapInAutoLayout(p, ids(request));
      break;
    case "create_component":
      data = await createComponent(p);
      break;
    case "create_instance":
      data = await createInstances(p);
      break;
    case "combine_as_variants":
      data = await combineAsVariants(p, ids(request));
      break;
    case "import_image":
      data = await importImage(p);
      break;
    case "import_svg":
      data = await importSvg(p);
      break;
    case "clone_node":
      data = await cloneNode(p, ids(request)[0]);
      break;
    case "create_page":
      data = await createPage(p);
      break;
    case "set_current_page":
      data = await setCurrentPage(p);
      break;
    case "set_effects":
      data = await setEffects(p, ids(request));
      break;
    case "create_style":
      data = await createStyle(p);
      break;
    default:
      return null;
  }
  return { type: request.type, requestId: request.requestId, data };
};
