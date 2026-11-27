// Live progress of one bench run: an elapsed-time line with the current activity and five steps
// that turn from ⌛ to ✅, ❌ or ⚠️ as the run goes.

import fs from 'node:fs';

import { scoresInText } from './logs.mjs';

export const STEP_ORDER = ['prepare', 'agent', 'score', 'report', 'result'];

const STEPS = {
  prepare: 'Подготовка',
  agent: 'Агент',
  score: 'Оценка',
  report: 'Отчёт',
  result: 'Итог',
};

const ICONS = {
  pending: '·',
  running: '⌛',
  done: '✅',
  fail: '❌',
  warn: '⚠️',
  skipped: '·',
};

const PHASES = {
  prepare: 'подготовка',
  agent: 'агент',
  score: 'оценка',
  report: 'отчёт',
  result: 'итог',
};

const CLOCK = '\u23f1';

export function formatElapsed(ms) {
  const total = Math.max(0, Math.floor(ms / 1000));
  const sec = total % 60;
  const min = Math.floor(total / 60) % 60;
  const hours = Math.floor(total / 3600);
  const pad = (n) => String(n).padStart(2, '0');
  return hours > 0 ? `${hours}:${pad(min)}:${pad(sec)}` : `${pad(min)}:${pad(sec)}`;
}

function oneLine(text, max = 70) {
  const flat = String(text || '').replace(/\s+/g, ' ').trim();
  return flat.length > max ? `${flat.slice(0, max - 1)}…` : flat;
}

function fit(text, columns) {
  if (!columns || columns < 20 || text.length <= columns) return text;
  return `${text.slice(0, columns - 2)}…`;
}

// RunProgress draws one run's block. The block is redrawn in place on a terminal; when the output
// is piped, only step changes and the final state are written.
export class RunProgress {
  constructor({ agent, model, source, threshold, page, startedAt = Date.now(), out = process.stdout, now = () => Date.now() }) {
    this.agent = agent;
    this.model = model;
    this.source = source;
    this.threshold = threshold;
    this.page = page;
    this.startedAt = startedAt;
    this.out = out;
    this.now = now;
    this.steps = new Map(STEP_ORDER.map((key) => [key, { status: 'pending', detail: '' }]));
    this.phase = 'подготовка';
    this.activity = '';
    this.calls = 0;
    this.score = null;
    this.reportPath = null;
    this.linesDrawn = 0;
    this.lastPlainStatus = '';
    this.plainStatusKey = '';
    this.started = false;
    this.ticker = null;
  }

  start(onTick) {
    this.started = true;
    this.out.write('\n');
    this.out.write(`▶ ${this.agent}${this.model ? ` · ${this.model}` : ''} · ${this.source} · t${this.threshold}\n`);
    this.out.write(`  страница «${this.page}»\n`);
    this.render();
    if (onTick) {
      this.ticker = setInterval(() => {
        try {
          onTick();
        } catch {
          // A live journal read must never stop the run.
        }
        this.render();
      }, 1000);
      this.ticker.unref?.();
    }
    return this;
  }

  set(key, status, detail = '') {
    if (!this.steps.has(key)) return this;
    this.steps.set(key, { status, detail });
    if (status === 'running') this.phase = PHASES[key] || key;
    if (key === 'result' && status === 'done') this.phase = 'готово';
    if (key === 'result' && (status === 'warn' || status === 'fail')) this.phase = 'остановлен';
    this.render();
    return this;
  }

  skip(key, detail = 'пропущено') {
    return this.set(key, 'skipped', detail);
  }

  live({ activity, calls, score } = {}) {
    if (activity !== undefined) this.activity = oneLine(activity);
    if (calls !== undefined) this.calls = calls;
    if (score !== undefined) this.score = score;
    return this;
  }

  report(path) {
    this.reportPath = path;
    return this;
  }

  statusLine() {
    const parts = [`${CLOCK} ${formatElapsed(this.now() - this.startedAt)}`];
    if (this.phase) parts.push(this.phase);
    if (this.activity && this.phase === 'агент') parts.push(this.activity);
    if (this.calls > 0) parts.push(`${this.calls} вызовов`);
    if (this.score != null) {
      const reached = typeof this.threshold === 'number' && this.score >= this.threshold;
      parts.push(`score ${this.score}${typeof this.threshold === 'number' ? ` ${reached ? '≥' : '<'} ${this.threshold}` : ''}`);
    }
    return `  ${parts.join(' · ')}`;
  }

  snapshot() {
    return [this.statusLine(), ...STEP_ORDER.map((key) => this.stepLine(key))];
  }

  stepLine(key) {
    const step = this.steps.get(key);
    const detail = step.detail ? ` — ${step.detail}` : '';
    return `  ${ICONS[step.status]} ${STEPS[key]}${detail}`;
  }

