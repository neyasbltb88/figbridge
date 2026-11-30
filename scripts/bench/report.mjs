// Writes a run's report and the launch summary in Russian.

import { reworkTotal } from './logs.mjs';

function fmt(v, digits = 1) {
  if (typeof v !== 'number' || !Number.isFinite(v)) return '—';
  const rounded = Math.round(v * 10 ** digits) / 10 ** digits;
  return String(rounded);
}

function int(v) {
  return typeof v === 'number' && Number.isFinite(v) ? String(Math.round(v)) : '—';
}

export function formatDuration(ms) {
  if (typeof ms !== 'number' || !Number.isFinite(ms)) return '—';
  const sec = Math.round(ms / 1000);
  const min = Math.floor(sec / 60);
  const rest = sec % 60;
  return min > 0 ? `${min} мин ${rest} с` : `${rest} с`;
}

function compactTokens(tokens) {
  const k = (n) => {
    if (typeof n !== 'number' || !n) return '0';
    return n >= 1000 ? `${Math.round(n / 100) / 10}k` : String(n);
  };
 return `${k(tokens.input)} / ${k(tokens.output)}`;
}

function costText(cost) {
  return typeof cost === 'number' && Number.isFinite(cost) ? `$${cost.toFixed(4)}` : '—';
}

function cell(text) {
  return String(text).replace(/\|/g, '\\|');
}

function scoreOf(report) {
  return report && report.score && typeof report.score === 'object' ? report.score : report || {};
}

export function worstFrame(frames) {
  if (!Array.isArray(frames) || frames.length === 0) return null;
  return frames.reduce((worst, frame) => {
    const a = scoreOf(worst);
    const b = scoreOf(frame);
    if ((b.total ?? Infinity) < (a.total ?? Infinity)) return frame;
    if (b.total === a.total && (b.similarity ?? Infinity) < (a.similarity ?? Infinity)) return frame;
    return worst;
  });
}

function scoreLine(report, threshold, worstTitle = '') {
  const score = scoreOf(report);
  const achieved = score.total >= threshold;
  const bPoints = (score.similarity ?? 0) * 0.3;
  const parts = score.parts || {};
  const bParts = ['B1', 'B2', 'B3', 'B4']
    .filter((code) => typeof parts[code] === 'number')
    .map((code) => `${code} ${fmt(parts[code])}`)
    .join(', ');
  const worstNote = worstTitle ? ` (худший кадр: «${worstTitle}»)` : '';
  return [
    `**total ${fmt(score.total)} из 100**${worstNote} — порог ${fmt(threshold)} ${achieved ? 'достигнут' : 'не достигнут'}.`,
    '',
    `- Структура A: ${fmt(score.structure)} из 70 (lint_layout ${fmt(parts.A)} из 66).`,
    `- Сходство B: ${fmt(bPoints)} из 30 — similarity ${fmt(score.similarity)}${bParts ? ` (${bParts})` : ''}.`,
  ].join('\n');
}

function framesTable(frames, threshold) {
  const rows = frames.map((frame, index) => {
    const s = scoreOf(frame);
    const bPoints = (s.similarity ?? 0) * 0.3;
    const reached = typeof threshold === 'number' ? (s.total >= threshold ? 'да' : 'нет') : '—';
    const structural = typeof frame.structuralFindings === 'number' ? String(frame.structuralFindings) : '—';
    return `| ${frame.index ?? index + 1} | ${cell(frame.title)} | ${fmt(s.total)} | ${fmt(s.structure)} | ${fmt(bPoints)} (${fmt(s.similarity)}) | ${structural} | ${reached} |`;
  });
  return [
    '| # | Кадр | total | Структура A | Сходство B (similarity) | Находки A | Порог |',
    '|---|---|---|---|---|---|---|',
    ...rows,
  ].join('\n');
}

function passesLine(stats, threshold, { hasFrames = false } = {}) {
  const passes = stats.scores || [];
  const label = hasFrames ? 'Оценок `score_layout` в журнале' : 'Проходов `score_layout`';
  if (passes.length === 0) {
    return `${label}: ${stats.scoreCalls || 0}; баллов в журнале нет.`;
  }
  const values = passes.map((s) => fmt(s.total)).join(' → ');
  if (hasFrames) {
    return `${label}: ${Math.max(stats.scoreCalls || 0, passes.length)} (${values}).`;
  }
  const reachedAt = passes.findIndex((s) => typeof threshold === 'number' && s.total >= threshold);
  const note = reachedAt >= 0 ? `; порог ${fmt(threshold)} достигнут на проходе ${reachedAt + 1}` : '';
  return `${label}: ${Math.max(stats.scoreCalls || 0, passes.length)} (${values})${note}.`;
}

