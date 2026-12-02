import { test } from "node:test";
import assert from "node:assert/strict";
import { CallQueue, CallLog, RECENT_CALLS, STOPPED_MESSAGE, ABANDONED_MESSAGE } from "../src/queue.ts";

const clock = () => {
  let t = 1000;
  return { now: () => t, advance: (ms: number) => (t += ms) };
};

const deferred = <T = unknown>() => {
  let resolve: (v: T) => void;
  const promise = new Promise<T>((r) => (resolve = r));
  return { promise, resolve };
};

const tick = () => new Promise((r) => setImmediate(r));

test("CallQueue runs calls one at a time in order", async () => {
  const q = new CallQueue();
  const first = deferred<string>();
  const order: string[] = [];
  const a = q.run({ type: "a", requestId: "1" }, async () => {
    order.push("a start");
    const v = await first.promise;
    order.push("a end");
    return v;
  });
  const b = q.run({ type: "b", requestId: "2" }, async () => {
    order.push("b");
    return "b";
  });
  await tick();
  assert.deepEqual(order, ["a start"]);
  assert.equal(q.snapshot().current.type, "a");
  assert.equal(q.snapshot().waiting, 1);
  first.resolve("a");
  assert.equal(await a, "a");
  assert.equal(await b, "b");
  assert.deepEqual(order, ["a start", "a end", "b"]);
  await tick();
  assert.equal(q.snapshot().current, null);
});

test("CallQueue passes a failed job's error and goes on", async () => {
  const q = new CallQueue();
  const a = q.run({ type: "a", requestId: "1" }, async () => {
    throw new Error("boom");
  });
  const b = q.run({ type: "b", requestId: "2" }, async () => "ok");
  await assert.rejects(a, /boom/);
  assert.equal(await b, "ok");
});

test("CallQueue refuses a call while the current one has outlived its timeout", async () => {
  const c = clock();
  const q = new CallQueue({ now: c.now });
  const stuckCall = q.run({ type: "use_figma", requestId: "1", timeoutMs: 5000 }, () => new Promise(() => {}));
  await tick();
  c.advance(4000);
  assert.equal(q.isStuck(), false);
  const queued = q.run({ type: "update_node", requestId: "2", timeoutMs: 30000 }, async () => "late");
  c.advance(2000);
  assert.equal(q.isStuck(), true);
  assert.equal(q.snapshot().stuck, true);
  await assert.rejects(
    q.run({ type: "update_node", requestId: "3" }, async () => "never"),
    /still busy with use_figma, which has run for 6s and has gone past its 5s timeout/,
  );
  // Stop fails the stuck call at once and cancels the one that waited behind it.
  q.reset();
  await assert.rejects(stuckCall, (err: Error) => err.message === ABANDONED_MESSAGE);
  await assert.rejects(queued, (err: Error) => err.message === STOPPED_MESSAGE);
  assert.equal(q.snapshot().current, null);
  assert.equal(await q.run({ type: "update_node", requestId: "4" }, async () => "ok"), "ok");
});

test("CallQueue counts a progress update as life, as the server does", async () => {
  const c = clock();
  const q = new CallQueue({ now: c.now });
  q.run({ type: "create_tree", requestId: "1", timeoutMs: 30000 }, () => new Promise(() => {}));
  await tick();
  c.advance(29000);
  q.touch("1", 60000);
  q.touch("other", 0);
  c.advance(59000);
  assert.equal(q.isStuck(), false);
  c.advance(2000);
  assert.equal(q.isStuck(), true);
});

test("CallQueue without a timeout is never stuck", async () => {
  const c = clock();
  const q = new CallQueue({ now: c.now });
  q.run({ type: "a", requestId: "1" }, () => new Promise(() => {}));
  await tick();
  c.advance(10 * 60 * 1000);
  assert.equal(q.isStuck(), false);
});

test("CallQueue ignores the end of a call abandoned by reset", async () => {
  const q = new CallQueue();
  const stuck = deferred();
  q.run({ type: "a", requestId: "1" }, () => stuck.promise).catch(() => {});
  await tick();
  q.reset();
  const next = deferred();
  const b = q.run({ type: "b", requestId: "2" }, () => next.promise);
  await tick();
  stuck.resolve(undefined);
  await tick();
  // b is still the current call: the abandoned one ending did not start anything new.
  assert.equal(q.snapshot().current.type, "b");
  next.resolve("b");
  assert.equal(await b, "b");
});

test("CallQueue reports changes", async () => {
  let changes = 0;
  const q = new CallQueue({ onChange: () => changes++ });
  await q.run({ type: "a", requestId: "1" }, async () => 1);
  await tick();
  assert.ok(changes >= 2);
});

test("CallLog keeps the last calls with durations and errors", () => {
  const c = clock();
  const log = new CallLog(c.now);
  for (let i = 0; i < RECENT_CALLS + 2; i++) {
    log.begin({ type: `t${i}`, requestId: `${i}` });
    c.advance(100 * (i + 1));
    log.end(`${i}`, i === RECENT_CALLS + 1 ? "failed" : undefined);
  }
  const recent = log.recent();
  assert.equal(recent.length, RECENT_CALLS);
  assert.deepEqual(recent[0], { type: `t${RECENT_CALLS + 1}`, requestId: `${RECENT_CALLS + 1}`, durationMs: 700, ok: false, error: "failed" });
  assert.equal(recent[1].ok, true);
  assert.equal(recent[RECENT_CALLS - 1].type, "t2");
});

test("CallLog names the oldest call in flight", () => {
  const c = clock();
  const log = new CallLog(c.now);
  assert.equal(log.oldest(), null);
  log.begin({ type: "get_screenshot", requestId: "1" });
  c.advance(50);
  log.begin({ type: "get_metadata", requestId: "2" });
  assert.equal(log.oldest().type, "get_screenshot");
  log.end("1");
  assert.equal(log.oldest().type, "get_metadata");
});
