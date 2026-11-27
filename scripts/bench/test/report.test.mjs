import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';

import { parseClaudeLog } from '../logs.mjs';
import { buildReport, buildSummary, formatDuration } from '../report.mjs';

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
