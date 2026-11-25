// $fig plan model — plan nodes, style and variable handles, the queue of operations on real
// nodes, and the $fig API that builds them. Pure module: everything Figma-bound goes through
// FigHost, so plans are unit-tested with stub nodes and materialized by materialize.ts.
//
// Unmaterialized plan nodes are edited in place (set merges into opts, append reparents in the
// plan); materialized ones and wrappers of existing nodes queue operations for the next flush.

import { gradientPaint } from "../color.ts";

export type FigDoneResult = {
  created: Record<string, string>;
  updated: Record<string, string>;
  deleted: Record<string, string>;
};

export type FigHost = {
  // undefined — not preloaded (resolved at flush); null — known to be missing.
  lookupNode(id: string): any | null | undefined;
  queryReal(selector: string, scope: any | null): any[];
  findStyle(nameOrId: string): any | null;
  findCollection(idOrName: string): any | null;
  findVariable(idOrName: string, collectionId?: string): any | null;
  materialize(builder: PlanBuilder): Promise<FigDoneResult>;
};

export type PropKind = "TEXT" | "BOOLEAN" | "INSTANCE_SWAP";

const NODE_ID_RE = /^I?\d+:\d+(;I?\d+:\d+)*$/;
export const isNodeId = (s: any) => typeof s === "string" && NODE_ID_RE.test(s);

const isPlainObject = (v: any) => !!v && typeof v === "object" && !Array.isArray(v) && !(v instanceof PlanNode);

const libraryKeyError = (key: string) =>
  new Error(
    `"${key}" is not a local node id. Library component/style/variable keys are not supported here — ` +
      "use ids of nodes in this file (e.g. \"12:34\").",
  );

// ── Plan nodes ──────────────────────────────────────────────────────────────

export type PlanNodeKind = "create" | "existing" | "clone";

const CREATE_TYPES: Record<string, string> = {
  frame: "FRAME",
  autoLayout: "FRAME",
  rectangle: "RECTANGLE",
  ellipse: "ELLIPSE",
  polygon: "REGULAR_POLYGON",
  star: "STAR",
  line: "LINE",
  vector: "VECTOR",
  text: "TEXT",
  section: "SECTION",
  slice: "SLICE",
  component: "COMPONENT",
  page: "PAGE",
  group: "GROUP",
  union: "BOOLEAN_OPERATION",
  subtract: "BOOLEAN_OPERATION",
  intersect: "BOOLEAN_OPERATION",
  exclude: "BOOLEAN_OPERATION",
  variants: "COMPONENT_SET",
};

const BOOLEAN_OPS: Record<string, string> = {
  union: "UNION",
  subtract: "SUBTRACT",
  intersect: "INTERSECT",
  exclude: "EXCLUDE",
};

// Types that take a children array.
const CONTAINER_TYPES = ["FRAME", "SECTION", "COMPONENT", "PAGE", "GROUP", "BOOLEAN_OPERATION", "COMPONENT_SET"];

export class PlanNode {
  readonly _type = "planNode";
  readonly planId: string;
  readonly kind: PlanNodeKind;
  readonly nodeType: string;
  opts: Record<string, any>;
  children: PlanNode[] = [];
  parent: PlanNode | null = null;
  // Position among the parent's children at build time (addAt); null — append.
  index: number | null = null;
  realId: string | null = null;
  removed = false;
  isAutoLayout = false;
  booleanOp: string | null = null;
  svgSource: string | null = null;
  isSvgComponent = false;
  compRef: PlanNode | string | null = null;
  cloneOf: PlanNode | null = null;
  propRefs: { kind: PropKind; name: string }[] = [];
  readonly builder: PlanBuilder;

  constructor(builder: PlanBuilder, kind: PlanNodeKind, nodeType: string, opts: Record<string, any> = {}) {
    this.builder = builder;
    this.kind = kind;
    this.nodeType = nodeType;
    this.opts = opts;
    this.planId = builder.nextId("node");
  }

  get materialized() {
    return this.realId !== null;
  }

  get id() {
    return this.realId !== null ? this.realId : this.planId;
  }

  get type() {
    const real = this.node;
    return real ? real.type : this.nodeType;
  }

  get name(): string {
    const real = this.node;
    if (real) return real.name;
    return this.opts.name !== undefined ? this.opts.name : this.nodeType;
  }

  // The real SceneNode, or null before materialization / after deletion.
  get node(): any {
    if (this.realId === null) return null;
    const real = this.builder.realNode(this.realId);
    return real && !real.removed ? real : null;
  }

