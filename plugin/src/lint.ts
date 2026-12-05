// lint_layout rules — a structural audit of a subtree against benchmark/RUBRIC.md (part A).
// Pure module: works on a plain snapshot (lint-handler.ts takes it from Figma), unit-tested
// with hand-made trees. Boxes are absolute, so siblings compare directly.

import { countTextLines } from "./text-lines.ts";

export type LNode = {
  id: string;
  name: string;
  type: string;
  x: number;
  y: number;
  width: number;
  height: number;
  visible: boolean;
  layoutMode?: string;
  layoutPositioning?: string;
  // Degrees; absent when 0.
  rotation?: number;
  itemSpacing?: number;
  clipsContent?: boolean;
  characters?: string;
  fontFamily?: string;
  fontStyle?: string;
  fontSize?: number;
  lineHeightPx?: number;
  textAutoResize?: string;
  textAlign?: string;
  expectedLines?: number;
  // First visible solid fill as hex, for "same style" checks.
  fill?: string | null;
  hasImageFill?: boolean;
  hasFill?: boolean;
  cornerRadius?: number;
  mainComponentId?: string;
  children?: LNode[];
};

// Components met in the subtree (their own nodes or the main components of its instances).
export type LComponent = { id: string; name: string; hasText: boolean; textProperties: number; external?: boolean };

export type Finding = {
  rule: string;
  code: string;
  nodeId: string;
  nodeName: string;
  nodeIds?: string[];
  message: string;
  fix: string;
};

export type LintResult = {
  findings: Finding[];
  counts: Record<string, number>;
  structural: number;
  score: { total: number; max: number; parts: Record<string, number>; note: string };
  nodesScanned: number;
};

const AUTO = (n: LNode) => !!n.layoutMode && n.layoutMode !== "NONE";
const CONTAINERS = ["FRAME", "GROUP", "COMPONENT"];
const right = (n: LNode) => n.x + n.width;
const bottom = (n: LNode) => n.y + n.height;
const area = (n: LNode) => Math.max(0, n.width) * Math.max(0, n.height);
const kids = (n: LNode) => (n.children || []).filter((c) => c.visible);
const flowKids = (n: LNode) => kids(n).filter((c) => c.layoutPositioning !== "ABSOLUTE");
const ids = (list: LNode[]) => list.map((n) => n.id);
const names = (list: LNode[], max = 4) =>
  list
    .slice(0, max)
    .map((n) => `"${n.name}"`)
    .join(", ") + (list.length > max ? ` and ${list.length - max} more` : "");

const overlapX = (a: LNode, b: LNode) => Math.min(right(a), right(b)) - Math.max(a.x, b.x);
const overlapY = (a: LNode, b: LNode) => Math.min(bottom(a), bottom(b)) - Math.max(a.y, b.y);
const isThin = (n: LNode) =>
  (n.type === "RECTANGLE" || n.type === "LINE" || n.type === "VECTOR") &&
  Math.min(n.width, n.height) <= 2 &&
  Math.max(n.width, n.height) >= 24;

// Full-bleed layers (backgrounds) don't take part in the arrangement.
const arranged = (parent: LNode) => {
  const a = area(parent);
  return flowKids(parent).filter((c) => !(a > 0 && area(c) >= 0.9 * a));
};

// Children stacked top to bottom / left to right without overlapping along that axis.
export const arrangement = (list: LNode[]): "column" | "row" | null => {
  if (list.length < 2) return null;
  const tol = 1;
  const byY = list.slice().sort((a, b) => a.y - b.y);
  const column = byY.every((n, i) => i === 0 || (n.y >= bottom(byY[i - 1]) - tol && overlapX(n, byY[i - 1]) > 0));
  if (column) return "column";
  const byX = list.slice().sort((a, b) => a.x - b.x);
  const row = byX.every((n, i) => i === 0 || (n.x >= right(byX[i - 1]) - tol && overlapY(n, byX[i - 1]) > 0));
  return row ? "row" : null;
};

const sameTextStyle = (a: LNode, b: LNode) =>
  a.fontFamily === b.fontFamily && a.fontStyle === b.fontStyle && a.fontSize === b.fontSize && a.fill === b.fill;