function findingsSection(score) {
  const structural = score.structuralFindings;
  const findings = Array.isArray(score.findings) ? score.findings : [];
  const omitted = score.findingsOmitted;
  const head = [];
  if (typeof structural === 'number') head.push(`Структурных находок \`lint_layout\`: ${structural}.`);
  if (omitted) head.push(`Показаны первые ${findings.length} находок сравнения, ещё ${omitted} опущено.`);
  if (findings.length === 0) {
    head.push('Находок сравнения нет.');
    return head.join('\n\n');
  }
  const rows = findings
    .slice(0, 15)
    .map((f) => {
      const where = [f.code, f.nodeName || f.nodeId].filter(Boolean).join(' · ');
      return `| ${cell(where)} | ${cell(f.expected || '—')} | ${cell(f.actual || '—')} | ${cell(f.fix || f.why || '—')} | ${fmt(f.cost)} |`;
    })
    .join('\n');
  return `${head.join('\n\n')}${head.length ? '\n\n' : ''}| Что | Ожидалось | Факт | Как исправить | Цена |\n|---|---|---|---|---|\n${rows}`;
}

// buildReport renders one scored run.
// run: config fields, startedAt, endedAt, page, name, stats, score, screens { source, result }.
export function buildReport(run) {
  const started = run.startedAt;
  const lines = [
    `# Прогон: ${run.modelShort} · ${run.source} · t${run.threshold}`,
    '',
    `- Агент: \`${run.agent}\``,
    `- Модель: \`${run.model}\``,
  ];
  const effort = run.effortResolved || run.effort;
  if (effort) lines.push(`- Effort: \`${effort}\``);
  const hasFrames = Array.isArray(run.frames) && run.frames.length > 0;
  const worst = hasFrames ? worstFrame(run.frames) : null;
  lines.push(
    `- Порог \`score_layout\`: ${run.threshold}`,
    `- Исходник: \`${run.source}\` (отчёт \`${run.name}\`)`,
    ...(run.viewport ? [`- Viewport: \`${run.viewport}\``] : []),
    `- Страница: «${run.page}»`,
    `- Начат: ${dateText(started)}`,
    `- Длительность: ${formatDuration(run.endedAt - started)}`,
    ...(run.sessionDir
      ? [`- Разбор сессии: [\`${run.sessionDir}\`](${run.sessionDir}) ([\`analysis.txt\`](${run.sessionDir}analysis.txt), [\`dump.txt\`](${run.sessionDir}dump.txt))`]
      : run.sessionWarning
        ? [`- Разбор сессии: ⚠️ ${run.sessionWarning}`]
        : []),
    ...(run.timedOut ? [`- Агент остановлен по таймауту`] : []),
    ...(run.agentWarning ? [`- Предупреждение: ${run.agentWarning}`] : []),
    '',
    '## Итог',
    '',
    scoreLine(run.score, run.threshold, worst ? worst.title : ''),
    ...(hasFrames ? ['', framesTable(run.frames, run.threshold)] : []),
    '',
    passesLine(run.stats, run.threshold, { hasFrames }),
    '',
    '## Процесс',
    '',
    '| | |',
    '|---|---|',
    `| Время | ${formatDuration(run.endedAt - started)} |`,
    `| Вызовы MCP | ${run.stats.mcpCalls} |`,
    `| Прочие вызовы | ${run.stats.otherCalls} |`,
    `| Ошибки | ${run.stats.errors.length} |`,
    `| Переделки | ${reworkTotal(run.stats)} (повторных правок ${run.stats.reworks.repeatedMutations}, удалений ${run.stats.reworks.deletes}, повторных \`create_tree\` ${run.stats.reworks.createTreeRetries}) |`,
    `| Токены | вход ${int(run.stats.tokens.input)}, выход ${int(run.stats.tokens.output)}, кэш ${int(run.stats.tokens.cacheRead)} / ${int(run.stats.tokens.cacheWrite)} |`,
    `| Стоимость | ${costText(run.stats.cost)} |`,
    `| Ходы | ${run.stats.turns == null ? '—' : run.stats.turns} |`,
    `| Вызовы \`lint_layout\` | ${run.stats.lintCalls} |`,
  );
  if (run.stats.errors.length > 0) {
    const rows = run.stats.errors
      .slice(0, 10)
      .map((e) => `| ${cell(e.tool)} | ${cell(e.text.replace(/\s+/g, ' '))} |`)
      .join('\n');
    lines.push('', 'Ошибки:', '', '| Инструмент | Текст |', '|---|---|', rows);
  }
  lines.push(
    '',
    '## Находки `score.json`',
    '',
    ...(worst ? [`Худший кадр: «${worst.title}».`, ''] : []),
    findingsSection(run.score),
  );
  lines.push('', '## Ответ модели', '');
  const final = String(run.stats.final || '').trim();
  const total = fmt(scoreOf(run.score).total);
  const reached = scoreOf(run.score).total >= run.threshold;
  lines.push(
    final
      ? final
          .slice(0, 2000)
          .split('\n')
          .map((line) => `> ${line}`)
          .join('\n')
      : '—',
  );
  const frameTag = run.screens && run.screens.frame ? ` (${run.screens.frame})` : '';
  const sourceCaption = `Исходник: ${run.source}${frameTag}`;
  const resultCaption = `Результат${frameTag}: total ${total}, порог ${fmt(run.threshold)} ${reached ? 'достигнут' : 'не достигнут'}`;
  lines.push(
    '',
    `![${sourceCaption}](${run.screens.source})`,
    '',
    `*${sourceCaption}*`,
    '',
    `![${resultCaption}](${run.screens.result})`,
    '',
    `*${resultCaption}*`,
    '',
  );
  return lines.join('\n');
}

