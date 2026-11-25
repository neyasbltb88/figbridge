import { test } from "node:test";
import assert from "node:assert/strict";
import { PlanBuilder, PlanNode, validatePlan, type FigHost } from "../src/fig-builder/plan.ts";
import { node } from "./helpers.ts";

const existing = node("FRAME", { id: "5:1", name: "Existing", layoutMode: "VERTICAL" });

const makeBuilder = (extra: Partial<FigHost> = {}) =>
  new PlanBuilder(
    Object.assign(
      {
        lookupNode: (id: string) => (id === "5:1" ? existing : id === "5:404" ? null : undefined),
        queryReal: () => [existing],
        findStyle: (n: string) => (n === "Brand" ? { id: "S:1", name: "Brand", type: "PAINT" } : null),
        findCollection: () => null,
        findVariable: () => null,
        materialize: async () => ({ created: {}, updated: {}, deleted: {} }),
      },
      extra,
    ),
  );

test("create methods take (name?, opts?, children?) and chain children", () => {
  const b = makeBuilder();
  const card = b.create("autoLayout", ["Card", { layoutMode: "VERTICAL", itemSpacing: 8 }, [b.create("text", [{ characters: "Hi" }])]]);
  const sub = card.text({ characters: "Sub" });
  assert.equal(card.nodeType, "FRAME");
  assert.ok(card.isAutoLayout);
  assert.deepEqual(card.opts, { name: "Card", layoutMode: "VERTICAL", itemSpacing: 8 });
  assert.deepEqual(card.children.map((c) => c.opts.characters), ["Hi", "Sub"]);
  assert.equal(sub.parent, card);
  assert.deepEqual(b.pendingRoots(), [card]);
  assert.equal(b.create("autoLayout", []).opts.layoutMode, "HORIZONTAL");
});

test("set on an unbuilt node merges into its opts; on an existing node it queues", () => {
  const b = makeBuilder();
  const r = b.create("rectangle", [{ width: 10 }]).set({ height: 20 });
  assert.deepEqual(r.opts, { width: 10, height: 20 });
  assert.equal(b.ops.length, 0);
  const e = b.get("5:1").set({ name: "Renamed" });
  assert.equal(e.node, existing);
  assert.deepEqual(b.ops.map((o) => o.op), ["set"]);
  assert.equal(b.get("5:1"), e, "one wrapper per id");
});

test("get rejects library keys and known-missing ids, defers unknown ids", () => {
  const b = makeBuilder();
  assert.throws(() => b.get("a1b2c3d4e5f60718293a4b5c6d7e8f9012345678"), /not a local node id/);
  assert.throws(() => b.get("5:404"), /Node not found: 5:404/);
  const lazy = b.get("7:7");
  assert.equal(lazy.realId, "7:7");
  assert.equal(lazy.node, null);
});

test("append, addAt, remove, replace and reorder edit the plan before materialization", () => {
  const b = makeBuilder();
  const list = b.create("autoLayout", ["List"]);
  const [x, y, z] = ["x", "y", "z"].map((n) => b.create("text", [n]));
  list.append(x, y);
  list.addAt(0, z);
  assert.deepEqual(list.children.map((c) => c.name), ["z", "x", "y"]);
  list.reorderChildren([y]);
  assert.deepEqual(list.children.map((c) => c.name), ["y", "z", "x"]);
  const w = b.create("text", ["w"]);
  z.replace(w);
  assert.deepEqual(list.children.map((c) => c.name), ["y", "w", "x"]);
  assert.ok(z.removed);
  x.remove();
  assert.deepEqual(list.children.map((c) => c.name), ["y", "w"]);
  assert.deepEqual(b.pendingRoots(), [list]);
  assert.throws(() => list.moveTo(y), /into its own subtree/);
});

test("clone of an unbuilt node copies the subtree as the next sibling", () => {
  const b = makeBuilder();
  const row = b.create("autoLayout", ["Row"]);
  const item = row.frame("Item", { width: 10 });
  item.text({ characters: "label" });
  const copy = item.clone({ name: "Item 2" });
  assert.deepEqual(row.children.map((c) => c.name), ["Item", "Item 2"]);
  assert.equal(copy.opts.width, 10);
  assert.equal(copy.children[0].opts.characters, "label");
  assert.notEqual(copy.children[0], item.children[0]);
});

