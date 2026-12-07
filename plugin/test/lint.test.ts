import { test } from "node:test";
import assert from "node:assert/strict";
import { lint, arrangement, loosePattern, flattenBoxes, type LNode } from "../src/lint.ts";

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

test("not false positives: heading + counter, table cells, SVG icons, rotated cards over a photo", () => {
  const titleRow = L("FRAME", [0, 0, 1000, 44], { name: "Title row", layoutMode: "HORIZONTAL", itemSpacing: 12 }, [
    text([0, 0, 180, 44], "Наушники", { fontSize: 36, lineHeightPx: 44 }),
    text([192, 14, 90, 18], "128 товаров", { fontSize: 15 }),
  ]);
  const cells = L("FRAME", [0, 60, 1000, 40], { name: "Table header", layoutMode: "HORIZONTAL" }, [
    text([0, 70, 176, 16], "Заказ", { fontSize: 12, textAutoResize: "HEIGHT" }),
    text([176, 70, 302, 16], "Клиент", { fontSize: 12, textAutoResize: "HEIGHT" }),
    text([478, 70, 246, 16], "Дата", { fontSize: 12, textAutoResize: "HEIGHT" }),
  ]);
  const icon = L("FRAME", [0, 120, 18, 18], { name: "Icon", layoutMode: "NONE" }, [
    L("ELLIPSE", [5, 121, 8, 8], { name: "Head" }),
    L("VECTOR", [3, 131, 12, 6], { name: "Body" }),
  ]);
  const card = L("INSTANCE", [700, 200, 400, 250], { name: "Card / front", mainComponentId: "3:3", layoutPositioning: "ABSOLUTE", rotation: -12 }, [
    text([720, 220, 100, 20], "NAME"),
  ]);
  const root = L("FRAME", [0, 0, 1280, 600], { name: "Screen", layoutMode: "VERTICAL" }, [titleRow, cells, icon, card]);
  const r = lint(root, [{ id: "3:3", name: "Bank card", hasText: true, textProperties: 1 }]);
  assert.deepEqual(rules(r), []);
  // Still found: auto-width pieces of one line, and unrotated content floating ABSOLUTE.
  const glued = L("FRAME", [0, 0, 300, 20], { name: "Logo", layoutMode: "HORIZONTAL" }, [
    text([0, 0, 80, 20], "запятая", { fontStyle: "Bold" }),
    text([80, 0, 6, 20], ",", { fontStyle: "Bold", fill: "#00b3a4" }),
  ]);
  const floating = text([400, 0, 100, 20], "Подпись", { layoutPositioning: "ABSOLUTE" });
  const r2 = lint(L("FRAME", [0, 0, 1280, 100], { name: "Header", layoutMode: "HORIZONTAL" }, [glued, floating]));
  assert.deepEqual(rules(r2), ["absolute-content", "split-line"]);
});

test("alike-looking neighbours with nothing in common are not copies; SVG illustration lines are not dividers", () => {
  // Rating and Prices in a card: both FRAME(TEXT, TEXT) of alike size, but no shared text.
  const row = (y: number, name: string, a: string, b: string) =>
    L("FRAME", [0, y, 200, 24], { name, layoutMode: "HORIZONTAL", itemSpacing: 8 }, [
      text([0, y, 90, 20], a),
      text([100, y, 90, 20], b),
    ]);
  const card = L("FRAME", [0, 0, 240, 200], { name: "Card", layoutMode: "VERTICAL", itemSpacing: 12 }, [
    row(0, "Rating", "4.8", "512 оценок"),
    row(36, "Prices", "1 299 ₽", "1 999 ₽"),
  ]);
  const r = lint(card);
  assert.equal(r.counts["repeated-not-component"], undefined);
  // The same pair sharing a text (a static label) is still copies.
  const copy = (y: number, v: string) =>
    L("FRAME", [0, y, 200, 24], { name: "Line", layoutMode: "HORIZONTAL", itemSpacing: 8 }, [
      text([0, y, 90, 20], "Итого"),
      text([100, y, 90, 20], v),
    ]);
  const list = L("FRAME", [0, 0, 240, 100], { name: "Totals", layoutMode: "VERTICAL", itemSpacing: 12 }, [copy(0, "100 ₽"), copy(36, "200 ₽")]);
  assert.equal(lint(list).counts["repeated-not-component"], 1);
  // Thin lines inside an imported SVG illustration are its drawing, not dividers.
  const drawing = L("FRAME", [0, 0, 200, 150], { name: "Иллюстрация", layoutMode: "NONE" }, [
    L("VECTOR", [10, 20, 180, 1], { name: "Line 1" }),
    L("VECTOR", [10, 60, 180, 1], { name: "Line 2" }),
    L("VECTOR", [10, 100, 1, 40], { name: "Line 3" }),
  ]);
  const rr = lint(drawing);
  assert.equal(rr.counts["divider-rectangles"], undefined);
});

