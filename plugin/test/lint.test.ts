import { test } from "node:test";
import assert from "node:assert/strict";
import { lint, arrangement, loosePattern, type LNode } from "../src/lint.ts";

let n = 0;
const L = (type: string, box: [number, number, number, number], props: Partial<LNode> = {}, children?: LNode[]): LNode => {
  n += 1;
  const [x, y, width, height] = box;
  return Object.assign({ id: `9:${n}`, name: `${type.toLowerCase()} ${n}x`, type, x, y, width, height, visible: true }, props, children ? { children } : {});
};
const text = (box: [number, number, number, number], characters: string, props: Partial<LNode> = {}) =>
  L("TEXT", box, Object.assign({ characters, name: characters, fontFamily: "Inter", fontStyle: "Regular", fontSize: 16, lineHeightPx: 20, fill: "#000000", textAutoResize: "WIDTH_AND_HEIGHT" }, props));
const rules = (r: ReturnType<typeof lint>) => r.findings.map((f) => f.rule).sort();

test("arrangement tells columns, rows and loose layouts apart", () => {
  const a = L("FRAME", [0, 0, 100, 20]);
  const b = L("FRAME", [0, 30, 100, 20]);
  const c = L("FRAME", [120, 0, 100, 20]);
  assert.equal(arrangement([b, a]), "column");
  assert.equal(arrangement([a, c]), "row");
  assert.equal(arrangement([a, L("FRAME", [50, 10, 100, 20])]), null);
});

test("the 34:58 problems are found: no auto-layout, split paragraph, split logo, fake button, order, dividers", () => {
  const header = L("FRAME", [0, 0, 1280, 100], { name: "Header", layoutMode: "NONE" }, [
    text([40, 40, 80, 20], "запятая", { fontStyle: "Bold" }),
    text([120, 40, 6, 20], ",", { fontStyle: "Bold", fill: "#00b3a4" }),
    text([128, 40, 40, 20], "банк", { fontStyle: "Bold" }),
  ]);
  const hero = L("FRAME", [0, 100, 1280, 400], { name: "Hero", layoutMode: "NONE" }, [
    text([40, 140, 600, 60], "Карта для молодых", { fontSize: 48, lineHeightPx: 60 }),
    text([40, 200, 600, 60], "и смелых", { fontSize: 48, lineHeightPx: 60 }),
    L("RECTANGLE", [40, 300, 200, 56], { name: "Button bg", hasFill: true, cornerRadius: 28 }),
    text([70, 318, 140, 20], "Оформить карту"),
  ]);
  const list = L("FRAME", [0, 500, 1280, 600], { name: "Features", layoutMode: "NONE" }, [
    text([40, 500, 40, 20], "01"),
    text([100, 500, 400, 20], "Кэшбэк", { fontSize: 20 }),
    L("RECTANGLE", [40, 540, 1200, 1], { name: "Divider 1", hasFill: true }),
    text([40, 560, 40, 20], "02"),
    text([100, 560, 400, 20], "Без комиссии", { fontSize: 20 }),
    L("RECTANGLE", [40, 600, 1200, 1], { name: "Divider 2", hasFill: true }),
    text([40, 620, 40, 20], "03"),
    text([100, 620, 400, 20], "Подписка", { fontSize: 20 }),
    L("RECTANGLE", [40, 660, 1200, 1], { name: "Divider 3", hasFill: true }),
  ]);
  // Hero after Features in the layers: reading order broken.
  const root = L("FRAME", [0, 0, 1280, 1100], { name: "Landing", layoutMode: "NONE" }, [header, list, hero]);
  const r = lint(root);
  const found = new Set(rules(r));
  for (const rule of ["no-auto-layout", "split-paragraph", "split-line", "fake-button", "layer-order", "divider-rectangles", "repeated-loose-layers"])
    assert.ok(found.has(rule), `missing ${rule}: ${[...found].join(", ")}`);
  const order = r.findings.find((f) => f.rule === "layer-order")!;
  assert.equal(order.nodeId, root.id);
  assert.deepEqual(order.nodeIds, [header.id, hero.id, list.id]);
  const logo = r.findings.find((f) => f.rule === "split-line")!;
  assert.equal(logo.nodeIds!.length, 3);
  assert.ok(r.structural >= 7);
  assert.ok(r.score.total < 40, `score ${r.score.total}`);
  assert.equal(r.score.parts.A1, 0);
  for (const f of r.findings) assert.ok(f.fix.length > 0 && f.message.length > 0);
});

