// CSS-like selectors over Figma nodes for node.query / node.matches / $fig.query.
// Pure module: works on any object shaped like a node ({id, name, type, parent, children}),
// so it is unit-tested without Figma.
//
// Supported: TYPE and *, #id and bare ids (2:5, I1:2;3:4), [attr], [attr=v], [attr!=v],
// [attr*=v], [attr^=v], [attr$=v], an `i` flag for case-insensitive matching, dot-paths with a
// * index ([fills.*.type=SOLID]), mainComponent ([mainComponent=2:5], [mainComponent.name="X"]),
// combinators `A B`, `A > B`, `A + B`, `A ~ B`, :first-child, :last-child, :nth-child(an+b),
// :not(…), :is(…), :where(…), and comma-separated lists.

export type SelectorNode = {
  id: string;
  name?: string;
  type: string;
  parent?: SelectorNode | null;
  children?: readonly SelectorNode[];
  [key: string]: any;
};

export type SelectorEnv = {
  // Instances' main components — sync access is forbidden under dynamic-page, so the
  // runtime resolves them ahead of time.
  mainComponentOf?: (node: SelectorNode) => any;
};

type AttrValue = { kind: "string" | "number" | "boolean" | "bare"; raw: string; value: string | number | boolean };

type AttrTest = { path: string[]; op: "" | "=" | "!=" | "*=" | "^=" | "$="; value?: AttrValue; insensitive: boolean };

type Pseudo =
  | { kind: "first-child" | "last-child" }
  | { kind: "nth-child"; a: number; b: number }
  | { kind: "not" | "is" | "where"; list: Complex[] };

type Compound = { type: string | null; ids: string[]; attrs: AttrTest[]; pseudos: Pseudo[] };

type Combinator = " " | ">" | "+" | "~";

// compounds[i] is joined to compounds[i - 1] by combinators[i - 1].
type Complex = { compounds: Compound[]; combinators: Combinator[] };

export type Selector = { source: string; list: Complex[] };

// Type aliases the skills use for node types whose Plugin API names differ.
const TYPE_ALIASES: Record<string, string> = {
  POLYGON: "REGULAR_POLYGON",
  BOOLEAN: "BOOLEAN_OPERATION",
  SYMBOL: "COMPONENT",
  COMPONENTSET: "COMPONENT_SET",
};

const ID_RE = /^I?\d+:\d+(;I?\d+:\d+)*$/;

class Parser {
  private pos = 0;
  private readonly src: string;
  constructor(src: string) {
    this.src = src;
  }

  fail(msg: string): never {
    throw new Error(`Invalid selector "${this.src}": ${msg} at position ${this.pos}`);
  }

  peek() {
    return this.src[this.pos];
  }

  eof() {
    return this.pos >= this.src.length;
  }

  skipSpaces() {
    let skipped = false;
    while (!this.eof() && /\s/.test(this.src[this.pos])) {
      this.pos++;
      skipped = true;
    }
    return skipped;
  }

  parseList(closing?: string): Complex[] {
    const list: Complex[] = [];
    for (;;) {
      this.skipSpaces();
      list.push(this.parseComplex(closing));
      this.skipSpaces();
      if (this.peek() === ",") {
        this.pos++;
        continue;
      }
      break;
    }
    return list;
  }

  parseComplex(closing?: string): Complex {
    const compounds: Compound[] = [this.parseCompound()];
    const combinators: Combinator[] = [];
    for (;;) {
      const hadSpace = this.skipSpaces();
      const c = this.peek();
      if (this.eof() || c === "," || (closing && c === closing)) break;
      let comb: Combinator = " ";
      if (c === ">" || c === "+" || c === "~") {
        comb = c;
        this.pos++;
        this.skipSpaces();
      } else if (!hadSpace) {
        this.fail(`unexpected "${c}"`);
      }
      combinators.push(comb);
      compounds.push(this.parseCompound());
    }
    return { compounds, combinators };
  }

  readWhile(re: RegExp) {
    const start = this.pos;
    while (!this.eof() && re.test(this.src[this.pos])) this.pos++;
    return this.src.slice(start, this.pos);
  }

