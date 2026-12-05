import { test } from "node:test";
import assert from "node:assert/strict";
import { normalizeTyped, fontProblem, closest, sizeSvg, paddingOf, effectsOf } from "../src/typed-props.ts";
import { hexToRgba } from "../src/color.ts";

const env = { hexToRgba };
const create = (nodeType: string, input: any, extra: any = {}) =>
  normalizeTyped(input, Object.assign({ nodeType, creating: true }, extra), env).props;

test("auto-layout frame: given sizes are FIXED, missing ones HUG — no silent HUG over a width (Б2)", () => {
  const p = create("FRAME", { layoutMode: "HORIZONTAL", width: 1280 });
  assert.equal(p.width, 1280);
  assert.equal(p.height, undefined);
  assert.equal(p.primaryAxisSizingMode, "FIXED");
  assert.equal(p.counterAxisSizingMode, "AUTO");
  const v = create("FRAME", { layoutMode: "VERTICAL", width: 400, height: 300 });
  assert.equal(v.primaryAxisSizingMode, "FIXED");
  assert.equal(v.counterAxisSizingMode, "FIXED");
  const hug = create("FRAME", { layoutMode: "VERTICAL", width: 400, layoutSizingHorizontal: "HUG" });
  assert.equal(hug.counterAxisSizingMode, "AUTO", "explicit HUG wins over a given width");
});

test("sizing modes come after resize in key order; FILL waits for the parent", () => {
  const p = create("FRAME", { layoutSizingHorizontal: "FILL", layoutMode: "VERTICAL", itemSpacing: 8, height: 50 });
  const keys = Object.keys(p);
  assert.ok(keys.indexOf("height") < keys.indexOf("primaryAxisSizingMode"));
  assert.equal(p.layoutSizingHorizontal, "FILL");
  assert.equal(p.counterAxisSizingMode, undefined);
  assert.equal(keys[keys.length - 1], "layoutSizingHorizontal");
});

test("plain frames and shapes default to 100×100; nested new frames get no fill (Б5)", () => {
  const root = create("FRAME", { name: "Page" });
  assert.equal(root.width, 100);
  assert.equal(root.fills, undefined, "root frame keeps Figma's white");
  assert.deepEqual(create("FRAME", { name: "Box" }, { nested: true }).fills, []);
  assert.deepEqual(create("FRAME", { fillColor: "none" }).fills, []);
  assert.equal(create("FRAME", { fillColor: "#ff000080" }).fills[0].opacity, 128 / 255);
});

test("padding, corner radius, stroke sides", () => {
  assert.deepEqual(paddingOf([8, 16]), { paddingTop: 8, paddingRight: 16, paddingBottom: 8, paddingLeft: 16 });
  const p = create("FRAME", {
    layoutMode: "VERTICAL",
    padding: 24,
    paddingTop: 0,
    cornerRadius: [8, 8, 0, 0],
    strokeColor: "#E5E5E5",
    strokeBottomWeight: 1,
  });
  assert.equal(p.paddingTop, 0);
  assert.equal(p.paddingLeft, 24);
  assert.equal(p.topLeftRadius, 8);
  assert.equal(p.bottomRightRadius, 0);
  assert.equal(p.strokeBottomWeight, 1);
  assert.equal(p.strokeTopWeight, 0, "bottom only means only the bottom");
  assert.throws(() => create("FRAME", { strokeBottomWeight: 1 }), /need a strokeColor/);
});

test("clear errors for wrong values and unknown keys", () => {
  assert.throws(() => create("FRAME", { layoutMode: "ROW" }), /layoutMode must be one of NONE, HORIZONTAL, VERTICAL/);
  assert.throws(() => create("FRAME", { counterAxisAlignItems: "STRETCH" }), /no STRETCH.*FILL/);
  assert.throws(() => create("FRAME", { itemSpacing: 8 }), /need an auto-layout frame/);
  assert.throws(() => create("FRAME", { paddingx: 8 }), /did you mean "padding"/);
  assert.throws(() => create("RECTANGLE", { layoutSizingHorizontal: "HUG" }), /HUG needs an auto-layout frame/);
  assert.throws(() => create("FRAME", { fillColor: "red" }), /hex color/);
  assert.throws(() => create("TEXT", { fontSize: 12 }), /text is required/);
  assert.throws(() => create("FRAME", { layoutMode: "VERTICAL", layoutSizingHorizontal: "FILL", layoutPositioning: "ABSOLUTE" }), /ABSOLUTE child cannot use FILL/);
});

