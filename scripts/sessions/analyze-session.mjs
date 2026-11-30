#!/usr/bin/env node
/**
 * Summarises a skill run recorded in a session store: where the wall-clock time went (model /
 * tool / waiting for the user), what every tool call cost, how the run split into phases (one per
 * skill invoked along the chain), and which prompts, repeats and errors drove the cost back up.
 *
 * Two stores are supported and auto-detected:
 *   - Claude Code: ~/.claude/projects/<project-slug>/*.jsonl
 *   - OpenCode:    ~/.local/share/opencode/opencode.db (SQLite, read-only, via node:sqlite); message
 *                  blocks inline or, in newer stores, as session_part rows; code-mode `execute`
 *                  calls are named after the tools they ran (execute:create_tree+get_node)
 *
 * node analyze-session.mjs [--project <dir>] [--agent claude|opencode] [--session <id|path>[,...]]
 *                          [--match <text>] [--all] [--skill <name>[,...] | --last-turn
 *                          | --from <entry #>] [--to <entry #>] [--list] [--json]
 *                          [--dump [--max-result <n>]] [-h|--help]
 */

import { readdirSync, readFileSync, statSync, existsSync } from 'node:fs';
import { homedir } from 'node:os';
import { join, resolve, basename } from 'node:path';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);

const FLAGS = new Set(['list', 'last-turn', 'json', 'help', 'all', 'dump']);
const args = parseArgs(process.argv.slice(2));

/** A session that entered a skill worktree keeps its transcripts under the main tree it was launched from. */
function launchDir(cwd) {
    const match = /^(.*?)[\\/]\.claude[\\/]worktrees[\\/][^\\/]+/.exec(cwd);
    return match ? match[1] : cwd;
}

function parseArgs(argv) {
    const out = { project: launchDir(process.cwd()) };
    for (let i = 0; i < argv.length; i++) {
        const a = argv[i];
        if (a === '-h' || a === '--help') {
            out.help = true;
            continue;
        }
        if (!a.startsWith('--')) continue;
        const key = a.slice(2);
        out[key] = FLAGS.has(key) ? true : argv[++i];
    }
    return out;
}

const HELP = `analyze-session.mjs — where a skill run's time and tokens went.

Reads a session store — Claude Code transcripts (~/.claude/projects/<slug>/*.jsonl) or the OpenCode
database (~/.local/share/opencode/opencode.db) — and prints the wall-clock split (model / tools /
waiting on you / idle), the billed token counts, the run's phases, a per-tool table, the cost of
every prompt, repeated calls, tool errors, the call timeline and the heaviest results.

Usage
  node analyze-session.mjs [options]

Choosing the store      (default: auto — whichever has the newest session for the project)
  --agent <name>        claude or opencode, when both are present or to force one.
  --project <dir>       Directory whose sessions to read (default: the current directory, or the
                        main tree when it is inside <main>/.claude/worktrees/<name>). Claude Code
                        maps it to its transcript folder; OpenCode matches it against the session's
                        recorded directory.

Choosing the sessions  (default: the most recent session of that project)
  --session <id|path>   Session id, or (Claude Code) a path to a .jsonl file. Comma-separated ids
                        are stitched into one run, oldest first.
  --match <text>        The newest session whose raw text contains <text>.
  --all                 With --match: every matching session, stitched into one run.
  --list                List the project's sessions — id, modified, entry count, skills used,
                        first prompt — and exit. Narrowed by --match, honours --json.

Choosing the scope     (default: the whole session)
  --skill <name>       Narrow to the run of that skill. Comma-separated names are one chain: the
                        scope starts at the prompt that invoked the first name (a /<name> command,
                        or the first turn attributed to it) and ends at your next prompt after
                        the last turn attributed to any of them. Claude Code tags turns with the
                        running skill itself; OpenCode has no such tag, so attribution is derived
                        from the skill tool calls (a turn belongs to the last skill that loaded).
  --last-turn          Start at the last user prompt of the transcript.
  --from <entry #>     Start at this entry index (indices are the ones printed in "scope:").
  --to <entry #>       End at this entry index, inclusive. Combines with any of the above.

Output
  --json               Print the whole analysis as JSON instead of the text report.
  --dump               Print the scoped entries as the session went instead of the report: prompts,
                        assistant text and reasoning, every tool call with its arguments, and its
                        result. Each line starts with the entry # and its time (UTC).
  --max-result <n>     With --dump: cut each tool result to <n> characters (default 1500, 0 = whole).
  -h, --help           Show this help and exit.

Notes
  * Times come from entry timestamps: "think" is model time before a call, "exec" is the gap until
    its result arrives. AskUserQuestion waits count as waiting on you, not as tool time. OpenCode's
    \`question\` tool is counted as AskUserQuestion; its \`skill\`/\`subagent\` calls are reported as
    Skill/Agent.
  * Wall clock is summed per session, so the days between two sessions of one run are left out;
    the calendar span is printed beside it.
  * A phase is named after the last skill a turn was attributed to — unattributed turns after it
    stay in that phase, so "attributed" tells how much of it the name really covers.
  * Token counts are what the API billed on the main thread (OpenCode reasoning tokens are summed
    into output); subagent usage is rolled up separately. Tool-result sizes are characters — the
    token figure beside them is an estimate (~4 chars/token), not a billed number.

Examples
  node analyze-session.mjs --project /path/to/repo --list
  node analyze-session.mjs --project /path/to/repo --skill mr-review
  node analyze-session.mjs --project /path/to/repo --skill ms-task-workflow,plan-workflow,commit
  node analyze-session.mjs --project /path/to/repo --match "SPD-1234" --all
  node analyze-session.mjs --project /path/to/repo --agent opencode --last-turn
  node analyze-session.mjs --agent opencode --session ses_abc123 --dump --max-result 4000`;

if (args.help) {
    console.log(HELP);
    process.exit(0);
}

function fail(msg) {
    console.error(msg);
    process.exit(1);
}

// ---------------------------------------------------------------- claude store

/** Transcripts live in ~/.claude/projects/<cwd with every non-alphanumeric turned into `-`>. */
function claudeDir(cwd) {
    return join(homedir(), '.claude', 'projects', resolve(cwd).replace(/[^a-zA-Z0-9]/g, '-'));
}

