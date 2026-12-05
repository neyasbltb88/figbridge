// Typed props — the flat, forgiving property vocabulary of the typed write tools (create_tree,
// create_frame, create_text, update_node, …) turned into Figma props for applyProps (set-props.ts).
// Pure module: unit-tested without Figma.
//
// What it decides so the caller does not have to:
// - sizing: a given width/height means FIXED on that axis, a missing one HUG (auto-layout) —
//   never a silent HUG over a given size; FILL waits for the parent (set-props splits it off);
// - key order: resize → font → auto-resize → text styling → characters → ranges;
// - shorthands: padding [v,h] / [t,r,b,l], cornerRadius [tl,tr,br,bl], fillColor "none",
//   stroke sides, lineHeight "150%", letterSpacing "2%", effects with hex colors.

export type FontRef = { family: string; style: string };

export type CurrentState = {
  layoutMode?: string;
  primaryAxisSizingMode?: string;
  counterAxisSizingMode?: string;
  textAutoResize?: string;
  fontName?: FontRef | null;
  characters?: string;
  width?: number;
};

export type NormalizeCtx = {
  // Figma node type: FRAME, COMPONENT, TEXT, RECTANGLE, ELLIPSE, INSTANCE, …
  nodeType: string;
  creating: boolean;
  // Created inside another node rather than on the page (new nested frames get no fill).
  nested?: boolean;
  // The node as it is now, for updates.
  current?: CurrentState;
};

export type NormalizeEnv = {
  hexToRgba(hex: string): { r: number; g: number; b: number; a: number };
  // A style name or id → style id; throws with the known names when missing.
  resolveStyle?(kind: "PAINT" | "TEXT" | "EFFECT", ref: string): string;
  // A local variable name or id → variable id; throws with the known names when missing.
  resolveVariable?(kind: "COLOR", ref: string): string;
  // Collection (name or id) + mode (name or id) → { collectionId, modeId }.
  resolveVariableMode?(collectionRef: string, modeRef: string): { collectionId: string; modeId: string };
};

export type Normalized = { props: Record<string, any>; fonts: FontRef[] };

const SIZING = ["FIXED", "HUG", "FILL"];
const LAYOUT_MODES = ["NONE", "HORIZONTAL", "VERTICAL"];
const PRIMARY_ALIGN = ["MIN", "CENTER", "MAX", "SPACE_BETWEEN"];
const COUNTER_ALIGN = ["MIN", "CENTER", "MAX", "BASELINE"];
const TEXT_AUTO_RESIZE = ["NONE", "WIDTH_AND_HEIGHT", "HEIGHT", "TRUNCATE"];
const TEXT_ALIGN_H = ["LEFT", "CENTER", "RIGHT", "JUSTIFIED"];
const TEXT_ALIGN_V = ["TOP", "CENTER", "BOTTOM"];
const TEXT_CASE = ["ORIGINAL", "UPPER", "LOWER", "TITLE", "SMALL_CAPS", "SMALL_CAPS_FORCED"];
const TEXT_DECORATION = ["NONE", "UNDERLINE", "STRIKETHROUGH"];
const STROKE_ALIGN = ["INSIDE", "OUTSIDE", "CENTER"];
const EFFECT_TYPES = ["DROP_SHADOW", "INNER_SHADOW", "LAYER_BLUR", "BACKGROUND_BLUR"];
const BLEND_MODES = [
  "PASS_THROUGH",
  "NORMAL",
  "DARKEN",
  "MULTIPLY",
  "LINEAR_BURN",
  "COLOR_BURN",
  "LIGHTEN",
  "SCREEN",
  "LINEAR_DODGE",
  "COLOR_DODGE",
  "OVERLAY",
  "SOFT_LIGHT",
  "HARD_LIGHT",
  "DIFFERENCE",
  "EXCLUSION",
  "HUE",
  "SATURATION",
  "COLOR",
  "LUMINOSITY",
];
const MASK_TYPES = ["ALPHA", "VECTOR", "LUMINANCE"];