  parseCompound(): Compound {
    const compound: Compound = { type: null, ids: [], attrs: [], pseudos: [] };
    const start = this.pos;
    const c = this.peek();
    if (c === "*") {
      this.pos++;
    } else if (c !== undefined && /[0-9]/.test(c)) {
      compound.ids.push(this.readId());
    } else if (c !== undefined && /[A-Za-z_]/.test(c)) {
      // A bare instance-sublayer id (I1:2;3:4) or a type name.
      const save = this.pos;
      const word = this.readWhile(/[A-Za-z0-9_]/);
      if (/^I\d+$/.test(word) && this.peek() === ":") {
        this.pos = save;
        compound.ids.push(this.readId());
      } else {
        const upper = word.toUpperCase();
        compound.type = TYPE_ALIASES[upper] || upper;
      }
    }
    for (;;) {
      const ch = this.peek();
      if (ch === "#") {
        this.pos++;
        compound.ids.push(this.readId());
      } else if (ch === "[") {
        compound.attrs.push(this.parseAttr());
      } else if (ch === ":") {
        compound.pseudos.push(this.parsePseudo());
      } else {
        break;
      }
    }
    if (this.pos === start) this.fail(this.eof() ? "unexpected end" : `unexpected "${this.peek()}"`);
    return compound;
  }

  readId() {
    if (this.peek() === '"' || this.peek() === "'") return this.readQuoted();
    const id = this.readWhile(/[A-Za-z0-9:;]/);
    if (!ID_RE.test(id)) this.fail(`invalid node id "${id}"`);
    return id;
  }

  readQuoted() {
    const quote = this.src[this.pos++];
    let out = "";
    while (!this.eof() && this.src[this.pos] !== quote) {
      if (this.src[this.pos] === "\\") {
        this.pos++;
        if (this.eof()) break;
      }
      out += this.src[this.pos++];
    }
    if (this.eof()) this.fail("unterminated string");
    this.pos++;
    return out;
  }

  parseAttr(): AttrTest {
    this.pos++; // [
    this.skipSpaces();
    // Segments are names or a * index; `*` and `$` right before `=` belong to the operator.
    const path: string[] = [];
    for (;;) {
      let seg: string;
      if (this.peek() === "*" && this.src[this.pos + 1] !== "=") {
        this.pos++;
        seg = "*";
      } else {
        seg = this.readWhile(/[A-Za-z0-9_-]/);
      }
      if (!seg) this.fail(path.length ? "expected a path segment after \".\"" : "expected attribute name");
      path.push(seg);
      if (this.peek() !== ".") break;
      this.pos++;
    }
    this.skipSpaces();
    let op: AttrTest["op"] = "";
    const two = this.src.slice(this.pos, this.pos + 2);
    if (two === "!=" || two === "*=" || two === "^=" || two === "$=") {
      op = two as AttrTest["op"];
      this.pos += 2;
    } else if (this.peek() === "=") {
      op = "=";
      this.pos++;
    }
    let value: AttrValue | undefined;
    let insensitive = false;
    if (op) {
      this.skipSpaces();
      value = this.parseValue();
      this.skipSpaces();
      if (this.peek() === "i" || this.peek() === "I") {
        insensitive = true;
        this.pos++;
        this.skipSpaces();
      }
    }
    if (this.peek() !== "]") this.fail('expected "]"');
    this.pos++;
    return { path, op, value, insensitive };
  }

  parseValue(): AttrValue {
    const c = this.peek();
    if (c === '"' || c === "'") {
      const raw = this.readQuoted();
      return { kind: "string", raw, value: raw };
    }
    const raw = this.readWhile(/[^\]\s]/);
    if (!raw) this.fail("expected attribute value");
    if (raw === "true" || raw === "false") return { kind: "boolean", raw, value: raw === "true" };
    if (/^-?(\d+\.?\d*|\.\d+)(e[-+]?\d+)?$/i.test(raw)) return { kind: "number", raw, value: Number(raw) };
    return { kind: "bare", raw, value: raw };
  }

  parsePseudo(): Pseudo {
    this.pos++; // :
    const name = this.readWhile(/[a-z-]/i).toLowerCase();
    switch (name) {
      case "first-child":
      case "last-child":
        return { kind: name };
      case "nth-child": {
        const arg = this.parseParenText();
        return { kind: "nth-child", ...parseNth(arg, (m) => this.fail(m)) };
      }
      case "not":
      case "is":
      case "where": {
        if (this.peek() !== "(") this.fail(`expected "(" after :${name}`);
        this.pos++;
        const list = this.parseList(")");
        this.skipSpaces();
        if (this.peek() !== ")") this.fail('expected ")"');
        this.pos++;
        return { kind: name, list };
      }
      default:
        return this.fail(`unknown pseudo-class ":${name}"`);
    }
  }

  parseParenText() {
    if (this.peek() !== "(") this.fail('expected "("');
    this.pos++;
    const text = this.readWhile(/[^)]/);
    if (this.peek() !== ")") this.fail('expected ")"');
    this.pos++;
    return text.trim();
  }
}

