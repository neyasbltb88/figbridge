import { test } from "node:test";
import assert from "node:assert/strict";
import { applyProps, splitParentDependent, type SetEnv } from "../src/set-props.ts";
import { hexToPaint, hexToRgba, gradientPaint } from "../src/color.ts";
import { QueryResult, renderTree } from "../src/query-result.ts";
import { node, sized } from "./helpers.ts";

const makeEnv = () => {
  const deferred: (() => Promise<void>)[] = [];
  const env: SetEnv = {
    defer: (w) => deferred.push(w),
    styleIdOf: (h: any) => h.id,
    variableOf: async (h: any) => ({ id: h.id, real: true }),
    hexToPaint,
    hexToRgba,
    bindPaint: (paint, v) => Object.assign({}, paint, { boundVariables: { color: v.id } }),
    bindEffect: (e, f, v) => Object.assign({}, e, { bound: f + ":" + v.id }),
    bindGrid: (g, f, v) => Object.assign({}, g, { bound: f + ":" + v.id }),
  };
  const run = async () => {
    for (const w of deferred.splice(0)) await w();
  };
  return { env, run };
};

test("layoutMode first, then resize, then fontName, then the rest in key order", () => {
  const n = sized("FRAME");
  const { env } = makeEnv();
  applyProps(n, { itemSpacing: 8, width: 320, name: "Card", fontName: { family: "Inter", style: "Bold" }, layoutMode: "VERTICAL" }, env);
  assert.deepEqual(n.calls, ["layoutMode", "resize(320,100)", "fontName", "itemSpacing", "name"]);
});

test("a missing dimension keeps the current size; zero is clamped", () => {
  const n = sized("RECTANGLE", { width: 40, height: 30 });
  const { env } = makeEnv();
  applyProps(n, { height: 0 }, env);
  assert.deepEqual(n.calls, ["resize(40,0.01)"]);
});

test("hex shorthands and {r,g,b,a} colors become valid SOLID paints", () => {
  const n = sized("RECTANGLE");
  const { env } = makeEnv();
  applyProps(n, { fills: "#ff000080" }, env);
  assert.deepEqual(n.fills, [{ type: "SOLID", color: { r: 1, g: 0, b: 0 }, opacity: 128 / 255 }]);
  applyProps(n, { fills: [{ type: "SOLID", color: { r: 0, g: 1, b: 0, a: 0.5 } }] }, env);
  assert.deepEqual(n.fills, [{ type: "SOLID", color: { r: 0, g: 1, b: 0 }, opacity: 0.5 }]);
});

test("style handles route to async *StyleId setters", async () => {
  const n: any = node("RECTANGLE");
  const seen: string[] = [];
  n.setFillStyleIdAsync = async (id: string) => seen.push("fill:" + id);
  n.setTextStyleIdAsync = async (id: string) => seen.push("text:" + id);
  const { env, run } = makeEnv();
  applyProps(n, { fills: { _type: "style", id: "S:1" }, textStyle: { _type: "style", id: "S:2" }, fillStyleId: "S:3" }, env);
  assert.equal(n.fills, undefined);
  await run();
  assert.deepEqual(seen, ["fill:S:1", "text:S:2", "fill:S:3"]);
});

test("variable handles bind fields, all four corners, and paint colors", async () => {
  const n: any = node("FRAME");
  const bound: string[] = [];
  n.setBoundVariable = (field: string, v: any) => bound.push(`${field}=${v.id}`);
  const { env, run } = makeEnv();
  const radius = { _type: "variable", id: "V:r" };
  const color = { _type: "variable", id: "V:c" };
  applyProps(n, { cornerRadius: radius, itemSpacing: { _type: "variable", id: "V:g" }, fills: [{ type: "SOLID", color }] }, env);
  assert.deepEqual(n.fills, [{ type: "SOLID", color: { r: 0, g: 0, b: 0 } }]);
  await run();
  assert.deepEqual(bound, ["topLeftRadius=V:r", "topRightRadius=V:r", "bottomLeftRadius=V:r", "bottomRightRadius=V:r", "itemSpacing=V:g"]);
  assert.equal(n.fills[0].boundVariables.color, "V:c");
});