const COMMON_KEYS = [
  "name",
  "x",
  "y",
  "width",
  "height",
  "visible",
  "opacity",
  "rotation",
  "locked",
  "blendMode",
  "isMask",
  "maskType",
  "fillColor",
  "fills",
  "fillStyle",
  "fillVariable",
  "strokeColor",
  "strokes",
  "strokeStyle",
  "strokeVariable",
  "strokeWeight",
  "strokeAlign",
  "strokeTopWeight",
  "strokeRightWeight",
  "strokeBottomWeight",
  "strokeLeftWeight",
  "dashPattern",
  "effects",
  "effectStyle",
  "layoutSizingHorizontal",
  "layoutSizingVertical",
  "layoutPositioning",
  "layoutGrow",
  "minWidth",
  "maxWidth",
  "minHeight",
  "maxHeight",
];
const CORNER_KEYS = ["cornerRadius"];
const FRAME_KEYS = [
  "layoutMode",
  "layoutWrap",
  "primaryAxisAlignItems",
  "counterAxisAlignItems",
  "itemSpacing",
  "counterAxisSpacing",
  "padding",
  "paddingTop",
  "paddingRight",
  "paddingBottom",
  "paddingLeft",
  "clipsContent",
  "texts",
  "variableModes",
];
const TEXT_KEYS = [
  "text",
  "characters",
  "fontFamily",
  "fontStyle",
  "fontSize",
  "lineHeight",
  "letterSpacing",
  "paragraphSpacing",
  "textAlignHorizontal",
  "textAlignVertical",
  "textCase",
  "textDecoration",
  "textAutoResize",
  "textStyle",
  "ranges",
];
const INSTANCE_KEYS = ["props", "nestedProps"];

export const allowedKeys = (nodeType: string) => {
  switch (nodeType) {
    case "TEXT":
      return COMMON_KEYS.concat(TEXT_KEYS);
    case "FRAME":
    case "COMPONENT":
      return COMMON_KEYS.concat(CORNER_KEYS, FRAME_KEYS);
    case "INSTANCE":
      return COMMON_KEYS.concat(CORNER_KEYS, FRAME_KEYS, INSTANCE_KEYS);
    case "RECTANGLE":
      return COMMON_KEYS.concat(CORNER_KEYS);
    case "SECTION":
      return COMMON_KEYS.concat(["variableModes"]);
    default:
      return COMMON_KEYS;
  }
};

// ── Suggestions ─────────────────────────────────────────────────────────────

const squash = (s: string) => s.toLowerCase().replace(/[\s_-]+/g, "");

const distance = (a: string, b: string) => {
  const dp: number[] = [];
  for (let j = 0; j <= b.length; j++) dp[j] = j;
  for (let i = 1; i <= a.length; i++) {
    let prev = dp[0];
    dp[0] = i;
    for (let j = 1; j <= b.length; j++) {
      const tmp = dp[j];
      dp[j] = Math.min(dp[j] + 1, dp[j - 1] + 1, prev + (a[i - 1] === b[j - 1] ? 0 : 1));
      prev = tmp;
    }
  }
  return dp[b.length];
};

// Candidates closest to `name`: equal ignoring case/spaces first, then by edit distance.
export const closest = (name: string, candidates: string[], max = 3) => {
  const target = squash(name);
  const exact = candidates.filter((c) => squash(c) === target);
  if (exact.length) return exact.slice(0, max);
  return candidates
    .map((c) => ({ c, d: distance(target, squash(c)) }))
    .filter((x) => x.d <= Math.max(2, Math.floor(target.length / 3)) || squash(x.c).indexOf(target) >= 0)
    .sort((a, b) => a.d - b.d)
    .slice(0, max)
    .map((x) => x.c);
};

const didYouMean = (name: string, candidates: string[]) => {
  const near = closest(name, candidates);
  return near.length ? ` — did you mean ${near.map((n) => `"${n}"`).join(" or ")}?` : "";
};

// Why a font is unavailable and what to use instead, from listAvailableFontsAsync's fonts.
export const fontProblem = (font: FontRef, available: FontRef[]) => {
  const styles = available.filter((f) => f.family === font.family).map((f) => f.style);
  if (styles.length) {
    if (styles.indexOf(font.style) >= 0) return null;
    return (
      `Font style "${font.style}" is not available for "${font.family}"${didYouMean(font.style, styles)} ` +
      `Styles of ${font.family}: ${styles.join(", ")}.`
    );
  }
  const families = Array.from(new Set(available.map((f) => f.family)));
  const near = closest(font.family, families);
  return (
    `Font family "${font.family}" is not available` +
    (near.length ? ` — did you mean ${near.map((n) => `"${n}"`).join(" or ")}?` : ".") +
    " get_fonts lists the fonts used in this file."
  );
};

// ── Value helpers ───────────────────────────────────────────────────────────

const fail = (msg: string): never => {
  throw new Error(msg);
};

const oneOf = (key: string, value: any, values: string[]) => {
  const v = typeof value === "string" ? value.toUpperCase() : value;
  if (values.indexOf(v) < 0) fail(`${key} must be one of ${values.join(", ")}, got: ${JSON.stringify(value)}`);
  return v as string;
};

const num = (key: string, value: any, min?: number) => {
  if (typeof value !== "number" || !isFinite(value)) fail(`${key} must be a number, got: ${JSON.stringify(value)}`);
  if (min !== undefined && value < min) fail(`${key} must be ≥ ${min}, got: ${value}`);
  return value as number;
};