const DEFAULT_NAME = /^(Frame|Group|Rectangle|Ellipse|Vector|Line|Polygon|Star|Component|Section|Auto layout)( \d+)?$/i;
const PLACEHOLDER_NAME = /(image|img|photo|picture|pic\b|avatar|placeholder|фото|изображ|картин|аватар|заглушк)/i;

const lineHeightOf = (t: LNode) => t.lineHeightPx || (t.fontSize || 14) * 1.2;

// An imported SVG or drawn icon: shapes only, at least one of them a path. Its parts are
// geometry, not a layout.
const SHAPES = ["VECTOR", "BOOLEAN_OPERATION", "ELLIPSE", "LINE", "STAR", "REGULAR_POLYGON", "POLYGON", "RECTANGLE"];
const PATHS = ["VECTOR", "BOOLEAN_OPERATION", "LINE", "STAR", "REGULAR_POLYGON", "POLYGON"];
const shapesOf = (n: LNode): LNode[] =>
  kids(n).reduce((all: LNode[], c) => all.concat(c.type === "GROUP" ? shapesOf(c) : [c]), []);
export const isGraphic = (n: LNode) => {
  const shapes = shapesOf(n);
  return shapes.length > 0 && shapes.every((c) => SHAPES.indexOf(c.type) >= 0) && shapes.some((c) => PATHS.indexOf(c.type) >= 0);
};