test("rows of instances (a card grid in two lines) are layout, not copies to componentize", () => {
  const card = (x: number, y: number) => L("INSTANCE", [x, y, 200, 300], { name: "Card", mainComponentId: "4:4" }, [text([x, y, 100, 20], "T")]);
  const row = (y: number) => L("FRAME", [0, y, 1000, 300], { name: "Row", layoutMode: "HORIZONTAL", itemSpacing: 24 }, [card(0, y), card(224, y), card(448, y)]);
  const grid = L("FRAME", [0, 0, 1000, 624], { name: "Grid", layoutMode: "VERTICAL", itemSpacing: 24 }, [row(0), row(324)]);
  const r = lint(grid, [{ id: "4:4", name: "Card", hasText: true, textProperties: 2 }]);
  assert.equal(r.counts["repeated-not-component"], undefined);
});

test("a one-line text in a rotated card is not a hand-broken paragraph", () => {
  // Rotated by -12°, a 20px line has a bounding box ~60px tall.
  const name = text([0, 0, 240, 60], "NAME SURNAME", { rotation: -12 });
  const card = L("FRAME", [0, 0, 420, 330], { name: "Card", rotation: -12, layoutPositioning: "ABSOLUTE" }, [name]);
  const hero = L("FRAME", [0, 0, 1280, 800], { name: "Hero", layoutMode: "VERTICAL" }, [card, text([0, 600, 400, 20], "Title")]);
  const r = lint(L("FRAME", [0, 0, 1280, 800], { name: "Screen", layoutMode: "VERTICAL" }, [hero]), [{ id: "4:4", name: "Card", hasText: true, textProperties: 1 }]);
  assert.equal(r.counts["manual-line-breaks"], undefined);
});

test("flattenBoxes: visible nodes relative to the root, with depth", () => {
  const root = L("FRAME", [100, 200, 400, 300], { name: "Screen" }, [
    L("FRAME", [100, 200, 400, 60], { name: "Header" }, [text([120, 220, 80, 20], "logo")]),
    L("FRAME", [100, 260, 400, 40], { name: "Hidden", visible: false }, [text([120, 270, 80, 20], "gone")]),
  ]);
  const boxes = flattenBoxes(root);
  assert.deepEqual(
    boxes.map((b) => [b.name, b.x, b.y, b.width, b.height, b.depth]),
    [
      ["Screen", 0, 0, 400, 300, 0],
      ["Header", 0, 0, 400, 60, 1],
      ["logo", 20, 20, 80, 20, 2],
    ],
  );
});

