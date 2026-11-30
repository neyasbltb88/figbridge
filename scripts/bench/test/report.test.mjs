import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { parseClaudeLog } from '../logs.mjs';
import { buildReport, buildSummary, formatDuration } from '../report.mjs';
import { copySource, promptFor, runArgs, safeName, uniquePageName } from '../run.mjs';

const score = {
  score: {
    total: 78.4,
    structure: 58,
    similarity: 68,
    parts: { A: 58, B1: 75, B2: 64, B3: 64, B4: 69 },
  },
  structuralFindings: 1,
  findings: [
    {
      code: 'element_position',
      part: 'B2',
      nodeId: '1:2',
      nodeName: 'Card',
      region: [10, 20, 30, 40],
      expected: 'зазор 8 px',
      actual: 'зазор 20 px',
      why: 'ниже своего места',
      fix: 'поставьте itemSpacing 8',
      cost: 2.4,
    },
  ],
};

function run(overrides = {}) {
  const stats = parseClaudeLog(fs.readFileSync(new URL('./fixtures/claude.jsonl', import.meta.url), 'utf8'));
  return {
    agent: 'claude',
    model: 'sonnet',
    modelShort: 'sonnet',
    effort: 'high',
    threshold: 85,
    source: 'catalog.png',
    name: '2026-11-26-0905-sonnet-high-catalog-t85',
    page: 'Bench 2026-11-26 09:05 · sonnet · catalog · t85',
    startedAt: new Date(2026, 10, 26, 9, 5),
    endedAt: new Date(2026, 10, 26, 9, 22),
    stats,
    score,
    screens: {
      source: 'screens/2026-11-26-0905-sonnet-high-catalog-t85-source.png',
      result: 'screens/2026-11-26-0905-sonnet-high-catalog-t85-result.png',
    },
    status: 'ok',
    ...overrides,
  };
}