const parseNth = (arg: string, fail: (msg: string) => never) => {
  const s = arg.replace(/\s+/g, "").toLowerCase();
  if (s === "odd") return { a: 2, b: 1 };
  if (s === "even") return { a: 2, b: 0 };
  if (/^[-+]?\d+$/.test(s)) return { a: 0, b: Number(s) };
  const m = /^([-+]?\d*)n([-+]\d+)?$/.exec(s);
  if (!m) return fail(`invalid :nth-child argument "${arg}"`);
  const a = m[1] === "" || m[1] === "+" ? 1 : m[1] === "-" ? -1 : Number(m[1]);
  return { a, b: m[2] ? Number(m[2]) : 0 };
};

const cache = new Map<string, Selector>();

export const parseSelector = (source: string): Selector => {
  if (typeof source !== "string") throw new Error("selector must be a string");
  const hit = cache.get(source);
  if (hit) return hit;
  const parser = new Parser(source);
  const list = parser.parseList();
  parser.skipSpaces();
  if (!parser.eof()) parser.fail(`unexpected "${parser.peek()}"`);
  const selector = { source, list };
  if (cache.size > 200) cache.clear();
  cache.set(source, selector);
  return selector;
};

// ── Matching ────────────────────────────────────────────────────────────────

const parentOf = (node: SelectorNode): SelectorNode | null => {
  const p = node.parent;
  return p && p.type !== "DOCUMENT" ? p : null;
};

const siblingsOf = (node: SelectorNode): readonly SelectorNode[] => {
  const p = node.parent;
  return (p && p.children) || [node];
};

const safeGet = (obj: any, key: string) => {
  try {
    return obj[key];
  } catch {
    return undefined;
  }
};

const isNodeLike = (v: any) => v && typeof v === "object" && typeof v.id === "string" && typeof v.type === "string";

// Every value the path reaches; a * segment fans out over array items.
const resolvePath = (node: SelectorNode, path: string[], env: SelectorEnv): any[] => {
  let values: any[] = [node];
  for (const seg of path) {
    const next: any[] = [];
    for (const v of values) {
      if (v == null) continue;
      if (seg === "*") {
        if (Array.isArray(v) || (typeof v === "object" && typeof v.length === "number")) {
          for (let i = 0; i < v.length; i++) next.push(v[i]);
        }
      } else if (seg === "mainComponent" && isNodeLike(v) && v.type === "INSTANCE") {
        next.push(env.mainComponentOf ? env.mainComponentOf(v) : safeGet(v, seg));
      } else {
        next.push(safeGet(v, seg));
      }
    }
    values = next;
  }
  return values;
};

const valueText = (v: any): string | null => {
  if (v === undefined || v === null) return null;
  if (typeof v === "symbol") return "mixed";
  // Nodes compare by id: [mainComponent=2:5].
  if (typeof v === "object") return typeof v.id === "string" ? v.id : null;
  return String(v);
};

const testValue = (actual: any, attr: AttrTest): boolean => {
  if (!attr.op) return actual !== undefined && actual !== null && actual !== false && actual !== "";
  const expected = attr.value!;
  if (attr.op === "=" || attr.op === "!=") {
    let equal: boolean;
    if (expected.kind === "boolean") equal = actual === expected.value;
    else if (expected.kind === "number" && typeof actual === "number")
      equal = Math.abs(actual - (expected.value as number)) < 1e-9;
    else {
      const text = valueText(actual);
      equal = text !== null && (attr.insensitive ? text.toLowerCase() === expected.raw.toLowerCase() : text === expected.raw);
    }
    return attr.op === "=" ? equal : !equal;
  }
  let text = valueText(actual);
  if (text === null) return false;
  let needle = expected.raw;
  if (attr.insensitive) {
    text = text.toLowerCase();
    needle = needle.toLowerCase();
  }
  if (attr.op === "*=") return text.includes(needle);
  if (attr.op === "^=") return text.startsWith(needle);
  return text.endsWith(needle);
};

