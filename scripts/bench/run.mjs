#!/usr/bin/env node
// npm run bench — runs models over benchmark/sources/ by benchmark/config.json and writes a
// report per run plus a summary per launch into benchmark/results/.

import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { spawn, spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

import { loadConfig, selectRecord, reportName, pageName, stamp } from './config.mjs';
import { lastErrorInText, parseLog } from './logs.mjs';
import { RunProgress, JournalTail, formatElapsed } from './live.mjs';
import { buildReport, buildSummary, dateText } from './report.mjs';

const here = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(here, '..', '..');
const resultsRoot = path.join(repoRoot, 'benchmark', 'results');
const screensRoot = path.join(resultsRoot, 'screens');
const runsLog = path.join(resultsRoot, 'runs.jsonl');
const port = 1994;
const SCORE_TIMEOUT_MS = 10 * 60 * 1000;

const bin = path.join(repoRoot, 'bin', process.platform === 'win32' ? 'figma-mcp-go.exe' : 'figma-mcp-go');

function fail(message) {
  console.error(message);
  process.exit(2);
}

function parseArgs(argv) {
  const args = { config: path.join(repoRoot, 'benchmark', 'config.json'), only: null, dryRun: false };
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === '--dry-run') args.dryRun = true;
    else if (arg === '--config') {
      if (!argv[i + 1]) fail('--config: нужен путь к файлу');
      args.config = path.resolve(argv[++i]);
    } else if (arg.startsWith('--config=')) args.config = path.resolve(arg.slice('--config='.length));
    else if (arg === '--only') {
      if (!argv[i + 1]) fail('--only: нужен номер записи');
      args.only = argv[++i];
    } else if (arg.startsWith('--only=')) args.only = arg.slice('--only='.length);
    else fail(`неизвестный аргумент: ${arg}\nИспользование: npm run bench -- [--config <путь>] [--only <номер записи>] [--dry-run]`);
  }
  return args;
}

function gitBash() {
  if (process.platform !== 'win32') return null;
  const candidates = [
    path.join(process.env.ProgramFiles || 'C:\\Program Files', 'Git', 'bin', 'bash.exe'),
    path.join(process.env['ProgramFiles(x86)'] || 'C:\\Program Files (x86)', 'Git', 'bin', 'bash.exe'),
  ];
  for (const candidate of candidates) if (fs.existsSync(candidate)) return candidate;
  const where = spawnSync('where', ['git'], { encoding: 'utf8' });
  for (const line of String(where.stdout || '').split(/\r?\n/)) {
    if (!line) continue;
    const candidate = path.join(path.dirname(line), '..', 'bin', 'bash.exe');
    if (fs.existsSync(candidate)) return path.resolve(candidate);
  }
  return null;
}

const bash = gitBash();

// agentCommand wraps the agent so Windows finds its shell shim: bash -c 'exec "$@"' bash <agent> ….
function agentCommand(agent, args) {
  if (process.platform === 'win32') {
    if (!bash) throw new Error('Git Bash не найден — он нужен, чтобы запустить claude/opencode');
    return { command: bash, args: ['-c', 'exec "$@"', 'bash', agent, ...args] };
  }
  return { command: agent, args };
}

