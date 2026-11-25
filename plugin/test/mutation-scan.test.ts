import { test } from "node:test";
import assert from "node:assert/strict";
import { mayMutateBefore } from "../src/mutation-scan.ts";
import { metadataXml } from "../src/metadata-xml.ts";
import { node } from "./helpers.ts";

const js = (...lines: string[]) => lines.join("\n");

test("read-only scripts never count as mutating", () => {
  const code = js(
    "const page = figma.root.children[1];",
    "await figma.setCurrentPageAsync(page);",
    "if (page.children.length === 0 || a.b >= 2) return null;",
    "const f = (n) => n.name;",
    "return page.query('FRAME').map(f);",
  );
  assert.equal(mayMutateBefore(code, 3), false);
  assert.equal(mayMutateBefore(code, null), false);
});

test("a linear script failing before its first mutation is safe", () => {
  const code = js("const n = await figma.getNodeByIdAsync('1:2');", "n.nope();", "n.name = 'x';");
  assert.equal(mayMutateBefore(code, 2), false);
  assert.equal(mayMutateBefore(code, 3), true);
  assert.equal(mayMutateBefore(code, null), true);
});

test("recognises writes, mutating calls and flushes", () => {
  for (const line of [
    "node.x += 4",
    "frame.appendChild(t)",
    "n.set({ opacity: 1 })",
    "const f = figma.createFrame()",
    "await $fig.done()",
    "figma.variables.createVariableCollection('x')",
    "Object.assign(node, { name: 'x' })",
    "node[key] = v",
  ])
    assert.equal(mayMutateBefore(line, 1), true, line);
});

test("an error inside a loop body that mutates counts as mutating", () => {
  const code = js(
    "for (const t of texts) {",
    "  await figma.loadFontAsync(t.fontName);",
    "  t.characters = t.characters + '!';",
    "}",
  );
  assert.equal(mayMutateBefore(code, 2), true);
  const each = js("texts.forEach((t) => {", "  check(t);", "  t.name = 'x';", "});");
  assert.equal(mayMutateBefore(each, 2), true);
});

test("calling a mutating function before the error counts, hoisted ones too", () => {
  const code = js("paint(frame);", "frame.nope();", "function paint(n) {", "  n.fills = [];", "}");
  assert.equal(mayMutateBefore(code, 2), true);
  const later = js("const r = check();", "paint(frame);", "function paint(n) {", "  n.fills = [];", "}");
  assert.equal(mayMutateBefore(later, 1), false);
});

test("an error inside a helper function counts when the script mutates anywhere", () => {
  const code = js("function read(n) {", "  return n.nope();", "}", "frame.name = 'x';", "read(frame);");
  assert.equal(mayMutateBefore(code, 2), true);
});

test("metadataXml renders the subtree with attributes, escaping and limits", () => {
  const root = node("FRAME", { id: "1:1", name: 'A "&" <b>', x: 0, y: 0, width: 100.004, height: 50 }, [
    node("TEXT", { id: "1:2", name: "T", x: 4, y: 4, width: 10, height: 5, visible: false }),
    node("ROUNDED_RECTANGLE", { id: "1:3", name: "R", x: 1, y: 1, width: 2, height: 2 }),
  ]);
  assert.equal(
    metadataXml(root),
    [
      '<frame id="1:1" name="A &quot;&amp;&quot; &lt;b&gt;" x="0" y="0" width="100" height="50">',
      '  <text id="1:2" name="T" x="4" y="4" width="10" height="5" hidden="true" />',
      '  <rounded-rectangle id="1:3" name="R" x="1" y="1" width="2" height="2" />',
      "</frame>",
    ].join("\n"),
  );
  assert.match(metadataXml(root, { maxDepth: 0 }), /childCount="2" \/>$/);
  assert.match(metadataXml(root, { maxNodes: 2 }), /<!-- truncated: 1 more nodes/);
});