function claudeFiles(dir) {
    if (!existsSync(dir)) return [];
    return readdirSync(dir)
        .filter(f => f.endsWith('.jsonl'))
        .map(f => ({ path: join(dir, f), mtime: statSync(join(dir, f)).mtimeMs }))
        .sort((a, b) => b.mtime - a.mtime);
}

function readEntries(path) {
    const entries = [];
    for (const line of readFileSync(path, 'utf8').split('\n')) {
        if (!line.trim()) continue;
        try {
            entries.push(JSON.parse(line));
        } catch {
            /* a half-written last line */
        }
    }
    return entries;
}

function claudeList() {
    return claudeFiles(claudeDir(args.project))
        .filter(f => !args.match || readFileSync(f.path, 'utf8').includes(args.match))
        .map(f => {
            const entries = readEntries(f.path);
            return {
                id: basename(f.path, '.jsonl'),
                sortKey: f.mtime,
                entries: entries.length,
                skills: [...new Set(entries.map(e => e.attributionSkill).filter(Boolean))],
                firstPrompt: promptLabel(entries.find(isHumanTurn) || {}, 60)
            };
        });
}

/** The transcripts to analyse, oldest first — several of them are one run split across sessions. */
function claudePick() {
    const dir = claudeDir(args.project);
    const files = claudeFiles(dir);
    if (!files.length) fail(`No Claude Code transcripts for this project: ${dir}`);
    let chosen;
    if (args.session) {
        chosen = args.session.split(',').map(s => {
            const key = s.trim();
            const hit = files.find(f => f.path === key || basename(f.path) === `${key}.jsonl`);
            if (!hit) fail(`No transcript "${key}" in ${dir}`);
            return hit;
        });
    } else if (args.match) {
        const hits = files.filter(f => readFileSync(f.path, 'utf8').includes(args.match));
        if (!hits.length) fail(`No transcript in ${dir} mentions "${args.match}"`);
        chosen = args.all ? hits : [hits[0]];
    } else {
        chosen = [files[0]];
    }
    return [...chosen].sort((a, b) => a.mtime - b.mtime).map(f => f.path);
}

function claudeLoad(paths) {
    const all = [];
    const subagents = new Map();
    for (const f of paths) {
        const id = basename(f, '.jsonl');
        for (const e of readEntries(f)) {
            e._session = id;
            all.push(e);
        }
        loadSubagents(f, subagents);
    }
    return { entries: all, subagents };
}

/** Subagent transcripts sit in <session>/subagents/, linked to their Agent call by a .meta.json. */
function loadSubagents(sessionPath, byToolUse) {
    const dir = join(sessionPath.replace(/\.jsonl$/, ''), 'subagents');
    if (!existsSync(dir)) return byToolUse;
    for (const f of readdirSync(dir).filter(f => f.endsWith('.meta.json'))) {
        const meta = JSON.parse(readFileSync(join(dir, f), 'utf8'));
        const transcript = join(dir, f.replace('.meta.json', '.jsonl'));
        if (!existsSync(transcript)) continue;
        const roll = {
            agentType: meta.agentType,
            turns: 0,
            tools: 0,
            output: 0,
            cacheWrite: 0,
            cacheRead: 0,
            models: new Set()
        };
        for (const e of readEntries(transcript)) {
            if (e.type !== 'assistant') continue;
            const u = e.message?.usage || {};
            roll.turns++;
            roll.tools += toolUses(e).length;
            roll.output += u.output_tokens || 0;
            roll.cacheWrite += u.cache_creation_input_tokens || 0;
            roll.cacheRead += u.cache_read_input_tokens || 0;
            if (e.message?.model) roll.models.add(e.message.model);
        }
        byToolUse.set(meta.toolUseId, roll);
    }
    return byToolUse;
}

// ---------------------------------------------------------------- opencode store

function opencodeDbPath() {
    return join(homedir(), '.local', 'share', 'opencode', 'opencode.db');
}

let dbHandle = null;
function openDb() {
    if (dbHandle) return dbHandle;
    let DatabaseSync;
    try {
        ({ DatabaseSync } = require('node:sqlite'));
    } catch {
        fail('This Node has no node:sqlite — it cannot read the OpenCode store. Use Node 22.5+ or pass --agent claude.');
    }
    const path = opencodeDbPath();
    if (!existsSync(path)) fail(`No OpenCode database at ${path}`);
    try {
        dbHandle = new DatabaseSync(path, { readOnly: true });
    } catch (error) {
        fail(`Cannot open ${path}: ${error.message}`);
    }
    return dbHandle;
}

/** Session directories are stored with forward slashes. */
const dirKey = p => resolve(p).replace(/\\/g, '/');

const isAssistantMsg = d => Array.isArray(d?.content) && !!d.agent;

function opencodeSessions() {
    return openDb()
        .prepare('SELECT id, directory, title, agent, model, parent_id, time_created, time_updated FROM session_v2')
        .all();
}

function opencodeList() {
    const key = dirKey(args.project);
    const rows = opencodeSessions().filter(s => !s.parent_id && dirKey(s.directory) === key);
    const out = [];
    for (const row of rows.sort((a, b) => b.time_updated - a.time_updated)) {
        const msgs = opencodeMessages(row.id);
        if (args.match && !msgs.some(m => m.raw.includes(args.match))) continue;
        const firstUser = msgs.find(({ d }) => typeof d.text === 'string')?.d;
        out.push({
            id: row.id,
            sortKey: row.time_updated,
            entries: msgs.length,
            skills: [...new Set(msgs.flatMap(({ d }) => skillCalls(d).map(c => c.state?.input?.id).filter(Boolean)))],
            firstPrompt: promptLabel(firstUser ? { message: { content: firstUser.text } } : {}, 60)
        });
    }
    return out;
}

function opencodePick() {
    const db = openDb();
    const key = dirKey(args.project);
    let rows;
    if (args.session) {
        rows = args.session.split(',').map(s => {
            const row = db.prepare('SELECT * FROM session_v2 WHERE id = ?').get(s.trim());
            if (!row) fail(`No OpenCode session "${s.trim()}"`);
            return row;
        });
    } else if (args.match) {
        const like = `%${args.match}%`;
        const hits = db
            .prepare(
                hasPartTable()
                    ? 'SELECT session_id FROM session_message WHERE data LIKE ? UNION SELECT session_id FROM session_part WHERE data LIKE ?'
                    : 'SELECT session_id FROM session_message WHERE data LIKE ? GROUP BY session_id'
            )
            .all(...(hasPartTable() ? [like, like] : [like]))
            .map(r => r.session_id);
        const full = opencodeSessions().filter(s => hits.includes(s.id) && !s.parent_id && dirKey(s.directory) === key);
        if (!full.length) fail(`No OpenCode session in ${key} mentions "${args.match}"`);
        rows = args.all ? full : [full.sort((a, b) => b.time_updated - a.time_updated)[0]];
    } else {
        rows = opencodeSessions().filter(s => !s.parent_id && dirKey(s.directory) === key)
            .sort((a, b) => b.time_updated - a.time_updated)
            .slice(0, 1);
        if (!rows.length) fail(`No OpenCode sessions for this project: ${key}`);
    }
    return rows.sort((a, b) => a.time_created - b.time_created);
}