const isNone = (v: any) => v === null || v === "none" || v === "transparent" || v === "";

const paintOf = (key: string, color: any, env: NormalizeEnv) => {
  if (typeof color !== "string") fail(`${key} must be a hex color like "#1A1A1A" or "none", got: ${JSON.stringify(color)}`);
  let rgba: { r: number; g: number; b: number; a: number };
  try {
    rgba = env.hexToRgba(color);
  } catch {
    return fail(`${key} must be a hex color like "#1A1A1A" (or "#1A1A1A80" with alpha), got: "${color}"`);
  }
  const paint: any = { type: "SOLID", color: { r: rgba.r, g: rgba.g, b: rgba.b } };
  if (rgba.a !== 1) paint.opacity = rgba.a;
  return paint;
};

const paintsOf = (key: string, value: any, env: NormalizeEnv) => {
  if (isNone(value)) return [];
  if (Array.isArray(value)) return value.map((p, i) => (typeof p === "string" ? paintOf(`${key}[${i}]`, p, env) : p));
  return [paintOf(key, value, env)];
};

// 24 → px, "150%" → percent, "AUTO" → auto.
export const lineHeightOf = (value: any) => {
  if (typeof value === "number") return { value, unit: "PIXELS" };
  if (typeof value === "string") {
    if (value.toUpperCase() === "AUTO") return { unit: "AUTO" };
    const m = /^\s*(-?\d+(?:\.\d+)?)\s*(%|px)?\s*$/i.exec(value);
    if (m) return { value: parseFloat(m[1]), unit: m[2] === "%" ? "PERCENT" : "PIXELS" };
  }
  if (value && typeof value === "object" && value.unit) return value;
  return fail(`lineHeight must be a number of px, a percentage like "150%" or "AUTO", got: ${JSON.stringify(value)}`);
};

// 0.5 → px, "2%" → percent.
export const letterSpacingOf = (value: any) => {
  if (typeof value === "number") return { value, unit: "PIXELS" };
  if (typeof value === "string") {
    const m = /^\s*(-?\d+(?:\.\d+)?)\s*(%|px)?\s*$/i.exec(value);
    if (m) return { value: parseFloat(m[1]), unit: m[2] === "%" ? "PERCENT" : "PIXELS" };
  }
  if (value && typeof value === "object" && value.unit) return value;
  return fail(`letterSpacing must be a number of px or a percentage like "2%", got: ${JSON.stringify(value)}`);
};

// [all] | [vertical, horizontal] | [top, right, bottom, left]
export const paddingOf = (value: any) => {
  const list = typeof value === "number" ? [value] : value;
  if (!Array.isArray(list) || list.some((v) => typeof v !== "number" || v < 0) || [1, 2, 4].indexOf(list.length) < 0)
    fail(`padding must be a number, [vertical, horizontal] or [top, right, bottom, left], got: ${JSON.stringify(value)}`);
  const [t, r, b, l] =
    list.length === 1 ? [list[0], list[0], list[0], list[0]] : list.length === 2 ? [list[0], list[1], list[0], list[1]] : list;
  return { paddingTop: t, paddingRight: r, paddingBottom: b, paddingLeft: l };
};

export const effectsOf = (value: any, env: NormalizeEnv) => {
  if (isNone(value)) return [];
  const list = Array.isArray(value) ? value : [value];
  return list.map((e: any, i: number) => {
    if (!e || typeof e !== "object") return fail(`effects[${i}] must be an object`);
    const type = oneOf(`effects[${i}].type`, e.type || "DROP_SHADOW", EFFECT_TYPES);
    const visible = e.visible !== false;
    const radius = e.radius !== undefined ? num(`effects[${i}].radius`, e.radius, 0) : type.indexOf("SHADOW") >= 0 ? 8 : 4;
    if (type === "LAYER_BLUR" || type === "BACKGROUND_BLUR") return { type, blurType: "NORMAL", radius, visible };
    const rgba = env.hexToRgba(typeof e.color === "string" ? e.color : "#00000040");
    const offset = e.offset || { x: e.offsetX !== undefined ? e.offsetX : 0, y: e.offsetY !== undefined ? e.offsetY : 4 };
    const out: any = {
      type,
      color: rgba,
      offset: { x: num(`effects[${i}].offsetX`, offset.x), y: num(`effects[${i}].offsetY`, offset.y) },
      radius,
      spread: e.spread !== undefined ? num(`effects[${i}].spread`, e.spread) : 0,
      visible,
      blendMode: "NORMAL",
    };
    if (type === "DROP_SHADOW") out.showShadowBehindNode = false;
    return out;
  });
};

