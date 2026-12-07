#!/usr/bin/env node
// npm run bench — runs models over benchmark/sources/ by benchmark/config.json and writes a
// report per run plus a summary per launch into benchmark/results/.

import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { spawn, spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

import { loadConfig, selectRecord, reportName, pageName, stamp, isHtmlSource, isConvertedSource, converterToolFor } from './config.mjs';
import { lastErrorInText, parseLog, sessionIdInText } from './logs.mjs';
import { RunProgress, JournalTail, formatElapsed } from './live.mjs';
import { buildReport, buildSummary, dateText, worstFrame } from './report.mjs';

const here = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(here, '..', '..');
const resultsRoot = path.join(repoRoot, 'benchmark', 'results');
const screensRoot = path.join(resultsRoot, 'screens');
const sessionsRoot = path.join(resultsRoot, 'sessions');
const runsLog = path.join(resultsRoot, 'runs.jsonl');
const analyzeScript = path.join(repoRoot, 'scripts', 'sessions', 'analyze-session.mjs');
const port = 1994;
const SCORE_TIMEOUT_MS = 10 * 60 * 1000;
const ANALYZE_TIMEOUT_MS = 60 * 1000;

const bin = path.join(repoRoot, 'bin', process.platform === 'win32' ? 'figbridge.exe' : 'figbridge');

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
    fail(`сервер figbridge не отвечает на http://127.0.0.1:${port}/ping — запустите сессию Claude Code или OpenCode, она поднимет его`);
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
  if (/plugin not connected|plugin did not connect|no figbridge server answers/.test(stderr)) {
    fail('плагин figbridge не подключён — запустите его в Figma и проверьте, что окно Figma на экране');
  }
  fail(`figbridge score не работает (код ${probe.code}). ${tail(path.join(dir, 'stderr.txt'))}`);
}

export function safeName(
  name,
  {
    resultsDir = resultsRoot,
    sessionsDir = sessionsRoot,
    workRoot = path.join(os.tmpdir(), 'figma-bench'),
  } = {},
) {
  let candidate = name;
  let suffix = 0;
  const taken = (id) =>
    fs.existsSync(path.join(resultsDir, `${id}.md`)) ||
    fs.existsSync(path.join(sessionsDir, id)) ||
    fs.existsSync(path.join(workRoot, id));
  while (taken(candidate)) {
    suffix = suffix === 0 ? 2 : suffix + 1;
    candidate = `${name}-${suffix}`;
  }
  return candidate;
}

export function uniquePageName(basePage, baseName, actualName) {
  if (actualName === baseName || !actualName.startsWith(`${baseName}-`)) return basePage;
  const n = actualName.slice(baseName.length + 1);
  return `${basePage} (${n})`;
}

// copySource copies the source file — or, when it sits in a subfolder of benchmark/sources/, that
// whole subfolder minus earlier *.figma converter outputs — into workDir.
export function copySource(run, workDir, sourcesRoot = path.join(repoRoot, 'benchmark', 'sources')) {
  const rel = String(run.source).replace(/\\/g, '/');
  const sourcePath = path.join(workDir, ...rel.split('/'));
  if (run.sourceSubdir) {
    const srcDir = path.join(sourcesRoot, run.sourceSubdir);
    const dstDir = path.join(workDir, run.sourceSubdir);
    fs.cpSync(srcDir, dstDir, {
      recursive: true,
      filter: (src) => !path.basename(src).endsWith('.figma'),
    });
  } else {
    fs.mkdirSync(path.dirname(sourcePath), { recursive: true });
    fs.copyFileSync(run.sourcePath, sourcePath);
  }
  return { sourceFile: rel, sourcePath };
}

export function promptFor(run, page, sourceFile = run.source) {
  if (run.isConverted || isConvertedSource(sourceFile)) {
    const isHtml = run.isHtml || isHtmlSource(sourceFile);
    const vp = isHtml && run.viewport ? ` Размер слайда (viewport): ${run.viewport}.` : '';
    return `Сверстай макет в Figma из файла ${sourceFile} (лежит в текущей папке).${vp} Порог качества score_layout: ${run.threshold}. Сначала создай новую страницу «${page}» и верстай на ней.`;
  }
  return `Сверстай этот макет в Figma: ${sourceFile} (лежит в текущей папке). Порог качества score_layout: ${run.threshold}. Сначала создай новую страницу «${page}» и верстай на ней.`;
}

