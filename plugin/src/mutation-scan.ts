// Whether a failed use_figma script may already have changed the document. Node setters are
// native and non-configurable, and change events arrive late (~0.5 s), so this is judged from
// the script text, conservatively: text order is not execution order once loops and functions
// are involved. Pure module (unit-tested).

const MUTATING_CODE = [
  // property writes: a.b = …, a.b += …, a.b++, a[k] = … (not ==, ===, =>)
  /\.\s*[A-Za-z_$][\w$]*\s*(=(?![=>])|\+=|-=|\*=|\/=|\+\+|--)/,
  /\]\s*=(?![=>])/,
  /\bObject\s*\.\s*assign\s*\(/,
  // mutating node methods; switching pages is not a document change
  /\.\s*(appendChild|insertChild|remove|resize\w*|rescale|set(?!CurrentPageAsync)\w*|clone|createInstance|detachInstance|swapComponent|resetOverrides|addComponentProperty|editComponentProperty|deleteComponentProperty|insertCharacters|deleteCharacters|outlineStroke|flatten)\s*\(/,
  /figma\s*\.\s*(create|group|ungroup|union|subtract|intersect|exclude|flatten|combineAsVariants|import)/,
  /\bvariables\s*\.\s*(create|import)/,
  // $fig plans only touch the document when materialized
  /\$fig\s*\.\s*done\s*\(/,
];

const LOOP_OPENER = /\b(for|while|do)\b|\.\s*(forEach|map|flatMap|filter|reduce|some|every|find)\s*\(/;
const FUNCTION_OPENER = /\bfunction\b|=>/;
const FUNCTION_NAME = [
  /\bfunction\s*\*?\s*([A-Za-z_$][\w$]*)\s*\(/,
  /\b(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=\s*(?:async\s+)?(?:function\b|\([^)]*\)\s*=>|[A-Za-z_$][\w$]*\s*=>)/,
];

const isMutating = (line: string) => MUTATING_CODE.some((re) => re.test(line));

// Net bracket depth change of a line, skipping string and template contents.
const depthDelta = (line: string) => {
  let delta = 0;
  let quote: string | null = null;
  for (let i = 0; i < line.length; i++) {
    const c = line[i];
    if (quote) {
      if (c === "\\") i++;
      else if (c === quote) quote = null;
      continue;
    }
    if (c === '"' || c === "'" || c === "`") quote = c;
    else if (c === "/" && line[i + 1] === "/") break;
    else if (c === "{" || c === "(" || c === "[") delta++;
    else if (c === "}" || c === ")" || c === "]") delta--;
  }
  return delta;
};

type Block = { start: number; end: number; name: string | null; kind: "loop" | "function" };

// Loop and function bodies as 1-based line ranges, found by bracket balance from the opening line.
const findBlocks = (lines: string[]): Block[] => {
  const blocks: Block[] = [];
  lines.forEach((line, i) => {
    const loop = LOOP_OPENER.test(line);
    const fn = FUNCTION_OPENER.test(line);
    if (!loop && !fn) return;
    let depth = 0;
    let end = i;
    for (let j = i; j < lines.length; j++) {
      depth += depthDelta(lines[j]);
      end = j;
      if (depth <= 0 && j >= i) break;
    }
    let name: string | null = null;
    for (const re of FUNCTION_NAME) {
      const m = re.exec(line);
      if (m) {
        name = m[1];
        break;
      }
    }
    blocks.push({ start: i + 1, end: end + 1, name, kind: fn ? "function" : "loop" });
  });
  return blocks;
};

const escapeRe = (s: string) => s.replace(/[$]/g, "\\$");

// errorLine — the 1-based script line the error was thrown at, null when unknown.
export const mayMutateBefore = (code: string, errorLine: number | null): boolean => {
  const lines = code.split("\n");
  const mutating = lines.map(isMutating);
  if (!mutating.some(Boolean)) return false;
  if (errorLine === null) return true;
  // 1. a mutating line at or before the failing one
  for (let i = 0; i < Math.min(errorLine, lines.length); i++) if (mutating[i]) return true;
  const blocks = findBlocks(lines);
  const hasMutation = (b: Block) => mutating.slice(b.start - 1, b.end).some(Boolean);
  for (const b of blocks) {
    if (errorLine < b.start || errorLine > b.end) continue;
    // 2. failing inside a loop body that mutates — an earlier iteration got through
    if (b.kind === "loop" && hasMutation(b)) return true;
    // 4. failing inside a function, which may have been called after any mutation
    if (b.kind === "function") return true;
  }
  // 3. a mutating function called at or before the failing line (hoisting included)
  for (const b of blocks) {
    if (b.kind !== "function" || !b.name || !hasMutation(b)) continue;
    const call = new RegExp(`(^|[^\\w$.])${escapeRe(b.name)}\\s*\\(`);
    for (let i = 0; i < Math.min(errorLine, lines.length); i++) {
      const inside = i + 1 >= b.start && i + 1 <= b.end;
      if (!inside && call.test(lines[i])) return true;
    }
  }
  return false;
};