  // ── Creating children ──

  private addCreated(child: PlanNode) {
    child.moveTo(this);
    return child;
  }

  frame(...args: any[]) {
    return this.addCreated(this.builder.create("frame", args));
  }
  autoLayout(...args: any[]) {
    return this.addCreated(this.builder.create("autoLayout", args));
  }
  rectangle(...args: any[]) {
    return this.addCreated(this.builder.create("rectangle", args));
  }
  ellipse(...args: any[]) {
    return this.addCreated(this.builder.create("ellipse", args));
  }
  polygon(...args: any[]) {
    return this.addCreated(this.builder.create("polygon", args));
  }
  star(...args: any[]) {
    return this.addCreated(this.builder.create("star", args));
  }
  line(...args: any[]) {
    return this.addCreated(this.builder.create("line", args));
  }
  vector(...args: any[]) {
    return this.addCreated(this.builder.create("vector", args));
  }
  text(...args: any[]) {
    return this.addCreated(this.builder.create("text", args));
  }
  section(...args: any[]) {
    return this.addCreated(this.builder.create("section", args));
  }
  slice(...args: any[]) {
    return this.addCreated(this.builder.create("slice", args));
  }
  component(...args: any[]) {
    return this.addCreated(this.builder.create("component", args));
  }
  group(...args: any[]) {
    return this.addCreated(this.builder.create("group", args));
  }
  union(...args: any[]) {
    return this.addCreated(this.builder.create("union", args));
  }
  subtract(...args: any[]) {
    return this.addCreated(this.builder.create("subtract", args));
  }
  intersect(...args: any[]) {
    return this.addCreated(this.builder.create("intersect", args));
  }
  exclude(...args: any[]) {
    return this.addCreated(this.builder.create("exclude", args));
  }
  variants(...args: any[]) {
    return this.addCreated(this.builder.create("variants", args));
  }
  svg(svg: string, opts?: any) {
    return this.addCreated(this.builder.createSvg(svg, opts, false));
  }
  svgComponent(svg: string, opts?: any) {
    return this.addCreated(this.builder.createSvg(svg, opts, true));
  }
  instance(compRef: any, opts?: any) {
    return this.addCreated(this.builder.createInstance(compRef, opts));
  }

  // componentPlanNode.createInstance(opts) — a root instance plan node, placed like any other.
  createInstance(opts?: any) {
    if (this.nodeType !== "COMPONENT" && this.nodeType !== "COMPONENT_SET")
      throw new Error(`createInstance() is available on components, not on ${this.nodeType}`);
    return this.builder.createInstance(this, opts);
  }

  // ── Mutations ──

  set(props: Record<string, any> | ((node: any) => void)) {
    if (typeof props === "function") {
      this.builder.queue({ op: "fn", target: this, fn: props as (node: any) => void });
      return this;
    }
    if (!isPlainObject(props)) throw new Error("set() expects an object of properties");
    if (!this.materialized && this.kind !== "existing") Object.assign(this.opts, props);
    else this.builder.queue({ op: "set", target: this, props: Object.assign({}, props) });
    return this;
  }

  remove() {
    if (!this.materialized && this.kind !== "existing") {
      this.detach();
      this.removed = true;
    } else {
      this.builder.queue({ op: "delete", target: this });
    }
    return this;
  }

  detach() {
    if (this.parent) {
      const i = this.parent.children.indexOf(this);
      if (i >= 0) this.parent.children.splice(i, 1);
      this.parent = null;
    }
  }

  moveTo(newParent: any, index?: number) {
    const parent = this.builder.toPlan(newParent);
    for (let p: PlanNode | null = parent; p; p = p.parent)
      if (p === this) throw new Error(`cannot move "${this.name}" into its own subtree`);
    if (!this.materialized && this.kind !== "existing") {
      this.detach();
      this.removed = false;
      this.parent = parent;
      const at = typeof index === "number" ? Math.max(0, Math.min(index, parent.children.length)) : parent.children.length;
      parent.children.splice(at, 0, this);
      this.index = typeof index === "number" ? index : null;
    } else {
      this.builder.queue({ op: "move", target: this, parent, index });
    }
    return this;
  }

  add(...children: any[]) {
    for (const c of children) if (c) this.builder.toPlan(c).moveTo(this);
    return this;
  }
  append(...children: any[]) {
    return this.add(...children);
  }
  addAt(index: number, child: any) {
    this.builder.toPlan(child).moveTo(this, index);
    return this;
  }