test("text-wrap-mismatch: checks expectedLines against rendered height and lineHeight", () => {
  const wrap = (node: LNode) => L("FRAME", [0, 0, 800, 400], { name: "Card", layoutMode: "VERTICAL" }, [node]);

  // 1. Matches (expectedLines: 2, height 40, lineHeightPx 20) → no finding, full score 66.
  const ok = lint(wrap(text([0, 0, 200, 40], "Two lines", { expectedLines: 2, textAutoResize: "HEIGHT", lineHeightPx: 20 })));
  assert.equal(ok.counts["text-wrap-mismatch"], undefined);
  assert.equal(ok.score.total, 66);

  // 2. Fewer lines in Figma (expectedLines: 2, height 20, lineHeightPx 20) → structural A4 finding.
  const fewer = lint(wrap(text([0, 0, 200, 20], "Шесть чашек", { expectedLines: 2, textAutoResize: "HEIGHT", lineHeightPx: 20 })));
  assert.equal(fewer.counts["text-wrap-mismatch"], 1);
  assert.equal(fewer.findings.find((f) => f.rule === "text-wrap-mismatch")!.code, "A4");
  assert.ok(fewer.structural >= 1);
  assert.ok(fewer.score.parts.A4 < 5);
  assert.ok(fewer.score.total < 66);

  // 3. More lines in Figma (expectedLines: 2, height 60, lineHeightPx 20) → structural A4 finding.
  const more = lint(wrap(text([0, 0, 200, 60], "Wrapped", { expectedLines: 2, textAutoResize: "HEIGHT", lineHeightPx: 20 })));
  assert.equal(more.counts["text-wrap-mismatch"], 1);
  assert.equal(more.findings.find((f) => f.rule === "text-wrap-mismatch")!.code, "A4");
  assert.ok(more.structural >= 1);
  assert.ok(more.score.parts.A4 < 5);
  assert.ok(more.score.total < 66);

  // 4. AUTO lineHeight (lineHeightPx: undefined, fontSize: 20 → 24px/line).
  const autoBad = lint(wrap(text([0, 0, 200, 24], "Auto", { expectedLines: 2, fontSize: 20, lineHeightPx: undefined, textAutoResize: "HEIGHT" })));
  assert.equal(autoBad.counts["text-wrap-mismatch"], 1);
  const autoOk = lint(wrap(text([0, 0, 200, 48], "Auto", { expectedLines: 2, fontSize: 20, lineHeightPx: undefined, textAutoResize: "HEIGHT" })));
  assert.equal(autoOk.counts["text-wrap-mismatch"], undefined);

  // 5. No expectedLines (no pluginData) → no finding.
  const noData = lint(wrap(text([0, 0, 200, 20], "Plain", { lineHeightPx: 20 })));
  assert.equal(noData.counts["text-wrap-mismatch"], undefined);

  // 6. textAutoResize NONE (fixed box) → no false positive.
  const fixedBox = lint(wrap(text([0, 0, 200, 60], "Fixed", { expectedLines: 1, textAutoResize: "NONE", lineHeightPx: 20 })));
  assert.equal(fixedBox.counts["text-wrap-mismatch"], undefined);
});

test("components: false disables A6/A7 checks and sets max score to 46", () => {
  const card = (y: number, label: string) =>
    L("FRAME", [0, y, 200, 60], { name: "Card", layoutMode: "VERTICAL" }, [text([0, 0, 200, 20], label)]);
  const root = L("FRAME", [0, 0, 200, 200], { name: "List", layoutMode: "VERTICAL" }, [
    card(0, "Item A"),
    card(70, "Item A"),
  ]);
  const comps = [{ id: "9:99", name: "Badge", hasText: true, textProperties: 0 }];

  const withComps = lint(root, comps);
  assert.equal(withComps.counts["repeated-not-component"], 1);
  assert.equal(withComps.counts["component-without-properties"], 1);
  assert.equal(withComps.score.max, 66);
  assert.ok("A6" in withComps.score.parts);
  assert.ok("A7" in withComps.score.parts);

  const withoutComps = lint(root, comps, { components: false });
  assert.equal(withoutComps.counts["repeated-not-component"], undefined);
  assert.equal(withoutComps.counts["component-without-properties"], undefined);
  assert.equal(withoutComps.score.max, 46);
  assert.equal(withoutComps.score.total, 46);
  assert.equal(withoutComps.score.parts.A6, undefined);
  assert.equal(withoutComps.score.parts.A7, undefined);
});

