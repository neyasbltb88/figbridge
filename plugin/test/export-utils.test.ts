import { test } from "node:test";
import assert from "node:assert/strict";
import { screenshotScale } from "../src/export-utils.ts";

test("screenshotScale without a scale fits the long side, at most 2x", () => {
  assert.deepEqual(screenshotScale(1440, 6000, undefined, 1600, 7680), { scale: 1600 / 6000, scaledDown: false });
  assert.deepEqual(screenshotScale(6000, 1440, undefined, 1600, 7680), { scale: 1600 / 6000, scaledDown: false });
  assert.deepEqual(screenshotScale(320, 200, undefined, 1600, 7680), { scale: 2, scaledDown: false });
  assert.deepEqual(screenshotScale(800, 100, undefined, 1600, 7680), { scale: 2, scaledDown: false });
});

test("screenshotScale keeps an asked scale under the cap and lowers it past", () => {
  assert.deepEqual(screenshotScale(1440, 900, 4, 1600, 7680), { scale: 4, scaledDown: false });
  assert.deepEqual(screenshotScale(1440, 6000, 4, 1600, 7680), { scale: 7680 / 6000, scaledDown: true });
  assert.deepEqual(screenshotScale(1920, 1080, 4, 1600, 7680), { scale: 4, scaledDown: false });
});

test("screenshotScale without limits keeps the old behaviour", () => {
  assert.deepEqual(screenshotScale(1440, 6000, undefined, 0, 0), { scale: 2, scaledDown: false });
  assert.deepEqual(screenshotScale(1440, 6000, 4, 0, 0), { scale: 4, scaledDown: false });
  assert.deepEqual(screenshotScale(0, 0, undefined, 1600, 7680), { scale: 2, scaledDown: false });
});