const hasPartTable = () =>
    !!openDb().prepare("SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'session_part'").get();

/**
 * Newer OpenCode stores keep a message's text, reasoning and tool blocks as rows of session_part
 * (message_id + ordinal) and leave the message's own content empty; the rows have the same shape
 * as the old inline blocks, so they are put back in place.
 */
function opencodeParts(sessionId) {
    const byMessage = new Map();
    if (!hasPartTable()) return byMessage;
    const rows = openDb()
        .prepare('SELECT message_id, data FROM session_part WHERE session_id = ? ORDER BY message_id, ordinal ASC')
        .all(sessionId);
    for (const r of rows) {
        let block;
        try {
            block = JSON.parse(r.data);
        } catch {
            continue;
        }
        if (!byMessage.has(r.message_id)) byMessage.set(r.message_id, { blocks: [], raw: [] });
        const entry = byMessage.get(r.message_id);
        entry.blocks.push(block);
        entry.raw.push(r.data);
    }
    return byMessage;
}

function opencodeMessages(sessionId) {
    const parts = opencodeParts(sessionId);
    return openDb()
        .prepare('SELECT id, seq, data FROM session_message WHERE session_id = ? ORDER BY seq ASC')
        .all(sessionId)
        .map(r => {
            let d;
            try {
                d = JSON.parse(r.data);
            } catch {
                return { seq: r.seq, d: null, raw: r.data };
            }
            const p = parts.get(r.id);
            if (p && d && Array.isArray(d.content) && !d.content.length) {
                d.content = p.blocks;
                return { seq: r.seq, d, raw: [r.data, ...p.raw].join('\n') };
            }
            return { seq: r.seq, d, raw: r.data };
        })
        .filter(m => m.d && typeof m.d === 'object');
}

const toolBlocks = d => (isAssistantMsg(d) ? d.content.filter(b => b.type === 'tool') : []);
const skillCalls = d => toolBlocks(d).filter(b => b.name === 'skill' && b.state?.status === 'completed');

/**
 * OpenCode records no skill attribution, so it is derived here: from the first turn after a skill
 * tool call completed, until the next one. The message that loads the skill keeps the previous
 * attribution, mirroring Claude Code where attribution covers the skill's own turns.
 */
function opencodeLoad(rows) {
    const entries = [];
    const subagents = new Map();
    for (const row of rows) {
        const msgs = opencodeMessages(row.id);
        opencodeSubagents(row, msgs, subagents);
        let skill = null;
        for (const m of msgs) {
            const d = m.d;
            if (isAssistantMsg(d)) {
                const t = d.time?.completed ?? d.time?.streamed ?? d.time?.created;
                if (!isFinite(t)) continue;
                const u = d.tokens || {};
                entries.push({
                    type: 'assistant',
                    timestamp: new Date(t).toISOString(),
                    attributionSkill: skill,
                    message: {
                        model: d.model ? `${d.model.providerID}/${d.model.id}` : undefined,
                        usage: {
                            input_tokens: u.input || 0,
                            output_tokens: (u.output || 0) + (u.reasoning || 0),
                            cache_read_input_tokens: u.cache?.read || 0,
                            cache_creation_input_tokens: u.cache?.write || 0
                        },
                        // Results ride on their tool_use block (_result): OpenCode interleaves
                        // tools with generation inside one message, so no entry ordering can pair
                        // them, and the block's own ran→completed span is the exact runtime. Text and
                        // reasoning stay in place for --dump.
                        content: d.content.flatMap(openCodeBlock)
                    },
                    _session: row.id
                });
                for (const call of skillCalls(d)) skill = call.state.input.id;
            } else if (typeof d.text === 'string') {
                const t = d.time?.created;
                if (!isFinite(t)) continue;
                entries.push({
                    type: 'user',
                    timestamp: new Date(t).toISOString(),
                    message: { content: d.text },
                    _session: row.id
                });
            }
        }
    }
    return { entries, subagents };
}

/** One OpenCode message block as Claude Code content: text, thinking, or a tool_use carrying its result. */
function openCodeBlock(block) {
    if (block?.type === 'text') return [{ type: 'text', text: block.text || '' }];
    if (block?.type === 'reasoning') return [{ type: 'thinking', thinking: block.text || '' }];
    if (block?.type !== 'tool') return [];
    const { use, result } = mapTool(block);
    return [result ? { ...use, _result: result } : use];
}

/** OpenCode tool names/inputs mapped onto the Claude Code shapes the report already knows. */
function mapTool(block) {
    const state = block.state || {};
    const input = state.input || {};
    let use = { type: 'tool_use', id: block.id, name: block.name, input };
    if (block.name === 'question') use = { type: 'tool_use', id: block.id, name: 'AskUserQuestion', input };
    else if (block.name === 'skill') {
        use = { type: 'tool_use', id: block.id, name: 'Skill', input: { skill: input.id, args: input.prompt || '' } };
    } else if (block.name === 'subagent') {
        use = { type: 'tool_use', id: block.id, name: 'Agent', input: { subagent_type: input.agent, description: input.description } };
    }
    // Code mode: `execute` runs a script that calls the real tools (MCP ones included); OpenCode
    // lists them in the block's metadata — older stores one level deeper — with their own status.
    const meta = state.metadata || {};
    const nested = meta.toolCalls || meta.metadata?.toolCalls;
    let nestedError = false;
    if (block.name === 'execute' && Array.isArray(nested) && nested.length) {
        const names = [...new Set(nested.map(c => String(c.tool || '?').replace(/^[^.]+\./, '')))];
        use = { type: 'tool_use', id: block.id, name: `execute:${names.join('+')}`, input };
        nestedError = meta.error === true || meta.metadata?.error === true || nested.some(c => c.status === 'error');
    }
    const asText = v => (v == null ? '' : typeof v === 'string' ? v : JSON.stringify(v));
    // Code-mode results sit in `content`; other tools keep theirs in `output`, failures in `error`.
    const resultText =
        (Array.isArray(state.content) ? state.content : [])
            .map(c => (typeof c.text === 'string' ? c.text : JSON.stringify(c)))
            .join('\n') ||
        asText(state.output) ||
        asText(state.error);
    const ran = block.time?.ran ?? block.time?.created;
    const done = block.time?.completed;
    const result =
        isFinite(ran) && isFinite(done)
            ? { text: resultText, error: state.status === 'error' || nestedError, execMs: Math.max(0, done - ran) }
            : null;
    return { use, result };
}

