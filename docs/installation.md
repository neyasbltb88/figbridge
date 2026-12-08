# Installation and configuration

**English** | [Русский](installation.ru.md)

The server runs with `npx` — nothing to build. To run your own build instead, see [Development](development.md).

## 1. Connect the server to your AI tool

**Claude Code** — the plugin adds the server and the [skills](skills.md) at once:

```
/plugin install figbridge --marketplace neyasbltb88/figbridge
```

or the server alone:

```bash
claude mcp add -s project figbridge -- npx -y @neyasbltb_88/figbridge@latest
```

**.mcp.json** (Claude and other MCP-compatible tools)
```json
{
  "mcpServers": {
    "figbridge": {
      "command": "npx",
      "args": ["-y", "@neyasbltb_88/figbridge"]
    }
  }
}
```

**.vscode/mcp.json** (Cursor / VS Code / GitHub Copilot)
```json
{
  "servers": {
    "figbridge": {
      "type": "stdio",
      "command": "npx",
      "args": ["-y", "@neyasbltb_88/figbridge"]
    }
  }
}
```

**OpenCode** — from the command line (add `--global` for every project):

```bash
opencode mcp add figbridge -- npx -y @neyasbltb_88/figbridge@latest
```

or in `opencode.json` (project root, or `~/.config/opencode/opencode.json` for every project):

```json
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "servers": {
      "figbridge": {
        "type": "local",
        "command": ["npx", "-y", "@neyasbltb_88/figbridge"]
      }
    }
  }
}
```

## 2. Install the Figma plugin

1. In Figma Desktop: **Plugins → Development → Import plugin from manifest**.
2. Select `manifest.json` from [plugin.zip](https://github.com/neyasbltb88/figbridge/releases).
3. Run the plugin in the Figma file you want to work on and keep it open: closing it drops the connection.

The plugin window shows the connection, the plugin's and the server's versions (a banner when they differ: update the plugin), the call that is running and the last five calls with their time and errors.

One Figma file holds the connection: running the plugin in a second file takes it over, and the first shows **Reconnect** instead of reconnecting by itself.

Several AI tools can work with the same Figma at once: each starts its own server process, and they elect a leader on port `1994` that holds the plugin connection. The port must be free.

## Server options

Add flags after the package name, e.g. `"args": ["-y", "@neyasbltb_88/figbridge", "--tools", "all"]`, or set the environment variable.

| Flag | Variable | Effect |
|------|----------|--------|
| `--tools core\|all` | `FIGMA_MCP_TOOLS` | Tool profile. `core` (default) leaves out ten single-purpose tools that `create_tree` and `update_node` cover; `all` adds them back — [list](tools.md#extra-tools---tools-all). Any other value stops the server with an error |
| `--no-exec` | `FIGMA_MCP_NO_EXEC=1` | Do not offer `use_figma` to this client. Other clients of the same Figma still get it; to refuse code execution for all of them, untick **Allow code execution** in the plugin window |
| `--no-skills` | `FIGMA_MCP_NO_SKILLS=1` | Do not serve the skills (resources, prompts, instructions) — for benchmark runs without them |
| — | `FIGMA_MCP_BROWSER` | Browser for the HTML and PSD converters instead of the installed Chrome or Edge |

## Troubleshooting

- **The server does not connect on the first start.** The first `npx` run downloads the package and can take longer than the client's connect timeout (30 s in Claude Code). Reconnect: `/mcp` in Claude Code.
- **A screenshot call fails after 20 s.** Figma renders exports only while its window is on screen — not minimized or covered by other windows.
- **Calls fail at once as "stuck".** Writes and scripts run one at a time; one that outlived its timeout blocks the rest. Press **Stop** in the plugin window to free the queue — the abandoned call may still change the file.
- **A call fails naming two server versions.** Another AI tool runs a server of a different version and holds port `1994` as the leader: restart that tool so both use the same version.
