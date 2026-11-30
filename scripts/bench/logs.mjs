// Parses the journals a bench run leaves behind — Claude Code's stream-json and OpenCode's json —
// into one statistics structure: tool calls, errors, rework, score_layout passes, tokens, cost,
// turns and the model's final answer.

const MUTATIONS = ['update_node', 'resize_nodes', 'move_nodes'];
const MCP_PREFIX = 'mcp__figma-mcp-go__';

function emptyStats(agent) {
  return {
    agent,
    sessionId: null,
    calls: {},
    mcpCalls: 0,
    otherCalls: 0,
    errors: [],
    reworks: { repeatedMutations: 0, deletes: 0, createTreeRetries: 0 },
    scores: [],
    scoreCalls: 0,
    lintCalls: 0,
    turns: null,
    tokens: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 },
    cost: null,
    final: '',
  };
}

export function reworkTotal(stats) {
  const r = stats.reworks;
  return r.repeatedMutations + r.deletes + r.createTreeRetries;
}

function textOf(content) {
  if (typeof content === 'string') return content;
  if (Array.isArray(content)) {
    return content
      .map((part) => (part && typeof part.text === 'string' ? part.text : ''))
      .join(' ');
  }
  return '';
}

// nodeIDsOf reads the targets of a mutation call: nodeId, or nodeIds as an array or a string.
function nodeIDsOf(input) {
  if (!input || typeof input !== 'object') return [];
  const ids = [];
  if (typeof input.nodeId === 'string') ids.push(input.nodeId);
  const many = input.nodeIds;
  if (Array.isArray(many)) {
    for (const id of many) if (typeof id === 'string') ids.push(id);
  } else if (typeof many === 'string') {
    for (const id of many.split(/[\s,]+/)) if (id) ids.push(id);
  }
  return ids;
}

function normalizedIDs(input) {
  return nodeIDsOf(input).map((id) => id.replace(/[-_]/g, ':'));
}

function addCall(stats, name) {
  stats.calls[name] = (stats.calls[name] || 0) + 1;
  stats.mcpCalls++;
}

// mutationStats counts a delete, and a repeat mutation: one whose target an earlier update_node,
// resize_nodes or move_nodes already touched.
function mutationStats(stats, name, input, touched) {
  if (name === 'delete_nodes') {
    stats.reworks.deletes++;
    return;
  }
  if (!MUTATIONS.includes(name)) return;
  const ids = normalizedIDs(input);
  if (ids.some((id) => touched.has(id))) stats.reworks.repeatedMutations++;
  for (const id of ids) touched.add(id);
}

function number(v) {
  return typeof v === 'number' && Number.isFinite(v) ? v : undefined;
}

function scoreFromObject(value, depth = 0) {
  if (!value || depth > 6) return null;
  if (typeof value === 'string') {
    const parsed = tryJSON(value);
    return parsed === undefined ? null : scoreFromObject(parsed, depth + 1);
  }
  if (typeof value !== 'object') return null;
  if (value.score && typeof value.score === 'object') {
    const s = value.score;
    // A score_layout report has structure and similarity; lint_layout's score has only total and max.
    if (number(s.total) !== undefined && (number(s.structure) !== undefined || number(s.similarity) !== undefined)) {
      return {
        total: number(s.total),
        structure: number(s.structure),
        similarity: number(s.similarity),
        parts: s.parts && typeof s.parts === 'object' ? s.parts : undefined,
      };
    }
  }
  for (const key of Object.keys(value)) {
    const found = scoreFromObject(value[key], depth + 1);
    if (found) return found;
  }
  return null;
}

function tryJSON(text) {
  try {
    return JSON.parse(text);
  } catch {
    return undefined;
  }
}

// scoresInText finds score_layout reports in a tool answer: a JSON report, or its text inside a
// larger string. A report seen twice (text and structure) counts once.
export function scoresInText(text) {
  const out = [];
  const seen = new Set();
  const push = (score) => {
    if (!score || number(score.total) === undefined) return;
    const key = JSON.stringify([score.total, score.structure, score.similarity]);
    if (seen.has(key)) return;
    seen.add(key);
    out.push(score);
  };
  const direct = scoreFromObject(text);
  if (direct) push(direct);
  const re = /"total"\s*:\s*(-?[\d.]+)[\s\S]{0,160}?"structure"\s*:\s*(-?[\d.]+)[\s\S]{0,160}?"similarity"\s*:\s*(-?[\d.]+)/g;
  let m;
  while ((m = re.exec(text))) {
    push({ total: Number(m[1]), structure: Number(m[2]), similarity: Number(m[3]) });
  }
  return out;
}

function usageOf(message) {
  const u = message && message.usage;
  if (!u) return null;
  return {
    input: number(u.input_tokens) || 0,
    output: number(u.output_tokens) || 0,
    cacheRead: number(u.cache_read_input_tokens) || 0,
    cacheWrite: number(u.cache_creation_input_tokens) || 0,
  };
}