/** Subagent sessions point at their parent; the Agent call's result text names the child id. */
function opencodeSubagents(row, msgs, byToolUse) {
    const db = openDb();
    const kids = db.prepare('SELECT * FROM session_v2 WHERE parent_id = ?').all(row.id);
    if (!kids.length) return byToolUse;
    const byId = new Map(kids.map(k => [k.id, k]));
    for (const m of msgs) {
        for (const b of toolBlocks(m.d)) {
            if (b.name !== 'subagent') continue;
            const text = (b.state?.content || []).map(c => c.text || '').join(' ');
            const kid = (text.match(/ses_[A-Za-z0-9]+/g) || []).map(h => byId.get(h)).find(Boolean);
            if (!kid) continue;
            const stats = opencodeMessages(kid.id).reduce(
                (acc, { d }) => {
                    if (!isAssistantMsg(d)) return acc;
                    acc.turns++;
                    acc.tools += toolBlocks(d).length;
                    return acc;
                },
                { turns: 0, tools: 0 }
            );
            byToolUse.set(b.id, {
                agentType: kid.agent,
                turns: stats.turns,
                tools: stats.tools,
                output: (kid.tokens_output || 0) + (kid.tokens_reasoning || 0),
                cacheWrite: kid.tokens_cache_write || 0,
                cacheRead: kid.tokens_cache_read || 0,
                models: new Set(kid.model ? [kid.model] : [])
            });
        }
    }
    return byToolUse;
}

// ---------------------------------------------------------------- select the store

function claudeProbe() {
    const files = claudeFiles(claudeDir(args.project));
    return files.length ? { latest: Math.max(...files.map(f => f.mtime)) } : null;
}

function opencodeProbe() {
    if (!existsSync(opencodeDbPath())) return null;
    try {
        const db = openDb();
        // Session rows lag one turn behind while it streams; message rows update live, so a
        // session being written right now still wins the "newest store" comparison.
        const row = db
            .prepare(
                `SELECT MAX(m) AS latest FROM (
                    SELECT MAX(time_updated) AS m FROM session_message
                    WHERE session_id IN (SELECT id FROM session_v2 WHERE parent_id IS NULL AND directory = ?)
                    UNION ALL
                    SELECT MAX(time_updated) AS m FROM session_v2 WHERE parent_id IS NULL AND directory = ?
                )`
            )
            .get(dirKey(args.project), dirKey(args.project));
        return row?.latest ? { latest: row.latest } : null;
    } catch {
        return null;
    }
}

function pickStore() {
    const wanted = args.agent;
    if (wanted && wanted !== 'claude' && wanted !== 'opencode') fail(`--agent must be claude or opencode, not "${wanted}"`);
    const claude = wanted === 'claude' ? claudeProbe() || { latest: 0 } : wanted ? null : claudeProbe();
    const opencode = wanted === 'opencode' ? opencodeProbe() || { latest: 0 } : wanted ? null : opencodeProbe();
    if (!claude && !opencode) {
        fail(
            `No sessions for this project in either store:\n` +
                `  claude:  ${claudeDir(args.project)}\n` +
                `  opencode: ${opencodeDbPath()} (directory ${dirKey(args.project)})`
        );
    }
    if (claude && (!opencode || claude.latest >= opencode.latest)) {
        return { agent: 'claude', path: claudeDir(args.project), list: claudeList, pick: claudePick, load: claudeLoad };
    }
    return { agent: 'opencode', path: opencodeDbPath(), list: opencodeList, pick: opencodePick, load: opencodeLoad };
}

const store = pickStore();

// ---------------------------------------------------------------- shared shape helpers

const ts = e => (e.timestamp ? Date.parse(e.timestamp) : NaN);

const blocks = e => (Array.isArray(e.message?.content) ? e.message.content : []);
const toolResults = e => blocks(e).filter(b => b.type === 'tool_result');
const toolUses = e => blocks(e).filter(b => b.type === 'tool_use');
const isHumanTurn = e => e.type === 'user' && !e.isSidechain && !e.isMeta && !toolResults(e).length;

function promptText(e) {
    const c = e.message?.content;
    if (typeof c === 'string') return c;
    return blocks(e)
        .filter(b => b.type === 'text')
        .map(b => b.text)
        .join(' ');
}

/** A prompt as one line: `/command its args` when it is one, otherwise its opening words. */
function promptLabel(e, max = 64) {
    const raw = promptText(e).replace(/\s+/g, ' ');
    const command = raw.match(/<command-name>\/?([\w-]+)<\/command-name>/);
    const cmdArgs = raw.match(/<command-args>([^<]*)<\/command-args>/);
    const body = command ? `/${command[1]} ${cmdArgs?.[1] || ''}` : raw;
    return body.replace(/\s+/g, ' ').trim().slice(0, max);
}

const dur = ms => (!isFinite(ms) ? '?' : ms >= 60000 ? `${(ms / 60000).toFixed(1)}m` : `${(ms / 1000).toFixed(1)}s`);
const kb = n => `${(n / 1024).toFixed(1)}kb`;
const clock = t => new Date(t).toISOString().slice(11, 19);
const num = n => Math.round(n).toLocaleString('en-US');
const pct = (part, whole) => (whole > 0 ? `${((100 * part) / whole).toFixed(0)}%` : '—');
const day = t => new Date(t).toISOString().slice(0, 16).replace('T', ' ');

/** ~4 chars per token — an estimate of what the result added to the context, not a billed count. */
const estTokens = chars => Math.round(chars / 4);

