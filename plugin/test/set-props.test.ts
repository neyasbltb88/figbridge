import { test } from "node:test";
import assert from "node:assert/strict";
import { applyProps, splitParentDependent, splitVariantProps, findMatchingVariant, applyNestedProps, type SetEnv } from "../src/set-props.ts";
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

test("variant props apply before width/height and texts; other props apply after", async () => {
  const events: string[] = [];
  const labelLayer: any = node("TEXT", {
    name: "Label",
    characters: "Default",
    fontName: { family: "Inter", style: "Regular" },
    getRangeAllFontNames: () => [{ family: "Inter", style: "Regular" }],
  });
  const inst: any = node("INSTANCE", {
    componentProperties: {
      Size: { type: "VARIANT" },
      "ShowIcon#1:2": { type: "BOOLEAN" },
    },
  }, [labelLayer]);
  inst.setProperties = (p: any) => {
    events.push(`props:${Object.keys(p).join(",")}`);
    if ("Size" in p) {
      // Simulate variant switch resetting text
      labelLayer.characters = "VariantDefault";
    }
  };
  inst.resize = (w: number, h: number) => {
    events.push(`resize:${w}x${h}`);
  };
  const { env, run } = makeEnv();
  applyProps(inst, {
    width: 200,
    height: 40,
    props: { Size: "lg", ShowIcon: true },
    texts: { Label: "Save" },
  }, env);
  await run();
  assert.deepEqual(events, ["props:Size", "resize:200x40", "props:ShowIcon#1:2"]);
  assert.equal(labelLayer.characters, "Save");
});

test("findMatchingVariant picks exact or partial variant from COMPONENT_SET", () => {
  const v1 = { id: "1:1", name: "Size=sm, Variant=filled", variantProperties: { Size: "sm", Variant: "filled" } };
  const v2 = { id: "1:2", name: "Size=lg, Variant=filled", variantProperties: { Size: "lg", Variant: "filled" } };
  const v3 = { id: "1:3", name: "Size=lg, Variant=outline", variantProperties: { Size: "lg", Variant: "outline" } };
  const set = {
    name: "Button",
    defaultVariant: v1,
    componentPropertyDefinitions: {
      Size: { type: "VARIANT" },
      Variant: { type: "VARIANT" },
      "Label#2:1": { type: "TEXT" },
    },
    children: [v1, v2, v3],
  };
  assert.equal(findMatchingVariant(set, { Size: "lg", Label: "Hi" }), v2);
  assert.equal(findMatchingVariant(set, { Size: "lg", Variant: "outline" }), v3);
  assert.equal(findMatchingVariant(set, { Label: "Hi" }), v1);
  assert.throws(() => findMatchingVariant(set, { Size: "xl" }), /No variant in "Button" matching Size=xl/);
});

test("applyNestedProps resolves exposedInstances first, then nested INSTANCE descendants", async () => {
  const iconText = node("TEXT", { name: "Glyph", characters: "x", fontName: { family: "Inter", style: "Regular" } });
  const exposedIcon: any = node("INSTANCE", {
    name: "LeadingIcon",
    componentProperties: { Name: { type: "VARIANT" } },
  }, [iconText]);
  const exposedSet: any[] = [];
  exposedIcon.setProperties = (p: any) => exposedSet.push(p);

  const deepBadgeText = node("TEXT", {
    name: "Count",
    characters: "0",
    fontName: { family: "Inter", style: "Regular" },
    getRangeAllFontNames: () => [{ family: "Inter", style: "Regular" }],
  });
  const deepBadge: any = node("INSTANCE", {
    name: "Badge",
    componentProperties: { Tone: { type: "VARIANT" } },
  }, [deepBadgeText]);
  const badgeSet: any[] = [];
  deepBadge.setProperties = (p: any) => badgeSet.push(p);

  const root: any = node("INSTANCE", {
    name: "Card",
    exposedInstances: [exposedIcon],
  }, [deepBadge]);

  const { env, run } = makeEnv();
  applyNestedProps(root, {
    LeadingIcon: { props: { Name: "check" } },
    Badge: { props: { Tone: "green" }, texts: { Count: "5" } },
  }, env);
  await run();

  assert.deepEqual(exposedSet, [{ Name: "check" }]);
  assert.deepEqual(badgeSet, [{ Tone: "green" }]);
  assert.equal(deepBadgeText.characters, "5");
  assert.throws(() => applyNestedProps(root, { Missing: { props: {} } }, env), /no nested instance named "Missing".*LeadingIcon/);
});

test("variableModes defers setVariableMode calls", async () => {
  const n = sized("FRAME");
  const { env, run } = makeEnv();
  const applied: string[] = [];
  env.setVariableMode = async (node, colId, modeId) => {
    applied.push(`${node.id}:${colId}=${modeId}`);
  };
  applyProps(n, { variableModes: { "VC:1": "M:2" } }, env);
  assert.deepEqual(applied, []);
  await run();
  assert.deepEqual(applied, [`${n.id}:VC:1=M:2`]);
});