  clone(props?: Record<string, any>) {
    if (!this.materialized && this.kind !== "existing") {
      const copy = this.builder.copySubtree(this, props);
      if (this.parent) {
        const at = this.parent.children.indexOf(this) + 1;
        copy.parent = this.parent;
        this.parent.children.splice(at, 0, copy);
      }
      return copy;
    }
    const copy = new PlanNode(this.builder, "clone", this.nodeType, Object.assign({}, props || {}));
    copy.cloneOf = this;
    this.builder.queue({ op: "clone", target: this, result: copy, props: props || {} });
    return copy;
  }

  replace(newNode: any) {
    const next = this.builder.toPlan(newNode);
    if (!this.materialized && this.kind !== "existing" && this.parent) {
      const parent = this.parent;
      const at = parent.children.indexOf(this);
      next.moveTo(parent, at);
      this.remove();
    } else {
      this.builder.queue({ op: "replace", target: this, replacement: next });
    }
    return next;
  }

  reorderChildren(children: any[]) {
    const order = children.map((c) => this.builder.toPlan(c));
    if (!this.materialized && this.kind !== "existing") {
      for (const c of order)
        if (c.parent !== this) throw new Error(`reorderChildren: "${c.name}" is not a child of "${this.name}"`);
      const rest = this.children.filter((c) => order.indexOf(c) < 0);
      this.children = order.concat(rest);
    } else {
      this.builder.queue({ op: "reorder", target: this, children: order });
    }
    return this;
  }

  gradient(type: string, stops: any[], transform?: number[][]) {
    return this.set({ fills: [gradientPaint(type, stops, transform)] });
  }

  image(hash: string, scaleMode?: string) {
    if (typeof hash !== "string" || !hash) throw new Error("image() expects an image hash");
    return this.set({ fills: [{ type: "IMAGE", imageHash: hash, scaleMode: scaleMode || "FILL" }] });
  }

  screenshot(opts?: { scale?: number; contentsOnly?: boolean }) {
    this.builder.screenshots.push({ target: this, opts: opts || {} });
    return this;
  }

  // Function selectors walk the plan; string selectors need the real subtree.
  query(selector: string | ((n: PlanNode) => boolean)) {
    if (typeof selector === "function") {
      const out: PlanNode[] = [];
      const walk = (n: PlanNode) => {
        for (const c of n.children) {
          if (selector(c)) out.push(c);
          walk(c);
        }
      };
      walk(this);
      return new FigQueryResult(this.builder, out);
    }
    const real = this.node;
    if (!real)
      throw new Error(
        `"${this.name}" is not materialized yet — string selectors on plan nodes work after await $fig.done(); ` +
          "before that pass a function selector (n => …)",
      );
    return this.builder.query(selector, real);
  }

  // ── Component properties ──

  textProp(name: string) {
    return this.addPropRef("TEXT", name);
  }
  booleanProp(name: string) {
    return this.addPropRef("BOOLEAN", name);
  }
  instanceSwapProp(name: string) {
    if (this.nodeType !== "INSTANCE") throw new Error("instanceSwapProp() can only be used on instances");
    return this.addPropRef("INSTANCE_SWAP", name);
  }
  private addPropRef(kind: PropKind, name: string) {
    if (typeof name !== "string" || !name) throw new Error("property name must be a non-empty string");
    if (this.materialized || this.kind !== "create")
      throw new Error(`property ref of type ${kind} can only be used on nodes within a component definition`);
    this.propRefs.push({ kind, name });
    return this;
  }

  toJSON() {
    return { id: this.id, name: this.name, type: this.type };
  }
}

// ── Query results over real nodes ───────────────────────────────────────────

export class FigQueryResult {
  readonly builder: PlanBuilder;
  readonly handles: PlanNode[];

  constructor(builder: PlanBuilder, handles: PlanNode[]) {
    this.builder = builder;
    this.handles = handles;
  }