function runProcess({ command, args, cwd, stdoutPath, stderrPath, timeoutMs }) {
  return new Promise((resolve) => {
    const stdout = fs.createWriteStream(stdoutPath);
    const stderr = fs.createWriteStream(stderrPath);
    let child;
    let settled = false;
    let timedOut = false;
    let spawnError = null;
    let timer = null;
    let fallback = null;
    const finish = (result) => {
      if (settled) return;
      settled = true;
      if (timer) clearTimeout(timer);
      if (fallback) clearTimeout(fallback);
      currentChild = null;
      currentForceClose = null;
      if (child) {
        try {
          child.stdout.unpipe(stdout);
        } catch {
          // already closed
        }
        try {
          child.stderr.unpipe(stderr);
        } catch {
          // already closed
        }
      }
      stdout.end();
      stderr.end();
      resolve(result);
    };
    const forceClose = () => finish({ code: null, signal: 'SIGKILL', timedOut, error: spawnError });
    try {
      child = spawn(command, args, { cwd, stdio: ['ignore', 'pipe', 'pipe'], windowsHide: true });
    } catch (err) {
      finish({ code: null, signal: null, timedOut: false, error: err.message });
      return;
    }
    currentChild = child;
    currentForceClose = forceClose;
    child.stdout.pipe(stdout);
    child.stderr.pipe(stderr);
    timer = setTimeout(() => {
      timedOut = true;
      killTree(child);
      // claude.exe may outlive the killed wrappers and keep the pipes open: stop waiting anyway.
      fallback = setTimeout(forceClose, 8000);
    }, timeoutMs);
    child.on('error', (err) => {
      spawnError = err.message;
    });
    child.on('close', (code, signal) => finish({ code, signal, timedOut, error: spawnError }));
  });
}

let currentChild = null;
let currentKillToken = null;
let currentForceClose = null;

// The launch's state, so a Ctrl+C can leave a summary behind even if the process is killed
// before the run loop returns.
let launchStart = null;
let summaryName = null;
let launchEntries = [];
let currentBase = null;

function writeLaunchSummary({ provisional = false, interrupted = true } = {}) {
  if (!launchStart || !summaryName) return;
  const list = launchEntries.slice();
  if (provisional && currentBase) list.push({ ...currentBase, status: 'interrupted', error: 'прерван' });
  fs.mkdirSync(resultsRoot, { recursive: true });
  fs.writeFileSync(
    path.join(resultsRoot, `${summaryName}.md`),
    buildSummary(list, { startedAt: launchStart, interrupted }),
  );
}

function killTree(child) {
  if (!child && !currentKillToken) return;
  if (process.platform === 'win32') {
    if (child) spawnSync('taskkill', ['/pid', String(child.pid), '/t', '/f'], { stdio: 'ignore' });
    if (currentKillToken) killByToken(currentKillToken);
  } else if (child) {
    child.kill('SIGTERM');
    setTimeout(() => child.kill('SIGKILL'), 5000).unref();
  }
}

// killByToken kills an agent whose real process left the harness's process tree: Claude Code runs
// through volta.exe and cmd.exe, so taskkill /t on the top bash misses claude.exe. The page name
// is in the command line of every wrapper and of the agent itself.
function killByToken(token) {
  const safe = String(token).replace(/[^A-Za-z0-9 .:_-]/g, '');
  if (!safe) return;
  const script = `$self = $PID; Get-CimInstance Win32_Process | Where-Object { $_.ProcessId -ne $self -and $_.CommandLine -like '*${safe}*' } | ForEach-Object { taskkill /pid $_.ProcessId /t /f }`;
  spawnSync('powershell', ['-NoProfile', '-ExecutionPolicy', 'Bypass', '-Command', script], { stdio: 'ignore' });
}

function tail(file, max = 600) {
  try {
    const text = fs.readFileSync(file, 'utf8').trim();
    return text.length > max ? `…${text.slice(-max)}` : text;
  } catch {
    return '';
  }
}

// readTail reads the last bytes of a file: journals grow to megabytes.
function readTail(file, maxBytes = 64 * 1024) {
  try {
    const size = fs.statSync(file).size;
    const start = Math.max(0, size - maxBytes);
    const buf = Buffer.alloc(size - start);
    const fd = fs.openSync(file, 'r');
    fs.readSync(fd, buf, 0, buf.length, start);
    fs.closeSync(fd);
    return buf.toString('utf8');
  } catch {
    return '';
  }
}

// lastLogError is the agent's own failure message, e.g. OpenCode's provider.no-route or a lost
// connection. The journal can be megabytes, and the error may sit far from its end: scan it all.
function lastLogError(file) {
  try {
    const size = fs.statSync(file).size;
    const text = size > 32 * 1024 * 1024 ? readTail(file, 32 * 1024 * 1024) : fs.readFileSync(file, 'utf8');
    return lastErrorInText(text);
  } catch {
    return '';
  }
}