test("instance props map declared names to property keys", () => {
  const n: any = node("INSTANCE", {
    componentProperties: { "Label#1:2": { type: "TEXT" }, State: { type: "VARIANT" } },
  });
  let got: any = null;
  n.setProperties = (p: any) => (got = p);
  const { env } = makeEnv();
  applyProps(n, { props: { Label: "Go", State: "On" } }, env);
  assert.deepEqual(got, { "Label#1:2": "Go", State: "On" });
  assert.throws(() => applyProps(n, { props: { Size: "L" } }, env), /has no property "Size" \(known: Label, State\)/);
});

test("errors name the property and the node", () => {
  const n: any = node("TEXT", { name: "T" });
  Object.defineProperty(n, "characters", {
    set() {
      throw new Error("font not loaded");
    },
  });
  const { env } = makeEnv();
  assert.throws(() => applyProps(n, { characters: "x" }, env), /cannot set "characters" on TEXT "T": font not loaded/);
});

test("parent-dependent props are split off; absolute x/y move with them", () => {
  const { own, later } = splitParentDependent({ name: "A", x: 4, layoutSizingHorizontal: "FILL", layoutPositioning: "ABSOLUTE" });
  assert.deepEqual(own, { name: "A" });
  assert.deepEqual(later, { layoutSizingHorizontal: "FILL", layoutPositioning: "ABSOLUTE", x: 4 });
  assert.deepEqual(splitParentDependent({ x: 1, layoutGrow: 1 }), { own: { x: 1 }, later: { layoutGrow: 1 } });
});

test("gradientPaint accepts bare colors and stop objects", () => {
  const g: any = gradientPaint("linear", ["#000", { position: 1, color: "#fff" }]);
  assert.equal(g.type, "GRADIENT_LINEAR");
  assert.deepEqual(g.gradientStops[0], { position: 0, color: { r: 0, g: 0, b: 0, a: 1 } });
  assert.deepEqual(g.gradientStops[1].color, { r: 1, g: 1, b: 1, a: 1 });
  assert.throws(() => gradientPaint("conic", ["#000", "#fff"]), /gradient type must be one of/);
});

test("QueryResult: chaining, values with dot-paths, sub-queries, iteration", () => {
  const a: any = node("TEXT", { name: "A", fills: [{ type: "SOLID" }] });
  const b: any = node("TEXT", { name: "B", fills: [] });
  const frame = node("FRAME", { name: "F" }, [a, b]);
  const setCalls: string[] = [];
  for (const n of [a, b]) n.set = (p: any) => setCalls.push(n.name + ":" + Object.keys(p).join());
  const qr = new QueryResult([a, b]);
  assert.equal(qr.length, 2);
  assert.equal(qr.first(), a);
  assert.equal(qr.last(), b);
  assert.deepEqual(qr.values(["name", "fills.0.type"]), [
    { name: "A", "fills.0.type": "SOLID" },
    { name: "B", "fills.0.type": undefined },
  ]);
  assert.equal(qr.filter((n) => n.name === "B").set({ opacity: 1 }).length, 1);
  assert.deepEqual(setCalls, ["B:opacity"]);
  assert.deepEqual([...new QueryResult([frame]).query("TEXT")].map((n: any) => n.name), ["A", "B"]);
  assert.deepEqual(qr.map((n) => n.name), ["A", "B"]);
});

test("tree() renders an indented outline with fields and limits", () => {
  const kids = [1, 2, 3].map((i) => node("TEXT", { name: "T" + i, id: "9:" + i, width: 10, height: 5, characters: "c" + i }));
  const root = node("FRAME", { name: "Root", id: "9:0", width: 100, height: 50 }, kids);
  assert.equal(
    renderTree(root, { maxChildren: 2, fields: ["characters"] }),
    [
      'FRAME "Root" 9:0 100x50 characters=undefined',
      '  TEXT "T1" 9:1 10x5 characters="c1"',
      '  TEXT "T2" 9:2 10x5 characters="c2"',
      "  … 1 more",
    ].join("\n"),
  );
  assert.equal(renderTree(root, { maxDepth: 0 }), 'FRAME "Root" 9:0 100x50\n  … 3 children (maxDepth 0)');
});