  render() {
    if (!this.started) return;
    const columns = this.out.columns ? this.out.columns - 1 : 0;
    const lines = this.snapshot().map((line) => fit(line, columns));
    if (!this.out.isTTY) {
      const statusKey = [this.phase, this.activity, this.calls, this.score].join('|');
      if (statusKey !== this.plainStatusKey) {
        this.out.write(`${lines[0]}\n`);
        this.plainStatusKey = statusKey;
      }
      for (const key of STEP_ORDER) {
        const index = STEP_ORDER.indexOf(key) + 1;
        const line = lines[index];
        if (this.plainSteps?.get(key) !== line) {
          this.plainSteps = this.plainSteps || new Map();
          this.plainSteps.set(key, line);
          this.out.write(`${line}\n`);
        }
      }
      return;
    }
    if (this.linesDrawn > 0) this.out.write(`\x1b[${this.linesDrawn}A`);
    for (const line of lines) this.out.write(`\x1b[2K${line}\n`);
    this.linesDrawn = lines.length;
  }

  finish() {
    if (this.ticker) {
      clearInterval(this.ticker);
      this.ticker = null;
    }
    this.render();
    if (this.reportPath) this.out.write(`  отчёт: ${this.reportPath}\n`);
    this.out.write('\n');
  }
}

// JournalTail reads the agent's journal as it grows and reports the last action, the MCP calls made
// so far and the latest score_layout total, without rereading the whole file.
export class JournalTail {
  constructor({ file, agent }) {
    this.file = file;
    this.agent = agent;
    this.offset = 0;
    this.buffer = '';
    this.activity = '';
    this.calls = 0;
    this.score = null;
    this.scoreCalls = 0;
  }

  poll() {
    let size = 0;
    try {
      size = fs.statSync(this.file).size;
    } catch {
      return this.state();
    }
    if (size <= this.offset) return this.state();
    const fd = fs.openSync(this.file, 'r');
    try {
      const length = size - this.offset;
      const buf = Buffer.alloc(length);
      fs.readSync(fd, buf, 0, length, this.offset);
      this.offset = size;
      this.buffer += buf.toString('utf8');
    } finally {
      fs.closeSync(fd);
    }
    const lines = this.buffer.split('\n');
    this.buffer = lines.pop();
    for (const line of lines) {
      if (!line.trim()) continue;
      let message;
      try {
        message = JSON.parse(line);
      } catch {
        continue;
      }
      this.handle(message);
    }
    return this.state();
  }

  state() {
    return { activity: this.activity, calls: this.calls, score: this.score };
  }

  addScore(text) {
    const found = scoresInText(text);
    if (found.length > 0) {
      this.scoreCalls += found.length;
      this.score = found[found.length - 1].total;
    }
  }

  handle(message) {
    const part = message.part || {};
    if (this.agent === 'claude') {
      this.handleClaude(message, part);
    } else {
      this.handleOpenCode(message, part);
    }
  }

  handleClaude(message, part) {
    if (message.type === 'assistant' && message.message) {
      for (const block of message.message.content || []) {
        if (block.type === 'tool_use') {
          const mcp = typeof block.name === 'string' && block.name.startsWith('mcp__figma-mcp-go__');
          const name = mcp ? block.name.slice('mcp__figma-mcp-go__'.length) : block.name;
          if (mcp) this.calls++;
          if (name === 'score_layout') this.scoreCalls++;
          this.activity = name;
        } else if (block.type === 'text' && block.text && block.text.trim()) {
          this.activity = `пишет: ${block.text}`;
        }
      }
    }
    if (message.type === 'user' && message.message) {
      for (const block of message.message.content || []) {
        if (block.type === 'tool_result' && !block.is_error && this.scoreCalls > 0) {
          const text = Array.isArray(block.content)
            ? block.content.map((x) => x.text || '').join(' ')
            : String(block.content || '');
          if (text.includes('"score"')) this.addScore(text);
        }
      }
    }
    if (message.type === 'result') this.activity = 'завершил';
  }

  handleOpenCode(message, part) {
    if (message.type === 'error') {
      this.activity = `ошибка: ${(message.error && message.error.message) || 'агент упал'}`;
      return;
    }
    if (message.type === 'text' && part.text && part.text.trim()) {
      this.activity = `пишет: ${part.text}`;
      return;
    }
    if (message.type !== 'tool_use' || !part.tool) return;
    if (part.tool === 'execute' && part.state && part.state.input && typeof part.state.input.code === 'string') {
      const names = [...part.state.input.code.matchAll(/tools\["figma-mcp-go"\]\.(\w+)\s*\(/g)].map((m) => m[1]);
      this.calls += names.length;
      this.scoreCalls += names.filter((name) => name === 'score_layout').length;
      this.activity = names.length ? names.join(' → ') : 'execute';
      if (part.state.output) this.addScore(String(part.state.output));
    } else {
      this.activity = part.tool;
    }
  }
}
