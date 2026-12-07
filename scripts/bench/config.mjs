// Reads benchmark/config.json: expands one config record into one run per source, checks every
// record, and names the run, its report and its Figma page.

import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

export const AGENTS = ['claude', 'opencode'];

// Claude Code aliases to the canonical names its settings use for per-model effort.
const CLAUDE_ALIASES = {
  sonnet: 'claude-sonnet-5-5',
  opus: 'claude-opus-5-5',
  haiku: 'claude-haiku-5-5',
};

export class ConfigError extends Error {
  constructor(errors) {
    super(errors.join('\n'));
    this.name = 'ConfigError';
    this.errors = errors;
  }
}

function pad(n) {
  return String(n).padStart(2, '0');
}

// stamp is the YYYY-MM-DD-HHMM part of a report name, in local time.
export function stamp(date) {
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}-${pad(date.getHours())}${pad(date.getMinutes())}`;
}

// humanStamp is the same moment as written in the page name.
export function humanStamp(date) {
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

// sourceStem is the source file's name without its extension (spaces turned into "-"): it goes into the report name.
export function sourceStem(source) {
  return path.basename(source, path.extname(source)).trim().replace(/\s+/g, '-');
}

export function sourceKind(source) {
  const s = String(source || '');
  if (/\.html?$/i.test(s)) return 'html';
  if (/\.pptx$/i.test(s)) return 'pptx';
  if (/\.ps[db]$/i.test(s)) return 'psd';
  return 'image';
}

export function isHtmlSource(source) {
  return sourceKind(source) === 'html';
}

export function isConvertedSource(source) {
  return sourceKind(source) !== 'image';
}

export function converterToolFor(source) {
  switch (sourceKind(source)) {
    case 'html':
      return 'html_to_tree';
    case 'pptx':
      return 'pptx_to_tree';
    case 'psd':
      return 'psd_to_tree';
    default:
      return null;
  }
}

// parseViewport reads "1920x1080" (or "1920×1080") into positive integer width and height.
export function parseViewport(value) {
  if (typeof value !== 'string') return null;
  const m = /^\s*(\d+)\s*[x×]\s*(\d+)\s*$/i.exec(value);
  if (!m) return null;
  const width = Number(m[1]);
  const height = Number(m[2]);
  if (!Number.isInteger(width) || !Number.isInteger(height) || width <= 0 || height <= 0) return null;
  return { width, height, text: `${width}x${height}` };
}

// resolveEffort is the effort the agent actually runs with. An explicit config value wins; without
// one Claude Code uses its settings' level (per model, then the global one, then auto), and OpenCode
// uses the model's default variant.
export function resolveEffort(run, { settingsPath = path.join(os.homedir(), '.claude', 'settings.json') } = {}) {
  if (run.effort) return run.effort;
  if (run.agent !== 'claude') return 'default';
  let settings = {};
  try {
    settings = JSON.parse(fs.readFileSync(settingsPath, 'utf8'));
  } catch {
    return 'auto';
  }
  const modelSettings = settings.modelSettings && typeof settings.modelSettings === 'object' ? settings.modelSettings : {};
  const matching = Object.keys(modelSettings).find(
    (key) => key === run.model || key.startsWith(`claude-${run.model}-`),
  );
  const canonical = matching || CLAUDE_ALIASES[run.model] || run.model;
  return modelSettings[canonical]?.effortLevel || settings.effortLevel || 'auto';
}

// effectiveEffort is the effort for a run object built outside loadConfig.
export function effectiveEffort(run) {
  return run.effortResolved || run.effort || (run.agent === 'opencode' ? 'default' : 'auto');
}

// modelShort is the model's name after the last "/": deepseek/deepseek-v4.1-flash → deepseek-v4.1-flash.
export function modelShort(model) {
  return String(model).split('/').pop();
}

// reportName is <YYYY-MM-DD-HHMM>-<model>-<effort>-<source>-t<threshold>.
export function reportName(run, startedAt) {
  return `${stamp(startedAt)}-${run.modelShort}-${effectiveEffort(run)}-${sourceStem(run.source)}-t${run.threshold}`;
}

// pageName is «Bench <YYYY-MM-DD HH:MM> · <model> · <effort> · <source> · t<N>».
export function pageName(run, startedAt) {
  return `Bench ${humanStamp(startedAt)} · ${run.modelShort} · ${effectiveEffort(run)} · ${sourceStem(run.source)} · t${run.threshold}`;
}

function isObject(v) {
  return v !== null && typeof v === 'object' && !Array.isArray(v);
}

function sourceList(source) {
  if (typeof source === 'string') return [source];
  if (Array.isArray(source)) return source;
  return null;
}

// loadConfig reads and validates the config. Every problem is collected, so one message lists them
// all; nothing is launched when it throws ConfigError.
export function loadConfig({ configPath, repoRoot, settingsPath }) {
  if (!fs.existsSync(configPath)) {
    throw new ConfigError([
      `${configPath}: нет файла конфига — скопируйте benchmark/config.example.json в benchmark/config.json`,
    ]);
  }
  let raw;
  try {
    raw = JSON.parse(fs.readFileSync(configPath, 'utf8'));
  } catch (err) {
    throw new ConfigError([`${configPath}: не разбирается как JSON: ${err.message}`]);
  }
  if (!isObject(raw)) throw new ConfigError([`${configPath}: ожидается объект с "defaults" и "runs"`]);
  const defaults = raw.defaults === undefined ? {} : raw.defaults;
  if (!isObject(defaults)) throw new ConfigError([`${configPath}: "defaults" должен быть объектом`]);
  if (!Array.isArray(raw.runs) || raw.runs.length === 0) {
    throw new ConfigError([`${configPath}: "runs" должен быть непустым массивом`]);
  }

  const errors = [];
  const runs = [];
  raw.runs.forEach((entry, i) => {
    const record = i + 1;
    if (!isObject(entry)) {
      errors.push(`Запись ${record}: ожидается объект`);
      return;
    }
    const merged = { ...defaults, ...entry };
    const sources = sourceList(merged.source);

    if (typeof merged.agent !== 'string' || !AGENTS.includes(merged.agent)) {
      errors.push(`Запись ${record}: неизвестный агент ${JSON.stringify(merged.agent)} — нужен ${AGENTS.join(' или ')}`);
    }
    if (typeof merged.model !== 'string' || merged.model.trim() === '') {
      errors.push(`Запись ${record}: не указана модель`);
    }
    if (merged.effort !== undefined && (typeof merged.effort !== 'string' || merged.effort.trim() === '')) {
      errors.push(`Запись ${record}: "effort" должен быть непустой строкой`);
    }
    if (typeof merged.threshold !== 'number' || !Number.isFinite(merged.threshold) || merged.threshold < 0 || merged.threshold > 100) {
      errors.push(`Запись ${record}: порог ${JSON.stringify(merged.threshold)} вне 0–100`);
    }
    if (typeof merged.timeoutMin !== 'number' || !Number.isFinite(merged.timeoutMin) || merged.timeoutMin <= 0) {
      errors.push(`Запись ${record}: "timeoutMin" должен быть числом больше 0`);
    }
    let viewport = null;
    if (merged.viewport !== undefined) {
      viewport = parseViewport(merged.viewport);
      if (!viewport) {
        errors.push(`Запись ${record}: "viewport" должен быть строкой вида "1920x1080"`);
      }
    }
    if (sources === null || sources.length === 0) {
      errors.push(`Запись ${record}: "source" должен быть именем файла или их непустым массивом`);
      return;
    }
    const sourcesDir = path.resolve(repoRoot, 'benchmark', 'sources');
    const checked = [];
    for (const source of sources) {
      if (typeof source !== 'string' || source.trim() === '') {
        errors.push(`Запись ${record}: исходник ${JSON.stringify(source)} — не имя файла`);
        continue;
      }
      const sourcePath = path.resolve(sourcesDir, source);
      const rel = path.relative(sourcesDir, sourcePath);
      if (!rel || rel.startsWith('..') || path.isAbsolute(rel)) {
        errors.push(`Запись ${record}: исходник ${JSON.stringify(source)} вне benchmark/sources/`);
        continue;
      }
      if (!fs.existsSync(sourcePath)) {
        errors.push(`Запись ${record}: нет исходника ${JSON.stringify(source)} в benchmark/sources/`);
        continue;
      }
      if (!fs.statSync(sourcePath).isFile()) {
        errors.push(`Запись ${record}: исходник ${JSON.stringify(source)} — папка, нужен файл`);
        continue;
      }
      const normalized = rel.replace(/\\/g, '/');
      const parts = normalized.split('/');
      checked.push({
        source: normalized,
        sourcePath,
        sourceSubdir: parts.length > 1 ? parts[0] : null,
      });
    }
    for (const { source, sourcePath, sourceSubdir } of checked) {
      const kind = sourceKind(source);
      const isHtml = kind === 'html';
      const isConverted = kind !== 'image';
      const run = {
        record,
        agent: merged.agent,
        model: merged.model,
        modelShort: modelShort(merged.model),
        effort: merged.effort === undefined ? undefined : merged.effort,
        threshold: merged.threshold,
        timeoutMin: merged.timeoutMin,
        viewport: viewport && isHtml ? viewport.text : undefined,
        source,
        sourcePath,
        sourceSubdir,
        sourceKind: kind,
        isHtml,
        isConverted,
      };
      run.effortResolved = resolveEffort(run, { settingsPath });
      runs.push(run);
    }
  });

  if (errors.length > 0) throw new ConfigError(errors);
  return { defaults, runs };
}

// selectRecord keeps the runs of one config record (--only <number>, 1-based).
export function selectRecord(runs, only) {
  const record = Number(only);
  const picked = runs.filter((run) => run.record === record);
  if (picked.length === 0) {
    throw new ConfigError([`--only ${only}: в конфиге нет записи ${only} (записей: ${Math.max(0, ...runs.map((r) => r.record))})`]);
  }
  return picked;
}
