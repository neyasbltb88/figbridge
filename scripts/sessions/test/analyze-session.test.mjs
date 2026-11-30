import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { DatabaseSync } from 'node:sqlite';

const script = fileURLToPath(new URL('../analyze-session.mjs', import.meta.url));
const repoRoot = fileURLToPath(new URL('../../../', import.meta.url));

// A fake home under the repo's .claude/tmp: both stores are looked up from os.homedir().
function fakeHome(t) {
  const base = path.join(repoRoot, '.claude', 'tmp');
  fs.mkdirSync(base, { recursive: true });
  const home = fs.mkdtempSync(path.join(base, 'sessions-test-'));
  t.after(() => fs.rmSync(home, { recursive: true, force: true }));
  return home;
}

function run(home, args) {
  const result = spawnSync(process.execPath, [script, ...args], {
    encoding: 'utf8',
    env: { ...process.env, HOME: home, USERPROFILE: home },
  });
  assert.equal(result.status, 0, result.stderr);
  return result.stdout;
}

const at = (s) => new Date(Date.UTC(2026, 10, 28, 10, 0, s)).toISOString();

function claudeTranscript(home, project, id) {
  const dir = path.join(home, '.claude', 'projects', path.resolve(project).replace(/[^a-zA-Z0-9]/g, '-'));
  fs.mkdirSync(dir, { recursive: true });
  const usage = { input_tokens: 10, output_tokens: 20, cache_read_input_tokens: 100, cache_creation_input_tokens: 5 };
  const entries = [
    { type: 'user', timestamp: at(0), message: { role: 'user', content: 'Сверстай макет из catalog.html' } },
    {
      type: 'assistant',
      timestamp: at(2),
      message: {
        model: 'claude-sonnet',
        usage,
        content: [
          { type: 'text', text: 'Создаю страницу' },
          { type: 'tool_use', id: 'tu1', name: 'mcp__figma-mcp-go__create_page', input: { name: 'Bench' } },
        ],
      },
    },
    {
      type: 'user',
      timestamp: at(3),
      message: { role: 'user', content: [{ type: 'tool_result', tool_use_id: 'tu1', content: '{"id":"1:2"}' }] },
    },
    {
      type: 'assistant',
      timestamp: at(5),
      message: {
        model: 'claude-sonnet',
        usage,
        content: [{ type: 'tool_use', id: 'tu2', name: 'mcp__figma-mcp-go__create_tree', input: { tree: {} } }],
      },
    },
    {
      type: 'user',
      timestamp: at(6),
      message: {
        role: 'user',
        content: [{ type: 'tool_result', tool_use_id: 'tu2', is_error: true, content: [{ type: 'text', text: 'tree.type is required' }] }],
      },
    },
    { type: 'assistant', timestamp: at(8), message: { model: 'claude-sonnet', usage, content: [{ type: 'text', text: 'Готово' }] } },
  ];
  fs.writeFileSync(path.join(dir, `${id}.jsonl`), entries.map((e) => JSON.stringify(e)).join('\n') + '\n');
}

