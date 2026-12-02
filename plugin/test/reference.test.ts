import { test } from "node:test";
import assert from "node:assert/strict";
import { isReplaceableReference, replaceableReferences, REFERENCE_DATA_KEY, REFERENCE_DATA_VALUE } from "../src/reference.ts";

const image = [{ type: "IMAGE", imageHash: "h" }];
const node = (props: any) =>
  Object.assign({ name: "Reference", locked: false, children: undefined, getPluginData: () => "" }, props);
const marked = (props: any) =>
  node(Object.assign({ getPluginData: (k: string) => (k === REFERENCE_DATA_KEY ? REFERENCE_DATA_VALUE : "") }, props));

test("a marked reference is replaceable, locked or not", () => {
  assert.equal(isReplaceableReference(marked({ type: "RECTANGLE", fills: image })), true);
  assert.equal(isReplaceableReference(marked({ type: "FRAME", children: [] })), true);
});

test("an unmarked node is replaceable only as a locked image or tile frame", () => {
  assert.equal(isReplaceableReference(node({ type: "RECTANGLE", fills: image, locked: true })), true);
  assert.equal(isReplaceableReference(node({ type: "RECTANGLE", fills: image })), false);
  assert.equal(isReplaceableReference(node({ type: "RECTANGLE", fills: [{ type: "SOLID" }], locked: true })), false);
  const tiles = [node({ name: "Tile 1", type: "RECTANGLE", fills: image }), node({ name: "Tile 2", type: "RECTANGLE", fills: image })];
  assert.equal(isReplaceableReference(node({ type: "FRAME", locked: true, children: tiles })), true);
  assert.equal(isReplaceableReference(node({ type: "FRAME", children: tiles })), false);
  const userFrame = [node({ name: "Hero", type: "FRAME", children: [] })];
  assert.equal(isReplaceableReference(node({ type: "FRAME", locked: true, children: userFrame })), false);
  assert.equal(isReplaceableReference(node({ type: "FRAME", locked: true, children: [] })), false);
});

test("replaceableReferences looks at the parent's children with the name", () => {
  const ours = marked({ type: "RECTANGLE", fills: image });
  const users = node({ type: "FRAME", children: [] });
  const other = marked({ name: "Reference / Slide 2", type: "RECTANGLE", fills: image });
  assert.deepEqual(replaceableReferences({ children: [users, ours, other] }, "Reference"), [ours]);
  assert.deepEqual(replaceableReferences(null, "Reference"), []);
});