function summaryRow(run) {
  const cells = [
    run.modelShort,
    run.effortResolved || run.effort || '—',
    run.source,
    run.threshold,
  ];
  if (run.status === 'ok') {
    const score = scoreOf(run.score);
    const worst = Array.isArray(run.frames) && run.frames.length > 0 ? worstFrame(run.frames) : null;
    const worstNote = worst ? ` (${worst.title})` : '';
    cells.push(
      `${fmt(score.total)}${worstNote}${run.agentWarning ? ' ⚠️' : ''}`,
      score.total >= run.threshold ? 'да' : 'нет',
      run.stats.scores.length || run.stats.scoreCalls || 0,
      run.stats.mcpCalls,
      run.stats.errors.length,
      compactTokens(run.stats.tokens),
      formatDuration(run.endedAt - run.startedAt),
      costText(run.stats.cost),
      `[отчёт](${run.name}.md)`,
    );
  } else if (run.status === 'interrupted') {
    cells.push('—', '—', '—', '—', '—', '—', '—', '—', 'прерван');
  } else {
    const why = String(run.error || 'не до оценён').replace(/\s+/g, ' ').slice(0, 120);
    cells.push('—', '—', '—', '—', '—', '—', '—', '—', `упал: ${why}`);
  }
  return `| ${cells.map(cell).join(' | ')} |`;
}

// buildSummary renders the table of one launch.
// runs: entries as built by run.mjs; startedAt: the launch's start; interrupted: Ctrl+C happened.
export function buildSummary(runs, { startedAt, interrupted }) {
  const ok = runs.filter((r) => r.status === 'ok');
  const achieved = ok.filter((r) => scoreOf(r.score).total >= r.threshold);
  const lines = [
    `# Бенчмарк вёрстки — ${dateText(startedAt)}`,
    '',
    `Прогонов: ${runs.length}; оценено: ${ok.length}; порог достигнут: ${achieved.length}.${interrupted ? ' Запуск прерван.' : ''}`,
    '',
    '| Модель | Effort | Исходник | Порог | total | Достигнут | Проходы | Вызовы | Ошибки | Токены | Время | Стоимость | Отчёт |',
    '|---|---|---|---|---|---|---|---|---|---|---|---|---|',
    ...runs.map(summaryRow),
    '',
  ];
  return lines.join('\n');
}

export function dateText(date) {
  const pad = (n) => String(n).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}