function opencodeStore(home, id) {
  const dir = path.join(home, '.local', 'share', 'opencode');
  fs.mkdirSync(dir, { recursive: true });
  const db = new DatabaseSync(path.join(dir, 'opencode.db'));
  db.exec(`
    CREATE TABLE session_v2 (id TEXT, directory TEXT, title TEXT, agent TEXT, model TEXT, parent_id TEXT,
      time_created INTEGER, time_updated INTEGER);
    CREATE TABLE session_message (id TEXT, session_id TEXT, seq INTEGER, data TEXT, time_updated INTEGER);
    CREATE TABLE session_part (session_id TEXT, message_id TEXT, ordinal INTEGER, data TEXT);
  `);
  const t0 = Date.parse(at(0));
  db.prepare('INSERT INTO session_v2 VALUES (?, ?, ?, ?, ?, NULL, ?, ?)').run(id, 'C:/work', null, 'build', 'kimi', t0, t0 + 9000);
  const message = db.prepare('INSERT INTO session_message VALUES (?, ?, ?, ?, ?)');
  message.run('m1', id, 1, JSON.stringify({ text: 'Сверстай макет из Nitro Coffee.html', time: { created: t0 } }), t0);
  message.run(
    'm2',
    id,
    2,
    JSON.stringify({
      agent: 'build',
      content: [],
      model: { providerID: 'opencode-go', id: 'kimi' },
      time: { created: t0 + 1000, completed: t0 + 8000 },
      tokens: { input: 300, output: 40, reasoning: 10, cache: { read: 1000, write: 0 } },
    }),
    t0 + 8000,
  );
  const part = db.prepare('INSERT INTO session_part VALUES (?, ?, ?, ?)');
  part.run(id, 'm2', 0, JSON.stringify({ type: 'reasoning', text: 'Сначала страница' }));
  part.run(
    id,
    'm2',
    1,
    JSON.stringify({
      type: 'tool',
      id: 'call1',
      name: 'execute',
      state: {
        status: 'completed',
        input: { code: 'return await tools["figma-mcp-go"].create_page({ name: "Nitro" });' },
        content: [{ type: 'text', text: '{"id":"7:1"}' }],
        metadata: { toolCalls: [{ tool: 'figma-mcp-go.create_page', status: 'completed' }] },
      },
      time: { ran: t0 + 2000, completed: t0 + 3000 },
    }),
  );
  part.run(id, 'm2', 2, JSON.stringify({ type: 'text', text: 'Готово' }));
  db.close();
}

test('Claude transcript: --json counts the calls and the error', (t) => {
  const home = fakeHome(t);
  const project = path.join(home, 'work');
  fs.mkdirSync(project);
  claudeTranscript(home, project, 'sess-1');
  const report = JSON.parse(run(home, ['--agent', 'claude', '--project', project, '--session', 'sess-1', '--json']));
  assert.equal(report.store.agent, 'claude');
  assert.equal(report.turns.toolCalls, 2);
  assert.equal(report.process.toolErrors, 1);
  assert.equal(report.tokens.output, 60);
  assert.deepEqual(report.errors.map((e) => e.tool), ['mcp__figma-mcp-go__create_tree']);
});

test('Claude transcript: --dump prints the prompt, the calls and their results', (t) => {
  const home = fakeHome(t);
  const project = path.join(home, 'work');
  fs.mkdirSync(project);
  claudeTranscript(home, project, 'sess-1');
  const dump = run(home, ['--agent', 'claude', '--project', project, '--session', 'sess-1', '--dump']);
  assert.match(dump, /\[user\] Сверстай макет из catalog\.html/);
  assert.match(dump, /\[assistant\] Создаю страницу/);
  assert.match(dump, />> mcp__figma-mcp-go__create_page \{"name":"Bench"\}/);
  assert.match(dump, /<< mcp__figma-mcp-go__create_page \{"id":"1:2"\}/);
  assert.match(dump, /<< mcp__figma-mcp-go__create_tree ERROR tree\.type is required/);

  const short = run(home, ['--agent', 'claude', '--project', project, '--session', 'sess-1', '--dump', '--max-result', '4']);
  assert.match(short, /ERROR tree …\[\+17\]/);
});

test('OpenCode store: --json and --dump read the session parts', (t) => {
  const home = fakeHome(t);
  opencodeStore(home, 'ses_test1');
  const report = JSON.parse(run(home, ['--agent', 'opencode', '--session', 'ses_test1', '--json']));
  assert.equal(report.store.agent, 'opencode');
  assert.equal(report.turns.toolCalls, 1);
  assert.equal(report.byTool[0].tool, 'execute:create_page');
  assert.equal(report.tokens.output, 50);

  const dump = run(home, ['--agent', 'opencode', '--session', 'ses_test1', '--dump']);
  assert.match(dump, /\[user\] Сверстай макет из Nitro Coffee\.html/);
  assert.match(dump, /\[think\] Сначала страница/);
  assert.match(dump, />> execute:create_page \{"code":/);
  assert.match(dump, /<< \{"id":"7:1"\}/);
  assert.match(dump, /\[assistant\] Готово/);
});