async function checkEnvironment() {
  if (!fs.existsSync(bin)) {
    fail(`нет ${path.relative(repoRoot, bin)} — соберите сервер: npm.cmd run build:server`);
  }
  let ping;
  try {
    const res = await fetch(`http://127.0.0.1:${port}/ping`, { signal: AbortSignal.timeout(3000) });
    ping = res.ok ? await res.json() : null;
  } catch {
    ping = null;
  }
  if (!ping || ping.status !== 'ok') {
    fail(`сервер figma-mcp-go не отвечает на http://127.0.0.1:${port}/ping — запустите сессию Claude Code или OpenCode, она поднимет его`);
  }
}

// checkPlugin proves the plugin is connected: score on a page that does not exist must fail with
// "no page named" — a missing plugin fails earlier, with a connection error.
async function checkPlugin(ref) {
  const dir = path.join(os.tmpdir(), 'figma-bench', '_preflight');
  fs.mkdirSync(dir, { recursive: true });
  const probe = await runProcess({
    command: bin,
    args: ['score', '--page', '__bench_preflight__', '--ref', ref, '--wait', '5s'],
    cwd: dir,
    stdoutPath: path.join(dir, 'stdout.txt'),
    stderrPath: path.join(dir, 'stderr.txt'),
    timeoutMs: 60_000,
  });
  if (probe.code === 0) return;
  // The "no page named" line comes first, then the whole page list: read enough of stderr.
  const stderr = tail(path.join(dir, 'stderr.txt'), 20000);
  if (/no page named/.test(stderr)) return;
  if (/plugin not connected|plugin did not connect|no figma-mcp-go server answers/.test(stderr)) {
    fail('плагин figma-mcp-go не подключён — запустите его в Figma и проверьте, что окно Figma на экране');
  }
  fail(`figma-mcp-go score не работает (код ${probe.code}). ${tail(path.join(dir, 'stderr.txt'))}`);
}

function safeName(name) {
  let candidate = name;
  let n = 2;
  while (fs.existsSync(path.join(resultsRoot, `${candidate}.md`))) {
    candidate = `${name}-${n++}`;
  }
  return candidate;
}

function promptFor(run, page, sourceFile) {
  return `Сверстай этот макет в Figma: ${sourceFile} (лежит в текущей папке). Порог качества score_layout: ${run.threshold}. Сначала создай новую страницу «${page}» и верстай на ней.`;
}

function runArgs(run, prompt, sourceFile) {
  if (run.agent === 'claude') {
    const args = ['-p', prompt, '--model', run.model];
    if (run.effort) args.push('--effort', run.effort);
    args.push(
      '--output-format', 'stream-json',
      '--verbose',
      '--mcp-config', 'mcp.json',
      '--strict-mcp-config',
      '--allowedTools', 'mcp__figma-mcp-go', 'Read', 'Glob', 'Skill',
    );
    return agentCommand('claude', args);
  }
  const model = run.effort ? `${run.model}#${run.effort}` : run.model;
  return agentCommand('opencode', [
    'run',
    '--standalone',
    '--auto',
    '--format', 'json',
    '--model', model,
    '--file', sourceFile,
    prompt,
  ]);
}

function writeMcpConfigs(workDir) {
  const command = bin.replace(/\\/g, '/');
  fs.writeFileSync(
    path.join(workDir, 'mcp.json'),
    `${JSON.stringify({ mcpServers: { 'figma-mcp-go': { command } } }, null, 2)}\n`,
  );
  fs.writeFileSync(
    path.join(workDir, 'opencode.json'),
    `${JSON.stringify({ $schema: 'https://opencode.ai/config.json', mcp: { servers: { 'figma-mcp-go': { type: 'local', command: [command] } } } }, null, 2)}\n`,
  );
}

function appendRunsLog(entry) {
  fs.mkdirSync(resultsRoot, { recursive: true });
  fs.appendFileSync(runsLog, `${JSON.stringify(entry)}\n`);
}