test("external UI-kit components skip component-without-properties (A7)", () => {
  const root = L("FRAME", [0, 0, 400, 100], { name: "Screen", layoutMode: "HORIZONTAL" });
  const ext = lint(root, [{ id: "9:10", name: "Mantine/Button", hasText: true, textProperties: 0, external: true }]);
  assert.equal(ext.counts["component-without-properties"], undefined);
  assert.equal(ext.score.parts.A7, 5);

  const local = lint(root, [{ id: "9:11", name: "LocalCard", hasText: true, textProperties: 0 }]);
  assert.equal(local.counts["component-without-properties"], 1);
  assert.equal(local.score.parts.A7, 0);
});

test("design rules are off by default and never alter structural findings or score when enabled", () => {
  const icon = L("VECTOR", [12, 12, 16, 16], { name: "Icon", fill: "#111111" });
  const btn = L("INSTANCE", [0, 0, 100, 32], { name: "Button", mainComponentId: "1:1" }, [
    L("FRAME", [0, 0, 100, 32], { name: "Frame 1", inInstance: true, fill: "#1E1E1E" }, [
      text([12, 8, 60, 16], "Button", { fill: "#FFFFFF", inInstance: true }),
      Object.assign({}, icon, { inInstance: true }),
    ]),
  ]);
  const root = L("FRAME", [0, 0, 400, 100], { name: "Toolbar", layoutMode: "HORIZONTAL", counterAxisAlignItems: "MIN", fill: "#1E1E1E" }, [
    btn,
    L("FRAME", [110, 0, 120, 40], { name: "Search Input", layoutMode: "HORIZONTAL" }, [
      text([118, 10, 80, 16], "Поиск", { fill: "#FFFFFF" }),
    ]),
  ]);

  const off = lint(root, [{ id: "1:1", name: "Btn", hasText: true, textProperties: 1 }]);
  assert.equal(off.designFindings, undefined);
  assert.equal(off.structural, 0);
  assert.equal(off.score.total, 66);

  const on = lint(root, [{ id: "1:1", name: "Btn", hasText: true, textProperties: 1 }], { design: true, locale: "ru" });
  assert.equal(on.structural, 0);
  assert.equal(on.score.total, 66);
  assert.equal(on.nodesScanned, off.nodesScanned);
  assert.ok((on.designFindings || 0) >= 4);
  assert.equal(on.counts["default-name"], undefined);
  assert.equal(flattenBoxes(root).some((b) => b.name === "Frame 1"), false);
});

test("D1 low-contrast catches dark-on-dark hover icons and faint text, skips disabled and photo backgrounds", () => {
  const hoverCard = L("FRAME", [0, 0, 200, 80], { name: "Hover State", fill: "#1E1E1E", layoutMode: "HORIZONTAL" }, [
    L("VECTOR", [10, 10, 20, 20], { name: "Hover Icon", fill: "#222222" }),
    text([40, 10, 100, 16], "Muted", { fontSize: 14, fill: "#444444" }),
    text([40, 40, 100, 28], "Large OK", { fontSize: 24, fill: "#767676" }),
  ]);
  const disabledCard = L("FRAME", [0, 100, 200, 60], { name: "Button / Disabled", fill: "#1E1E1E", layoutMode: "HORIZONTAL" }, [
    text([10, 10, 100, 16], "Disabled", { fontSize: 14, fill: "#333333" }),
  ]);
  const photoCard = L("FRAME", [0, 180, 200, 100], { name: "Hero Photo", fill: "#1E1E1E", hasImageFill: true, layoutMode: "HORIZONTAL" }, [
    text([10, 10, 100, 16], "Overlay", { fontSize: 14, fill: "#333333" }),
  ]);
  const iconButton = L("FRAME", [0, 290, 32, 32], { name: "Icon Button", fill: "#1E1E1E", layoutMode: "HORIZONTAL" }, [
    L("VECTOR", [8, 8, 16, 16], { name: "Dark Glyphs", fill: "#222222" }),
  ]);
  const root = L("FRAME", [0, 0, 400, 340], { name: "Screen", layoutMode: "VERTICAL", fill: "#FFFFFF" }, [hoverCard, disabledCard, photoCard, iconButton]);

  const r = lint(root, [], { design: true });
  const low = r.findings.filter((f) => f.rule === "low-contrast").map((f) => f.nodeName);
  assert.deepEqual(low.sort(), ["Dark Glyphs", "Hover Icon", "Muted"]);
});