test("text: width wraps (HEIGHT), FILL wraps, HUG auto-sizes; characters and ranges come last", () => {
  const p = create("TEXT", { text: "Hello world", width: 300, fontFamily: "Inter", fontStyle: "Bold", lineHeight: "150%", letterSpacing: -0.5 });
  const keys = Object.keys(p);
  assert.equal(p.textAutoResize, "HEIGHT");
  assert.deepEqual(p.fontName, { family: "Inter", style: "Bold" });
  assert.deepEqual(p.lineHeight, { value: 150, unit: "PERCENT" });
  assert.deepEqual(p.letterSpacing, { value: -0.5, unit: "PIXELS" });
  assert.ok(keys.indexOf("textAutoResize") < keys.indexOf("characters"));
  assert.equal(keys[keys.length - 1], "characters");
  assert.equal(create("TEXT", { text: "a", layoutSizingHorizontal: "FILL" }).textAutoResize, "HEIGHT");
  assert.equal(create("TEXT", { text: "a", layoutSizingHorizontal: "HUG" }).textAutoResize, "WIDTH_AND_HEIGHT");
  assert.equal(create("TEXT", { text: "a", width: 100, height: 40 }).textAutoResize, "NONE");
  assert.equal(create("TEXT", { text: "a" }).textAutoResize, undefined);
});

test("text ranges: by offsets or by substring, with fonts collected", () => {
  const n = normalizeTyped(
    {
      text: "запятая, банк",
      fontFamily: "Inter",
      fontStyle: "Bold",
      ranges: [{ text: ",", fillColor: "#00B3A4" }, { start: 9, end: 13, fontStyle: "Regular" }],
    },
    { nodeType: "TEXT", creating: true },
    env,
  );
  const r = n.props.ranges;
  assert.equal(Object.keys(n.props).pop(), "ranges");
  assert.deepEqual([r[0].start, r[0].end], [7, 8]);
  assert.equal(r[0].fills[0].type, "SOLID");
  assert.deepEqual(r[1].fontName, { family: "Inter", style: "Regular" });
  assert.deepEqual(n.fonts, [{ family: "Inter", style: "Bold" }, { family: "Inter", style: "Regular" }]);
  assert.throws(
    () => normalizeTyped({ text: "abc", ranges: [{ text: "x", fillColor: "#000" }] }, { nodeType: "TEXT", creating: true }, env),
    /does not occur/,
  );
  assert.throws(
    () => normalizeTyped({ text: "abc", ranges: [{ start: 0, end: 1, colour: "#000" }] }, { nodeType: "TEXT", creating: true }, env),
    /not supported/,
  );
});

test("updates keep the other axis' sizing when one size changes (resize resets both)", () => {
  const p = normalizeTyped(
    { width: 500 },
    { nodeType: "FRAME", creating: false, current: { layoutMode: "VERTICAL", primaryAxisSizingMode: "AUTO", counterAxisSizingMode: "FIXED" } },
    env,
  ).props;
  assert.equal(p.counterAxisSizingMode, "FIXED");
  assert.equal(p.primaryAxisSizingMode, "AUTO", "height keeps hugging");
  const untouched = normalizeTyped(
    { itemSpacing: 4 },
    { nodeType: "FRAME", creating: false, current: { layoutMode: "VERTICAL", primaryAxisSizingMode: "AUTO" } },
    env,
  ).props;
  assert.deepEqual(untouched, { itemSpacing: 4 });
  const font = normalizeTyped(
    { fontStyle: "Bold" },
    { nodeType: "TEXT", creating: false, current: { fontName: { family: "Roboto", style: "Regular" }, characters: "x" } },
    env,
  );
  assert.deepEqual(font.props.fontName, { family: "Roboto", style: "Bold" });
});

test("font problems name the nearest real style or family", () => {
  const available = [
    { family: "Inter", style: "Regular" },
    { family: "Inter", style: "Semi Bold" },
    { family: "Inter", style: "Bold" },
    { family: "Roboto", style: "Regular" },
  ];
  assert.match(fontProblem({ family: "Inter", style: "SemiBold" }, available)!, /did you mean "Semi Bold"/);
  assert.match(fontProblem({ family: "Robotto", style: "Regular" }, available)!, /did you mean "Roboto"/);
  assert.equal(fontProblem({ family: "Inter", style: "Bold" }, available), null);
  assert.deepEqual(closest("semibold", ["Semi Bold", "Bold"]), ["Semi Bold"]);
});

test("effects shorthand and SVG sizing", () => {
  const [shadow, blur] = effectsOf([{ type: "DROP_SHADOW", color: "#00000033", offsetY: 2, radius: 6 }, { type: "LAYER_BLUR", radius: 10 }], env);
  assert.equal(shadow.offset.y, 2);
  assert.equal(shadow.color.a, 0.2);
  assert.deepEqual(blur, { type: "LAYER_BLUR", blurType: "NORMAL", radius: 10, visible: true });
  const svg = sizeSvg('<svg viewBox="0 0 24 12" width="24"><path/></svg>', 48);
  assert.match(svg, /^<svg width="48" height="24" viewBox="0 0 24 12">/);
  assert.match(sizeSvg('<svg width="10" height="20"></svg>', undefined, 40), /width="20" height="40"/);
});