  get length() {
    return this.handles.length;
  }
  first() {
    return this.handles.length ? this.handles[0] : null;
  }
  last() {
    return this.handles.length ? this.handles[this.handles.length - 1] : null;
  }
  toArray() {
    return this.handles.slice();
  }
  // Callbacks get the real node when there is one, the plan node otherwise.
  private subject(h: PlanNode) {
    return h.node || h;
  }
  each(fn: (node: any, i: number) => void) {
    this.handles.forEach((h, i) => fn(this.subject(h), i));
    return this;
  }
  map<R>(fn: (node: any, i: number) => R) {
    return this.handles.map((h, i) => fn(this.subject(h), i));
  }
  filter(fn: (node: any, i: number) => boolean) {
    return new FigQueryResult(
      this.builder,
      this.handles.filter((h, i) => fn(this.subject(h), i)),
    );
  }
  values(keys: string[]) {
    if (!Array.isArray(keys)) throw new Error("values() expects an array of keys");
    return this.handles.map((h) => {
      const subject: any = this.subject(h);
      const row: Record<string, any> = {};
      for (const k of keys) {
        let v = subject;
        for (const seg of k.split(".")) v = v == null ? undefined : v[seg];
        row[k] = typeof v === "symbol" ? "mixed" : v;
      }
      return row;
    });
  }
  set(props: Record<string, any>) {
    for (const h of this.handles) h.set(props);
    return this;
  }
  remove() {
    for (const h of this.handles) h.remove();
    return this;
  }
  screenshot(opts?: { max?: number; scale?: number; contentsOnly?: boolean }) {
    const o = Object.assign({}, opts || {});
    const max = typeof o.max === "number" ? o.max : 5;
    delete o.max;
    if (this.handles.length > max)
      throw new Error(
        `queryResult.screenshot() matched ${this.handles.length} nodes, which exceeds the cap of ${max}. ` +
          "Narrow the query (filter/first) or pass { max: N } explicitly.",
      );
    for (const h of this.handles) h.screenshot(o);
    return this;
  }
  [Symbol.iterator]() {
    return this.handles[Symbol.iterator]();
  }
  toJSON() {
    return this.handles.map((h) => h.toJSON());
  }
}

// ── Styles ──────────────────────────────────────────────────────────────────

export type StyleKind = "PAINT" | "TEXT" | "EFFECT" | "GRID";

export class PlanStyle {
  readonly _type = "style";
  readonly planId: string;
  readonly styleType: StyleKind;
  opts: Record<string, any>;
  realId: string | null;
  removed = false;
  readonly builder: PlanBuilder;

  constructor(builder: PlanBuilder, styleType: StyleKind, opts: Record<string, any>, realId: string | null = null) {
    this.builder = builder;
    this.styleType = styleType;
    this.opts = opts;
    this.realId = realId;
    this.planId = builder.nextId("style");
  }
  get id() {
    return this.realId !== null ? this.realId : this.planId;
  }
  get name() {
    const s = this.style;
    return s ? s.name : this.opts.name;
  }
  get type() {
    return this.styleType;
  }
  get style(): any {
    return this.realId !== null ? this.builder.realStyle(this.realId) : null;
  }
  set(opts: Record<string, any> | ((style: any) => void)) {
    if (typeof opts !== "function" && !isPlainObject(opts)) throw new Error("set() expects an object or a function");
    if (this.realId === null && typeof opts !== "function") Object.assign(this.opts, opts);
    else this.builder.queue({ op: "styleSet", target: this, props: opts });
    return this;
  }
  remove() {
    if (this.realId === null) this.removed = true;
    else this.builder.queue({ op: "styleRemove", target: this });
    return this;
  }
  toJSON() {
    return { id: this.id, name: this.name, type: this.styleType };
  }
}

// ── Variables ───────────────────────────────────────────────────────────────

export class PlanVarCollection {
  readonly _type = "variableCollection";
  readonly planId: string;
  opts: Record<string, any>;
  realId: string | null;
  removed = false;
  readonly builder: PlanBuilder;