const fontOf = (family: any, style: any, current: FontRef | null | undefined): FontRef => {
  const f = family !== undefined ? family : current ? current.family : "Inter";
  const s = style !== undefined ? style : family === undefined && current ? current.style : "Regular";
  if (typeof f !== "string" || !f) fail(`fontFamily must be a font family name like "Inter", got: ${JSON.stringify(family)}`);
  if (typeof s !== "string" || !s) fail(`fontStyle must be a style name like "Bold", got: ${JSON.stringify(style)}`);
  return { family: f, style: s };
};

// ranges: [{start, end} | {text, occurrence?}, fillColor?, fontStyle?, …] → set-props ranges.
const rangesOf = (value: any, characters: string | undefined, base: FontRef | null, env: NormalizeEnv, fonts: FontRef[]) => {
  if (!Array.isArray(value)) return fail("ranges must be an array of {start, end, …} or {text, …}");
  return value.map((r: any, i: number) => {
    if (!r || typeof r !== "object") return fail(`ranges[${i}] must be an object`);
    let { start, end } = r;
    if (typeof r.text === "string") {
      if (characters === undefined) fail(`ranges[${i}].text needs the node's text; give start/end instead`);
      let at = -1;
      const nth = r.occurrence !== undefined ? num(`ranges[${i}].occurrence`, r.occurrence, 1) : 1;
      for (let k = 0; k < nth; k++) {
        at = characters!.indexOf(r.text, at + 1);
        if (at < 0) break;
      }
      if (at < 0) fail(`ranges[${i}].text "${r.text}" does not occur ${nth > 1 ? nth + " times " : ""}in the text`);
      start = at;
      end = at + r.text.length;
    }
    const out: any = { start, end };
    for (const key of Object.keys(r)) {
      const v = r[key];
      if (v === undefined || ["start", "end", "text", "occurrence"].indexOf(key) >= 0) continue;
      switch (key) {
        case "fontFamily":
        case "fontStyle":
          break;
        case "fillColor":
        case "color":
          out.fills = paintsOf(`ranges[${i}].${key}`, v, env);
          break;
        case "fills":
          out.fills = paintsOf(`ranges[${i}].fills`, v, env);
          break;
        case "fontSize":
          out.fontSize = num(`ranges[${i}].fontSize`, v, 1);
          break;
        case "textCase":
          out.textCase = oneOf(`ranges[${i}].textCase`, v, TEXT_CASE);
          break;
        case "textDecoration":
          out.textDecoration = oneOf(`ranges[${i}].textDecoration`, v, TEXT_DECORATION);
          break;
        case "letterSpacing":
          out.letterSpacing = letterSpacingOf(v);
          break;
        case "lineHeight":
          out.lineHeight = lineHeightOf(v);
          break;
        default:
          fail(
            `ranges[${i}].${key} is not supported${didYouMean(key, ["fillColor", "fontFamily", "fontStyle", "fontSize", "textCase", "textDecoration", "letterSpacing", "lineHeight"])} ` +
              "Range keys: start/end or text, fillColor, fontFamily, fontStyle, fontSize, textCase, textDecoration, letterSpacing, lineHeight.",
          );
      }
    }
    if (r.fontFamily !== undefined || r.fontStyle !== undefined) {
      const f = fontOf(r.fontFamily !== undefined ? r.fontFamily : base ? base.family : undefined, r.fontStyle, null);
      out.fontName = f;
      fonts.push(f);
    }
    return out;
  });
};

// ── Normalization ───────────────────────────────────────────────────────────

const AUTO = "AUTO";