test("a FILL text gets a starting width — FILL keeps a 0-wide text at 0", () => {
  const p = create("TEXT", { text: "Круглосуточная поддержка", layoutSizingHorizontal: "FILL" });
  assert.equal(p.width, 100);
  assert.equal(p.textAutoResize, "HEIGHT");
  assert.equal(p.layoutSizingHorizontal, "FILL");
  assert.equal(create("TEXT", { text: "a", width: 300, layoutSizingHorizontal: "FILL" }).width, 300);
  const upd = (width: number) =>
    normalizeTyped({ layoutSizingHorizontal: "FILL" }, { nodeType: "TEXT", creating: false, current: { width, characters: "x" } }, env).props;
  assert.equal(upd(0).width, 100);
  assert.equal(upd(240).width, undefined);
});

test("switching direction keeps each axis' sizing (width stays fixed, height keeps hugging)", () => {
  const p = normalizeTyped(
    { layoutMode: "VERTICAL" },
    { nodeType: "FRAME", creating: false, current: { layoutMode: "HORIZONTAL", primaryAxisSizingMode: "FIXED", counterAxisSizingMode: "AUTO" } },
    env,
  ).props;
  assert.equal(p.counterAxisSizingMode, "FIXED", "width (now the counter axis) stays fixed");
  assert.equal(p.primaryAxisSizingMode, "AUTO", "height (now the primary axis) keeps hugging");
});

test("blendMode, isMask and maskType normalize and validate", () => {
  const p = create("RECTANGLE", { blendMode: "multiply", isMask: true, maskType: "luminance" });
  assert.equal(p.blendMode, "MULTIPLY");
  assert.equal(p.isMask, true);
  assert.equal(p.maskType, "LUMINANCE");
  assert.ok(Object.keys(p).indexOf("isMask") < Object.keys(p).indexOf("maskType"));

  assert.throws(() => create("RECTANGLE", { blendMode: "ADD" }), /blendMode must be one of/);
  assert.throws(() => create("RECTANGLE", { maskType: "ALPHA" }), /maskType requires "isMask": true/);
  assert.throws(() => create("RECTANGLE", { isMask: true, maskType: "RGBA" }), /maskType must be one of/);

  const upd = normalizeTyped({ maskType: "VECTOR" }, { nodeType: "RECTANGLE", creating: false }, env).props;
  assert.equal(upd.maskType, "VECTOR");
});

test("nestedProps is allowed on INSTANCE and validated", () => {
  const p = create("INSTANCE", {
    props: { Variant: "filled" },
    nestedProps: { LeadingIcon: { props: { Name: "plus" }, texts: { Label: "Add" } } },
  });
  assert.deepEqual(p.nestedProps, { LeadingIcon: { props: { Name: "plus" }, texts: { Label: "Add" } } });
  assert.throws(() => create("FRAME", { nestedProps: {} }), /not a property of FRAME/);
  assert.throws(() => create("INSTANCE", { nestedProps: [] }), /nestedProps must be an object/);
  assert.throws(() => create("INSTANCE", { nestedProps: { Icon: { props: "bad" } } }), /nestedProps\["Icon"\]\.props must be an object/);
});

test("fillVariable, strokeVariable and variableModes resolve and validate conflicts", () => {
  const varEnv = {
    hexToRgba,
    resolveVariable: (kind: "COLOR", ref: string) => {
      if (ref === "bg/primary") return "V:1";
      if (ref === "border/subtle") return "V:2";
      throw new Error(`No local ${kind} variable "${ref}"`);
    },
    resolveVariableMode: (col: string, mode: string) => {
      if (col === "Theme" && mode === "Dark") return { collectionId: "VC:1", modeId: "M:2" };
      throw new Error(`Unknown mode ${col}:${mode}`);
    },
  };
  const p = normalizeTyped(
    {
      fillVariable: "bg/primary",
      strokeVariable: "border/subtle",
      strokeBottomWeight: 1,
      variableModes: { Theme: "Dark" },
    },
    { nodeType: "FRAME", creating: true },
    varEnv,
  ).props;
  assert.deepEqual(p.fills, [{ type: "SOLID", color: { _type: "variable", id: "V:1" } }]);
  assert.deepEqual(p.strokes, [{ type: "SOLID", color: { _type: "variable", id: "V:2" } }]);
  assert.equal(p.strokeBottomWeight, 1);
  assert.deepEqual(p.variableModes, { "VC:1": "M:2" });

  assert.throws(
    () => normalizeTyped({ fillVariable: "bg/primary", fillColor: "#fff" }, { nodeType: "FRAME", creating: true }, varEnv),
    /give only one of/,
  );
  assert.throws(
    () => normalizeTyped({ strokeVariable: "border/subtle", strokeStyle: "S:1" }, { nodeType: "FRAME", creating: true }, varEnv),
    /give only one of/,
  );
  assert.throws(
    () => normalizeTyped({ variableModes: "Dark" }, { nodeType: "FRAME", creating: true }, varEnv),
    /variableModes must be an object/,
  );
});