  constructor(builder: PlanBuilder, opts: Record<string, any>, realId: string | null = null) {
    this.builder = builder;
    this.opts = opts;
    this.realId = realId;
    this.planId = builder.nextId("collection");
  }
  get id() {
    return this.realId !== null ? this.realId : this.planId;
  }
  get name() {
    return this.opts.name;
  }
  private makeVar(resolvedType: string, opts: Record<string, any>) {
    if (!isPlainObject(opts) || typeof opts.name !== "string" || !opts.name)
      throw new Error("variable opts.name is required");
    validateVariableName(opts.name);
    const v = new PlanVariable(this.builder, this, resolvedType, Object.assign({}, opts));
    this.builder.variables.push(v);
    return v;
  }
  colorVar(opts: Record<string, any>) {
    return this.makeVar("COLOR", opts);
  }
  numVar(opts: Record<string, any>) {
    return this.makeVar("FLOAT", opts);
  }
  boolVar(opts: Record<string, any>) {
    return this.makeVar("BOOLEAN", opts);
  }
  stringVar(opts: Record<string, any>) {
    return this.makeVar("STRING", opts);
  }
  getVar(nameOrId: string) {
    const planned = this.builder.variables.find(
      (v) => v.collection === this && (v.opts.name === nameOrId || v.id === nameOrId),
    );
    if (planned) return planned;
    const real = this.realId !== null ? this.builder.host.findVariable(nameOrId, this.realId) : null;
    if (!real) throw new Error(`Variable "${nameOrId}" not found in collection "${this.name}"`);
    return this.builder.wrapVariable(real);
  }
  set(opts: Record<string, any> | ((c: any) => void)) {
    if (this.realId === null && typeof opts !== "function") Object.assign(this.opts, opts);
    else this.builder.queue({ op: "collectionSet", target: this, props: opts });
    return this;
  }
  remove() {
    if (this.realId === null) this.removed = true;
    else this.builder.queue({ op: "collectionRemove", target: this });
    return this;
  }
  toJSON() {
    return { id: this.id, name: this.name, type: "VARIABLE_COLLECTION" };
  }
}

export const validateVariableName = (name: string) => {
  if (/[.{}]/.test(name)) throw new Error(`Variable name "${name}" may not contain ".", "{" or "}"`);
  if (name.split("/").some((seg) => seg === "" || seg.startsWith("$")))
    throw new Error(`Variable name "${name}": "/"-separated segments may not be empty or start with "$"`);
};

export class PlanVariable {
  readonly _type = "variable";
  readonly planId: string;
  readonly collection: PlanVarCollection | null;
  readonly resolvedType: string;
  opts: Record<string, any>;
  realId: string | null;
  removed = false;
  readonly builder: PlanBuilder;

  constructor(
    builder: PlanBuilder,
    collection: PlanVarCollection | null,
    resolvedType: string,
    opts: Record<string, any>,
    realId: string | null = null,
  ) {
    this.builder = builder;
    this.collection = collection;
    this.resolvedType = resolvedType;
    this.opts = opts;
    this.realId = realId;
    this.planId = builder.nextId("variable");
  }
  get id() {
    return this.realId !== null ? this.realId : this.planId;
  }
  get name() {
    const v = this.variable;
    return v ? v.name : this.opts.name;
  }
  get type() {
    return "VARIABLE";
  }
  get variable(): any {
    return this.realId !== null ? this.builder.realVariable(this.realId) : null;
  }
  value(mode: string, v: any) {
    return this.setValues({ [mode]: v });
  }
  setValues(map: Record<string, any> | ((v: any) => void)) {
    if (this.realId === null && typeof map !== "function") {
      this.opts.values = Object.assign({}, this.opts.values || {}, map);
    } else {
      this.builder.queue({ op: "variableValues", target: this, values: map });
    }
    return this;
  }
  set(opts: Record<string, any> | ((v: any) => void)) {
    if (typeof opts !== "function" && opts.name) validateVariableName(opts.name);
    if (this.realId === null && typeof opts !== "function") Object.assign(this.opts, opts);
    else this.builder.queue({ op: "variableSet", target: this, props: opts });
    return this;
  }
  remove() {
    if (this.realId === null) this.removed = true;
    else this.builder.queue({ op: "variableRemove", target: this });
    return this;
  }
  // Used by set-props bindings once the variable exists.
  async resolveVariable() {
    const real = this.variable;
    if (!real) throw new Error(`Variable "${this.opts.name}" is not created yet — bind it through a $fig plan`);
    return real;
  }
  toJSON() {
    return { id: this.id, name: this.name, type: "VARIABLE", resolvedType: this.resolvedType };
  }
}

// ── Operations queued for materialized / existing targets ───────────────────

export type PlanOp =
  | { op: "set"; target: PlanNode; props: Record<string, any> }
  | { op: "fn"; target: PlanNode; fn: (node: any) => void }
  | { op: "delete"; target: PlanNode }
  | { op: "move"; target: PlanNode; parent: PlanNode; index?: number }
  | { op: "clone"; target: PlanNode; result: PlanNode; props: Record<string, any> }
  | { op: "replace"; target: PlanNode; replacement: PlanNode }
  | { op: "reorder"; target: PlanNode; children: PlanNode[] }
  | { op: "styleSet"; target: PlanStyle; props: any }
  | { op: "styleRemove"; target: PlanStyle }
  | { op: "collectionSet"; target: PlanVarCollection; props: any }
  | { op: "collectionRemove"; target: PlanVarCollection }
  | { op: "variableValues"; target: PlanVariable; values: any }
  | { op: "variableSet"; target: PlanVariable; props: any }
  | { op: "variableRemove"; target: PlanVariable };