export const lint = (root: LNode, components: LComponent[] = [], opts?: { components?: boolean }): LintResult => {
  const useComponents = opts?.components !== false;
  const findings: Finding[] = [];
  let nodesScanned = 0;
  const add = (rule: string, code: string, node: LNode, message: string, fix: string, related?: LNode[]) => {
    const f: Finding = { rule, code, nodeId: node.id, nodeName: node.name, message, fix };
    if (related && related.length) f.nodeIds = ids(related);
    findings.push(f);
  };
  // Score inputs.
  let alGood = 0;
  let alBad = 0;
  let paragraphs = 0;
  let paragraphsWrapped = 0;
  let groupsGood = 0;
  let groupsBad = 0;
  let namedTotal = 0;
  let namedDefault = 0;
  let absoluteText = 0;
  let splitText = 0;
  let fakeButtons = 0;
  let orderViolations = 0;

  const visit = (n: LNode, clip: LNode | null) => {
    nodesScanned += 1;
    if (!n.visible) return;

    // A9 — default names.
    if (CONTAINERS.indexOf(n.type) >= 0 || n.type === "SECTION" || n.type === "RECTANGLE" || n.type === "ELLIPSE") {
      namedTotal += 1;
      if (DEFAULT_NAME.test(n.name.trim())) {
        namedDefault += 1;
        add(
          "default-name",
          "A9",
          n,
          `"${n.name}" is a default name — the layers panel says nothing about what this is`,
          'update_node with name (e.g. "Header", "Card / Price", "Divider")',
        );
      }
    }

    // TEXT on its own.
    if (n.type === "TEXT") {
      const fs = n.fontSize || 14;
      const lines = (n.characters || "").split("\n").length;
      const multi = lines > 1 || (!n.rotation && n.height > 1.6 * lineHeightOf(n));
      const actualLines =
        n.expectedLines && n.expectedLines > 0 && !n.rotation && n.textAutoResize !== "NONE"
          ? countTextLines(n.height, lineHeightOf(n))
          : 0;
      const wrapMismatch = actualLines > 0 && actualLines !== n.expectedLines;
      if (multi) {
        paragraphs += 1;
        if (n.textAutoResize && n.textAutoResize !== "WIDTH_AND_HEIGHT") {
          if (!wrapMismatch) paragraphsWrapped += 1;
        } else
          add(
            "manual-line-breaks",
            "A4",
            n,
            `"${n.name}" breaks lines by hand (${lines} lines, auto width) — any text edit or width change breaks the paragraph`,
            'update_node: width (or layoutSizingHorizontal "FILL") + textAutoResize "HEIGHT", and the text without manual line breaks',
          );
      } else if (wrapMismatch) {
        paragraphs += 1;
      }
      if (wrapMismatch) {
        add(
          "text-wrap-mismatch",
          "A4",
          n,
          `"${n.name}" wraps into ${actualLines} ${actualLines === 1 ? "line" : "lines"} in Figma, expected ${n.expectedLines} from the browser — font or width differs`,
          "check the font (get_fonts: family and style as in the summary) and width; update_node to fix — do not insert manual \\n line breaks",
        );
      }
      const len = (n.characters || "").length;
      if (n.width < 1 || n.height < 1 || (len > 3 && n.width < fs * 1.5 && n.textAutoResize !== "WIDTH_AND_HEIGHT"))
        add(
          "text-collapsed",
          "B4",
          n,
          `"${n.name}" is ${Math.round(n.width)}×${Math.round(n.height)}px — the text is squeezed into a sliver or invisible`,
          'update_node: a real width, or layoutSizingHorizontal "FILL" inside a parent with a fixed width',
        );
      else if (n.textAutoResize === "TRUNCATE")
        add(
          "text-clipped",
          "B4",
          n,
          `"${n.name}" is truncated — the end of the text is cut off with an ellipsis`,
          'update_node: width (or layoutSizingHorizontal "FILL") + textAutoResize "HEIGHT" so the text wraps instead',
        );
      else if (clip && (n.x < clip.x - 1 || right(n) > right(clip) + 1 || n.y < clip.y - 1 || bottom(n) > bottom(clip) + 1))
        add(
          "text-clipped",
          "B4",
          n,
          `"${n.name}" sticks out of "${clip.name}", which clips its content — part of the text is hidden`,
          'update_node: width (or layoutSizingHorizontal "FILL") + textAutoResize "HEIGHT" on the text, or let the container hug its content',
          [n, clip],
        );
    }

    // Placeholders where an image should be.
    if ((n.type === "RECTANGLE" || (n.type === "FRAME" && !kids(n).length)) && !n.hasImageFill && n.width >= 32 && n.height >= 32 && PLACEHOLDER_NAME.test(n.name))
      add(
        "image-placeholder",
        "B4",
        n,
        `"${n.name}" is an empty ${n.type.toLowerCase()} standing in for an image`,
        "import_image with nodeId (fills this node) and filePath",
      );

    // An instance's insides come from its component, linted where the component is.
    const children = kids(n);
    if (!children.length || n.type === "INSTANCE" || isGraphic(n)) return;

    // Container rules.
    const flow = flowKids(n);
    const isAuto = AUTO(n);
    const set = arranged(n);
    const shape = isAuto ? null : arrangement(set);

    // A1 — related children without auto-layout.
    if (CONTAINERS.indexOf(n.type) >= 0 && flow.length >= 2) {
      if (isAuto) alGood += 1;
      else if (shape) {
        alBad += 1;
        add(
          "no-auto-layout",
          "A1",
          n,
          `${set.length} children of "${n.name}" sit in a ${shape} by hand-set x/y — moving or resizing one breaks the rest`,
          `wrap_in_auto_layout with their nodeIds (or update_node layoutMode "${shape === "column" ? "VERTICAL" : "HORIZONTAL"}" + itemSpacing)`,
          set,
        );
      }
    }

    // A8 — layer order ≠ reading order.
    if (!isAuto && shape) {
      const byPos = set.slice().sort((a, b) => (shape === "column" ? a.y - b.y : a.x - b.x));
      const byIndex = set.slice().sort((a, b) => children.indexOf(a) - children.indexOf(b));
      if (byPos.some((c, i) => c !== byIndex[i])) {
        orderViolations += 1;
        add(
          "layer-order",
          "A8",
          n,
          `the layers of "${n.name}" are not in reading order: ${names(byIndex, 6)} — on screen ${names(byPos, 6)}`,
          "reparent_nodes with index to reorder (or wrap_in_auto_layout, which orders by position)",
          byPos,
        );
      }
    }

    // A2 — floating content inside auto-layout. A rotated layer is a composition (cards fanned
    // over a photo) that auto-layout cannot place.
    if (isAuto)
      for (const c of children)
        if (c.layoutPositioning === "ABSOLUTE" && !c.rotation && (c.type === "TEXT" || c.type === "INSTANCE" || hasText(c))) {
          absoluteText += 1;
          add(
            "absolute-content",
            "A2",
            c,
            `"${c.name}" floats (ABSOLUTE) inside auto-layout "${n.name}" though it is content, not decoration`,
            'update_node layoutPositioning "AUTO" and place it with reparent_nodes index',
          );
        }

    // A3 — paragraphs split into lines, lines split into words.
    const texts = flow.filter((c) => c.type === "TEXT");
    if (texts.length >= 2) {
      const byY = texts.slice().sort((a, b) => a.y - b.y || a.x - b.x);
      let run: LNode[] = [byY[0]];
      const flushRun = () => {
        if (run.length >= 2) {
          splitText += 1;
          paragraphs += 1;
          add(
            "split-paragraph",
            "A3",
            run[0],
            `${run.length} text layers (${names(run)}) are one paragraph cut into lines`,
            'update_node on the first with the whole paragraph as text, width + textAutoResize "HEIGHT"; delete_nodes the rest',
            run,
          );
        }
      };
      for (let i = 1; i < byY.length; i++) {
        const prev = run[run.length - 1];
        const t = byY[i];
        const fs = prev.fontSize || 14;
        const gap = t.y - bottom(prev);
        const aligned =
          Math.abs(t.x - prev.x) <= 2 ||
          Math.abs(right(t) - right(prev)) <= 2 ||
          Math.abs(t.x + t.width / 2 - (prev.x + prev.width / 2)) <= 2;
        if (sameTextStyle(prev, t) && gap >= -1 && gap <= Math.max(2, 0.35 * fs) && aligned) run.push(t);
        else {
          flushRun();
          run = [t];
        }
      }
      flushRun();

      // Pieces of one line are auto-width texts: a text of fixed width is a cell or a column,
      // laid next to the other ones on purpose.
      const byX = texts
        .filter((t) => !t.textAutoResize || t.textAutoResize === "WIDTH_AND_HEIGHT")
        .sort((a, b) => a.x - b.x);
      const used = new Set<LNode>();
      for (const a of byX) {
        if (used.has(a)) continue;
        const chain = [a];
        let last = a;
        for (const b of byX) {
          if (b === last || used.has(b) || chain.indexOf(b) >= 0 || b.x < last.x) continue;
          // The smaller size sets the gap: a heading with a counter beside it is two elements.
          const fs = Math.min(last.fontSize || 14, b.fontSize || 14);
          const gap = b.x - right(last);
          const sameLine = overlapY(last, b) >= 0.5 * Math.min(last.height, b.height);
          if (sameLine && gap >= -1 && gap <= 0.4 * fs) {
            chain.push(b);
            last = b;
          }
        }
        if (chain.length >= 2) {
          chain.forEach((c) => used.add(c));
          splitText += 1;
          add(
            "split-line",
            "A3",
            chain[0],
            `${chain.length} text layers (${names(chain)}) are glued into one line by position`,
            "update_node on the first with the whole line as text and ranges for the differently styled part (e.g. ranges: [{text: \"…\", fillColor: \"#…\"}]); delete_nodes the rest",
            chain,
          );
        }
      }
    }

    // A5 — text over a rectangle instead of an auto-layout button.
    for (const t of texts) {
      const ti = children.indexOf(t);
      const box = children.find(
        (r, ri) =>
          ri < ti &&
          r.type === "RECTANGLE" &&
          r.hasFill &&
          t.x >= r.x - 1 &&
          t.y >= r.y - 1 &&
          right(t) <= right(r) + 1 &&
          bottom(t) <= bottom(r) + 1 &&
          r.height <= 3 * t.height + 48 &&
          area(r) < 0.9 * area(n),
      );
      if (box) {
        fakeButtons += 1;
        add(
          "fake-button",
          "A5",
          t,
          `"${t.name}" lies on top of "${box.name}" — a button/badge drawn as two layers that do not move or grow together`,
          "create_tree autoLayout with padding, cornerRadius, fillColor and the text inside (HUG); delete the rectangle",
          [t, box],
        );
      }
    }

    // A6 — repeated structures that are not instances.
    if (useComponents) {
      const bySig = new Map<string, LNode[]>();
      for (const c of flow) {
        if (c.type === "TEXT" || (!(c.children && c.children.length) && c.type !== "INSTANCE")) continue;
        // A row of instances (one line of a card grid) is layout, not an element to componentize.
        if (c.type !== "INSTANCE" && kids(c).length > 0 && kids(c).every((k) => k.type === "INSTANCE")) continue;
        // Copies are also alike in size: same width (±10%), height within ±50% (text may wrap).
        const base = signature(c);
        let k = 0;
        const alike = (a: LNode) =>
          Math.abs(a.width - c.width) <= 0.1 * Math.max(a.width, c.width) &&
          Math.abs(a.height - c.height) <= 0.5 * Math.max(a.height, c.height);
        while (bySig.has(`${base}#${k}`) && !alike(bySig.get(`${base}#${k}`)![0])) k += 1;
        const sig = `${base}#${k}`;
        const list = bySig.get(sig) || [];
        list.push(c);
        bySig.set(sig, list);
      }
      bySig.forEach((list, sig) => {
        if (list.length < 2) return;
        // A pair of alike siblings with nothing in common in their texts (a rating row and a
        // price row) is a coincidence of structure, not copies of one element.
        if (list.length === 2 && sig.indexOf("INSTANCE:") !== 0 && !shareText(list[0], list[1])) return;
        if (sig.indexOf("INSTANCE:") === 0) groupsGood += 1;
        else {
          groupsBad += 1;
          add(
            "repeated-not-component",
            "A6",
            n,
            `${list.length} children of "${n.name}" (${names(list)}) share one structure but are separate copies`,
            "create_component from the first (with textProperties), then create_instance with items for the rest; delete the copies",
            list,
          );
        }
      });
      const pattern = isAuto ? null : loosePattern(set, shape);
      if (pattern) {
        groupsBad += 1;
        add(
          "repeated-loose-layers",
          "A6",
          n,
          `"${n.name}" repeats the same run of loose layers ${pattern.reps}× (${pattern.tokens.join(" + ")}) — list items without a container`,
          "build one item as an auto-layout frame, create_component, and create_instance with items for the rest",
          pattern.nodes,
        );
      }
    }

    // Thin rectangles used as dividers between stacked content. The thin lines of an imported
    // SVG illustration are its drawing, not dividers.
    const thin = flow.filter(isThin);
    if (!isAuto && thin.length >= 2 && !isGraphic(n))
      add(
        "divider-rectangles",
        "A1",
        n,
        `${thin.length} thin rectangles (${names(thin)}) separate stacked content in "${n.name}" — they stay put when the content grows`,
        'make each item an auto-layout frame with strokeBottomWeight (strokeColor) instead, or keep dividers as children of an auto-layout stack',
        thin,
      );

    const childClip = n.clipsContent ? n : clip;
    for (const c of children) visit(c, childClip);
  };

  visit(root, null);

  // A7 — component properties.
  let compsWithText = 0;
  let compsWithProps = 0;
  if (useComponents) {
    for (const c of components) {
      if (!c.hasText || c.external) continue;
      compsWithText += 1;
      if (c.textProperties > 0) compsWithProps += 1;
      else
        findings.push({
          rule: "component-without-properties",
          code: "A7",
          nodeId: c.id,
          nodeName: c.name,
          message: `component "${c.name}" has text but no TEXT properties — instances can only be changed by digging into layers`,
          fix: `create_component with nodeId "${c.id}" and textProperties (the text layer names)`,
        });
    }
  }

  const ratio = (good: number, bad: number) => (good + bad === 0 ? 1 : good / (good + bad));
  const parts: Record<string, number> = {
    A1: 15 * ratio(alGood, alBad),
    A2: Math.max(0, 5 - 2 * absoluteText),
    A3: Math.max(0, 10 - 2 * splitText),
    A4: 5 * (paragraphs === 0 ? 1 : paragraphsWrapped / paragraphs),
    A5: Math.max(0, 5 - 2 * fakeButtons),
    A8: Math.max(0, 3 - orderViolations),
    A9: 3 * (namedTotal === 0 ? 1 : 1 - namedDefault / namedTotal),
  };
  if (useComponents) {
    parts.A6 = 15 * ratio(groupsGood, groupsBad);
    parts.A7 = 5 * (compsWithText === 0 ? 1 : compsWithProps / compsWithText);
  }
  const max = useComponents ? 66 : 46;
  for (const k of Object.keys(parts)) parts[k] = Math.round(parts[k] * 10) / 10;
  const total = Math.round(Object.keys(parts).reduce((s, k) => s + parts[k], 0) * 10) / 10;
  const counts: Record<string, number> = {};
  for (const f of findings) counts[f.rule] = (counts[f.rule] || 0) + 1;
  return {
    findings,
    counts,
    structural: findings.filter((f) => f.code[0] === "A").length,
    score: { total, max, parts, note: "Rubric part A without A10 (raster UI), which is checked by eye; 70 with it." },
    nodesScanned,
  };
};