const matchAttr = (node: SelectorNode, attr: AttrTest, env: SelectorEnv) => {
  const values = resolvePath(node, attr.path, env);
  // [x!=v] holds when no reached value equals v.
  if (attr.op === "!=") return values.every((v) => testValue(v, attr));
  return values.some((v) => testValue(v, attr));
};

const matchPseudo = (node: SelectorNode, pseudo: Pseudo, env: SelectorEnv): boolean => {
  switch (pseudo.kind) {
    case "first-child": {
      const sibs = siblingsOf(node);
      return sibs[0] === node;
    }
    case "last-child": {
      const sibs = siblingsOf(node);
      return sibs[sibs.length - 1] === node;
    }
    case "nth-child": {
      const index = siblingsOf(node).indexOf(node) + 1;
      if (index === 0) return false;
      const { a, b } = pseudo;
      if (a === 0) return index === b;
      const n = (index - b) / a;
      return Number.isInteger(n) && n >= 0;
    }
    case "not":
      return !pseudo.list.some((c) => matchComplex(node, c, env));
    case "is":
    case "where":
      return pseudo.list.some((c) => matchComplex(node, c, env));
  }
};

const matchCompound = (node: SelectorNode, compound: Compound, env: SelectorEnv) => {
  if (compound.type && node.type !== compound.type) return false;
  for (const id of compound.ids) if (node.id !== id) return false;
  for (const attr of compound.attrs) if (!matchAttr(node, attr, env)) return false;
  for (const pseudo of compound.pseudos) if (!matchPseudo(node, pseudo, env)) return false;
  return true;
};

const matchFrom = (node: SelectorNode, complex: Complex, index: number, env: SelectorEnv): boolean => {
  if (!matchCompound(node, complex.compounds[index], env)) return false;
  if (index === 0) return true;
  const comb = complex.combinators[index - 1];
  if (comb === ">") {
    const p = parentOf(node);
    return !!p && matchFrom(p, complex, index - 1, env);
  }
  if (comb === " ") {
    for (let p = parentOf(node); p; p = parentOf(p)) if (matchFrom(p, complex, index - 1, env)) return true;
    return false;
  }
  const sibs = siblingsOf(node);
  const at = sibs.indexOf(node);
  if (comb === "+") return at > 0 && matchFrom(sibs[at - 1], complex, index - 1, env);
  for (let i = at - 1; i >= 0; i--) if (matchFrom(sibs[i], complex, index - 1, env)) return true;
  return false;
};

const matchComplex = (node: SelectorNode, complex: Complex, env: SelectorEnv) =>
  matchFrom(node, complex, complex.compounds.length - 1, env);

export const matchesSelector = (node: SelectorNode, selector: string | Selector, env: SelectorEnv = {}) => {
  const sel = typeof selector === "string" ? parseSelector(selector) : selector;
  return sel.list.some((c) => matchComplex(node, c, env));
};

// Types every match must have, or null when some branch accepts any type.
const candidateTypes = (sel: Selector): string[] | null => {
  const types = new Set<string>();
  for (const c of sel.list) {
    const last = c.compounds[c.compounds.length - 1];
    if (!last.type) return null;
    types.add(last.type);
  }
  return Array.from(types);
};

const walkDescendants = (root: SelectorNode, out: SelectorNode[]) => {
  const kids = root.children;
  if (!kids) return;
  for (const child of kids) {
    out.push(child);
    walkDescendants(child, out);
  }
};

// Descendants of root (root itself excluded) matching the selector, in document order.
export const querySelectorAll = (root: SelectorNode, selector: string | Selector, env: SelectorEnv = {}) => {
  const sel = typeof selector === "string" ? parseSelector(selector) : selector;
  let candidates: SelectorNode[] | null = null;
  const types = candidateTypes(sel);
  if (types && typeof (root as any).findAllWithCriteria === "function") {
    try {
      candidates = (root as any).findAllWithCriteria({ types });
    } catch {
      // An unknown type name — the plain walk simply finds nothing of that type.
    }
  }
  if (!candidates) {
    candidates = [];
    walkDescendants(root, candidates);
  }
  return candidates.filter((n) => n !== root && sel.list.some((c) => matchComplex(n, c, env)));
};

// Whether a selector reads instances' main components (the runtime then preloads them).
export const selectorUsesMainComponent = (selector: string) => /mainComponent/.test(selector);