function statsRecord(stats) {
  return {
    calls: stats.calls,
    mcpCalls: stats.mcpCalls,
    otherCalls: stats.otherCalls,
    errors: stats.errors,
    reworks: stats.reworks,
    scorePasses: stats.scores.map((s) => s.total),
    scoreCalls: stats.scoreCalls,
    lintCalls: stats.lintCalls,
    turns: stats.turns,
    tokens: stats.tokens,
    cost: stats.cost,
  };
}

async function runOne(run) {
  const startedAt = new Date();
  const name = safeName(reportName(run, startedAt));
  const page = pageName(run, startedAt);
  const workDir = path.join(os.tmpdir(), 'figma-bench', name);
  fs.mkdirSync(workDir, { recursive: true });
  const sourceFile = run.source;
  const sourcePath = path.join(workDir, sourceFile);
  fs.copyFileSync(run.sourcePath, sourcePath);
  writeMcpConfigs(workDir);
  const prompt = promptFor(run, page, sourceFile);
  const logPath = path.join(workDir, 'log.jsonl');
  const errPath = path.join(workDir, 'err.txt');
  fs.writeFileSync(path.join(workDir, 'prompt.txt'), `${prompt}\n`);

  const base = {
    ...run,
    name,
    page,
    startedAt,
    workDir,
    reportFile: `${name}.md`,
  };
  currentBase = base;
  currentKillToken = page.split(' · ')[0];
  const progress = new RunProgress({
    agent: `${run.agent} (${run.effortResolved})`,
    model: run.model,
    source: run.source,
    threshold: run.threshold,
    page,
    startedAt: startedAt.getTime(),
  });
  const journal = new JournalTail({ file: logPath, agent: run.agent });
  progress.set('prepare', 'running');
  progress.start(() => progress.live(journal.poll()));
  try {
    progress.set('prepare', 'done', 'папка, исходник, mcp.json');
    progress.set('agent', 'running');
    const command = runArgs(run, prompt, sourceFile);
    const result = await runProcess({
      command: command.command,
      args: command.args,
      cwd: workDir,
      stdoutPath: logPath,
      stderrPath: errPath,
      timeoutMs: run.timeoutMin * 60 * 1000,
    });
    const endedAt = new Date();
    base.endedAt = endedAt;
    journal.poll();

    if (interrupted) {
      progress.set('agent', 'warn', 'прерван');
      progress.skip('score');
      progress.skip('report');
      progress.set('result', 'fail', 'прерван');
      const entry = { ...base, status: 'interrupted', error: 'прерван' };
      appendRunsLog(logRecord(entry, null));
      return entry;
    }

    let stats;
    try {
      stats = parseLog(run.agent, fs.readFileSync(logPath, 'utf8'));
    } catch (err) {
      stats = null;
      result.error = result.error || `журнал не читается: ${err.message}`;
    }

    const why = result.timedOut
      ? `таймаут ${run.timeoutMin} мин`
      : result.error || `агент завершился с кодом ${result.code}${result.signal ? ` (${result.signal})` : ''}`;
    const agentFailed = Boolean(result.error) || (!result.timedOut && result.code !== 0);
    const detail = tail(errPath) || lastLogError(logPath);
    const hasFinal = Boolean(stats && stats.final && stats.final.trim());
    let agentWarning = '';
    if (result.timedOut) {
      agentWarning = `${why}${detail ? `: ${detail}` : ''} — оцениваю что успел`;
      progress.set('agent', 'warn', agentWarning);
    } else if (agentFailed && !hasFinal) {
      progress.set('agent', 'fail', detail ? `${why}: ${detail}` : why);
      progress.skip('score');
      progress.skip('report');
      progress.set('result', 'fail', 'не оценён');
      const entry = {
        ...base,
        status: 'failed',
        error: detail ? `${why}: ${detail}` : why,
        stats: stats || undefined,
      };
      appendRunsLog(logRecord(entry, null));
      return entry;
    } else if (agentFailed) {
      agentWarning = `${why}${detail ? `: ${detail}` : ''} — был финальный ответ, оцениваю что есть`;
      progress.set('agent', 'warn', agentWarning);
    } else {
      progress.set('agent', 'done', `${formatElapsed(endedAt - startedAt)}${result.code === 0 ? '' : `, код ${result.code}`}`);
    }
    if (!stats) progress.set('agent', 'warn', 'журнал не разобрался');
    base.agentWarning = agentWarning || undefined;

    progress.set('score', 'running');
    const scoreDir = path.join(workDir, 'score');
    const scoreRun = await runProcess({
      command: bin,
      args: ['score', '--page', page, '--ref', sourcePath, '--out', scoreDir],
      cwd: workDir,
      stdoutPath: path.join(workDir, 'score.out'),
      stderrPath: path.join(workDir, 'score.err'),
      timeoutMs: SCORE_TIMEOUT_MS,
    });
    const scoreFile = path.join(scoreDir, 'score.json');
    if (interrupted) {
      progress.set('score', 'warn', 'прерван');
      progress.skip('report');
      progress.set('result', 'fail', 'прерван');
      const entry = { ...base, status: 'interrupted', error: 'прерван', stats };
      appendRunsLog(logRecord(entry, null));
      return entry;
    }
    if (scoreRun.timedOut || scoreRun.code !== 0 || !fs.existsSync(scoreFile)) {
      const scoreWhy = scoreRun.timedOut
        ? 'оценка не уложилась в 10 мин'
        : `figma-mcp-go score: ${tail(path.join(workDir, 'score.err')) || `код ${scoreRun.code}`}`;
      const error = base.agentWarning ? `${scoreWhy} (агент: ${base.agentWarning})` : scoreWhy;
      progress.set('score', 'fail', scoreWhy);
      progress.skip('report');
      progress.set('result', 'fail', 'не оценён');
      const entry = { ...base, status: 'failed', error, stats };
      appendRunsLog(logRecord(entry, null));
      return entry;
    }
    let score;
    try {
      score = JSON.parse(fs.readFileSync(scoreFile, 'utf8'));
    } catch (err) {
      const scoreWhy = `score.json не разбирается: ${err.message}`;
      const error = base.agentWarning ? `${scoreWhy} (агент: ${base.agentWarning})` : scoreWhy;
      progress.set('score', 'fail', scoreWhy);
      progress.skip('report');
      progress.set('result', 'fail', 'не оценён');
      const entry = { ...base, status: 'failed', error, stats };
      appendRunsLog(logRecord(entry, null));
      return entry;
    }
    progress.set('score', 'done', `total ${score.score.total}`);
    progress.live({ score: score.score.total });

    progress.set('report', 'running');
    if (interrupted) {
      progress.set('report', 'warn', 'прерван');
      progress.set('result', 'fail', 'прерван');
      const stopped = { ...base, status: 'interrupted', error: 'прерван', stats };
      appendRunsLog(logRecord(stopped, null));
      return stopped;
    }
    fs.mkdirSync(screensRoot, { recursive: true });
    const sourceExt = path.extname(run.source).toLowerCase() || '.png';
    const sourceShot = `${name}-source${sourceExt}`;
    const resultShot = `${name}-result.png`;
    fs.copyFileSync(sourcePath, path.join(screensRoot, sourceShot));
    fs.copyFileSync(path.join(scoreDir, 'result.png'), path.join(screensRoot, resultShot));

    const entry = {
      ...base,
      status: 'ok',
      stats,
      score,
      timedOut: result.timedOut || undefined,
      screens: { source: `screens/${sourceShot}`, result: `screens/${resultShot}` },
    };
    const report = buildReport(entry);
    fs.mkdirSync(resultsRoot, { recursive: true });
    fs.writeFileSync(path.join(resultsRoot, `${name}.md`), report);
    if (interrupted) {
      progress.set('report', 'warn', 'прерван');
      progress.set('result', 'fail', 'прерван');
      const stopped = { ...base, status: 'interrupted', error: 'прерван', stats };
      appendRunsLog(logRecord(stopped, null));
      return stopped;
    }
    appendRunsLog(logRecord(entry, score));
    progress.set('report', 'done', 'отчёт, скрины, runs.jsonl');
    const reached = score.score.total >= run.threshold;
    progress.set(
      'result',
      reached ? 'done' : 'warn',
      `total ${score.score.total}, порог ${run.threshold} ${reached ? 'достигнут' : 'не достигнут'}`,
    );
    progress.report(`benchmark/results/${name}.md`);
    return entry;
  } finally {
    currentKillToken = null;
    progress.finish();
  }
}