// ── Builder ─────────────────────────────────────────────────────────────────

export class PlanBuilder {
  readonly host: FigHost;
  created: PlanNode[] = [];
  ops: PlanOp[] = [];
  screenshots: { target: PlanNode; opts: any }[] = [];
  styles: PlanStyle[] = [];
  collections: PlanVarCollection[] = [];
  variables: PlanVariable[] = [];
  result: FigDoneResult = { created: {}, updated: {}, deleted: {} };
  flushedOnce = false;
  // Real nodes / styles / variables met during materialization, by id.
  realNodes = new Map<string, any>();
  realStyles = new Map<string, any>();
  realVariables = new Map<string, any>();
  private wrappers = new Map<string, PlanNode>();
  private counter = 0;

  constructor(host: FigHost) {
    this.host = host;
  }

  nextId(kind: string) {
    this.counter += 1;
    return `plan:${kind}:${this.counter}`;
  }

  queue(op: PlanOp) {
    this.ops.push(op);
  }

  realNode(id: string) {
    const known = this.realNodes.get(id);
    if (known) return known;
    const looked = this.host.lookupNode(id);
    return looked || null;
  }
  realStyle(id: string) {
    return this.realStyles.get(id) || this.host.findStyle(id);
  }
  realVariable(id: string) {
    return this.realVariables.get(id) || this.host.findVariable(id);
  }

  // `(name?, opts?, children?)` — the shape every create method shares.
  create(method: string, args: any[]) {
    const nodeType = CREATE_TYPES[method];
    if (!nodeType) throw new Error(`Unknown $fig create method: ${method}`);
    let i = 0;
    const opts: Record<string, any> = {};
    if (typeof args[i] === "string") opts.name = args[i++];
    if (isPlainObject(args[i])) Object.assign(opts, args[i++]);
    let children: any[] = [];
    if (Array.isArray(args[i])) children = args[i++];
    if (args.length > i && args[i] !== undefined)
      throw new Error(`$fig.${method}: expected (name?, opts?, children?), got an extra argument`);
    if (children.length && CONTAINER_TYPES.indexOf(nodeType) < 0)
      throw new Error(`$fig.${method} cannot have children`);
    const node = new PlanNode(this, "create", nodeType, opts);
    if (method === "autoLayout") {
      node.isAutoLayout = true;
      if (opts.layoutMode === undefined) opts.layoutMode = "HORIZONTAL";
    }
    if (BOOLEAN_OPS[method]) node.booleanOp = BOOLEAN_OPS[method];
    this.created.push(node);
    for (const c of children) {
      if (c === null || c === undefined || c === false) continue;
      if (!(c instanceof PlanNode)) throw new Error(`$fig.${method}: children must be plan nodes`);
      c.moveTo(node);
    }
    if ((nodeType === "GROUP" || nodeType === "BOOLEAN_OPERATION") && node.children.length === 0 && children.length)
      throw new Error(`$fig.${method} needs at least one child`);
    if (nodeType === "COMPONENT_SET")
      for (const c of node.children)
        if (c.nodeType !== "COMPONENT") throw new Error("$fig.variants children must be $fig.component nodes");
    return node;
  }

  createSvg(svg: string, opts: any, asComponent: boolean) {
    if (typeof svg !== "string" || svg.indexOf("<svg") < 0) throw new Error("$fig.svg expects an SVG string");
    const node = new PlanNode(this, "create", asComponent ? "COMPONENT" : "FRAME", Object.assign({}, opts || {}));
    node.svgSource = svg;
    node.isSvgComponent = asComponent;
    this.created.push(node);
    return node;
  }

  createInstance(compRef: any, opts: any) {
    let ref: PlanNode | string;
    if (compRef instanceof PlanNode) {
      if (compRef.nodeType !== "COMPONENT" && compRef.nodeType !== "COMPONENT_SET" && compRef.kind === "create")
        throw new Error(`$fig.instance expects a component, got ${compRef.nodeType}`);
      ref = compRef;
    } else if (typeof compRef === "string") {
      if (!isNodeId(compRef)) throw libraryKeyError(compRef);
      ref = compRef;
    } else if (compRef && typeof compRef.id === "string") {
      ref = this.wrapExisting(compRef);
    } else {
      throw new Error("$fig.instance expects a component plan node or a component node id");
    }
    const node = new PlanNode(this, "create", "INSTANCE", Object.assign({}, opts || {}));
    node.compRef = ref;
    this.created.push(node);
    return node;
  }