const hasText = (n: LNode): boolean => n.type === "TEXT" || (n.children || []).some(hasText);

// The trimmed texts of a subtree, for "are these two really copies" checks.
const textsOf = (n: LNode, into: Set<string> = new Set()): Set<string> => {
  if (n.type === "TEXT" && n.characters) {
    const t = n.characters.trim();
    if (t) into.add(t);
  }
  (n.children || []).forEach((c) => textsOf(c, into));
  return into;
};

const shareText = (a: LNode, b: LNode): boolean => {
  const ta = textsOf(a);
  for (const t of textsOf(b)) if (ta.has(t)) return true;
  return false;
};

// Structure of a subtree: types and nesting, not content. Instances by their main component.
export const signature = (n: LNode): string => {
  if (n.type === "INSTANCE") return `INSTANCE:${n.mainComponentId || "?"}`;
  const c = (n.children || []).filter((k) => k.visible);
  return c.length ? `${n.type}(${c.map(signature).join(",")})` : n.type;
};

const token = (n: LNode) => (isThin(n) ? "DIVIDER" : n.type === "INSTANCE" ? `INSTANCE:${n.mainComponentId}` : n.type);

// The same run of loose sibling layers repeated (e.g. TEXT + TEXT + DIVIDER per list item).
// Consecutive equal tokens collapse, so items with one or two lines of text still match.
export const loosePattern = (list: LNode[], shape: "column" | "row" | null) => {
  if (list.length < 4) return null;
  const ordered = list.slice().sort((a, b) => (shape === "row" ? a.x - b.x : a.y - b.y));
  const runs: { token: string; nodes: LNode[] }[] = [];
  for (const n of ordered) {
    const t = token(n);
    const last = runs[runs.length - 1];
    if (last && last.token === t) last.nodes.push(n);
    else runs.push({ token: t, nodes: [n] });
  }
  let best: { reps: number; tokens: string[]; nodes: LNode[] } | null = null;
  for (let p = 2; p <= 4; p++) {
    for (let start = 0; start + 2 * p <= runs.length; start++) {
      const window = runs.slice(start, start + p).map((r) => r.token);
      if (new Set(window).size < 2) continue;
      let reps = 1;
      while (
        start + (reps + 1) * p <= runs.length &&
        runs.slice(start + reps * p, start + (reps + 1) * p).every((r, i) => r.token === window[i])
      )
        reps += 1;
      // A trailing partial item (no divider after the last one) still counts.
      const need = p === 2 ? 3 : 2;
      if (reps >= need && (!best || reps * p > best.reps * best.tokens.length)) {
        const nodes: LNode[] = [];
        runs.slice(start, start + reps * p).forEach((r) => nodes.push(...r.nodes));
        best = { reps, tokens: window, nodes };
      }
    }
  }
  return best;
};

export type Box = { id: string; name: string; type: string; x: number; y: number; width: number; height: number; depth: number };

// flattenBoxes lists the visible nodes of a snapshot with boxes relative to the root, for
// score_layout to name the node under a difference. The snapshot already stops at instances.
export const flattenBoxes = (root: LNode): Box[] => {
  const out: Box[] = [];
  const walk = (n: LNode, depth: number) => {
    if (!n.visible) return;
    out.push({ id: n.id, name: n.name, type: n.type, x: n.x - root.x, y: n.y - root.y, width: n.width, height: n.height, depth });
    for (const c of n.children || []) walk(c, depth + 1);
  };
  walk(root, 0);
  return out;
};