test("ranges style character spans after the text; bad spans and keys fail clearly", () => {
  const calls: string[] = [];
  const t: any = node("TEXT", { characters: "" });
  Object.defineProperty(t, "characters", { get: () => t._c || "", set: (v) => { calls.push("characters"); t._c = v; } });
  t.setRangeFills = (s: number, e: number, v: any) => calls.push(`fills(${s},${e},${v[0].type})`);
  t.setRangeFontName = (s: number, e: number, v: any) => calls.push(`font(${s},${e},${v.style})`);
  const { env } = makeEnv();
  applyProps(t, { ranges: [{ start: 0, end: 3, fills: ["#ff0000"], fontName: { family: "Inter", style: "Bold" } }], characters: "abcdef" }, env);
  assert.deepEqual(calls, ["characters", "fills(0,3,SOLID)", "font(0,3,Bold)"]);
  assert.throws(() => applyProps(t, { ranges: [{ start: 2, end: 99 }] }, env), /start < end ≤ 6/);
  assert.throws(() => applyProps(t, { ranges: [{ start: 0, end: 1, colour: "#000" }] }, env), /not supported/);
  assert.throws(() => applyProps(node("FRAME"), { ranges: [] }, env), /applies to TEXT/);
});

test("texts replace text layers by name, loading their fonts; instance TEXT properties win", async () => {
  const label: any = node("TEXT", { name: "Label", characters: "old", fontName: { family: "Inter", style: "Bold" } });
  label.getRangeAllFontNames = () => [label.fontName];
  const inst: any = node("INSTANCE", { componentProperties: { "Title#1:2": { type: "TEXT", value: "t" } } }, [label]);
  inst.findAll = (f: any) => [label].filter(f);
  const set: any[] = [];
  inst.setProperties = (m: any) => set.push(m);
  const loaded: string[] = [];
  const { env, run } = makeEnv();
  env.loadFont = async (f) => {
    loaded.push(f.style);
  };
  applyProps(inst, { texts: { Title: "New title", Label: "new" } }, env);
  assert.deepEqual(set, [{ "Title#1:2": "New title" }]);
  assert.equal(label.characters, "old", "layer text waits for its font");
  await run();
  assert.deepEqual(loaded, ["Bold"]);
  assert.equal(label.characters, "new");
  assert.throws(() => applyProps(inst, { texts: { Nope: "x" } }, env), /no TEXT layer named "Nope".*Label/);
});

test("padding shorthand: one value, [vertical, horizontal], [top, right, bottom, left]", () => {
  const { env } = makeEnv();
  const a = sized("FRAME");
  applyProps(a, { padding: 16 }, env);
  assert.deepEqual([a.paddingTop, a.paddingRight, a.paddingBottom, a.paddingLeft], [16, 16, 16, 16]);
  const b = sized("FRAME");
  applyProps(b, { padding: [8, 24] }, env);
  assert.deepEqual([b.paddingTop, b.paddingRight, b.paddingBottom, b.paddingLeft], [8, 24, 8, 24]);
  const c = sized("FRAME");
  applyProps(c, { padding: [1, 2, 3, 4] }, env);
  assert.deepEqual([c.paddingTop, c.paddingRight, c.paddingBottom, c.paddingLeft], [1, 2, 3, 4]);
  assert.throws(() => applyProps(sized("FRAME"), { padding: [1, 2, 3] }, env), /padding expects/);
});

test("fillColor / strokeColor from the typed tools work in node.set too", () => {
  const { env } = makeEnv();
  const n = sized("FRAME");
  applyProps(n, { fillColor: "#FF0000", strokeColor: "none" }, env);
  assert.equal(n.fills[0].type, "SOLID");
  assert.deepEqual(n.fills[0].color, { r: 1, g: 0, b: 0 });
  assert.deepEqual(n.strokes, []);
});