  // A wrapper for an existing node — one per id, so ops on it keep their order.
  wrapExisting(real: any) {
    const id: string = real.id;
    let w = this.wrappers.get(id);
    if (!w) {
      w = new PlanNode(this, "existing", real.type || "UNKNOWN", {});
      w.realId = id;
      this.wrappers.set(id, w);
    }
    if (real && typeof real === "object") this.realNodes.set(id, real);
    return w;
  }

  get(idOrNode: any) {
    if (idOrNode instanceof PlanNode) return idOrNode;
    if (idOrNode && typeof idOrNode === "object" && typeof idOrNode.id === "string") return this.wrapExisting(idOrNode);
    if (!isNodeId(idOrNode)) throw libraryKeyError(String(idOrNode));
    const real = this.host.lookupNode(idOrNode);
    if (real === null) throw new Error(`Node not found: ${idOrNode}`);
    if (real) return this.wrapExisting(real);
    let w = this.wrappers.get(idOrNode);
    if (!w) {
      w = new PlanNode(this, "existing", "UNKNOWN", {});
      w.realId = idOrNode;
      this.wrappers.set(idOrNode, w);
    }
    return w;
  }

  toPlan(x: any): PlanNode {
    if (x instanceof PlanNode) return x;
    if (typeof x === "string" || (x && typeof x === "object" && typeof x.id === "string")) return this.get(x);
    throw new Error("expected a plan node, a node or a node id");
  }

  query(selector: string, scope?: any) {
    let realScope: any = null;
    if (scope !== undefined && scope !== null) {
      const plan = scope instanceof PlanNode ? scope : null;
      realScope = plan ? plan.node : scope;
      if (!realScope)
        throw new Error("$fig.query scope is not materialized yet — await $fig.done() first or pass a real node");
    }
    return new FigQueryResult(
      this,
      this.host.queryReal(selector, realScope).map((n) => this.wrapExisting(n)),
    );
  }

  copySubtree(src: PlanNode, props?: Record<string, any>): PlanNode {
    const copy = new PlanNode(this, "create", src.nodeType, Object.assign({}, src.opts, props || {}));
    copy.isAutoLayout = src.isAutoLayout;
    copy.booleanOp = src.booleanOp;
    copy.svgSource = src.svgSource;
    copy.isSvgComponent = src.isSvgComponent;
    copy.compRef = src.compRef;
    copy.propRefs = src.propRefs.slice();
    this.created.push(copy);
    for (const c of src.children) {
      const cc = this.copySubtree(c);
      cc.parent = copy;
      cc.index = c.index;
      copy.children.push(cc);
    }
    return copy;
  }

  // ── Styles & variables ──

  makeStyle(styleType: StyleKind, opts: Record<string, any>) {
    if (!isPlainObject(opts) || typeof opts.name !== "string" || !opts.name)
      throw new Error("style opts.name is required");
    const s = new PlanStyle(this, styleType, Object.assign({}, opts));
    this.styles.push(s);
    return s;
  }

  wrapStyle(real: any) {
    const kind = String(real.type) as StyleKind;
    this.realStyles.set(real.id, real);
    const existing = this.styles.find((s) => s.realId === real.id);
    if (existing) return existing;
    const s = new PlanStyle(this, kind, { name: real.name }, real.id);
    this.styles.push(s);
    return s;
  }

  getStyle(nameOrId: string) {
    const planned = this.styles.find((s) => !s.removed && (s.opts.name === nameOrId || s.id === nameOrId));
    if (planned) return planned;
    const real = this.host.findStyle(nameOrId);
    return real ? this.wrapStyle(real) : null;
  }

  varCollection(opts: Record<string, any>) {
    if (!isPlainObject(opts) || typeof opts.name !== "string" || !opts.name)
      throw new Error("varCollection opts.name is required");
    if (!Array.isArray(opts.modes) || opts.modes.length === 0 || opts.modes.some((m: any) => typeof m !== "string"))
      throw new Error("varCollection opts.modes must be a non-empty array of mode names");
    const c = new PlanVarCollection(this, Object.assign({}, opts));
    this.collections.push(c);
    return c;
  }