export const normalizeTyped = (input: Record<string, any>, ctx: NormalizeCtx, env: NormalizeEnv): Normalized => {
  const p = input || {};
  const type = ctx.nodeType;
  const allowed = allowedKeys(type);
  for (const key of Object.keys(p)) {
    if (p[key] === undefined) continue;
    if (allowed.indexOf(key) < 0) {
      const hint = didYouMean(key, allowed);
      fail(`"${key}" is not a property of ${type} nodes here${hint || "."} Allowed: ${allowed.join(", ")}.`);
    }
  }
  const has = (k: string) => p[k] !== undefined;
  const props: Record<string, any> = {};
  const fonts: FontRef[] = [];
  const cur = ctx.current || {};
  const isText = type === "TEXT";
  const isFrameLike = type === "FRAME" || type === "COMPONENT" || type === "INSTANCE";

  if (has("name")) {
    if (typeof p.name !== "string") fail("name must be a string");
    props.name = p.name;
  }

  // Size: explicit sizes, with defaults for new shapes and plain frames.
  const layoutMode = has("layoutMode") ? oneOf("layoutMode", p.layoutMode, LAYOUT_MODES) : cur.layoutMode || "NONE";
  const auto = isFrameLike && layoutMode !== "NONE";
  if (has("layoutMode")) {
    if (!isFrameLike || type === "INSTANCE") fail(`layoutMode applies to frames and components, not ${type}`);
    props.layoutMode = layoutMode;
  }
  let width = has("width") ? num("width", p.width, 0) : undefined;
  let height = has("height") ? num("height", p.height, 0) : undefined;
  if (ctx.creating && !isText && type !== "INSTANCE" && !auto) {
    if (width === undefined) width = 100;
    if (height === undefined) height = 100;
  }
  if (width !== undefined) props.width = width;
  if (height !== undefined) props.height = height;

  // Sizing per axis.
  const sizing = (axis: "Horizontal" | "Vertical") => {
    const key = `layoutSizing${axis}`;
    return has(key) ? oneOf(key, p[key], SIZING) : undefined;
  };
  const sh = sizing("Horizontal");
  const sv = sizing("Vertical");
  const later: Record<string, any> = {};
  if (auto) {
    const spec = (explicit: string | undefined, given: boolean, currentMode: string | undefined) =>
      explicit !== undefined ? explicit : given ? "FIXED" : ctx.creating ? "HUG" : currentMode === AUTO ? "HUG" : currentMode ? "FIXED" : undefined;
    // The new direction picks where modes are written; the current modes belong to the old one.
    const horizontal = layoutMode === "HORIZONTAL";
    const wasHorizontal = cur.layoutMode === "HORIZONTAL";
    const curH = wasHorizontal ? cur.primaryAxisSizingMode : cur.counterAxisSizingMode;
    const curV = wasHorizontal ? cur.counterAxisSizingMode : cur.primaryAxisSizingMode;
    const h = spec(sh, width !== undefined, curH);
    const v = spec(sv, height !== undefined, curV);
    // Updates leave sizing alone unless a size, a sizing or the layout mode changes (resize resets both axes).
    const touch = ctx.creating || has("layoutMode") || width !== undefined || height !== undefined || sh || sv;
    if (touch) {
      const mode = (s: string | undefined) => (s === "HUG" ? AUTO : "FIXED");
      if (h !== undefined && h !== "FILL") props[horizontal ? "primaryAxisSizingMode" : "counterAxisSizingMode"] = mode(h);
      if (v !== undefined && v !== "FILL") props[horizontal ? "counterAxisSizingMode" : "primaryAxisSizingMode"] = mode(v);
      if (h === "FILL") later.layoutSizingHorizontal = "FILL";
      if (v === "FILL") later.layoutSizingVertical = "FILL";
      if (!ctx.creating && sh === "FIXED") later.layoutSizingHorizontal = "FIXED";
      if (!ctx.creating && sv === "FIXED") later.layoutSizingVertical = "FIXED";
    }
  } else if (isText) {
    // Text: HUG is auto-resize, FILL/FIXED widths wrap.
    if (sh === "FILL") later.layoutSizingHorizontal = "FILL";
    if (sv === "FILL") later.layoutSizingVertical = "FILL";
    if (sh === "FIXED") later.layoutSizingHorizontal = "FIXED";
    if (sv === "FIXED") later.layoutSizingVertical = "FIXED";
  } else {
    for (const [axis, s] of [["Horizontal", sh], ["Vertical", sv]] as [string, string | undefined][]) {
      if (s === undefined) continue;
      if (s === "HUG" && type !== "INSTANCE")
        fail(
          `layoutSizing${axis} HUG needs an auto-layout frame (give it layoutMode HORIZONTAL or VERTICAL) or a text; ` +
            `use FIXED with ${axis === "Horizontal" ? "width" : "height"} or FILL instead`,
        );
      later[`layoutSizing${axis}`] = s;
    }
  }

  // Text font and auto-resize come before the text itself.
  let characters: string | undefined = cur.characters;
  if (isText) {
    if (has("text") && has("characters")) fail('give the text as "text" only (not both "text" and "characters")');
    const txt = has("text") ? p.text : p.characters;
    if (txt !== undefined) {
      if (typeof txt !== "string") fail("text must be a string");
      characters = txt;
    }
    let font: FontRef | null = cur.fontName || null;
    if (ctx.creating || has("fontFamily") || has("fontStyle")) {
      font = fontOf(p.fontFamily, p.fontStyle, ctx.creating ? null : cur.fontName);
      props.fontName = font;
      fonts.push(font);
    }
    let autoResize = has("textAutoResize") ? oneOf("textAutoResize", p.textAutoResize, TEXT_AUTO_RESIZE) : undefined;
    if (autoResize === undefined) {
      if (sh === "HUG") autoResize = "WIDTH_AND_HEIGHT";
      else if (width !== undefined || sh === "FILL" || sh === "FIXED")
        autoResize = height !== undefined || sv === "FIXED" ? "NONE" : "HEIGHT";
      else if (sv === "HUG") autoResize = "HEIGHT";
    }
    if (autoResize === "HEIGHT" && sh === "HUG")
      fail("textAutoResize HEIGHT wraps at a fixed width — it cannot go with layoutSizingHorizontal HUG");
    if (autoResize !== undefined) props.textAutoResize = autoResize;
    // FILL grows a text from its own width, and a new empty text is 0 wide — FILL would keep it
    // at 0 and wrap every character. A starting width (resized before anything else) avoids it.
    if (sh === "FILL" && width === undefined && (ctx.creating || (cur.width !== undefined && cur.width < 1))) props.width = 100;
    if (has("textStyle")) {
      if (!env.resolveStyle) fail("textStyle is not available here");
      props.textStyleId = env.resolveStyle!("TEXT", String(p.textStyle));
    }
    if (has("fontSize")) props.fontSize = num("fontSize", p.fontSize, 1);
    if (has("lineHeight")) props.lineHeight = lineHeightOf(p.lineHeight);
    if (has("letterSpacing")) props.letterSpacing = letterSpacingOf(p.letterSpacing);
    if (has("paragraphSpacing")) props.paragraphSpacing = num("paragraphSpacing", p.paragraphSpacing, 0);
    if (has("textAlignHorizontal")) props.textAlignHorizontal = oneOf("textAlignHorizontal", p.textAlignHorizontal, TEXT_ALIGN_H);
    if (has("textAlignVertical")) props.textAlignVertical = oneOf("textAlignVertical", p.textAlignVertical, TEXT_ALIGN_V);
    if (has("textCase")) props.textCase = oneOf("textCase", p.textCase, TEXT_CASE);
    if (has("textDecoration")) props.textDecoration = oneOf("textDecoration", p.textDecoration, TEXT_DECORATION);
    if (ctx.creating && characters === undefined) fail('text is required: the characters to show, e.g. "text": "Hello"');
    (props as any).__font = font;
  }

  // Auto-layout container.
  if (isFrameLike) {
    if (has("layoutWrap")) props.layoutWrap = oneOf("layoutWrap", p.layoutWrap, ["NO_WRAP", "WRAP"]);
    if (props.layoutWrap === "WRAP" && layoutMode !== "HORIZONTAL") fail("layoutWrap WRAP needs layoutMode HORIZONTAL");
    if (has("primaryAxisAlignItems"))
      props.primaryAxisAlignItems = oneOf("primaryAxisAlignItems", p.primaryAxisAlignItems, PRIMARY_ALIGN);
    if (has("counterAxisAlignItems")) {
      if (String(p.counterAxisAlignItems).toUpperCase() === "STRETCH")
        fail('counterAxisAlignItems has no STRETCH: give the children layoutSizingHorizontal/Vertical "FILL" instead');
      props.counterAxisAlignItems = oneOf("counterAxisAlignItems", p.counterAxisAlignItems, COUNTER_ALIGN);
    }
    if (has("itemSpacing")) props.itemSpacing = num("itemSpacing", p.itemSpacing);
    if (has("counterAxisSpacing")) props.counterAxisSpacing = num("counterAxisSpacing", p.counterAxisSpacing, 0);
    if (has("padding")) Object.assign(props, paddingOf(p.padding));
    for (const k of ["paddingTop", "paddingRight", "paddingBottom", "paddingLeft"]) if (has(k)) props[k] = num(k, p[k], 0);
    const layoutOnly = ["layoutWrap", "primaryAxisAlignItems", "counterAxisAlignItems", "itemSpacing", "counterAxisSpacing"];
    if (!auto && type !== "INSTANCE") {
      const stray = layoutOnly.filter(has);
      if (stray.length) fail(`${stray.join(", ")} need an auto-layout frame — add layoutMode "HORIZONTAL" or "VERTICAL"`);
    }
    if (has("clipsContent")) props.clipsContent = !!p.clipsContent;
  }

  // Paints.
  const fillConflictCount = [has("fillColor"), has("fills"), has("fillStyle"), has("fillVariable")].filter(Boolean).length;
  if (fillConflictCount > 1) fail('give only one of "fillColor", "fills", "fillStyle", or "fillVariable"');
  if (has("fillColor")) props.fills = paintsOf("fillColor", p.fillColor, env);
  else if (has("fills")) props.fills = paintsOf("fills", p.fills, env);
  else if (has("fillVariable")) {
    if (typeof p.fillVariable !== "string" || !p.fillVariable) fail("fillVariable must be a variable name or id");
    if (!env.resolveVariable) fail("fillVariable is not available here");
    const varId = env.resolveVariable("COLOR", p.fillVariable);
    props.fills = [{ type: "SOLID", color: { _type: "variable", id: varId } }];
  } else if (ctx.creating && (type === "FRAME" || type === "COMPONENT") && ctx.nested) props.fills = [];
  if (has("fillStyle")) {
    if (!env.resolveStyle) fail("fillStyle is not available here");
    props.fillStyleId = env.resolveStyle!("PAINT", String(p.fillStyle));
  }
  const strokeConflictCount = [has("strokeColor"), has("strokes"), has("strokeStyle"), has("strokeVariable")].filter(Boolean).length;
  if (strokeConflictCount > 1) fail('give only one of "strokeColor", "strokes", "strokeStyle", or "strokeVariable"');
  if (has("strokeColor")) props.strokes = paintsOf("strokeColor", p.strokeColor, env);
  else if (has("strokes")) props.strokes = paintsOf("strokes", p.strokes, env);
  else if (has("strokeVariable")) {
    if (typeof p.strokeVariable !== "string" || !p.strokeVariable) fail("strokeVariable must be a variable name or id");
    if (!env.resolveVariable) fail("strokeVariable is not available here");
    const varId = env.resolveVariable("COLOR", p.strokeVariable);
    props.strokes = [{ type: "SOLID", color: { _type: "variable", id: varId } }];
  }
  if (has("strokeStyle")) {
    if (!env.resolveStyle) fail("strokeStyle is not available here");
    props.strokeStyleId = env.resolveStyle!("PAINT", String(p.strokeStyle));
  }
  if (has("strokeWeight")) props.strokeWeight = num("strokeWeight", p.strokeWeight, 0);
  if (has("strokeAlign")) props.strokeAlign = oneOf("strokeAlign", p.strokeAlign, STROKE_ALIGN);
  const sides = ["strokeTopWeight", "strokeRightWeight", "strokeBottomWeight", "strokeLeftWeight"];
  if (sides.some(has)) {
    if (!isFrameLike && type !== "RECTANGLE") fail(`stroke sides apply to frames and rectangles, not ${type}`);
    if (ctx.creating && !has("strokeColor") && !has("strokes") && !has("strokeStyle") && !has("strokeVariable"))
      fail("stroke sides need a strokeColor, e.g. \"strokeColor\": \"#E5E5E5\", \"strokeBottomWeight\": 1");
    // A side that is not given gets 0 on new nodes: "bottom only" means only the bottom.
    for (const k of sides) {
      if (has(k)) props[k] = num(k, p[k], 0);
      else if (ctx.creating) props[k] = 0;
    }
  }
  if (has("dashPattern")) props.dashPattern = p.dashPattern;

  if (has("cornerRadius")) {
    if (type === "TEXT" || type === "ELLIPSE") fail(`cornerRadius does not apply to ${type}`);
    if (Array.isArray(p.cornerRadius)) {
      if (p.cornerRadius.length !== 4) fail("cornerRadius as a list needs 4 values: [topLeft, topRight, bottomRight, bottomLeft]");
      const [tl, tr, br, bl] = p.cornerRadius.map((v: any) => num("cornerRadius", v, 0));
      Object.assign(props, { topLeftRadius: tl, topRightRadius: tr, bottomRightRadius: br, bottomLeftRadius: bl });
    } else props.cornerRadius = num("cornerRadius", p.cornerRadius, 0);
  }
  if (has("effects")) props.effects = effectsOf(p.effects, env);
  if (has("effectStyle")) {
    if (!env.resolveStyle) fail("effectStyle is not available here");
    props.effectStyleId = env.resolveStyle!("EFFECT", String(p.effectStyle));
  }

  for (const k of ["opacity", "rotation"]) if (has(k)) props[k] = num(k, p[k]);
  if (has("opacity") && (p.opacity < 0 || p.opacity > 1)) fail(`opacity must be between 0 and 1, got: ${p.opacity}`);
  for (const k of ["visible", "locked"]) if (has(k)) props[k] = !!p[k];
  if (has("blendMode")) props.blendMode = oneOf("blendMode", p.blendMode, BLEND_MODES);
  if (has("isMask")) props.isMask = !!p.isMask;
  if (has("maskType")) {
    if (ctx.creating && !p.isMask) fail('maskType requires "isMask": true');
    props.maskType = oneOf("maskType", p.maskType, MASK_TYPES);
  }
  for (const k of ["minWidth", "maxWidth", "minHeight", "maxHeight"]) if (has(k)) props[k] = p[k] === null ? null : num(k, p[k], 0);
  if (has("x")) props.x = num("x", p.x);
  if (has("y")) props.y = num("y", p.y);

  // Parent-dependent: applied after insertion (set-props.splitParentDependent).
  if (has("layoutPositioning")) {
    const pos = oneOf("layoutPositioning", p.layoutPositioning, ["AUTO", "ABSOLUTE"]);
    if (pos === "ABSOLUTE" && (later.layoutSizingHorizontal === "FILL" || later.layoutSizingVertical === "FILL"))
      fail("an ABSOLUTE child cannot use FILL — give it width/height instead");
    later.layoutPositioning = pos;
  }
  if (has("layoutGrow")) later.layoutGrow = num("layoutGrow", p.layoutGrow, 0);
  Object.assign(props, later);

  // Text and its ranges go last.
  if (isText) {
    const font = (props as any).__font as FontRef | null;
    delete (props as any).__font;
    if (characters !== undefined && (has("text") || has("characters"))) props.characters = characters;
    if (has("ranges")) props.ranges = rangesOf(p.ranges, characters, font, env, fonts);
  }
  if (has("texts")) {
    if (!p.texts || typeof p.texts !== "object" || Array.isArray(p.texts))
      fail('texts must be an object {"Layer name": "new text"}');
    props.texts = p.texts;
  }
  if (has("props")) {
    if (!p.props || typeof p.props !== "object" || Array.isArray(p.props))
      fail('props must be an object {"Property name": value}');
    props.props = p.props;
  }
  if (has("nestedProps")) {
    if (!p.nestedProps || typeof p.nestedProps !== "object" || Array.isArray(p.nestedProps))
      fail('nestedProps must be an object {"Nested instance name": {props?, texts?}}');
    for (const k of Object.keys(p.nestedProps)) {
      const spec = p.nestedProps[k];
      if (!spec || typeof spec !== "object" || Array.isArray(spec))
        fail(`nestedProps["${k}"] must be an object {props?, texts?}`);
      if (spec.props !== undefined && (!spec.props || typeof spec.props !== "object" || Array.isArray(spec.props)))
        fail(`nestedProps["${k}"].props must be an object`);
      if (spec.texts !== undefined && (!spec.texts || typeof spec.texts !== "object" || Array.isArray(spec.texts)))
        fail(`nestedProps["${k}"].texts must be an object`);
    }
    props.nestedProps = p.nestedProps;
  }
  if (has("variableModes")) {
    if (!p.variableModes || typeof p.variableModes !== "object" || Array.isArray(p.variableModes))
      fail('variableModes must be an object {"Collection": "Mode"}');
    if (!env.resolveVariableMode) fail("variableModes is not available here");
    const resolvedModes: Record<string, string> = {};
    for (const colRef of Object.keys(p.variableModes)) {
      const modeRef = p.variableModes[colRef];
      if (typeof modeRef !== "string" || !modeRef)
        fail(`variableModes["${colRef}"] must be a mode name or id`);
      const { collectionId, modeId } = env.resolveVariableMode(colRef, modeRef);
      resolvedModes[collectionId] = modeId;
    }
    props.variableModes = resolvedModes;
  }
  return { props, fonts };
};