test("instances: plan components, local ids; library keys rejected", () => {
  const b = makeBuilder();
  const comp = b.create("component", ["Button"]);
  const i1 = comp.createInstance({ name: "Primary" });
  assert.equal(i1.nodeType, "INSTANCE");
  assert.equal(i1.compRef, comp);
  assert.equal(b.createInstance("12:34", {}).compRef, "12:34");
  assert.throws(() => b.createInstance("0123456789abcdef0123456789abcdef01234567", {}), /not a local node id/);
  assert.throws(() => b.create("rectangle", []).createInstance(), /available on components/);
});

test("FILL on a root or under a non-auto-layout parent is rejected before the flush", () => {
  const b = makeBuilder();
  b.create("autoLayout", ["Body", { layoutSizingHorizontal: "FILL" }]);
  assert.throws(() => validatePlan(b), /"Body" uses layoutSizing FILL but has no parent/);

  const b2 = makeBuilder();
  const plain = b2.create("frame", ["Plain"]);
  plain.text({ layoutSizingHorizontal: "FILL" });
  assert.throws(() => validatePlan(b2), /inside "Plain", which is not auto-layout/);

  const b3 = makeBuilder();
  const body = b3.create("autoLayout", ["Body", { layoutSizingHorizontal: "FILL" }]);
  b3.create("autoLayout", ["Screen", { layoutMode: "VERTICAL", width: 390 }, [body]]);
  assert.deepEqual(validatePlan(b3), []);
});

test("component property refs must sit inside a component", () => {
  const b = makeBuilder();
  b.create("component", ["Button", [b.create("text", [{ characters: "Go" }]).textProp("Label")]]);
  assert.doesNotThrow(() => validatePlan(b));
  const b2 = makeBuilder();
  b2.create("frame", ["Plain", { width: 10 }, [b2.create("text", []).booleanProp("Show")]]);
  assert.throws(() => validatePlan(b2), /can only be used on nodes within a component definition/);
  assert.throws(() => b2.create("text", []).instanceSwapProp("Icon"), /only be used on instances/);
});

test("draft roots produce warnings", () => {
  const b = makeBuilder();
  b.create("autoLayout", ["Screen", [b.create("text", ["t"])]]);
  b.create("frame", ["Draft"]);
  b.create("rectangle", ["Stray"]);
  const warnings = validatePlan(b);
  assert.equal(warnings.length, 2);
  assert.match(warnings[0], /"Draft" \(FRAME\) is created at the page root/);
  assert.match(warnings[1], /"Stray" \(RECTANGLE\)/);
});

test("query results: screenshot cap, function selectors on plan nodes", () => {
  const b = makeBuilder();
  const qr = b.query("FRAME");
  assert.equal(qr.first()!.node, existing);
  assert.throws(() => qr.screenshot({ max: 0 }), /matched 1 nodes, which exceeds the cap of 0/);
  qr.screenshot();
  assert.equal(b.screenshots.length, 1);
  const card = b.create("frame", ["Card"]);
  card.text({ characters: "a" });
  card.rectangle({ name: "r" });
  assert.equal(card.query((n: PlanNode) => n.nodeType === "TEXT").length, 1);
  assert.throws(() => card.query("TEXT"), /not materialized yet/);
});

test("styles and variables: plan handles, lookups, validation", () => {
  const b = makeBuilder();
  const brand = b.makeStyle("PAINT", { name: "Brand/Primary", paints: ["#2563eb"] });
  assert.equal(brand._type, "style");
  assert.match(brand.id, /^plan:style:/);
  assert.equal(b.getStyle("Brand/Primary"), brand);
  assert.equal(b.getStyle("Brand")!.realId, "S:1");
  assert.equal(b.getStyle("Nope"), null);
  const tokens = b.varCollection({ name: "Tokens", modes: ["Light", "Dark"] });
  const blue = tokens.colorVar({ name: "color/brand", values: { Light: "#3B82F6" } }).value("Dark", "#60A5FA");
  assert.deepEqual(blue.opts.values, { Light: "#3B82F6", Dark: "#60A5FA" });
  assert.equal(tokens.getVar("color/brand"), blue);
  assert.throws(() => tokens.numVar({ name: "space/0.5" }), /may not contain/);
  assert.throws(() => b.varCollection({ name: "X", modes: [] }), /non-empty array/);
  assert.ok(b.hasPendingWork());
});

test("plan nodes serialize as {id, name, type}", () => {
  const b = makeBuilder();
  const n = b.create("frame", ["Card"]);
  assert.deepEqual(JSON.parse(JSON.stringify(n)), { id: n.planId, name: "Card", type: "FRAME" });
});