  getVarCollection(idOrName: string) {
    const planned = this.collections.find((c) => !c.removed && (c.opts.name === idOrName || c.id === idOrName));
    if (planned) return planned;
    const real = this.host.findCollection(idOrName);
    if (!real) throw new Error(`Variable collection not found: ${idOrName}`);
    const existing = this.collections.find((c) => c.realId === real.id);
    if (existing) return existing;
    const c = new PlanVarCollection(this, { name: real.name, modes: real.modes.map((m: any) => m.name) }, real.id);
    this.collections.push(c);
    return c;
  }

  wrapVariable(real: any) {
    this.realVariables.set(real.id, real);
    const existing = this.variables.find((v) => v.realId === real.id);
    if (existing) return existing;
    const v = new PlanVariable(this, null, real.resolvedType, { name: real.name }, real.id);
    this.variables.push(v);
    return v;
  }

  getVar(idOrName: string) {
    const planned = this.variables.find((v) => !v.removed && (v.id === idOrName || v.opts.name === idOrName));
    if (planned) return planned;
    const real = this.host.findVariable(idOrName);
    if (!real) {
      if (!/^VariableID:/.test(idOrName) && /^[0-9a-f]{20,}$/i.test(idOrName)) throw libraryKeyError(idOrName);
      throw new Error(`Variable not found: ${idOrName}`);
    }
    return this.wrapVariable(real);
  }

  // ── State ──

  // Plan roots still to build: created, unattached, not removed, not built.
  pendingRoots() {
    return this.created.filter((n) => n.kind === "create" && !n.removed && !n.materialized && n.parent === null);
  }

  hasPendingWork() {
    return (
      this.created.some((n) => n.kind === "create" && !n.removed && !n.materialized) ||
      this.ops.length > 0 ||
      this.screenshots.length > 0 ||
      this.styles.some((s) => s.realId === null && !s.removed) ||
      this.collections.some((c) => c.realId === null && !c.removed) ||
      this.variables.some((v) => v.realId === null && !v.removed)
    );
  }
}

// ── Checks before a flush ───────────────────────────────────────────────────

const isAutoLayoutPlan = (n: PlanNode) =>
  n.isAutoLayout || n.opts.layoutMode === "HORIZONTAL" || n.opts.layoutMode === "VERTICAL" || n.opts.layoutMode === "GRID";

const usesFill = (n: PlanNode) => n.opts.layoutSizingHorizontal === "FILL" || n.opts.layoutSizingVertical === "FILL";

// Throws on plans Figma would reject; returns warnings for likely drafts.
export const validatePlan = (builder: PlanBuilder) => {
  const warnings: string[] = [];
  const roots = builder.pendingRoots();
  for (const n of builder.created) {
    if (n.kind !== "create" || n.removed || n.materialized) continue;
    if (!usesFill(n)) continue;
    const parent = n.parent;
    if (!parent)
      throw new Error(
        `"${n.name}" uses layoutSizing FILL but has no parent — the page is not an auto-layout parent. ` +
          "Attach it to an auto-layout parent before the flush (or use FIXED/HUG).",
      );
    if (parent.kind === "create" && !parent.materialized && !isAutoLayoutPlan(parent))
      throw new Error(
        `"${n.name}" uses layoutSizing FILL inside "${parent.name}", which is not auto-layout — ` +
          "give the parent a layoutMode or use FIXED sizing.",
      );
  }
  for (const n of builder.created) {
    if (n.kind !== "create" || n.removed || n.materialized) continue;
    for (const ref of n.propRefs) {
      let p: PlanNode | null = n.parent;
      while (p && p.nodeType !== "COMPONENT") p = p.parent;
      if (!p)
        throw new Error(
          `property ref of type ${ref.kind} ("${ref.name}") on "${n.name}" can only be used on nodes within a component definition`,
        );
    }
  }
  if (roots.length > 1) {
    const containers = roots.filter((n) => CONTAINER_TYPES.indexOf(n.nodeType) >= 0 && n.nodeType !== "PAGE");
    for (const n of roots) {
      const emptyContainer =
        n.nodeType === "FRAME" && !n.svgSource && n.children.length === 0 && n.opts.width === undefined && n.opts.height === undefined;
      const strayLeaf = CONTAINER_TYPES.indexOf(n.nodeType) < 0 && n.nodeType !== "INSTANCE" && containers.length > 0;
      if (emptyContainer || strayLeaf)
        warnings.push(
          `"${n.name}" (${n.nodeType}) is created at the page root — every queued root is materialized. ` +
            "If it is a draft, delete it from the script; if it belongs inside another node, append it there.",
        );
    }
  }
  return warnings;
};