function summarizeInput(name, input = {}) {
    const f = v => String(v ?? '').replace(/\s+/g, ' ').slice(0, 72);
    if (name === 'AskUserQuestion') return f((input.questions || []).map(q => q.question).join(' | '));
    if (name === 'Agent') return f(`${input.subagent_type || 'agent'}: ${input.description || input.prompt}`);
    if (name === 'Skill') return f(input.skill + (input.args ? ` ${input.args}` : ''));
    if (input.command) return f(input.command);
    if (input.file_path) return f(input.file_path);
    if (input.path) return f(input.path);
    if (input.pattern) return f(input.pattern) + (input.path ? ` in ${f(input.path)}` : '');
    return f(input.description || input.prompt || JSON.stringify(input));
}

// ---------------------------------------------------------------- select

if (args.list) {
    const sessions = store.list();
    if (args.json) console.log(JSON.stringify(sessions, null, 2));
    else
        for (const s of sessions) {
            console.log(
                [
                    s.id,
                    new Date(s.sortKey).toISOString().slice(0, 16).replace('T', ' '),
                    `${s.entries} entries`,
                    s.skills.length ? `skills: ${s.skills.join(', ')}` : '',
                    s.firstPrompt
                ]
                    .filter(Boolean)
                    .join('  |  ')
            );
        }
    process.exit(0);
}

const picked = store.pick();
const { entries: all, subagents } = store.load(picked);
if (!all.length) fail(`Empty session: ${picked.map(p => (typeof p === 'string' ? p : p.id)).join(', ')}`);

// Bound the run at the prompt that started it. `attributionSkill` alone can't be the anchor — it
// sits on the skill's own turns, so the last one lands in the middle of the run.
const chain = args.skill ? args.skill.split(',').map(s => s.trim()).filter(Boolean) : [];
let start = 0;
let end = all.length;
let anchor = '';
if (args.from) {
    start = Number(args.from);
} else if (args['last-turn']) {
    for (let i = all.length - 1; i >= 0; i--) {
        if (isHumanTurn(all[i])) {
            start = i;
            anchor = 'the last user prompt';
            break;
        }
    }
    if (!anchor) console.error('! no user prompt found in this transcript — analysing the whole session');
} else if (chain.length) {
    const root = chain[0];
    // The prompt that ran the skill, not one that merely talks about it — a later "доработай
    // /mr-review" would otherwise anchor the scope past the run it is asking about.
    const escaped = root.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
    const command = new RegExp(`<command-name>/?${escaped}</command-name>`);
    for (let i = all.length - 1; i >= 0; i--) {
        if (isHumanTurn(all[i]) && command.test(promptText(all[i]))) {
            start = i;
            anchor = `the /${root} command`;
            break;
        }
    }
    // Model-invoked runs carry no command line; fall back to the first turn the harness attributed
    // to the skill, backed up to the prompt that triggered it.
    if (!anchor) {
        const first = all.findIndex(e => e.attributionSkill === root);
        if (first > 0) {
            start = first;
            for (let i = first; i >= 0; i--) {
                if (isHumanTurn(all[i])) {
                    start = i;
                    break;
                }
            }
            anchor = `first turn attributed to ${root}`;
        }
    }
    if (!anchor) console.error(`! "${root}" not found in these transcripts — analysing everything`);

    // End the run at your next prompt after the last turn any chain skill was attributed to —
    // otherwise the scope swallows whatever the session went on to do. Attribution covers only each
    // skill's own turns, so a name missing from the chain cuts the run short at that point.
    let lastAttributed = -1;
    for (let i = all.length - 1; i >= start; i--) {
        if (chain.includes(all[i].attributionSkill)) {
            lastAttributed = i;
            break;
        }
    }
    if (lastAttributed >= 0) {
        for (let i = lastAttributed + 1; i < all.length; i++) {
            if (isHumanTurn(all[i])) {
                end = i;
                break;
            }
        }
    }
}
if (args.to) end = Number(args.to) + 1;
const entries = all.slice(start, end);
const cutOff = all.slice(end);
const cutOffCalls = cutOff.reduce((n, e) => n + (e.type === 'assistant' ? toolUses(e).length : 0), 0);

// ---------------------------------------------------------------- dump

/** Cut to n characters (0 = no limit), saying how much was left out. */
function cut(value, n) {
    const text = String(value ?? '');
    return n > 0 && text.length > n ? `${text.slice(0, n)} …[+${text.length - n}]` : text;
}

function resultBody(content) {
    if (typeof content === 'string') return content;
    if (!Array.isArray(content)) return JSON.stringify(content ?? '');
    return content.map(c => (c.type === 'text' ? c.text : `<${c.type}>`)).join('\n');
}

/** The scoped entries as the session went: prompts, text, reasoning, calls and their results. */
function printDump(list, first, maxResult) {
    const names = new Map();
    const result = (head, name, error, body) =>
        console.log(`${head} << ${name ? `${name} ` : ''}${error ? 'ERROR ' : ''}${cut(body, maxResult)}`);
    for (const [k, e] of list.entries()) {
        if (e.isSidechain) continue;
        const t = ts(e);
        const head = `#${first + k}${isFinite(t) ? ` ${clock(t)}` : ''}`;
        if (e.type === 'assistant') {
            for (const b of blocks(e)) {
                if (b.type === 'text' && b.text?.trim()) console.log(`\n${head} [assistant] ${cut(b.text, 4000)}`);
                else if (b.type === 'thinking' && b.thinking?.trim()) console.log(`\n${head} [think] ${cut(b.thinking, 2000)}`);
                else if (b.type === 'tool_use') {
                    names.set(b.id, b.name);
                    console.log(`\n${head} >> ${b.name} ${cut(JSON.stringify(b.input ?? {}), 2500)}`);
                    if (b._result) result(head, '', b._result.error, b._result.text);
                }
            }
        } else if (isHumanTurn(e)) {
            console.log(`\n${head} [user] ${cut(promptText(e), 4000)}`);
        } else if (e.type === 'user' && e.isMeta) {
            console.log(`\n${head} [meta] ${cut(promptText(e), 300)}`);
        } else if (e.type === 'user') {
            for (const r of toolResults(e)) result(head, names.get(r.tool_use_id), r.is_error === true, resultBody(r.content));
        }
    }
}

if (args.dump) {
    const maxResult = args['max-result'] === undefined ? 1500 : Number(args['max-result']);
    if (!Number.isInteger(maxResult) || maxResult < 0) fail(`--max-result must be a whole number ≥ 0, not "${args['max-result']}"`);
    console.log(`# ${store.agent} — ${picked.map(p => (typeof p === 'string' ? basename(p, '.jsonl') : p.id)).join(', ')}`);
    printDump(entries, start, maxResult);
    process.exit(0);
}