function logRecord(entry, score) {
  return {
    name: entry.name,
    startedAt: entry.startedAt.toISOString(),
    endedAt: entry.endedAt.toISOString(),
    agent: entry.agent,
    model: entry.model,
    effort: entry.effortResolved || entry.effort || null,
    threshold: entry.threshold,
    source: entry.source,
    page: entry.page,
    status: entry.status,
    total: score ? score.score.total : null,
    structure: score ? score.score.structure : null,
    similarity: score ? score.score.similarity : null,
    achieved: score ? score.score.total >= entry.threshold : null,
    stats: entry.stats ? statsRecord(entry.stats) : null,
    timedOut: entry.timedOut || false,
    agentWarning: entry.agentWarning || null,
    error: entry.error || null,
    report: entry.status === 'ok' ? `benchmark/results/${entry.name}.md` : null,
  };
}

function printDryRun(runs) {
  const now = new Date();
  console.log(`Сухой прогон: ${runs.length} прогон(ов), ничего не запускается.`);
  runs.forEach((run, i) => {
    const name = reportName(run, now);
    const page = pageName(run, now);
    const effort = ` · effort ${run.effortResolved}`;
    console.log(`${i + 1}. ${run.agent}${effort} · ${run.model} · ${run.source} · t${run.threshold} → ${name}.md`);
    console.log(`   страница «${page}», рабочая папка %TEMP%/figma-bench/${name}/`);
  });
}

