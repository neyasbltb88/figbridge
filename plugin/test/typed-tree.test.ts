import { test } from "node:test";
import assert from "node:assert/strict";
import { PlanBuilder, validatePlan, type FigHost } from "../src/fig-builder/plan.ts";
import { buildTree, checkFills, imageHashes } from "../src/typed-tree.ts";
import { hexToRgba } from "../src/color.ts";

const host: FigHost = {
  lookupNode: () => undefined,
  queryReal: () => [],
  findStyle: () => null,
  findCollection: () => null,
  findVariable: () => null,
  materialize: async () => ({ created: {}, updated: {}, deleted: {} }),
};
const env = { hexToRgba, imageHash: (b64: string) => `hash:${b64.length}` };
const build = (tree: any, nested = false) => {
  const b = new PlanBuilder(host);
  return { b, t: buildTree(b, tree, env, { nested }) };
};

const section = {
  type: "autoLayout",
  key: "section",
  name: "Features",
  layoutMode: "VERTICAL",
  width: 1280,
  padding: [80, 120],
  itemSpacing: 32,
  children: [
    { type: "text", key: "title", text: "Что даёт карта", fontSize: 48, layoutSizingHorizontal: "FILL" },
    {
      type: "component",
      key: "item",
      name: "List item",
      layoutMode: "HORIZONTAL",
      layoutSizingHorizontal: "FILL",
      itemSpacing: 24,
      children: [
        { type: "text", name: "Number", text: "01", textProperty: "Number" },
        { type: "text", name: "Label", text: "Кэшбэк", textProperty: "Label", layoutSizingHorizontal: "FILL" },
      ],
    },
    { type: "instance", key: "item2", componentKey: "item", layoutSizingHorizontal: "FILL", props: { Number: "02" } },
    { type: "image", key: "photo", imageData: "AAAA", width: 200, height: 100 },
  ],
};

test("a tree becomes one plan root with keyed nodes, in order", () => {
  const { b, t } = build(section);
  assert.equal(t.root.nodeType, "FRAME");
  assert.equal(t.root.opts.layoutMode, "VERTICAL");
  assert.equal(t.root.opts.primaryAxisSizingMode, "AUTO");
  assert.equal(t.root.opts.counterAxisSizingMode, "FIXED");
  assert.deepEqual(t.root.children.map((c) => c.name), ["TEXT", "List item", "INSTANCE", "RECTANGLE"]);
  assert.deepEqual(Array.from(t.keys.keys()), ["section", "title", "item", "item2", "photo"]);
  assert.equal(t.keys.get("item2")!.compRef, t.keys.get("item"));
  assert.deepEqual(t.keys.get("item")!.children.map((c) => c.propRefs[0].name), ["Number", "Label"]);
  assert.equal(t.keys.get("photo")!.opts.fills[0].imageHash, "hash:4");
  assert.equal(t.keys.get("title")!.opts.textAutoResize, "HEIGHT");
  assert.deepEqual(b.pendingRoots(), [t.root]);
  assert.deepEqual(validatePlan(b), []);
  assert.deepEqual(t.fonts[0], { family: "Inter", style: "Regular" });
  checkFills(t, null);
});

test("nested frames are transparent unless they set a fill", () => {
  const { t } = build({ type: "frame", children: [{ type: "frame", key: "inner" }, { type: "frame", key: "red", fillColor: "#f00" }] });
  assert.equal(t.root.opts.fills, undefined);
  assert.deepEqual(t.keys.get("inner")!.opts.fills, []);
  assert.equal(t.keys.get("red")!.opts.fills.length, 1);
});