// ---------------------------------------------------------------- walk

const usage = { input_tokens: 0, cache_creation_input_tokens: 0, cache_read_input_tokens: 0, output_tokens: 0 };
const models = new Set();
const byTool = new Map();
const repeats = new Map();
const calls = [];
const pending = new Map();
const phases = [];
const prompts = [];
const spans = new Map();
const errors = [];
const time = { model: 0, tool: 0, user: 0 };
let assistantTurns = 0;
let humanTurns = 0;
let asked = { n: 0, wait: 0 };
let prevAt = NaN;
let prevSession = null;
let pendingThink = 0;
/** Tool/user runtime booked through `_result` that must come back out of model time. */
let execShift = 0;

const newBucket = extra => ({
    entries: 0,
    attributed: 0,
    assistant: 0,
    human: 0,
    toolCalls: 0,
    model: 0,
    tool: 0,
    user: 0,
    output: 0,
    cacheWrite: 0,
    cacheRead: 0,
    chars: 0,
    from: null,
    to: null,
    execShift: 0,
    ...extra
});

let phase = null;
let prompt = null;

function openPhase(skill, i, t) {
    phase = newBucket({ skill, first: i, last: i, start: t, end: t });
    phases.push(phase);
}

function openPrompt(e, i, t) {
    prompt = newBucket({ label: promptLabel(e), first: i, last: i, start: t, end: t });
    prompts.push(prompt);
}

function account(bucket, i, t, e) {
    if (!bucket) return;
    bucket.entries++;
    bucket.last = i;
    bucket.end = t;
    if (e.attributionSkill) bucket.attributed++;
}

/** Book a finished call into chars/errors/per-tool/repeat counters. */
function settleCall(call, chars) {
    call.chars = chars;
    if (call.error) errors.push(call);
    if (phase) phase.chars += chars;
    if (prompt) prompt.chars += chars;
    const agg = byTool.get(call.name) || { n: 0, exec: 0, think: 0, chars: 0, errors: 0 };
    agg.n++;
    agg.exec += call.exec || 0;
    agg.think += call.think || 0;
    agg.chars += chars;
    agg.errors += call.error ? 1 : 0;
    byTool.set(call.name, agg);
    const key = `${call.name}(${call.input})`;
    const rep = repeats.get(key) || { n: 0, chars: 0, exec: 0 };
    rep.n++;
    rep.chars += chars;
    rep.exec += call.exec || 0;
    repeats.set(key, rep);
}

for (const [k, e] of entries.entries()) {
    const i = start + k;
    const t = ts(e);
    // Bookkeeping entries (mode, attachment, snapshots) carry no time of their own —
    // skip them so the gap they sit in stays attributed to whatever really caused it.
    const counts =
        !e.isSidechain && (e.type === 'assistant' || isHumanTurn(e) || (e.type === 'user' && toolResults(e).length));
    if (!counts || !isFinite(t)) continue;

    // A new transcript resumes the run days later: that gap belongs to no bucket.
    if (e._session !== prevSession) {
        prevAt = NaN;
        prevSession = e._session;
    }
    const span = spans.get(e._session) || { from: t, to: t, first: i };
    span.to = t;
    spans.set(e._session, span);

    const gap = isFinite(prevAt) ? t - prevAt : 0;
    prevAt = t;

    // A phase runs from one skill invocation to the next; turns the harness attributed to nothing
    // stay with the skill before them.
    if (e.attributionSkill && e.attributionSkill !== phase?.skill) openPhase(e.attributionSkill, i, t);
    else if (!phase) openPhase(null, i, t);

    if (e.type === 'assistant') {
        const u = e.message?.usage || {};
        assistantTurns++;
        if (e.message?.model) models.add(e.message.model);
        for (const key of Object.keys(usage)) usage[key] += u[key] || 0;
        time.model += gap;
        pendingThink += gap;
        for (const b of [phase, prompt]) {
            if (!b) continue;
            b.assistant++;
            b.model += gap;
            b.output += u.output_tokens || 0;
            b.cacheWrite += u.cache_creation_input_tokens || 0;
            b.cacheRead += u.cache_read_input_tokens || 0;
        }
        account(phase, i, t, e);
        account(prompt, i, t, e);

        const uses = toolUses(e);
        for (const [j, tu] of uses.entries()) {
            const call = {
                id: tu.id,
                name: tu.name,
                input: summarizeInput(tu.name, tu.input),
                at: t,
                entry: i,
                skill: phase?.skill || null,
                think: j === 0 ? pendingThink : 0,
                parallel: uses.length > 1,
                sub: subagents.get(tu.id)
            };
            calls.push(call);
            pending.set(tu.id, call);
            if (phase) phase.toolCalls++;
            if (prompt) prompt.toolCalls++;
            // OpenCode results ride on the call (`_result`): its runtime sits inside the gap this
            // entry already booked as model time, so hand it to the tool/user bucket and shift it
            // back out of model at the end.
            if (tu._result) {
                const waited = call.name === 'AskUserQuestion';
                const bucket = waited ? 'user' : 'tool';
                call.exec = tu._result.execMs;
                call.error = tu._result.error;
                time[bucket] += tu._result.execMs;
                execShift += tu._result.execMs;
                for (const b of [phase, prompt]) {
                    if (!b) continue;
                    b[bucket] += tu._result.execMs;
                    b.execShift += tu._result.execMs;
                }
                if (waited) {
                    asked.n++;
                    asked.wait += tu._result.execMs;
                }
                settleCall(call, tu._result.text.length);
            }
        }
        if (uses.length) pendingThink = 0;
        continue;
    }

    if (isHumanTurn(e)) {
        humanTurns++;
        time.user += gap;
        pendingThink = 0;
        if (phase) {
            phase.human++;
            phase.user += gap;
        }
        if (prompt) prompt.user += gap;
        account(phase, i, t, e);
        openPrompt(e, i, t);
        continue;
    }

    {
        const results = toolResults(e);
        // A tool_result's gap is the tool's own runtime — except AskUserQuestion, which is you answering.
        const waited = results.some(r => pending.get(r.tool_use_id)?.name === 'AskUserQuestion');
        time[waited ? 'user' : 'tool'] += gap;
        for (const b of [phase, prompt]) {
            if (b) b[waited ? 'user' : 'tool'] += gap;
        }
        if (waited) {
            asked.n++;
            asked.wait += gap;
        }
        account(phase, i, t, e);
        account(prompt, i, t, e);

        for (const r of results) {
            const call = pending.get(r.tool_use_id);
            const chars = typeof r.content === 'string' ? r.content.length : JSON.stringify(r.content ?? '').length;
            if (!call) continue;
            call.exec = t - call.at;
            call.error = r.is_error === true;
            settleCall(call, chars);
        }
    }
}