// ── SVG sizing ──────────────────────────────────────────────────────────────

// Sets width/height on the root <svg> so the import is drawn at that size (keeping the aspect
// ratio when only one is given). Needs a viewBox, or width/height attributes to derive one.
export const sizeSvg = (svg: string, width?: number, height?: number) => {
  if (width === undefined && height === undefined) return svg;
  const m = /<svg\b[^>]*>/i.exec(svg);
  if (!m) return fail("svg must contain an <svg> element");
  let tag = m[0];
  const attr = (name: string) => {
    const a = new RegExp(`\\s${name}\\s*=\\s*["']([^"']*)["']`, "i").exec(tag);
    return a ? a[1] : null;
  };
  let viewBox = attr("viewBox");
  const w0 = parseFloat(attr("width") || "");
  const h0 = parseFloat(attr("height") || "");
  if (!viewBox) {
    if (!isFinite(w0) || !isFinite(h0)) return fail("svg needs a viewBox (or width and height) to be resized");
    viewBox = `0 0 ${w0} ${h0}`;
    tag = tag.replace(/<svg\b/i, `<svg viewBox="${viewBox}"`);
  }
  const vb = viewBox.split(/[\s,]+/).map(parseFloat);
  const ratio = vb[2] > 0 && vb[3] > 0 ? vb[3] / vb[2] : 1;
  const w = width !== undefined ? width : (height as number) / ratio;
  const h = height !== undefined ? height : (width as number) * ratio;
  tag = tag.replace(/\s(width|height)\s*=\s*["'][^"']*["']/gi, "");
  tag = tag.replace(/<svg\b/i, `<svg width="${w}" height="${h}"`);
  return svg.slice(0, m.index) + tag + svg.slice(m.index + m[0].length);
};