test("errors point at the node by path and key", () => {
  assert.throws(() => build({ type: "box" }), /tree.type must be one of .* got: "box"/);
  assert.throws(() => build({ type: "frme" }), /did you mean "frame"/);
  assert.throws(() => build({ type: "text", text: "a", children: [] }), /cannot have children/);
  assert.throws(
    () => build({ type: "autoLayout", children: [{ type: "text", key: "t", text: "a", fontSize: -1 }] }),
    /tree.children\[0\] \("t"\): fontSize must be ≥ 1/,
  );
  assert.throws(() => build({ type: "frame", children: [{ type: "frame", key: "a" }, { type: "frame", key: "a" }] }), /used twice/);
  assert.throws(() => build({ type: "instance", componentKey: "nope" }), /nor the key of a component in this tree/);
  assert.throws(() => build({ type: "instance", componentId: "nope" }), /nor the key of a component in this tree/);
  // A key given as componentId works like componentKey.
  const { t } = build({ type: "autoLayout", children: [{ type: "component", key: "ic", width: 18, height: 18 }, { type: "instance", key: "i", componentId: "ic" }] });
  assert.equal(t.keys.get("i")!.compRef, t.keys.get("ic"));
  assert.throws(() => build({ type: "image" }), /needs filePath/);
  assert.throws(() => build({ type: "text", text: "a", textProperty: "X" }), /only work inside a component/);
  assert.throws(
    () => build({ type: "component", key: "c", layoutMode: "VERTICAL", children: [{ type: "instance", componentKey: "c" }] }),
    /cannot sit inside "c" itself/,
  );
});

test("FILL is checked against plan parents and an existing parent", () => {
  const { t } = build({ type: "frame", children: [{ type: "frame", name: "Child", layoutSizingHorizontal: "FILL" }] });
  assert.throws(() => checkFills(t, null), /uses FILL inside "FRAME", which has no auto-layout/);
  const root = build({ type: "frame", layoutSizingHorizontal: "FILL" }, true).t;
  assert.throws(() => checkFills(root, false), /its parent has no auto-layout/);
  assert.throws(() => checkFills(root, null), /at the page root/);
  checkFills(root, true);
});

test("svg nodes are sized through the markup", () => {
  const { t } = build({ type: "svg", svg: '<svg viewBox="0 0 10 10"><rect/></svg>', width: 32, name: "Icon" });
  assert.match(t.root.svgSource!, /width="32" height="32"/);
  assert.equal(t.root.opts.width, undefined);
  assert.equal(t.root.opts.name, "Icon");
});

test("swapProperty makes an instance swappable; props name the icon by its key", () => {
  const icon = (key: string) => ({ type: "component", key, name: key, children: [{ type: "svg", svg: '<svg width="18" height="18" viewBox="0 0 18 18"><path d="M0 0h18v18H0z"/></svg>', width: 18, height: 18 }] });
  const { t } = build({
    type: "autoLayout",
    key: "lib",
    children: [
      icon("icon-grid"),
      icon("icon-list"),
      {
        type: "component",
        key: "nav",
        layoutMode: "HORIZONTAL",
        children: [
          { type: "instance", key: "navIcon", componentKey: "icon-grid", swapProperty: "Icon" },
          { type: "text", text: "Обзор", textProperty: "Label" },
        ],
      },
      { type: "instance", key: "item", componentKey: "nav", props: { Icon: "icon-list", Label: "icon-grid" } },
    ],
  });
  assert.deepEqual(t.keys.get("navIcon")!.propRefs, [{ kind: "INSTANCE_SWAP", name: "Icon" }]);
  const props = t.keys.get("item")!.opts.props;
  // Both values name components of the tree; which one is a swap is decided when applied.
  assert.equal(props.Icon._type, "componentRef");
  assert.equal(props.Icon.plan, t.keys.get("icon-list"));
  assert.equal(props.Label.text, "icon-grid");
  assert.throws(
    () => build({ type: "component", children: [{ type: "text", text: "x", swapProperty: "Icon" }] }),
    /swapProperty goes on an instance/,
  );
});

