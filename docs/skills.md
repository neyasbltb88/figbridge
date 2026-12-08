# Skills

**English** | [Русский](skills.ru.md)

Skills teach the model to use the tools well — above all, to lay out a screen so that the result is editable: auto-layout instead of hand-set positions, one text node per paragraph, components and instances for everything that repeats.

| Skill | Load it |
|-------|---------|
| `figma-layout` | before laying out a screen, a section or a card from a picture, an HTML/PSD file, or a description |
| `figma-ui-design` | before designing a screen or section from a description or on top of an existing design system |
| `figma-components` | before building anything that repeats or has states |
| `figma-edit` | before changing or syncing a screen that already exists |
| `figma-plugin-api` | before the first `use_figma` call that changes the file |
| `figma-read` | before inspecting or analysing a design |

The skills live in [`skills/`](../skills/). The server serves them itself, so every client can get them:

- **MCP resources** `skill://<name>/SKILL.md` and `skill://<name>/references/<file>`;
- **MCP prompts** named after the skills;
- the server's `instructions` (sent in `initialize`) tell the model which skill to read before which work.

## Connecting

**Claude Code** — the plugin installs the MCP server and the skills in one step (Claude Code 2.1.275 or later):

```
/plugin install figbridge --marketplace neyasbltb88/figbridge
```

Older versions: `/plugin marketplace add neyasbltb88/figbridge`, then `/plugin install figbridge@figbridge`. If you already added the server with `claude mcp add`, remove it, or keep it and use the plugin for the skills only. The first start may outlive the connect timeout — see [Troubleshooting](installation.md#troubleshooting).

**OpenCode** loads skills from `.claude/skills` of the project and of your home directory, and from the paths in its config. Point it at a checkout of this repository:

```json
{
  "$schema": "https://opencode.ai/config.json",
  "skills": { "paths": ["/absolute/path/to/figbridge/skills"] }
}
```

or copy the `skills/figma-*` directories into `~/.claude/skills/`.

**Other clients** read the `instructions` and fetch a skill as the resource `skill://figma-layout/SKILL.md` or the prompt `figma-layout`. Where a client shows neither, paste the skill into the conversation or the system prompt.

## Results

Three reference screens ([`benchmark/`](../benchmark/README.md)) laid out from a picture, scored by `lint_layout` (structure, out of 66):

| Model | without skills | with skills |
|-------|----------------|-------------|
| Claude Sonnet 5.5 (Claude Code) | 47–51 | 64–66 |
| DeepSeek V4.1 Flash (OpenCode) | 51–66 | 66 |
| Kimi for Coding (OpenCode) | 51 | 66 |
| Claude Haiku 5.5 (Claude Code subagent) | 44–51 | 62–66 |

With the skills every finished run reused components and instances throughout and, but for two Haiku runs (catalog 1282 px tall instead of 1316, landing-bank 4979 instead of 4880), matched the reference's size; without them most runs built no components at all. Details, screenshots next to the references and what the runs cost: [`benchmark/results/legacy/2026-11-25-summary.md`](../benchmark/results/legacy/2026-11-25-summary.md).