const times = entries.map(ts).filter(isFinite);
const sessionSpans = [...spans].map(([id, s]) => ({ id, ...s }));
// Summed per session: the days between two sessions of one run are nobody's time.
const wall = sessionSpans.reduce((s, x) => s + (x.to - x.from), 0);
const calendar = Math.max(...times) - Math.min(...times);
const t0 = Math.min(...times);
const resultChars = calls.reduce((s, c) => s + (c.chars || 0), 0);
const subRoll = [...subagents.values()].filter(s => calls.some(c => c.sub === s));
const repeated = [...repeats].filter(([, r]) => r.n > 1).sort((a, b) => b[1].chars - a[1].chars);

// OpenCode calls carry their results: their runtime was inside a gap booked as model time, so
// hand it back. Claude Code results arrive as their own entries and shift nothing.
time.model = Math.max(0, time.model - execShift);
for (const b of [...phases, ...prompts]) b.model = Math.max(0, b.model - b.execShift);

// Whatever no bucket claims: the session sitting open before the first prompt and after the last
// answer. Nobody's cost, but it is inside the wall clock, so name it instead of losing it.
const idle = Math.max(0, wall - time.model - time.tool - time.user);

// ---------------------------------------------------------------- report

if (args.json) {
    console.log(
        JSON.stringify(
            {
                store: { agent: store.agent, path: store.path },
                sessions: sessionSpans.map(s => ({
                    id: s.id,
                    from: new Date(s.from).toISOString(),
                    to: new Date(s.to).toISOString()
                })),
                project: resolve(args.project),
                models: [...models],
                scope: {
                    firstEntry: start,
                    lastEntry: end - 1,
                    totalEntries: all.length,
                    anchor: anchor || null,
                    chain,
                    wholeSession: !start && end === all.length,
                    leftOut: { entries: cutOff.length, toolCalls: cutOffCalls }
                },
                timeMs: { wall, calendar, model: time.model, tool: time.tool, user: time.user, idle },
                tokens: {
                    output: usage.output_tokens,
                    cacheWrite: usage.cache_creation_input_tokens,
                    cacheRead: usage.cache_read_input_tokens,
                    uncachedInput: usage.input_tokens,
                    toolResultChars: resultChars,
                    toolResultTokensEstimated: estTokens(resultChars)
                },
                turns: { assistant: assistantTurns, human: humanTurns, toolCalls: calls.length },
                process: {
                    prompts: humanTurns,
                    askUserQuestion: asked.n,
                    askUserQuestionWaitMs: asked.wait,
                    toolErrors: errors.length,
                    repeatedCalls: repeated.length
                },
                phases: phases.map(p => ({
                    skill: p.skill,
                    entries: p.entries,
                    attributedTurns: p.attributed,
                    firstEntry: p.first,
                    lastEntry: p.last,
                    from: new Date(p.start).toISOString(),
                    spanMs: p.end - p.start,
                    modelMs: p.model,
                    toolMs: p.tool,
                    userMs: p.user,
                    prompts: p.human,
                    toolCalls: p.toolCalls,
                    output: p.output,
                    cacheWrite: p.cacheWrite,
                    cacheRead: p.cacheRead,
                    chars: p.chars
                })),
                promptCosts: prompts.map(p => ({
                    entry: p.first,
                    label: p.label,
                    spanMs: p.end - p.start,
                    modelMs: p.model,
                    toolMs: p.tool,
                    toolCalls: p.toolCalls,
                    output: p.output,
                    cacheWrite: p.cacheWrite,
                    cacheRead: p.cacheRead,
                    chars: p.chars
                })),
                subagents: subRoll.map(s => ({
                    agentType: s.agentType,
                    models: [...s.models],
                    turns: s.turns,
                    toolCalls: s.tools,
                    output: s.output,
                    cacheWrite: s.cacheWrite,
                    cacheRead: s.cacheRead
                })),
                byTool: [...byTool]
                    .sort((x, y) => y[1].exec + y[1].think - (x[1].exec + x[1].think))
                    .map(([name, a]) => ({
                        tool: name,
                        calls: a.n,
                        thinkMs: a.think,
                        execMs: a.exec,
                        chars: a.chars,
                        errors: a.errors
                    })),
                repeats: repeated.map(([call, r]) => ({ call, times: r.n, chars: r.chars, execMs: r.exec })),
                errors: errors.map(c => ({ entry: c.entry, tool: c.name, input: c.input })),
                timeline: calls.map((c, i) => ({
                    n: i + 1,
                    tool: c.name,
                    input: c.input,
                    phase: c.skill,
                    entry: c.entry,
                    at: new Date(c.at).toISOString(),
                    offsetMs: c.at - t0,
                    thinkMs: isFinite(c.think) ? c.think : null,
                    execMs: isFinite(c.exec) ? c.exec : null,
                    chars: c.chars ?? null,
                    tokensEstimated: c.chars == null ? null : estTokens(c.chars),
                    parallel: c.parallel,
                    error: !!c.error,
                    subagent: c.sub ? c.sub.agentType : null
                }))
            },
            null,
            2
        )
    );
    process.exit(0);
}

console.log(`# Run in ${resolve(args.project)}`);
console.log(`store:   ${store.agent} — ${store.path}`);
for (const s of sessionSpans) console.log(`session: ${s.id}  ${day(s.from)} → ${day(s.to)}`);
const range = `entries #${start}–#${end - 1} of ${all.length}${anchor ? ` — ${anchor}` : ''}`;
console.log(`scope:   ${start || end < all.length ? range : 'everything loaded'}`);
if (chain.length) console.log(`chain:   ${chain.join(' → ')}`);
if (cutOffCalls) {
    console.log(
        `         ${cutOff.length} later entries left out (${cutOffCalls} tool calls) — ` +
            `if the run carried on in follow-ups, widen with --to <entry #>`
    );
}
console.log(`models:  ${[...models].join(', ') || '?'}`);