let interrupted = false;
function onInterrupt() {
  if (interrupted) return;
  interrupted = true;
  try {
    writeLaunchSummary({ provisional: true });
  } catch {
    // The final summary below still gets its chance.
  }
  if (currentChild || currentKillToken) killTree(currentChild);
  if (currentChild) {
    // The direct child may die while claude.exe/opencode.exe still holds the pipes: stop waiting.
    setTimeout(() => {
      if (currentForceClose) currentForceClose();
    }, 8000);
  }
}
process.on('SIGINT', onInterrupt);
process.on('SIGTERM', onInterrupt);

async function main() {
  const args = parseArgs(process.argv.slice(2));
  let runs;
  try {
    const config = loadConfig({ configPath: args.config, repoRoot });
    runs = args.only == null ? config.runs : selectRecord(config.runs, args.only);
  } catch (err) {
    if (err.name === 'ConfigError') fail(err.errors.join('\n'));
    fail(err.message);
  }
  if (args.dryRun) {
    printDryRun(runs);
    return;
  }
  await checkEnvironment();
  await checkPlugin(runs[0].sourcePath);

  const launchStartNow = new Date();
  launchStart = launchStartNow;
  summaryName = safeName(`${stamp(launchStartNow)}-summary`);
  launchEntries = [];
  for (const run of runs) {
    const entry = await runOne(run);
    currentBase = null;
    launchEntries.push(entry);
    if (interrupted) break;
  }
  writeLaunchSummary({ provisional: false, interrupted });
  console.log(`\nСводка: benchmark/results/${summaryName}.md (${dateText(launchStartNow)})`);
  const failed = launchEntries.some((e) => e.status !== 'ok');
  const code = failed ? 1 : 0;
  process.exitCode = code;
  // A killed claude.exe/opencode.exe can still hold the piped journal open: do not hang the shell.
  setImmediate(() => process.exit(code));
}

main().catch((err) => {
  console.error(err && err.stack ? err.stack : String(err));
  process.exit(1);
});
