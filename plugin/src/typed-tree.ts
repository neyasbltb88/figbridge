// create_tree's JSON tree → a $fig plan (fig-builder/plan.ts). Pure module: images are turned
// into hashes through TreeEnv, so the translation is unit-tested with a stub builder host.
//
// A tree node is {type, key?, children?, …typed props}; typed props are normalized by
// typed-props.ts. The plan is materialized by the same engine as use_figma's $fig, which loads
// fonts, creates top-down and applies parent-dependent sizing after insertion.

import { PlanBuilder, PlanNode, isNodeId } from "./fig-builder/plan.ts";
import { normalizeTyped, sizeSvg, closest, type FontRef, type NormalizeEnv } from "./typed-props.ts";

export type TreeInput = Record<string, any>;

export type TreeEnv = NormalizeEnv & {
  // Image bytes (base64) → an image hash; plugin side calls figma.createImage.
  imageHash?(base64: string): string;
  // An imageRef of the request's images table (one entry per picture file the server read) → its
  // hash; undefined when the table has no such ref.
  imageRef?(ref: string): string | undefined;
};

export type TreeBuild = {
  root: PlanNode;
  keys: Map<string, PlanNode>;
  fonts: FontRef[];
  // Plan nodes with FILL sizing, checked against their parents before the flush.
  fills: PlanNode[];
  expectedLines: { node: PlanNode; lines: number }[];
  unwrap: boolean;
};

export const TREE_TYPES = ["frame", "autoLayout", "component", "text", "rectangle", "ellipse", "image", "svg", "instance"];

const NODE_TYPE: Record<string, string> = {
  frame: "FRAME",
  autoLayout: "FRAME",
  component: "COMPONENT",
  text: "TEXT",
  rectangle: "RECTANGLE",
  ellipse: "ELLIPSE",
  image: "RECTANGLE",
  svg: "FRAME",
  instance: "INSTANCE",
};

const CONTAINERS = ["frame", "autoLayout", "component"];
const STRUCTURE_KEYS = ["type", "key", "children", "textProperty", "visibleProperty", "swapProperty", "lines", "unwrap"];
const IMAGE_KEYS = ["imageData", "imageHash", "imageRef", "scaleMode", "filePath"];
const SCALE_MODES = ["FILL", "FIT", "CROP", "TILE"];

const pathOf = (path: string, key?: string) => (key ? `${path} ("${key}")` : path);

// imageHashes hashes each picture of a call once: an imageRef of the images table once per ref, an
// inline imageData once per distinct string (an inline tree may repeat one).
export const imageHashes = (hash: (base64: string) => string, images?: Record<string, unknown>) => {
  const byData = new Map<string, string>();
  const byRef = new Map<string, string>();
  const imageHash = (base64: string) => {
    let h = byData.get(base64);
    if (h === undefined) {
      h = hash(base64);
      byData.set(base64, h);
    }
    return h;
  };
  const imageRef = (ref: string) => {
    let h = byRef.get(ref);
    if (h === undefined) {
      const data = images && Object.prototype.hasOwnProperty.call(images, ref) ? images[ref] : undefined;
      if (typeof data !== "string" || !data) return undefined;
      h = imageHash(data);
      byRef.set(ref, h);
    }
    return h;
  };
  return { imageHash, imageRef };
};