function addUsage(tokens, usage) {
  tokens.input += usage.input;
  tokens.output += usage.output;
  tokens.cacheRead += usage.cacheRead;
  tokens.cacheWrite += usage.cacheWrite;
}

// lastErrorInText finds the agent's own failure message, e.g. OpenCode's provider.no-route or a
// lost connection. It can sit far from the journal's end, so the whole text is scanned.
export function lastErrorInText(text) {
  const lines = String(text).split('\n');
  for (let i = lines.length - 1; i >= 0; i--) {
    let message;
    try {
      message = JSON.parse(lines[i]);
    } catch {
      continue;
    }
    if (message && message.type === 'error' && message.error && message.error.message) {
      const kind = message.error.type ? `${message.error.type}: ` : '';
      return `${kind}${message.error.message}`;
    }
    if (message && message.type === 'result' && (message.is_error || /error/i.test(String(message.subtype)))) {
      return [message.subtype, message.result].filter(Boolean).join(': ');
    }
  }
  return '';
}

// parseClaudeLog reads `claude -p --output-format stream-json` lines.
export function parseClaudeLog(text) {
  const stats = emptyStats('claude');
  const tools = new Map(); // tool_use id → { name, input }
  const touched = new Set();
  const seenMessages = new Map(); // message id → usage
  let createTreeErrored = false;
  let result = null;

  for (const line of String(text).split('\n')) {
    if (!line.trim()) continue;
    const message = tryJSON(line);
    if (!message || typeof message !== 'object') continue;
    if (!stats.sessionId && typeof message.session_id === 'string' && message.session_id) {
      stats.sessionId = message.session_id;
    }

    if (message.type === 'assistant' && message.message) {
      const usage = usageOf(message.message);
      if (usage && message.message.id) {
        if (!seenMessages.has(message.message.id)) seenMessages.set(message.message.id, usage);
      } else if (usage) {
        seenMessages.set(`no-id-${seenMessages.size}`, usage);
      }
      for (const block of message.message.content || []) {
        if (block.type !== 'tool_use') continue;
        const mcp = typeof block.name === 'string' && block.name.startsWith(MCP_PREFIX);
        const name = mcp ? block.name.slice(MCP_PREFIX.length) : block.name;
        const input = block.input || {};
        if (mcp) {
          addCall(stats, name);
          mutationStats(stats, name, input, touched);
          if (name === 'score_layout') stats.scoreCalls++;
          if (name === 'lint_layout') stats.lintCalls++;
          if (name === 'create_tree' && createTreeErrored) stats.reworks.createTreeRetries++;
        } else {
          stats.otherCalls++;
        }
        tools.set(block.id, { name, mcp, input });
      }
    }

    if (message.type === 'user' && message.message) {
      for (const block of message.message.content || []) {
        if (block.type !== 'tool_result') continue;
        const tool = tools.get(block.tool_use_id);
        const answer = textOf(block.content);
        if (block.is_error) {
          stats.errors.push({ tool: tool ? tool.name : 'unknown', text: answer.slice(0, 200) });
          if (tool && tool.name === 'create_tree') createTreeErrored = true;
        } else if (tool && tool.name === 'create_tree') {
          createTreeErrored = false;
        }
        if (tool && tool.name === 'score_layout' && !block.is_error) {
          stats.scores.push(...scoresInText(answer));
        }
      }
    }

    if (message.type === 'result') result = message;
  }

  for (const usage of seenMessages.values()) addUsage(stats.tokens, usage);
  if (result) {
    const usage = usageOf({ usage: result.usage });
    if (usage) {
      stats.tokens = {
        input: usage.input,
        output: usage.output,
        cacheRead: usage.cacheRead,
        cacheWrite: usage.cacheWrite,
      };
    }
    stats.turns = number(result.num_turns) ?? null;
    stats.cost = number(result.total_cost_usd) ?? null;
    if (typeof result.result === 'string') stats.final = result.result;
  }
  return stats;
}

// sliceCall returns the text inside the call's parentheses, strings and nested brackets included.
function sliceCall(code, openIndex) {
  let depth = 0;
  let quote = '';
  for (let i = openIndex; i < code.length; i++) {
    const c = code[i];
    if (quote) {
      if (c === '\\') i++;
      else if (c === quote) quote = '';
      continue;
    }
    if (c === '"' || c === "'" || c === '`') {
      quote = c;
      continue;
    }
    if (c === '(') depth++;
    else if (c === ')') {
      depth--;
      if (depth === 0) return code.slice(openIndex + 1, i);
    }
  }
  return code.slice(openIndex + 1);
}