test("a well-built section has no structural findings and full score", () => {
  const comp = "5:1";
  const item = (i: number) =>
    L("INSTANCE", [120, 200 + i * 60, 1040, 48], { name: `Item ${i}`, mainComponentId: comp, layoutPositioning: "AUTO" }, [
      text([120, 200, 40, 20], "01"),
    ]);
  const root = L("FRAME", [0, 0, 1280, 600], { name: "Features", layoutMode: "VERTICAL", itemSpacing: 12 }, [
    text([120, 80, 1040, 120], "Что даёт карта: длинный заголовок\nв две строки", { fontSize: 48, lineHeightPx: 60, textAutoResize: "HEIGHT", name: "Title" }),
    L("FRAME", [120, 200, 1040, 400], { name: "List", layoutMode: "VERTICAL", itemSpacing: 12 }, [1, 2, 3, 4, 5].map(item)),
  ]);
  const r = lint(root, [{ id: comp, name: "List item", hasText: true, textProperties: 2 }]);
  assert.deepEqual(r.findings, []);
  assert.equal(r.structural, 0);
  assert.equal(r.score.total, 66);
});

test("repeated copies, missing properties, default names, absolute content, manual breaks, collapsed text, placeholders", () => {
  const card = (i: number) =>
    L("FRAME", [i * 300, 0, 280, 200], { name: `Card ${i}`, layoutMode: "VERTICAL" }, [text([i * 300, 0, 280, 20], "Title"), text([i * 300, 30, 280, 20], "Body")]);
  const root = L("FRAME", [0, 0, 1200, 600], { name: "Frame 12", layoutMode: "HORIZONTAL" }, [
    card(0),
    card(1),
    text([900, 0, 200, 60], "line one\nline two", { layoutPositioning: "ABSOLUTE" }),
    text([900, 100, 4, 200], "squeezed", { textAutoResize: "HEIGHT" }),
    L("RECTANGLE", [900, 400, 200, 150], { name: "Photo", hasFill: true, hasImageFill: false }),
  ]);
  const r = lint(root, [{ id: "7:7", name: "Badge", hasText: true, textProperties: 0 }]);
  const found = rules(r);
  for (const rule of ["repeated-not-component", "component-without-properties", "default-name", "absolute-content", "manual-line-breaks", "text-collapsed", "image-placeholder"])
    assert.ok(found.indexOf(rule) >= 0, `missing ${rule}: ${found.join(", ")}`);
  assert.equal(r.counts["default-name"], 1);
  assert.equal(r.score.parts.A6, 0);
  assert.equal(r.score.parts.A7, 0);
});

test("instances are not looked into; loose patterns need real repeats", () => {
  const inst = L("INSTANCE", [0, 0, 100, 100], { name: "Button", mainComponentId: "1:1" }, [L("FRAME", [0, 0, 10, 10], { name: "Frame 1" })]);
  assert.deepEqual(lint(inst).findings, []);
  const t = (y: number) => text([0, y, 100, 20], "x" + y, { fontSize: 30 });
  assert.equal(loosePattern([t(0), t(40), t(80), t(120)], "column"), null);
});

test("same structure but different sizes are not copies (a hero and a footer)", () => {
  const section = (y: number, h: number, name: string) =>
    L("FRAME", [0, y, 1280, h], { name }, [L("RECTANGLE", [0, y, 1280, h], { name: name + " bg", hasFill: true }), text([40, y + 40, 400, 20], name)]);
  const root = L("FRAME", [0, 0, 1280, 2000], { name: "Page", layoutMode: "VERTICAL" }, [section(0, 1380, "Hero"), section(1380, 500, "Footer")]);
  assert.equal(lint(root).counts["repeated-not-component"], undefined);
});

test("clipped text: TRUNCATE or sticking out of a clipping frame; text inside it is fine", () => {
  const inside = text([10, 10, 100, 20], "fits", { textAutoResize: "HEIGHT" });
  const out = text([10, 40, 300, 20], "too long for the box", { textAutoResize: "HEIGHT" });
  const cut = text([10, 70, 100, 20], "truncated text", { textAutoResize: "TRUNCATE" });
  const box = L("FRAME", [0, 0, 200, 100], { name: "Box", layoutMode: "VERTICAL", clipsContent: true }, [inside, out, cut]);
  const r = lint(box);
  const clipped = r.findings.filter((f) => f.rule === "text-clipped").map((f) => f.nodeId);
  assert.deepEqual(clipped.sort(), [cut.id, out.id].sort());
});
