import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';

import { parseClaudeLog, parseLog, parseOpenCodeLog, reworkTotal, sessionIdInText } from '../logs.mjs';

function fixture(name) {
  return fs.readFileSync(new URL(`./fixtures/${name}`, import.meta.url), 'utf8');
}

test('Claude stream-json: calls, errors, rework, scores, tokens, cost, final', () => {
  const stats = parseClaudeLog(fixture('claude.jsonl'));
  assert.equal(stats.mcpCalls, 11);
  assert.equal(stats.otherCalls, 1);
  assert.deepEqual(stats.calls, {
    create_page: 1,
    create_tree: 2,
    update_node: 2,
    resize_nodes: 1,
    move_nodes: 1,
    delete_nodes: 1,
    lint_layout: 1,
    score_layout: 2,
  });
  assert.equal(stats.errors.length, 1);
  assert.equal(stats.errors[0].tool, 'create_tree');
  assert.match(stats.errors[0].text, /tree\.type is required/);
  assert.deepEqual(stats.reworks, { repeatedMutations: 3, deletes: 1, createTreeRetries: 1 });
  assert.equal(reworkTotal(stats), 5);
  assert.deepEqual(stats.scores.map((s) => s.total), [71.2, 78.4]);
  assert.equal(stats.scoreCalls, 2);
  assert.equal(stats.lintCalls, 1);
  assert.deepEqual(stats.tokens, { input: 22, output: 15865, cacheRead: 439794, cacheWrite: 49530 });
  assert.equal(stats.turns, 15);
  assert.equal(stats.cost, 0.4007934);
  assert.match(stats.final, /Сверстал макет/);
});

test('OpenCode json: execute scripts, errors, rework, scores, tokens, cost, final', () => {
  const stats = parseOpenCodeLog(fixture('opencode.jsonl'));
  assert.equal(stats.mcpCalls, 10);
  assert.deepEqual(stats.calls, {
    create_page: 1,
    create_tree: 3,
    update_node: 2,
    delete_nodes: 1,
    lint_layout: 1,
    score_layout: 2,
  });
  assert.equal(stats.errors.length, 1);
  assert.match(stats.errors[0].text, /tree\.type is required/);
  assert.deepEqual(stats.reworks, { repeatedMutations: 1, deletes: 1, createTreeRetries: 1 });
  assert.deepEqual(stats.scores.map((s) => s.total), [62.5, 70.1], 'lint_layout scores are not score_layout passes');
  assert.equal(stats.scoreCalls, 2);
  assert.equal(stats.lintCalls, 1);
  assert.deepEqual(stats.tokens, { input: 3000, output: 500, cacheRead: 1100, cacheWrite: 0 });
  assert.equal(stats.turns, 2);
  assert.equal(stats.cost, 0.03);
  assert.equal(stats.final, 'Готово. Сверстал макет на новой странице.');
});

test('mcpCallsInCode reads several calls and their node ids', async () => {
  const { mcpCallsInCode } = await import('../logs.mjs');
  const calls = mcpCallsInCode(
    'const a = await tools["figma-mcp-go"].update_node({ nodeIds: ["1:2", "1:3"], width: 10 });\n' +
      'await tools["figma-mcp-go"].move_nodes({ nodeId: "1:4", x: 0 });',
  );
  assert.deepEqual(calls.map((c) => c.name), ['update_node', 'move_nodes']);
  assert.match(calls[0].args, /nodeIds/);
  assert.match(calls[1].args, /nodeId/);
});

test('lastErrorInText finds an error far from the journal end', async () => {
  const { lastErrorInText } = await import('../logs.mjs');
  const error = JSON.stringify({
    type: 'error',
    error: { type: 'provider.transport', message: 'Connection lost while reading the response: ECONNRESET' },
  });
  const filler = Array.from({ length: 5000 }, (_, i) => JSON.stringify({ type: 'text', part: { text: `line ${i}` } })).join('\n');
  assert.equal(
    lastErrorInText(`${error}\n${filler}`),
    'provider.transport: Connection lost while reading the response: ECONNRESET',
  );
});

test('parseLog picks the parser by agent', () => {
  assert.equal(parseLog('claude', fixture('claude.jsonl')).agent, 'claude');
  assert.equal(parseLog('opencode', fixture('opencode.jsonl')).agent, 'opencode');
});

test('sessionId is read from Claude system/init and OpenCode json events', () => {
  const claude = fixture('claude.jsonl');
  const opencode = fixture('opencode.jsonl');
  assert.equal(parseClaudeLog(claude).sessionId, 'sess-claude-fixture');
  assert.equal(sessionIdInText('claude', `/c/.bin/claude\n${claude}`), 'sess-claude-fixture');
  assert.equal(parseOpenCodeLog(opencode).sessionId, 'ses_test');
  assert.equal(sessionIdInText('opencode', opencode), 'ses_test');
  assert.equal(sessionIdInText('claude', '{"type":"assistant"}\n'), null);
});