// mcpCallsInCode reads tools["figma-mcp-go"].<name>(…) calls from an execute script.
export function mcpCallsInCode(code) {
  const calls = [];
  const re = /tools\["figma-mcp-go"\]\.(\w+)\s*\(/g;
  let m;
  while ((m = re.exec(code))) {
    calls.push({ name: m[1], args: sliceCall(code, re.lastIndex - 1) });
  }
  return calls;
}

function idsInArgs(args) {
  const ids = [];
  const re = /\bnodeIds?\s*:\s*(\[[^\]]*\]|"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*')/g;
  let m;
  while ((m = re.exec(args))) {
    for (const s of m[1].matchAll(/["']([^"']+)["']/g)) ids.push(s[1]);
  }
  return ids;
}

function looksLikeError(text) {
  if (/"isError"\s*:\s*true|isError:\s*true/.test(text)) return true;
  if (/"failed"\s*:\s*[1-9]/.test(text)) return true;
  if (/"success"\s*:\s*false/.test(text)) return true;
  if (/(^|\n)Error:|"text"\s*:\s*"Error:/.test(text)) return true;
  return false;
}

// parseOpenCodeLog reads `opencode run --format json` lines; MCP tools are called from execute
// scripts as tools["figma-mcp-go"].<name>(…).
export function parseOpenCodeLog(text) {
  const stats = emptyStats('opencode');
  const touched = new Set();
  let createTreeErrored = false;
  let steps = 0;

  for (const line of String(text).split('\n')) {
    if (!line.trim()) continue;
    const message = tryJSON(line);
    if (!message || typeof message !== 'object') continue;
    const part = message.part || {};
    const sid = message.sessionID || part.sessionID;
    if (!stats.sessionId && typeof sid === 'string' && sid) {
      stats.sessionId = sid;
    }

    if (message.type === 'step_finish') {
      steps++;
      if (typeof part.cost === 'number') stats.cost = (stats.cost || 0) + part.cost;
      const t = part.tokens;
      if (t && typeof t === 'object') {
        stats.tokens.input += number(t.input) || 0;
        stats.tokens.output += number(t.output) || 0;
        const cache = t.cache || {};
        stats.tokens.cacheRead += number(cache.read) || 0;
        stats.tokens.cacheWrite += number(cache.write) || 0;
      }
      continue;
    }

    if (message.type === 'text' && typeof part.text === 'string' && part.text.trim()) {
      stats.final = part.text;
      continue;
    }

    if (message.type !== 'tool_use' || part.type !== 'tool') continue;
    const state = part.state || {};
    if (part.tool === 'execute' && state.input && typeof state.input.code === 'string') {
      for (const call of mcpCallsInCode(state.input.code)) {
        addCall(stats, call.name);
        if (MUTATIONS.includes(call.name)) {
          const ids = idsInArgs(call.args).map((id) => id.replace(/[-_]/g, ':'));
          if (ids.some((id) => touched.has(id))) stats.reworks.repeatedMutations++;
          for (const id of ids) touched.add(id);
        }
        if (call.name === 'delete_nodes') stats.reworks.deletes++;
        if (call.name === 'score_layout') stats.scoreCalls++;
        if (call.name === 'lint_layout') stats.lintCalls++;
        if (call.name === 'create_tree' && createTreeErrored) stats.reworks.createTreeRetries++;
      }
      const output = String(state.output ?? '');
      const failed = state.status === 'error' || looksLikeError(output);
      if (state.status === 'error') {
        stats.errors.push({
          tool: 'execute',
          text: String(state.error || output || 'execute failed').slice(0, 200),
        });
      } else if (failed) {
        stats.errors.push({ tool: 'execute', text: output.slice(0, 200) });
      }
      if (/tools\["figma-mcp-go"\]\.create_tree\s*\(/.test(state.input.code)) {
        createTreeErrored = state.status === 'error' || looksLikeError(output);
      }
      if (state.status !== 'error' && output) {
        for (const score of scoresInText(output)) {
          const last = stats.scores[stats.scores.length - 1];
          if (!last || last.total !== score.total || last.structure !== score.structure) stats.scores.push(score);
        }
      }
    } else if (part.tool) {
      stats.otherCalls++;
      if (state.status === 'error') {
        stats.errors.push({
          tool: part.tool,
          text: String(state.error || state.output || 'failed').slice(0, 200),
        });
      }
    }
  }
  stats.turns = steps || null;
  return stats;
}

// sessionIdInText extracts the session id from an agent journal without walking every tool call.
export function sessionIdInText(agent, text) {
  for (const line of String(text).split('\n')) {
    if (!line.trim()) continue;
    const message = tryJSON(line);
    if (!message || typeof message !== 'object') continue;
    if (agent === 'claude') {
      if (typeof message.session_id === 'string' && message.session_id) return message.session_id;
    } else {
      const sid = message.sessionID || message.part?.sessionID;
      if (typeof sid === 'string' && sid) return sid;
    }
  }
  return null;
}

// parseLog picks the parser by agent.
export function parseLog(agent, text) {
  return agent === 'claude' ? parseClaudeLog(text) : parseOpenCodeLog(text);
}