test("D2 mixed-control-heights and D3 unaligned-row-controls catch toolbar regressions", () => {
  const badRow = L("FRAME", [0, 0, 500, 48], { name: "Toolbar", layoutMode: "HORIZONTAL", counterAxisAlignItems: "MIN" }, [
    L("FRAME", [0, 0, 100, 32], { name: "Primary Button", layoutMode: "HORIZONTAL" }),
    L("FRAME", [110, 0, 160, 40], { name: "Filter Select", layoutMode: "HORIZONTAL" }),
    L("FRAME", [280, 0, 40, 22], { name: "Toggle", layoutMode: "HORIZONTAL" }),
  ]);
  const goodRow = L("FRAME", [0, 60, 500, 48], { name: "Clean Toolbar", layoutMode: "HORIZONTAL", counterAxisAlignItems: "CENTER" }, [
    L("FRAME", [0, 0, 100, 36], { name: "Primary Button", layoutMode: "HORIZONTAL" }),
    L("FRAME", [110, 0, 160, 36], { name: "Filter Select", layoutMode: "HORIZONTAL" }),
  ]);
  const root = L("FRAME", [0, 0, 500, 140], { name: "Header", layoutMode: "VERTICAL" }, [badRow, goodRow]);

  const r = lint(root, [], { design: true });
  assert.equal(r.counts["mixed-control-heights"], 1);
  assert.equal(r.counts["unaligned-row-controls"], 1);
  assert.equal(r.findings.find((f) => f.rule === "unaligned-row-controls")!.nodeId, badRow.id);
});

test("D4 default-copy-leak activates only for non-English locales and checks inside instances", () => {
  const inst = L("INSTANCE", [0, 0, 120, 36], { name: "Submit", mainComponentId: "2:1" }, [
    text([10, 10, 80, 16], "Button", { inInstance: true }),
    text([10, 26, 80, 16], "Сохранить", { inInstance: true }),
  ]);
  const root = L("FRAME", [0, 0, 300, 100], { name: "Form", layoutMode: "VERTICAL" }, [inst]);

  assert.equal(lint(root, [{ id: "2:1", name: "Btn", hasText: true, textProperties: 1 }], { design: true }).counts["default-copy-leak"], undefined);
  assert.equal(lint(root, [{ id: "2:1", name: "Btn", hasText: true, textProperties: 1 }], { design: true, locale: "en-US" }).counts["default-copy-leak"], undefined);
  const ru = lint(root, [{ id: "2:1", name: "Btn", hasText: true, textProperties: 1 }], { design: true, locale: "ru" });
  assert.equal(ru.counts["default-copy-leak"], 1);
});

test("D5 duplicate-sibling-icons catches shared icons on distinct menu items", () => {
  const navItem = (y: number, label: string, iconCompId: string) =>
    L("FRAME", [0, y, 200, 36], { name: "Nav Item", layoutMode: "HORIZONTAL" }, [
      L("INSTANCE", [8, y + 10, 16, 16], { name: "Icon", mainComponentId: iconCompId }),
      text([32, y + 10, 120, 16], label),
    ]);
  const sidebar = L("FRAME", [0, 0, 220, 200], { name: "Sidebar Menu", layoutMode: "VERTICAL" }, [
    navItem(0, "Проекты", "8:1"),
    navItem(40, "Задачи", "8:1"),
    navItem(80, "Настройки", "8:2"),
  ]);
  const r = lint(sidebar, [
    { id: "8:1", name: "FolderIcon", hasText: false, textProperties: 0 },
    { id: "8:2", name: "GearIcon", hasText: false, textProperties: 0 },
  ], { design: true });
  assert.equal(r.counts["duplicate-sibling-icons"], 1);
});

