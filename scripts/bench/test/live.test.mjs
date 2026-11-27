import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { formatElapsed, JournalTail, RunProgress } from '../live.mjs';

const repoRoot = fileURLToPath(new URL('../../../', import.meta.url));
const tmpBase = path.join(repoRoot, '.claude', 'tmp');

function testDir(name) {
  fs.mkdirSync(tmpBase, { recursive: true });
  return fs.mkdtempSync(path.join(tmpBase, name));
}

function fixture(name) {
  return fs.readFileSync(new URL(`./fixtures/${name}`, import.meta.url), 'utf8');
}

function fakeOut() {
  return { isTTY: true, columns: 120, buf: '', write(s) { this.buf += s; } };
}

test('elapsed time is mm:ss and grows to h:mm:ss', () => {
  assert.equal(formatElapsed(0), '00:00');
  assert.equal(formatElapsed(65_000), '01:05');
  assert.equal(formatElapsed(3_723_000), '1:02:03');
});

test('only the running step carries ⌛; pending steps stay quiet', () => {
  let now = 0;
  const out = fakeOut();
  const progress = new RunProgress({
    agent: 'opencode (max)',
    model: 'opencode-go/deepseek-v4.1-flash',
    source: 'dashboard.png',
    threshold: 98,
    page: 'Bench test',
    startedAt: 0,
    out,
    now: () => now,
  });
  progress.set('prepare', 'running');
  progress.start();
  now = 65_000;
  progress.set('prepare', 'done', 'папка, исходник, mcp.json');
  progress.set('agent', 'running');
  progress.live({ activity: 'use_figma → inspect_image', calls: 12, score: 96.9 });

  const lines = progress.snapshot();
  assert.match(lines[0], /⏱ 01:05 · агент · use_figma → inspect_image · 12 вызовов · score 96\.9 < 98/);
  assert.equal(lines[1], '  ✅ Подготовка — папка, исходник, mcp.json');
  assert.equal(lines[2], '  ⌛ Агент');
  for (const line of lines.slice(3)) assert.match(line, /^  · /, `pending line: ${line}`);
  assert.match(out.buf, /\x1b\[/);
  progress.finish();
});

test('a finished run shows ✅, warnings, failures and skipped steps', () => {
  let now = 0;
  const progress = new RunProgress({
    agent: 'claude',
    model: 'sonnet',
    source: 'catalog.png',
    threshold: 85,
    page: 'Bench test',
    startedAt: 0,
    out: fakeOut(),
    now: () => now,
  });
  progress.set('prepare', 'running');
  progress.start();
  now = 1000;
  progress.set('prepare', 'done', 'папка');
  progress.set('agent', 'warn', 'таймаут 60 мин — оцениваю что успел');
  progress.set('score', 'done', 'total 78.4');
  progress.set('report', 'done', 'отчёт, скрины, runs.jsonl');
  progress.set('result', 'warn', 'total 78.4, порог 85 не достигнут');

  const lines = progress.snapshot();
  assert.equal(lines[1], '  ✅ Подготовка — папка');
  assert.equal(lines[2], '  ⚠️ Агент — таймаут 60 мин — оцениваю что успел');
  assert.equal(lines[3], '  ✅ Оценка — total 78.4');
  assert.equal(lines[4], '  ✅ Отчёт — отчёт, скрины, runs.jsonl');
  assert.equal(lines[5], '  ⚠️ Итог — total 78.4, порог 85 не достигнут');
  assert.match(lines[0], /· остановлен$/);
  progress.finish();

  const failed = new RunProgress({ agent: 'opencode', model: 'x', source: 'y.png', threshold: 85, page: 'p', startedAt: 0, out: fakeOut(), now: () => 0 });
  failed.set('prepare', 'running');
  failed.start();
  failed.set('prepare', 'done', 'папка');
  failed.set('agent', 'fail', 'код 1');
  failed.skip('score');
  failed.skip('report');
  failed.set('result', 'fail', 'не оценён');
  const failLines = failed.snapshot();
  assert.equal(failLines[2], '  ❌ Агент — код 1');
  assert.equal(failLines[3], '  · Оценка — пропущено');
  assert.equal(failLines[4], '  · Отчёт — пропущено');
  assert.equal(failLines[5], '  ❌ Итог — не оценён');
  failed.finish();
});

test('JournalTail follows an opencode journal as it grows', (t) => {
  const dir = testDir('bench-live-');
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  const file = path.join(dir, 'log.jsonl');
  const lines = fixture('opencode.jsonl').split('\n').filter(Boolean);
  fs.writeFileSync(file, `${lines.slice(0, 4).join('\n')}\n`);
  const tail = new JournalTail({ file, agent: 'opencode' });
  let live = tail.poll();
  assert.equal(live.calls, 3, 'create_page, create_tree and the first update_node');
  assert.equal(live.activity, 'update_node');

  fs.appendFileSync(file, `${lines.slice(4).join('\n')}\n`);
  live = tail.poll();
  assert.equal(live.calls, 10);
  assert.equal(live.score, 70.1);
  assert.match(live.activity, /пишет: Готово/);
});

test('JournalTail follows a claude journal', (t) => {
  const dir = testDir('bench-live-');
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  const file = path.join(dir, 'log.jsonl');
  fs.writeFileSync(file, fixture('claude.jsonl'));
  const tail = new JournalTail({ file, agent: 'claude' });
  const live = tail.poll();
  assert.equal(live.calls, 11);
  assert.equal(live.score, 78.4);
  assert.equal(live.activity, 'завершил');
});