console.log(`\n## Time`);
const summed = sessionSpans.length > 1 ? ` (summed over ${sessionSpans.length} sessions)` : '';
console.log(`wall clock:        ${dur(wall)}${summed}`);
if (calendar > wall) console.log(`calendar span:     ${dur(calendar)} (first prompt → last answer)`);
console.log(`model generating:  ${dur(time.model)} (${pct(time.model, wall)})`);
console.log(`tools running:     ${dur(time.tool)} (${pct(time.tool, wall)})`);
console.log(`waiting on user:   ${dur(time.user)} (${pct(time.user, wall)})`);
console.log(`idle at the edges: ${dur(idle)} (${pct(idle, wall)})`);

console.log(`\n## Tokens (main thread, as billed)`);
console.log(`output:         ${num(usage.output_tokens)}`);
console.log(`cache writes:   ${num(usage.cache_creation_input_tokens)}`);
console.log(`cache reads:    ${num(usage.cache_read_input_tokens)}`);
console.log(`uncached input: ${num(usage.input_tokens)}`);
console.log(`assistant turns: ${assistantTurns}, prompts: ${humanTurns}, tool calls: ${calls.length}`);
console.log(`tool results added ${kb(resultChars)} ≈ ${num(estTokens(resultChars))} tokens of context (estimated)`);

console.log(`\n## Process`);
console.log(`prompts you sent:  ${humanTurns}`);
console.log(`AskUserQuestion:   ${asked.n} calls, ${dur(asked.wait)} waiting`);
console.log(`tool errors:       ${errors.length}`);
console.log(`repeated calls:    ${repeated.length} distinct (${repeated.reduce((s, [, r]) => s + r.n, 0)} calls)`);

console.log(`\n## Phases   (attributed = turns tagged with that skill; the rest are inferred)`);
console.log(
    `${'phase'.padEnd(20)} ${'range'.padStart(13)} ${'entries'.padStart(7)} ${'attrib'.padStart(7)} ` +
        `${'prompts'.padStart(8)} ${'calls'.padStart(6)} ${'model'.padStart(10)} ${'tool'.padStart(10)} ` +
        `${'user'.padStart(10)} ${'tokens'.padStart(10)}`
);
for (const p of phases) {
    const range = `#${p.first}–#${p.last}`;
    console.log(
        `${(p.skill || '(before the skill)').padEnd(20)} ${range.padStart(13)} ${String(p.entries).padStart(7)} ` +
            `${String(p.attributed).padStart(7)} ${String(p.human).padStart(8)} ${String(p.toolCalls).padStart(6)} ` +
            `${dur(p.model).padStart(10)} ${dur(p.tool).padStart(10)} ${dur(p.user).padStart(10)} ` +
            `${num(p.output + p.cacheWrite).padStart(10)}`
    );
}
console.log(`tokens = output + cache writes`);

if (subRoll.length) {
    console.log(`\n## Subagents`);
    for (const s of subRoll) {
        console.log(
            `${s.agentType} [${[...s.models].join(',')}]: ${s.turns} turns, ${s.tools} tool calls, ` +
                `${num(s.output)} output, ${num(s.cacheWrite)} cache writes, ${num(s.cacheRead)} cache reads`
        );
    }
}

console.log(`\n## By tool   (think = model time before the call, exec = tool runtime)`);
console.log(`tool                   n      think       exec    payload  errors`);
for (const [name, a] of [...byTool].sort((x, y) => y[1].exec + y[1].think - (x[1].exec + x[1].think))) {
    console.log(
        `${name.padEnd(20)} ${String(a.n).padStart(3)} ${dur(a.think).padStart(10)} ${dur(a.exec).padStart(10)} ` +
            `${kb(a.chars).padStart(10)} ${String(a.errors || '').padStart(7)}`
    );
}

// Each prompt with what answering it cost: a step re-run after a correction shows up as a second
// expensive prompt with the same subject.
const cost = p => p.output + p.cacheWrite;
const shown =
    prompts.length > 30
        ? [...prompts]
              .sort((a, b) => cost(b) - cost(a))
              .slice(0, 30)
              .sort((a, b) => a.first - b.first)
        : prompts;
const trimmed = shown.length < prompts.length ? `   (the 30 costliest of ${prompts.length})` : '';
console.log(`\n## Cost per prompt${trimmed}`);
console.log(`entry     model       tool  calls     tokens  prompt`);
for (const p of shown) {
    console.log(
        `${String('#' + p.first).padStart(5)} ${dur(p.model).padStart(9)} ${dur(p.tool).padStart(10)} ` +
            `${String(p.toolCalls).padStart(6)} ${num(p.output + p.cacheWrite).padStart(10)}  ${p.label}`
    );
}

if (repeated.length) {
    console.log(`\n## Repeated calls   (same tool, same target — the second one paid for context it already had)`);
    for (const [call, r] of repeated.slice(0, 15)) {
        console.log(`${String(r.n).padStart(3)}×  ${kb(r.chars).padStart(9)}  ${dur(r.exec).padStart(8)}  ${call}`);
    }
}

if (errors.length) {
    console.log(`\n## Failed calls`);
    for (const c of errors.slice(0, 10)) console.log(`#${c.entry}  ${c.name}(${c.input})`);
}

console.log(`\n## Timeline   (∥ = issued in parallel with its neighbours, ! = failed)`);
let lastPhase;
for (const [i, c] of calls.entries()) {
    if (c.skill !== lastPhase) {
        console.log(`--- ${c.skill || '(before the skill)'}`);
        lastPhase = c.skill;
    }
    console.log(
        `${String(i + 1).padStart(3)} ${clock(c.at)} +${dur(c.at - t0).padStart(6)} ` +
            `think ${dur(c.think).padStart(6)} exec ${dur(c.exec).padStart(6)} ${kb(c.chars || 0).padStart(9)} ` +
            `${c.parallel ? '∥' : ' '}${c.error ? '!' : ' '}${c.name}(${c.input})`
    );
}

console.log(`\n## Heaviest tool results`);
for (const c of [...calls].sort((a, b) => (b.chars || 0) - (a.chars || 0)).slice(0, 12)) {
    console.log(
        `${kb(c.chars || 0).padStart(9)} ≈ ${String(num(estTokens(c.chars || 0))).padStart(8)} tok  ` +
            `${c.name}(${c.input})`
    );
}