export const buildTree = (builder: PlanBuilder, tree: TreeInput, env: TreeEnv, opts: { nested: boolean }): TreeBuild => {
  const keys = new Map<string, PlanNode>();
  const fonts: FontRef[] = [];
  const fills: PlanNode[] = [];
  const expectedLines: { node: PlanNode; lines: number }[] = [];
  // Instances of components defined later in the same tree resolve after the walk.
  const pendingInstances: { node: PlanNode; key: string; at: string }[] = [];
  const instances: PlanNode[] = [];

  const walk = (input: TreeInput, path: string, nested: boolean, inComponent: boolean): PlanNode => {
    if (!input || typeof input !== "object" || Array.isArray(input))
      throw new Error(`${path} must be an object like {"type": "frame", …}`);
    const kind = input.type;
    if (typeof kind !== "string" || TREE_TYPES.indexOf(kind) < 0) {
      const near = typeof kind === "string" ? closest(kind, TREE_TYPES) : [];
      throw new Error(
        `${path}.type must be one of ${TREE_TYPES.join(", ")}, got: ${JSON.stringify(kind)}` +
          (near.length ? ` — did you mean "${near[0]}"?` : ""),
      );
    }
    const key = input.key;
    if (key !== undefined && (typeof key !== "string" || !key)) throw new Error(`${path}.key must be a non-empty string`);
    if (key && keys.has(key)) throw new Error(`${pathOf(path, key)}: key "${key}" is used twice — keys must be unique`);
    const where = pathOf(path, key);
    if (input.children !== undefined && CONTAINERS.indexOf(kind) < 0)
      throw new Error(`${where}: a ${kind} cannot have children — only frame, autoLayout and component can`);
    if (input.children !== undefined && !Array.isArray(input.children)) throw new Error(`${where}.children must be an array`);
    if (input.unwrap !== undefined) {
      if (typeof input.unwrap !== "boolean") throw new Error(`${where}.unwrap must be true or false`);
      if (input.unwrap) {
        if (path !== "tree") throw new Error(`${where}: unwrap is only allowed on the root node`);
        if (CONTAINERS.indexOf(kind) < 0) throw new Error(`${where}: unwrap only works on a container node`);
      }
    }

    const typed: Record<string, any> = {};
    for (const k of Object.keys(input)) {
      if (STRUCTURE_KEYS.indexOf(k) >= 0) continue;
      if (kind === "image" && IMAGE_KEYS.indexOf(k) >= 0) continue;
      if (kind === "svg" && k === "svg") continue;
      if (kind === "instance" && (k === "componentId" || k === "componentKey")) continue;
      typed[k] = input[k];
    }
    if (kind === "autoLayout" && typed.layoutMode === undefined) typed.layoutMode = "HORIZONTAL";
    if (kind === "autoLayout" && typed.layoutMode === "NONE")
      throw new Error(`${where}: an autoLayout needs layoutMode HORIZONTAL or VERTICAL — use type "frame" for no layout`);

    // SVGs are scaled through their own width/height attributes, not by resizing the frame.
    let svgSource: string | null = null;
    if (kind === "svg") {
      if (typeof input.svg !== "string" || input.svg.indexOf("<svg") < 0)
        throw new Error(`${where}.svg must be SVG markup ("<svg …>…</svg>")`);
      svgSource = sizeSvg(input.svg, typed.width, typed.height);
      delete typed.width;
      delete typed.height;
    }

    const nodeType = NODE_TYPE[kind];
    let normalized;
    try {
      normalized = normalizeTyped(typed, { nodeType: kind === "svg" ? "VECTOR_FRAME" : nodeType, creating: true, nested }, env);
    } catch (err: any) {
      throw new Error(`${where}: ${err && err.message}`);
    }
    const props = normalized.props;
    fonts.push(...normalized.fonts);
    if (kind === "svg") {
      delete props.width;
      delete props.height;
    }

    if (kind === "image") {
      const scaleMode = input.scaleMode !== undefined ? String(input.scaleMode).toUpperCase() : "FILL";
      if (SCALE_MODES.indexOf(scaleMode) < 0) throw new Error(`${where}.scaleMode must be one of ${SCALE_MODES.join(", ")}`);
      let hash = input.imageHash;
      if (hash === undefined && input.imageRef !== undefined) {
        hash = env.imageRef ? env.imageRef(String(input.imageRef)) : undefined;
        if (hash === undefined) throw new Error(`${where}: imageRef ${JSON.stringify(input.imageRef)} is not in the request's images`);
      } else if (hash === undefined) {
        if (typeof input.imageData !== "string" || !input.imageData)
          throw new Error(`${where}: an image needs filePath (a PNG/JPG on disk), imageData (base64) or imageHash`);
        if (!env.imageHash) throw new Error(`${where}: images are not available here`);
        hash = env.imageHash(input.imageData);
      }
      props.fills = [{ type: "IMAGE", imageHash: hash, scaleMode }];
    }

    if (input.lines !== undefined) {
      if (kind !== "text") throw new Error(`${where}: lines only works on a text node`);
      if (typeof input.lines !== "number" || !Number.isInteger(input.lines) || input.lines < 1)
        throw new Error(`${where}.lines must be a positive integer (number of lines), got: ${JSON.stringify(input.lines)}`);
    }

    let node: PlanNode;
    if (kind === "svg") node = builder.createSvg(svgSource!, props, false);
    else if (kind === "instance") {
      // A componentId that is not an id is taken as the key of a component in this tree.
      const localKey =
        typeof input.componentKey === "string" ? input.componentKey
        : input.componentId !== undefined && !isNodeId(String(input.componentId)) ? String(input.componentId)
        : null;
      if (localKey !== null) {
        node = builder.createInstance("0:0", props);
        pendingInstances.push({ node, key: localKey, at: where });
      } else if (input.componentId !== undefined) {
        node = builder.createInstance(String(input.componentId), props);
      } else throw new Error(`${where}: an instance needs componentId (an existing component) or componentKey (the key of a component in this tree)`);
    } else node = builder.create(kind === "image" ? "rectangle" : kind, [props]);

    if (input.lines !== undefined) expectedLines.push({ node, lines: input.lines });

    if (input.textProperty !== undefined || input.visibleProperty !== undefined || input.swapProperty !== undefined) {
      if (!inComponent) throw new Error(`${where}: textProperty/visibleProperty/swapProperty only work inside a component`);
      if (input.textProperty !== undefined) {
        if (kind !== "text") throw new Error(`${where}: textProperty goes on a text node`);
        node.textProp(String(input.textProperty));
      }
      if (input.visibleProperty !== undefined) node.booleanProp(String(input.visibleProperty));
      if (input.swapProperty !== undefined) {
        if (kind !== "instance") throw new Error(`${where}: swapProperty goes on an instance (e.g. the icon of a menu item)`);
        node.instanceSwapProp(String(input.swapProperty));
      }
    }
    if (kind === "instance") instances.push(node);
    if (props.layoutSizingHorizontal === "FILL" || props.layoutSizingVertical === "FILL") fills.push(node);
    if (key) keys.set(key, node);

    const children: TreeInput[] = input.children || [];
    children.forEach((c, i) => {
      const child = walk(c, `${where}.children[${i}]`, true, inComponent || kind === "component");
      child.moveTo(node);
    });
    return node;
  };

  const root = walk(tree, "tree", opts.nested, false);
  for (const { node, key, at } of pendingInstances) {
    const comp = keys.get(key);
    if (!comp)
      throw new Error(`${at}: "${key}" is neither a component id like "12:34" nor the key of a component in this tree`);
    if (comp.nodeType !== "COMPONENT") throw new Error(`${at}: componentKey "${key}" is a ${comp.nodeType}, not a component`);
    for (let p: PlanNode | null = node.parent; p; p = p.parent)
      if (p === comp) throw new Error(`${at}: an instance of "${key}" cannot sit inside "${key}" itself`);
    node.compRef = comp;
  }
  // A swap property may name a component of this tree by its key: {"props": {"Icon": "icon-cart"}}.
  // The text stays alongside: a TEXT property whose value happens to be a key keeps it.
  for (const node of instances) {
    const values = node.opts.props;
    if (!values || typeof values !== "object") continue;
    for (const name of Object.keys(values)) {
      const ref = typeof values[name] === "string" ? keys.get(values[name]) : undefined;
      if (ref && ref.nodeType === "COMPONENT") values[name] = { _type: "componentRef", plan: ref, text: values[name] };
    }
  }
  return { root, keys, fonts, fills, expectedLines, unwrap: tree.unwrap === true };
};

const isAutoLayoutPlan = (n: PlanNode) => n.opts.layoutMode === "HORIZONTAL" || n.opts.layoutMode === "VERTICAL";

// FILL needs an auto-layout parent: checked inside the tree here, against an existing parent by
// the caller (parentAutoLayout).
export const checkFills = (build: TreeBuild, parentAutoLayout: boolean | null) => {
  for (const n of build.fills) {
    const parent = n.parent;
    const label = `"${n.name}"`;
    if (parent && parent.kind === "create") {
      if (!isAutoLayoutPlan(parent))
        throw new Error(
          `${label} uses FILL inside "${parent.name}", which has no auto-layout — give "${parent.name}" a layoutMode, ` +
            "or give the child a width (FIXED)",
        );
    } else if (n === build.root && parentAutoLayout === false) {
      throw new Error(`${label} uses FILL, but its parent has no auto-layout — FILL only works inside an auto-layout frame`);
    } else if (n === build.root && parentAutoLayout === null) {
      throw new Error(`${label} uses FILL at the page root — FILL only works inside an auto-layout frame (pass parentId)`);
    }
  }
};
