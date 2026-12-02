import { test } from "node:test";
import assert from "node:assert/strict";
import { beginProgress, endProgress, tickProgress, PROGRESS_INTERVAL_MS } from "../src/progress.ts";

const setup = () => {
  let t = 0;
  const posted: any[] = [];
  beginProgress("req-1", (m) => posted.push(m), () => t);
  return { posted, advance: (ms: number) => (t += ms) };
};

test("tickProgress posts at most once per interval", () => {
  const { posted, advance } = setup();
  assert.equal(tickProgress(10, "built 10"), false);
  advance(PROGRESS_INTERVAL_MS);
  assert.equal(tickProgress(20, "built 20", 200), true);
  assert.deepEqual(posted, [{ type: "progress_update", requestId: "req-1", progress: 10, message: "built 20" }]);
  advance(PROGRESS_INTERVAL_MS - 1);
  assert.equal(tickProgress(30, "built 30"), false);
  advance(1);
  assert.equal(tickProgress(30, "built 30"), true);
  assert.equal(posted.length, 2);
  assert.equal(posted[1].progress, 1);
  endProgress("req-1");
});

test("tickProgress stays quiet while the count does not grow", () => {
  const { posted, advance } = setup();
  advance(PROGRESS_INTERVAL_MS);
  assert.equal(tickProgress(5, "built 5"), true);
  advance(PROGRESS_INTERVAL_MS * 10);
  assert.equal(tickProgress(5, "built 5"), false);
  assert.equal(posted.length, 1);
  endProgress();
});

test("tickProgress keeps progress below 100 and does nothing without a request", () => {
  const { posted, advance } = setup();
  advance(PROGRESS_INTERVAL_MS);
  tickProgress(200, "all built", 200);
  assert.equal(posted[0].progress, 99);
  endProgress("req-1");
  advance(PROGRESS_INTERVAL_MS);
  assert.equal(tickProgress(300, "after end"), false);
});

test("endProgress of another request leaves the current one", () => {
  const { posted, advance } = setup();
  endProgress("req-0");
  advance(PROGRESS_INTERVAL_MS);
  assert.equal(tickProgress(1, "still going"), true);
  assert.equal(posted.length, 1);
  endProgress();
});