test('a run report carries the score, the process, the findings and both screens with captions', () => {
  const text = buildReport(run());
  assert.match(text, /^# Прогон: sonnet · catalog\.png · t85/m);
  assert.match(text, /\*\*total 78\.4 из 100\*\* — порог 85 не достигнут\./);
  assert.match(text, /Структура A: 58 из 70 \(lint_layout 58 из 66\)\./);
  assert.match(text, /Сходство B: 20\.4 из 30 — similarity 68 \(B1 75, B2 64, B3 64, B4 69\)\./);
  assert.match(text, /Проходов `score_layout`: 2 \(71\.2 → 78\.4\)\./);
  assert.match(text, /\| Переделки \| 5 \(повторных правок 3, удалений 1, повторных `create_tree` 1\) \|/);
  assert.match(text, /\| Токены \| вход 22, выход 15865, кэш 439794 \/ 49530 \|/);
  assert.match(text, /\| Стоимость \| \$0\.4008 \|/);
  assert.match(text, /element_position · Card/);
  assert.match(text, /поставьте itemSpacing 8/);
  assert.match(text, /!\[Исходник: catalog\.png\]\(screens\/2026-11-26-0905-sonnet-high-catalog-t85-source\.png\)/);
  assert.match(text, /\*Исходник: catalog\.png\*/);
  assert.match(text, /!\[Результат: total 78\.4, порог 85 не достигнут\]\(screens\/2026-11-26-0905-sonnet-high-catalog-t85-result\.png\)/);
  assert.match(text, /\*Результат: total 78\.4, порог 85 не достигнут\*/);
});

test('a reached threshold says so', () => {
  const reached = { ...score, score: { ...score.score, total: 90.2, structure: 66, similarity: 80.7 } };
  const text = buildReport(run({ score: reached, threshold: 85 }));
  assert.match(text, /порог 85 достигнут\./);
  assert.match(text, /\*Результат: total 90\.2, порог 85 достигнут\*/);
});

test('the summary lists scored and failed runs, and marks an interruption', () => {
  const ok = run();
  const failed = run({
    name: '2026-11-26-0924-sonnet-high-dashboard-t85',
    source: 'dashboard.png',
    status: 'failed',
    error: 'таймаут 60 мин',
    score: undefined,
    stats: undefined,
  });
  const text = buildSummary([ok, failed], { startedAt: new Date(2026, 10, 26, 9, 5), interrupted: true });
  assert.match(text, /^# Бенчмарк вёрстки — 2026-11-26 09:05/m);
  assert.match(text, /Прогонов: 2; оценено: 1; порог достигнут: 0\. Запуск прерван\./);
  assert.match(text, /\| sonnet \| high \| catalog\.png \| 85 \| 78\.4 \| нет \| 2 \| 11 \| 1 \| 22 \/ 15\.9k \|/);
  assert.match(text, /\[отчёт\]\(2026-11-26-0905-sonnet-high-catalog-t85\.md\)/);
  assert.match(text, /\| sonnet \| high \| dashboard\.png \| 85 \| — \| — \| — \| — \| — \| — \| — \| — \| упал: таймаут 60 мин \|/);
});

test('a timed-out agent is named in the report', () => {
  const text = buildReport(run({ timedOut: true }));
  assert.match(text, /- Агент остановлен по таймауту/);
});

test('an agent warning and the pass that reached the threshold are named', () => {
  const stats = { ...run().stats, scores: [{ total: 88 }, { total: 93.3 }, { total: 95 }], scoreCalls: 3 };
  const reached = { ...score, score: { ...score.score, total: 95, structure: 68, similarity: 90 } };
  const text = buildReport(
    run({
      stats,
      score: reached,
      threshold: 90,
      agentWarning: 'агент завершился с кодом 1: provider.transport: Connection lost',
    }),
  );
  assert.match(text, /- Предупреждение: агент завершился с кодом 1: provider\.transport: Connection lost/);
  assert.match(text, /Проходов `score_layout`: 3 \(88 → 93\.3 → 95\); порог 90 достигнут на проходе 2\./);
  const summary = buildSummary([run({ agentWarning: 'x' })], { startedAt: new Date(2026, 10, 26, 9, 5), interrupted: false });
  assert.match(summary, /\| 78\.4 ⚠️ \|/);
});

test('a duration is written in minutes and seconds', () => {
  assert.equal(formatDuration(17 * 60 * 1000 + 4000), '17 мин 4 с');
  assert.equal(formatDuration(4000), '4 с');
});

test('a board HTML run renders the per-frame table, session link and worst frame in the summary', () => {
  const frames = [
    { index: 1, title: '00 — Концепция', score: { total: 97.4, structure: 70, similarity: 91.3 }, structuralFindings: 0 },
    { index: 2, title: '04 — Графика', score: { total: 88.5, structure: 66, similarity: 75, parts: { A: 62, B1: 80, B2: 72, B3: 74, B4: 74 } }, structuralFindings: 1 },
    { index: 3, title: '06 — Маркетинг', score: { total: 95.1, structure: 70, similarity: 83.7 }, structuralFindings: 0 },
  ];
  const worstScore = {
    score: frames[1].score,
    structuralFindings: 1,
    findings: score.findings,
  };
  const board = run({
    source: 'coffe-html/Nitro Coffee.html',
    viewport: '1920x1080',
    threshold: 85,
    score: worstScore,
    frames,
    sessionDir: 'sessions/2026-11-28-0905-kimi-default-Nitro-Coffee-t85/',
    screens: {
      source: 'screens/nitro-source.png',
      result: 'screens/nitro-result.png',
      frame: '04 — Графика',
    },
  });
  const text = buildReport(board);
  assert.match(text, /- Viewport: `1920x1080`/);
  assert.match(text, /- Разбор сессии: \[`sessions\/2026-11-28-0905-kimi-default-Nitro-Coffee-t85\/`\]/);
  assert.match(text, /\*\*total 88\.5 из 100\*\* \(худший кадр: «04 — Графика»\) — порог 85 достигнут\./);
  assert.match(text, /\| 1 \| 00 — Концепция \| 97\.4 \| 70 \| 27\.4 \(91\.3\) \| 0 \| да \|/);
  assert.match(text, /\| 2 \| 04 — Графика \| 88\.5 \| 66 \| 22\.5 \(75\) \| 1 \| да \|/);
  assert.match(text, /Худший кадр: «04 — Графика»\./);
  assert.match(text, /\*Результат \(04 — Графика\): total 88\.5, порог 85 достигнут\*/);

  const summary = buildSummary([board], { startedAt: new Date(2026, 10, 28, 9, 5), interrupted: false });
  assert.match(summary, /\| 88\.5 \(04 — Графика\) \| да \|/);
});

test('HTML prompt, OpenCode args and subfolder copy exclude stale .figma outputs', (t) => {
  const htmlPrompt = promptFor(
    { source: 'coffe-html/Nitro Coffee.html', isHtml: true, viewport: '1920x1080', threshold: 85 },
    'Bench page',
  );
  assert.match(htmlPrompt, /Сверстай макет в Figma из файла coffe-html\/Nitro Coffee\.html \(лежит в текущей папке\)\./);
  assert.match(htmlPrompt, /Размер слайда \(viewport\): 1920x1080\./);

  const ocHtml = runArgs(
    { agent: 'opencode', model: 'moonshot/kimi', isHtml: true },
    htmlPrompt,
    'coffe-html/Nitro Coffee.html',
  );
  assert.ok(!ocHtml.args.includes('--file'), 'OpenCode HTML run must not inline the HTML via --file');
  const ocPng = runArgs(
    { agent: 'opencode', model: 'moonshot/kimi', isHtml: false },
    'prompt',
    'catalog.png',
  );
  assert.ok(ocPng.args.includes('--file'));

  const repoRoot = fileURLToPath(new URL('../../../', import.meta.url));
  const tmpBase = path.join(repoRoot, '.claude', 'tmp');
  fs.mkdirSync(tmpBase, { recursive: true });
  const root = fs.mkdtempSync(path.join(tmpBase, 'bench-copy-'));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  const sources = path.join(root, 'sources');
  const work = path.join(root, 'work');
  fs.mkdirSync(path.join(sources, 'coffe-html', 'Nitro Coffee.figma'), { recursive: true });
  fs.mkdirSync(path.join(sources, 'coffe-html', 'assets'), { recursive: true });
  fs.writeFileSync(path.join(sources, 'coffe-html', 'Nitro Coffee.html'), '<h1>ok</h1>');
  fs.writeFileSync(path.join(sources, 'coffe-html', 'assets', 'logo.svg'), '<svg/>');
  fs.writeFileSync(path.join(sources, 'coffe-html', 'Nitro Coffee.figma', 'summary.json'), '{}');

  const copied = copySource(
    {
      source: 'coffe-html/Nitro Coffee.html',
      sourcePath: path.join(sources, 'coffe-html', 'Nitro Coffee.html'),
      sourceSubdir: 'coffe-html',
    },
    work,
    sources,
  );
  assert.equal(copied.sourceFile, 'coffe-html/Nitro Coffee.html');
  assert.ok(fs.existsSync(path.join(work, 'coffe-html', 'Nitro Coffee.html')));
  assert.ok(fs.existsSync(path.join(work, 'coffe-html', 'assets', 'logo.svg')));
  assert.ok(!fs.existsSync(path.join(work, 'coffe-html', 'Nitro Coffee.figma')));
});

test('board report does not claim threshold reached on pass 1 when worst frame is below threshold', () => {
  const frames = [
    { index: 1, title: '00 — Концепция', score: { total: 97.4, structure: 70, similarity: 91.3 }, structuralFindings: 0 },
    { index: 2, title: '04 — Графика', score: { total: 80.0, structure: 62, similarity: 60 }, structuralFindings: 1 },
  ];
  const stats = { ...run().stats, scores: [{ total: 97.4 }, { total: 80.0 }], scoreCalls: 2 };
  const text = buildReport(
    run({
      source: 'coffe-html/Nitro Coffee.html',
      threshold: 85,
      stats,
      score: { score: frames[1].score, structuralFindings: 1, findings: [] },
      frames,
      screens: { source: 'screens/s.png', result: 'screens/r.png', frame: '04 — Графика' },
    }),
  );
  assert.match(text, /\*\*total 80 из 100\*\* \(худший кадр: «04 — Графика»\) — порог 85 не достигнут\./);
  assert.match(text, /Оценок `score_layout` в журнале: 2 \(97\.4 → 80\)\./);
  assert.doesNotMatch(text, /достигнут на проходе/);
});

test('safeName checks sessions and workDir collisions and uniquePageName carries the suffix', (t) => {
  const repoRoot = fileURLToPath(new URL('../../../', import.meta.url));
  const tmpBase = path.join(repoRoot, '.claude', 'tmp');
  fs.mkdirSync(tmpBase, { recursive: true });
  const root = fs.mkdtempSync(path.join(tmpBase, 'bench-safename-'));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  const resultsDir = path.join(root, 'results');
  const sessionsDir = path.join(root, 'sessions');
  const workRoot = path.join(root, 'work');
  fs.mkdirSync(path.join(sessionsDir, '2026-11-29-2316-sonnet-medium-catalog-t85'), { recursive: true });
  fs.mkdirSync(path.join(workRoot, '2026-11-29-2316-sonnet-medium-catalog-t85-2'), { recursive: true });
  fs.mkdirSync(resultsDir, { recursive: true });

  const base = '2026-11-29-2316-sonnet-medium-catalog-t85';
  const next = safeName(base, { resultsDir, sessionsDir, workRoot });
  assert.equal(next, `${base}-3`);
  assert.equal(uniquePageName('Bench · catalog · t85', base, base), 'Bench · catalog · t85');
  assert.equal(uniquePageName('Bench · catalog · t85', base, next), 'Bench · catalog · t85 (3)');
});
