import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { ConfigError, loadConfig, pageName, reportName, selectRecord } from '../config.mjs';

const repoRoot = fileURLToPath(new URL('../../../', import.meta.url));
const tmpBase = path.join(repoRoot, '.claude', 'tmp');

function workspace(t) {
  fs.mkdirSync(tmpBase, { recursive: true });
  const root = fs.mkdtempSync(path.join(tmpBase, 'bench-config-'));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  fs.mkdirSync(path.join(root, 'benchmark', 'sources'), { recursive: true });
  for (const name of ['catalog.png', 'dashboard.png', 'landing-bank.png']) {
    fs.writeFileSync(path.join(root, 'benchmark', 'sources', name), 'png');
  }
  return root;
}

function writeConfig(root, config) {
  const file = path.join(root, 'benchmark', 'config.json');
  fs.writeFileSync(file, JSON.stringify(config));
  return file;
}

function writeSettings(root, settings) {
  const file = path.join(root, 'settings.json');
  fs.writeFileSync(file, JSON.stringify(settings));
  return file;
}

const example = {
  defaults: { threshold: 85, timeoutMin: 60 },
  runs: [
    { agent: 'claude', model: 'sonnet', effort: 'high', threshold: 90, source: ['catalog.png', 'dashboard.png'] },
    { agent: 'opencode', model: 'deepseek/deepseek-v4.1-flash', effort: 'high', source: 'landing-bank.png' },
  ],
};

test('one record with two sources expands into two runs', (t) => {
  const root = workspace(t);
  const config = loadConfig({ configPath: writeConfig(root, example), repoRoot: root });
  assert.equal(config.runs.length, 3);
  const [catalog, dashboard, landing] = config.runs;
  assert.equal(catalog.record, 1);
  assert.equal(catalog.source, 'catalog.png');
  assert.equal(catalog.threshold, 90);
  assert.equal(dashboard.source, 'dashboard.png');
  assert.equal(dashboard.threshold, 90);
  assert.equal(landing.record, 2);
  assert.equal(landing.threshold, 85, 'defaults fill the missing threshold');
  assert.equal(landing.timeoutMin, 60);
  assert.equal(landing.modelShort, 'deepseek-v4.1-flash');
});

test('report and page names follow the agreed shape', (t) => {
  const root = workspace(t);
  const { runs } = loadConfig({ configPath: writeConfig(root, example), repoRoot: root });
  const when = new Date(2026, 10, 26, 9, 5);
  assert.equal(reportName(runs[0], when), '2026-11-26-0905-sonnet-high-catalog-t90');
  assert.equal(reportName(runs[2], when), '2026-11-26-0905-deepseek-v4.1-flash-high-landing-bank-t85');
  assert.equal(pageName(runs[0], when), 'Bench 2026-11-26 09:05 · sonnet · high · catalog · t90');
  assert.equal(pageName(runs[2], when), 'Bench 2026-11-26 09:05 · deepseek-v4.1-flash · high · landing-bank · t85');
});

test('a missing effort is resolved: Claude from its settings, OpenCode to the default variant', (t) => {
  const root = workspace(t);
  const settings = writeSettings(root, {
    effortLevel: 'medium',
    modelSettings: { 'claude-sonnet-5-5': { effortLevel: 'high' } },
  });
  const config = writeConfig(root, {
    defaults: { threshold: 70, timeoutMin: 60 },
    runs: [
      { agent: 'claude', model: 'sonnet', source: 'catalog.png' },
      { agent: 'opencode', model: 'x/y', source: 'dashboard.png' },
    ],
  });
  const { runs } = loadConfig({ configPath: config, repoRoot: root, settingsPath: settings });
  const when = new Date(2026, 10, 26, 9, 5);
  assert.equal(runs[0].effortResolved, 'high');
  assert.equal(runs[1].effortResolved, 'default');
  assert.equal(reportName(runs[0], when), '2026-11-26-0905-sonnet-high-catalog-t70');
  assert.equal(pageName(runs[0], when), 'Bench 2026-11-26 09:05 · sonnet · high · catalog · t70');
  assert.equal(reportName(runs[1], when), '2026-11-26-0905-y-default-dashboard-t70');
  assert.equal(pageName(runs[1], when), 'Bench 2026-11-26 09:05 · y · default · dashboard · t70');
});

test('every config problem is reported at once', (t) => {
  const root = workspace(t);
  const config = writeConfig(root, {
    defaults: { threshold: 85, timeoutMin: 60 },
    runs: [
      { agent: 'gemini', model: 'flash', source: 'catalog.png' },
      { agent: 'claude', model: 'sonnet', source: 'missing.png' },
      { agent: 'opencode', source: 'dashboard.png', threshold: 120 },
      { agent: 'claude', model: 'sonnet', source: [], threshold: 70 },
    ],
  });
  assert.throws(
    () => loadConfig({ configPath: config, repoRoot: root }),
    (err) => {
      assert.ok(err instanceof ConfigError);
      const text = err.errors.join('\n');
      assert.match(text, /Запись 1: неизвестный агент "gemini"/);
      assert.match(text, /Запись 2: нет исходника "missing.png"/);
      assert.match(text, /Запись 3: не указана модель/);
      assert.match(text, /Запись 3: порог 120 вне 0–100/);
      assert.match(text, /Запись 4: "source" должен быть именем файла или их непустым массивом/);
      return true;
    },
  );
});

test('a missing config points at config.example.json', (t) => {
  const root = workspace(t);
  assert.throws(
    () => loadConfig({ configPath: path.join(root, 'benchmark', 'config.json'), repoRoot: root }),
    (err) => {
      assert.ok(err instanceof ConfigError);
      assert.match(err.errors[0], /config\.example\.json/);
      return true;
    },
  );
});

test('--only picks one record, and an unknown one is an error', (t) => {
  const root = workspace(t);
  const { runs } = loadConfig({ configPath: writeConfig(root, example), repoRoot: root });
  const picked = selectRecord(runs, '2');
  assert.equal(picked.length, 1);
  assert.equal(picked[0].source, 'landing-bank.png');
  assert.throws(() => selectRecord(runs, '7'), ConfigError);
});