test("lines is a structural key on text nodes: positive integer, not passed to opts", () => {
  const { t } = build({
    type: "autoLayout",
    children: [{ type: "text", key: "p", text: "Two\nlines", lines: 2 }],
  });
  assert.equal(t.expectedLines.length, 1);
  assert.equal(t.expectedLines[0].node, t.keys.get("p"));
  assert.equal(t.expectedLines[0].lines, 2);
  assert.equal("lines" in t.keys.get("p")!.opts, false);

  assert.throws(() => build({ type: "text", text: "a", lines: 0 }), /positive integer/);
  assert.throws(() => build({ type: "text", text: "a", lines: -1 }), /positive integer/);
  assert.throws(() => build({ type: "text", text: "a", lines: 1.5 }), /positive integer/);
  assert.throws(() => build({ type: "text", text: "a", lines: "2" }), /positive integer/);
  assert.throws(() => build({ type: "autoLayout", lines: 1 }), /lines only works on a text node/);
  assert.throws(() => build({ type: "frame", lines: 2 }), /lines only works on a text node/);
});

test("unwrap is a structural key allowed only on the root container as a boolean", () => {
  const { t } = build({
    type: "autoLayout",
    unwrap: true,
    children: [{ type: "frame", key: "screen", width: 100, height: 100 }],
  });
  assert.equal(t.unwrap, true);
  assert.equal("unwrap" in t.root.opts, false);

  const { t: plain } = build({ type: "autoLayout", children: [] });
  assert.equal(plain.unwrap, false);

  assert.throws(
    () => build({ type: "autoLayout", children: [{ type: "autoLayout", unwrap: true }] }),
    /unwrap is only allowed on the root node/,
  );
  assert.throws(() => build({ type: "autoLayout", unwrap: "yes" }), /unwrap must be true or false/);
  assert.throws(() => build({ type: "text", text: "x", unwrap: true }), /unwrap only works on a container node/);
});

test("imageRef reads the request's images table; each picture is hashed once", () => {
  let calls = 0;
  const hashes = imageHashes((b64) => (calls++, `hash:${b64}`), { img1: "AAAA", img2: "BBBB" });
  const refEnv = Object.assign({ hexToRgba }, hashes);
  const tree = {
    type: "autoLayout",
    children: ["a", "b", "c", "d", "e", "f"].map((key, i) => ({
      type: "image",
      key,
      ...[{ imageRef: "img1" }, { imageRef: "img1" }, { imageData: "AAAA" }, { imageRef: "img2" }, { imageData: "CCCC" }, { imageData: "CCCC" }][i],
    })),
  };
  const t = buildTree(new PlanBuilder(host), tree, refEnv, { nested: false });
  const hashOf = (k: string) => t.keys.get(k)!.opts.fills[0].imageHash;
  assert.deepEqual(["a", "b", "c", "d", "e", "f"].map(hashOf), ["hash:AAAA", "hash:AAAA", "hash:AAAA", "hash:BBBB", "hash:CCCC", "hash:CCCC"]);
  assert.equal(calls, 3);
  assert.equal("imageRef" in t.keys.get("a")!.opts, false);

  const one = (input: any, e: any = refEnv) => buildTree(new PlanBuilder(host), input, e, { nested: false });
  assert.throws(() => one({ type: "image", imageRef: "img9" }), /^Error: tree: imageRef "img9" is not in the request's images$/);
  assert.throws(() => one({ type: "image", imageRef: "constructor" }), /imageRef "constructor" is not in/);
  assert.throws(() => one({ type: "image", imageRef: "img1" }, env), /imageRef "img1" is not in the request's images/);
});

test("mask node in create_tree", () => {
  const { t } = build({
    type: "frame",
    children: [
      { type: "rectangle", key: "m", isMask: true, maskType: "LUMINANCE", blendMode: "MULTIPLY" },
      { type: "rectangle", key: "fg", width: 50, height: 50 },
    ],
  });
  const m = t.keys.get("m")!;
  assert.equal(m.opts.isMask, true);
  assert.equal(m.opts.maskType, "LUMINANCE");
  assert.equal(m.opts.blendMode, "MULTIPLY");
});

test("instance node carries props and nestedProps into the plan", () => {
  const { t } = build({
    type: "instance",
    componentId: "10:1",
    props: { Variant: "filled" },
    nestedProps: { Icon: { props: { Name: "check" } } },
  });
  assert.deepEqual(t.root.opts.props, { Variant: "filled" });
  assert.deepEqual(t.root.opts.nestedProps, { Icon: { props: { Name: "check" } } });
});