export function runArgs(run, prompt, sourceFile) {
  if (run.agent === 'claude') {
    const args = ['-p', prompt, '--model', run.model];
    if (run.effort) args.push('--effort', run.effort);
    args.push(
      '--output-format', 'stream-json',
      '--verbose',
      '--mcp-config', 'mcp.json',
      '--strict-mcp-config',
      '--allowedTools', 'mcp__figbridge', 'Read', 'Glob', 'Skill',
    );
    return agentCommand('claude', args);
  }
  const model = run.effort ? `${run.model}#${run.effort}` : run.model;
  const opencodeArgs = [
    'run',
    '--standalone',
    '--auto',
    '--format', 'json',
    '--model', model,
  ];
  if (!run.isConverted && !isConvertedSource(sourceFile)) opencodeArgs.push('--file', sourceFile);
  opencodeArgs.push(prompt);
  return agentCommand('opencode', opencodeArgs);
}

function writeMcpConfigs(workDir) {
  const command = bin.replace(/\\/g, '/');
  fs.writeFileSync(
    path.join(workDir, 'mcp.json'),
    `${JSON.stringify({ mcpServers: { 'figbridge': { command } } }, null, 2)}\n`,
  );
  fs.writeFileSync(
    path.join(workDir, 'opencode.json'),
    `${JSON.stringify({ $schema: 'https://opencode.ai/config.json', mcp: { servers: { 'figbridge': { type: 'local', command: [command] } } } }, null, 2)}\n`,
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

// captureSession copies the raw agent journal into benchmark/results/sessions/<name>/ and runs
// analyze-session.mjs to write analysis.txt, analysis.json and dump.txt. Never throws.
async function captureSession({ name, agent, workDir, logPath, errPath, sessionId }) {
  try {
    const outDir = path.join(sessionsRoot, name);
    fs.mkdirSync(outDir, { recursive: true });
    if (fs.existsSync(logPath)) fs.copyFileSync(logPath, path.join(outDir, 'log.jsonl'));
    if (fs.existsSync(errPath)) fs.copyFileSync(errPath, path.join(outDir, 'err.txt'));
    if (!sessionId) {
      return { sessionDir: null, sessionWarning: 'id сессии не найден в журнале' };
    }
    const baseArgs = [analyzeScript, '--project', workDir, '--session', sessionId, '--agent', agent];
    const jobs = [
      { file: 'analysis.txt', extra: [] },
      { file: 'analysis.json', extra: ['--json'] },
      { file: 'dump.txt', extra: ['--dump'] },
    ];
    const stderrPath = path.join(workDir, 'analyze.err');
    for (const job of jobs) {
      if (interrupted) return { sessionDir: null, sessionWarning: 'прерван' };
      const outPath = path.join(outDir, job.file);
      const res = await runProcess({
        command: process.execPath,
        args: [...baseArgs, ...job.extra],
        cwd: repoRoot,
        stdoutPath: outPath,
        stderrPath,
        timeoutMs: ANALYZE_TIMEOUT_MS,
      });
      if (res.timedOut) return { sessionDir: null, sessionWarning: `${job.file}: таймаут разбора` };
      if (res.code !== 0 || !fs.existsSync(outPath) || fs.statSync(outPath).size === 0) {
        const why = tail(stderrPath, 200) || res.error || `код ${res.code}`;
        return { sessionDir: null, sessionWarning: `${job.file}: ${why}` };
      }
    }
    return { sessionDir: `sessions/${name}/`, sessionWarning: null };
  } catch (err) {
    return { sessionDir: null, sessionWarning: err.message };
  }
}

async function runScoreOnce({ args, workDir, scoreDir, tag = 'score' }) {
  const stdoutPath = path.join(workDir, `${tag}.out`);
  const stderrPath = path.join(workDir, `${tag}.err`);
  const scoreRun = await runProcess({
    command: bin,
    args,
    cwd: workDir,
    stdoutPath,
    stderrPath,
    timeoutMs: SCORE_TIMEOUT_MS,
  });
  if (interrupted) return { interrupted: true };
  const scoreFile = path.join(scoreDir, 'score.json');
  if (scoreRun.timedOut || scoreRun.code !== 0 || !fs.existsSync(scoreFile)) {
    const scoreWhy = scoreRun.timedOut
      ? 'оценка не уложилась в 10 мин'
      : `figbridge score: ${tail(stderrPath) || `код ${scoreRun.code}`}`;
    return { ok: false, scoreWhy };
  }
  try {
    return { ok: true, score: JSON.parse(fs.readFileSync(scoreFile, 'utf8')) };
  } catch (err) {
    return { ok: false, scoreWhy: `score.json не разбирается: ${err.message}` };
  }
}

// scoreTarget runs figbridge score: --page for an image run, --page + --name from summary.json
// for an HTML run (frame by frame for a board, taking the worst frame as the run's total).
async function scoreTarget({ run, page, sourcePath, workDir, progress }) {
  const scoreDir = path.join(workDir, 'score');
  if (!run.isConverted && !isConvertedSource(run.source)) {
    const one = await runScoreOnce({
      args: ['score', '--page', page, '--ref', sourcePath, '--out', scoreDir],
      workDir,
      scoreDir,
    });
    if (one.interrupted || !one.ok) return one;
    return {
      ok: true,
      score: one.score,
      frames: null,
      sourceImagePath: sourcePath,
      resultImagePath: path.join(scoreDir, 'result.png'),
      screenFrame: null,
    };
  }

  const tool = converterToolFor(run.source) || 'html_to_tree';
  const figmaDir = `${sourcePath.replace(/\.[^.\\/]+$/, '')}.figma`;
  const summaryPath = path.join(figmaDir, 'summary.json');
  if (!fs.existsSync(summaryPath)) {
    return { ok: false, scoreWhy: `оценка не выполнена: нет summary.json (модель не вызвала ${tool})` };
  }
  let summary;
  try {
    summary = JSON.parse(fs.readFileSync(summaryPath, 'utf8'));
  } catch (err) {
    return { ok: false, scoreWhy: `summary.json не разбирается: ${err.message}` };
  }

  if (Array.isArray(summary.frameRefs) && summary.frameRefs.length > 0) {
    const collected = [];
    for (const [idx, fr] of summary.frameRefs.entries()) {
      const num = idx + 1;
      const refPath = fr.file ? path.join(figmaDir, ...String(fr.file).split('/')) : '';
      if (!refPath || !fs.existsSync(refPath)) {
        return { ok: false, scoreWhy: `кадр «${fr.title}»: нет эталона ${fr.file || '(пусто)'}` };
      }
      progress.set('score', 'running', `кадр ${num}/${summary.frameRefs.length}: ${fr.title}`);
      const frameDir = path.join(scoreDir, `frame-${String(num).padStart(2, '0')}`);
      const one = await runScoreOnce({
        args: ['score', '--page', page, '--name', fr.title, '--ref', refPath, '--out', frameDir],
        workDir,
        scoreDir: frameDir,
        tag: `score-${String(num).padStart(2, '0')}`,
      });
      if (one.interrupted) return one;
      if (!one.ok) return { ok: false, scoreWhy: `кадр «${fr.title}»: ${one.scoreWhy}` };
      collected.push({
        index: num,
        title: fr.title,
        refPath,
        resultPath: path.join(frameDir, 'result.png'),
        report: one.score,
      });
    }
    const frames = collected.map((c) => ({
      index: c.index,
      title: c.title,
      score: c.report.score,
      structuralFindings: c.report.structuralFindings,
      findings: c.report.findings,
    }));
    const worstMeta = worstFrame(frames);
    const worst = collected.find((c) => c.index === worstMeta.index) || collected[0];
    return {
      ok: true,
      score: worst.report,
      frames,
      sourceImagePath: worst.refPath,
      resultImagePath: worst.resultPath,
      screenFrame: worst.title,
    };
  }

  const refPath = path.join(figmaDir, 'reference.png');
  if (!fs.existsSync(refPath)) {
    return { ok: false, scoreWhy: `оценка не выполнена: нет reference.png в выводе ${tool}` };
  }
  const screenNode = summary.screen
    ? (summary.outline || []).find((n) => n.key === summary.screen)
    : null;
  const frameName = (screenNode && screenNode.name) || summary.root?.name;
  if (!frameName) {
    return { ok: false, scoreWhy: 'оценка не выполнена: в summary.json нет имени экранного фрейма' };
  }
  const one = await runScoreOnce({
    args: ['score', '--page', page, '--name', frameName, '--ref', refPath, '--out', scoreDir],
    workDir,
    scoreDir,
  });
  if (one.interrupted || !one.ok) return one;
  return {
    ok: true,
    score: one.score,
    frames: null,
    sourceImagePath: refPath,
    resultImagePath: path.join(scoreDir, 'result.png'),
    screenFrame: null,
  };
}

async function runOne(run) {
  const startedAt = new Date();
  const baseName = reportName(run, startedAt);
  const name = safeName(baseName);
  const page = uniquePageName(pageName(run, startedAt), baseName, name);
  const workDir = path.join(os.tmpdir(), 'figma-bench', name);
  fs.mkdirSync(workDir, { recursive: true });
  const { sourceFile, sourcePath } = copySource(run, workDir);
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
    let rawLog = '';
    try {
      rawLog = fs.readFileSync(logPath, 'utf8');
      stats = parseLog(run.agent, rawLog);
    } catch (err) {
      stats = null;
      result.error = result.error || `журнал не читается: ${err.message}`;
    }

    const sessionId = (stats && stats.sessionId) || sessionIdInText(run.agent, rawLog);
    const session = await captureSession({
      name,
      agent: run.agent,
      workDir,
      logPath,
      errPath,
      sessionId,
    });
    base.sessionDir = session.sessionDir || undefined;
    base.sessionWarning = session.sessionWarning || undefined;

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
    const scored = await scoreTarget({ run, page, sourcePath, workDir, progress });
    if (scored.interrupted || interrupted) {
      progress.set('score', 'warn', 'прерван');
      progress.skip('report');
      progress.set('result', 'fail', 'прерван');
      const entry = { ...base, status: 'interrupted', error: 'прерван', stats };
      appendRunsLog(logRecord(entry, null));
      return entry;
    }
    if (!scored.ok) {
      const error = base.agentWarning ? `${scored.scoreWhy} (агент: ${base.agentWarning})` : scored.scoreWhy;
      progress.set('score', 'fail', scored.scoreWhy);
      progress.skip('report');
      progress.set('result', 'fail', 'не оценён');
      const entry = { ...base, status: 'failed', error, stats };
      appendRunsLog(logRecord(entry, null));
      return entry;
    }
    const { score, frames } = scored;
    const scoreDetail = frames
      ? `total ${score.score.total} (худший из ${frames.length}: ${scored.screenFrame})`
      : `total ${score.score.total}`;
    progress.set('score', 'done', scoreDetail);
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
    const sourceExt = path.extname(scored.sourceImagePath).toLowerCase() || '.png';
    const sourceShot = `${name}-source${sourceExt}`;
    const resultShot = `${name}-result.png`;
    fs.copyFileSync(scored.sourceImagePath, path.join(screensRoot, sourceShot));
    fs.copyFileSync(scored.resultImagePath, path.join(screensRoot, resultShot));

    const entry = {
      ...base,
      status: 'ok',
      stats,
      score,
      frames: frames || undefined,
      timedOut: result.timedOut || undefined,
      screens: {
        source: `screens/${sourceShot}`,
        result: `screens/${resultShot}`,
        ...(scored.screenFrame ? { frame: scored.screenFrame } : {}),
      },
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
    if (session.sessionWarning) {
      progress.set('report', 'warn', `разбор сессии: ${session.sessionWarning}`);
    } else {
      progress.set('report', 'done', 'отчёт, скрины, сессия, runs.jsonl');
    }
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
    ...(entry.viewport ? { viewport: entry.viewport } : {}),
    page: entry.page,
    status: entry.status,
    total: score ? score.score.total : null,
    structure: score ? score.score.structure : null,
    similarity: score ? score.score.similarity : null,
    achieved: score ? score.score.total >= entry.threshold : null,
    ...(entry.frames
      ? {
          frames: entry.frames.map((f) => ({
            title: f.title,
            total: f.score.total,
            structure: f.score.structure,
            similarity: f.score.similarity,
          })),
        }
      : {}),
    stats: entry.stats ? statsRecord(entry.stats) : null,
    timedOut: entry.timedOut || false,
    agentWarning: entry.agentWarning || null,
    error: entry.error || null,
    report: entry.status === 'ok' ? `benchmark/results/${entry.name}.md` : null,
    ...(entry.sessionDir ? { session: `benchmark/results/${entry.sessionDir}` } : {}),
  };
}

function printDryRun(runs) {
  const now = new Date();
  console.log(`Сухой прогон: ${runs.length} прогон(ов), ничего не запускается.`);
  runs.forEach((run, i) => {
    const name = reportName(run, now);
    const page = pageName(run, now);
    const effort = ` · effort ${run.effortResolved}`;
    const vp = run.viewport ? ` · viewport ${run.viewport}` : '';
    console.log(`${i + 1}. ${run.agent}${effort} · ${run.model} · ${run.source}${vp} · t${run.threshold} → ${name}.md`);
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

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main().catch((err) => {
    console.error(err && err.stack ? err.stack : String(err));
    process.exit(1);
  });
}
