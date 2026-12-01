import { test } from "node:test";
import assert from "node:assert/strict";
import { EXPECTED_LINES_KEY, lineHeightPx, countTextLines, nodeLineCount, checkExpectedLines } from "../src/text-lines.ts";

test("lineHeightPx handles PIXELS, PERCENT, AUTO and symbols", () => {
  assert.equal(lineHeightPx({ unit: "PIXELS", value: 24 }, 16), 24);
  assert.equal(lineHeightPx({ unit: "PERCENT", value: 150 }, 16), 24);
  assert.equal(lineHeightPx({ unit: "AUTO" }, 20), 24);
  assert.equal(lineHeightPx(null, 20), 24);
  assert.equal(lineHeightPx(Symbol("mixed"), 20), 24);
});

test("countTextLines rounds height / lineHeight and guards invalid inputs", () => {
  assert.equal(countTextLines(40, 20), 2);
  assert.equal(countTextLines(21.4, 20), 1);
  assert.equal(countTextLines(38.5, 20), 2);
  assert.equal(countTextLines(5, 20), 1);
  assert.equal(countTextLines(0, 20), 0);
  assert.equal(countTextLines(40, 0), 0);
});

test("nodeLineCount reads regular and symbol-ranged text nodes", () => {
  assert.equal(nodeLineCount({ height: 48, fontSize: 20, lineHeight: { unit: "AUTO" } }), 2);
  assert.equal(
    nodeLineCount({
      height: 60,
      characters: "hello",
      fontSize: Symbol("mixed"),
      lineHeight: Symbol("mixed"),
      getRangeFontSize: () => 20,
      getRangeLineHeight: () => ({ unit: "PIXELS", value: 30 }),
    }),
    2,
  );
});

test("checkExpectedLines stores h2t.lines and warns on mismatch", () => {
  const data = new Map<string, string>();
  const makeNode = (id: string, name: string, height: number) => ({
    id,
    name,
    type: "TEXT",
    height,
    fontSize: 16,
    lineHeight: { unit: "PIXELS", value: 20 },
    setPluginData: (k: string, v: string) => data.set(`${id}:${k}`, v),
  });
  const ok = makeNode("1:1", "Match", 40);
  const fewer = makeNode("1:2", "Шесть чашек", 20);
  const more = makeNode("1:3", "Wrapped", 60);

  const warnings = checkExpectedLines([
    { node: { node: ok }, lines: 2 },
    { node: { node: fewer }, lines: 2 },
    { node: { node: more }, lines: 2 },
  ]);

  assert.equal(data.get(`1:1:${EXPECTED_LINES_KEY}`), "2");
  assert.equal(data.get(`1:2:${EXPECTED_LINES_KEY}`), "2");
  assert.equal(data.get(`1:3:${EXPECTED_LINES_KEY}`), "2");
  assert.deepEqual(warnings, [
    '"Шесть чашек" (1:2): 1 line in Figma, 2 in the browser — font or width differs',
    '"Wrapped" (1:3): 3 lines in Figma, 2 in the browser — font or width differs',
  ]);
});