test("D6 emoji-as-icon catches pictographs but not typography", () => {
  const row = (labels: string[]) =>
    L("FRAME", [0, 0, 400, 200], { name: "Row", layoutMode: "VERTICAL" }, labels.map((s, i) => text([0, i * 24, 200, 20], s)));
  const bad = lint(row(["🗑 Удалить", "🔒 Заблокировано", "📍 Москва", "↻"]), [], { design: true });
  assert.equal(bad.counts["emoji-as-icon"], 4);
  assert.ok(bad.findings.some((f) => f.code === "D6" && f.message.includes("🔒")));
  const good = lint(row(["Москва — Казань", "Загрузка…", "Закрыть ×", "Далее →", "• пункт · © 2026 ⌘K"]), [], { design: true });
  assert.equal(good.counts["emoji-as-icon"], undefined);
  assert.equal(lint(row(["🔒 Заблокировано"])).counts["emoji-as-icon"], undefined);
});

test("D7 unbound-color flags hard-coded colours only when the file has colour variables", () => {
  const card = (props: Partial<LNode>) =>
    L("FRAME", [0, 0, 300, 100], { name: "Card", layoutMode: "VERTICAL", fill: "#ffffff", fillBound: true }, [
      L("RECTANGLE", [0, 0, 300, 40], Object.assign({ name: "Badge", hasFill: true, fill: "#ff0000" }, props)),
    ]);
  const on = lint(card({}), [], { design: true, hasColorVariables: true });
  assert.equal(on.counts["unbound-color"], 1);
  assert.equal(on.findings.find((f) => f.code === "D7")!.nodeName, "Badge");
  assert.equal(on.structural, lint(card({}), [], { design: true }).structural);
  assert.deepEqual(on.score, lint(card({}), [], { design: true }).score);
  assert.equal(lint(card({}), [], { design: true, hasColorVariables: false }).counts["unbound-color"], undefined);
  assert.equal(lint(card({ fillBound: true }), [], { design: true, hasColorVariables: true }).counts["unbound-color"], undefined);
  assert.equal(lint(card({ inInstance: true }), [], { design: true, hasColorVariables: true }).counts["unbound-color"], undefined);
  assert.equal(lint(card({ type: "INSTANCE", mainComponentId: "8:9" }), [], { design: true, hasColorVariables: true }).counts["unbound-color"], undefined);
  assert.equal(lint(card({ fill: null, stroke: "#cccccc" }), [], { design: true, hasColorVariables: true }).counts["unbound-color"], 1);
  assert.equal(lint(card({}), [], { hasColorVariables: true }).counts["unbound-color"], undefined);
});


test("A5 fake-button ignores multi-text background bar but catches single-text button", () => {
  const headerBar = L("RECTANGLE", [0, 0, 1320, 64], { name: "header", hasFill: true });
  const logo = text([40, 20, 120, 24], "Brand");
  const phone = text([1000, 20, 140, 24], "8 800 555-35-35");
  const btnRect = L("RECTANGLE", [40, 120, 180, 48], { name: "btn-bg", hasFill: true });
  const btnText = text([80, 134, 100, 20], "Заказать");
  const root = L("FRAME", [0, 0, 1440, 1024], { name: "Slide", layoutMode: "NONE" }, [
    headerBar,
    logo,
    phone,
    btnRect,
    btnText,
  ]);
  const r = lint(root, [], { components: false });
  assert.equal(r.counts["fake-button"], 1);
  assert.equal(r.findings.find((f) => f.rule === "fake-button")?.nodeId, btnText.id);
});
