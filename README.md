# figbridge

**English** | [Русский](README.ru.md)

Open-source Figma MCP server with full read/write access through a local plugin — no REST API, no token, no rate limits. Turn pictures, HTML, PSD, PPTX or a description into editable Figma layouts, and designs into code. Works with Claude Code, OpenCode, Cursor, VS Code, GitHub Copilot and any MCP client.

- **Read and write** the open Figma file over a local WebSocket. Figma's REST API is read-only and capped — 6 calls a month on Starter, 200 a day on a Dev seat; figbridge doesn't use it.
- **Layout from anything:** a screenshot (`inspect_image` measures it), or a one-pass converter from HTML, PSD/PSB and PPTX. The result uses auto-layout and components, not hand-placed layers.
- **Quality checks:** `lint_layout` audits structure, `score_layout` compares a screen with its reference.
- **Skills** that teach the model to build editable layouts, served by the server to every client. With them, Sonnet, Haiku, DeepSeek and Kimi score 62–66 of 66 on structure, against 44–51 for most runs without.
- **`use_figma`** runs Plugin API scripts, compatible with Figma's own `figma-use` skills and `$fig` builder.
- Several AI tools can share one Figma at once. Written in Go, distributed via npm.

## Quick start

1. **Connect the server.** Claude Code — the server and the skills in one step:

   ```
   /plugin install figbridge --marketplace neyasbltb88/figbridge
   ```

   Any other MCP client:

   ```json
   {
     "mcpServers": {
       "figbridge": { "command": "npx", "args": ["-y", "@neyasbltb_88/figbridge"] }
     }
   }
   ```

   Configs for Cursor, VS Code, OpenCode and server options: [docs/installation.md](docs/installation.md).

2. **Install the Figma plugin.** In Figma Desktop: **Plugins → Development → Import plugin from manifest**, pick `manifest.json` from [plugin.zip](https://github.com/neyasbltb88/figbridge/releases), and run the plugin in your file.

3. **Ask your AI tool**, for example:

   - *Lay out `reference.png` on a new page with auto-layout and components, and check it with `score_layout` (85+).*
   - *Convert `landing.html` (or `design.psd`, `deck.pptx`) into an editable Figma layout.*
   - *Build a pricing section with three plan cards and a Monthly/Yearly toggle; make the card a component with variants.*
   - *Implement the selected frame as a React/Tailwind component with exact spacing, type and colors.*
   - *Run `lint_layout` on the selected frame and fix what it finds.*

## Documentation

- [Installation and configuration](docs/installation.md) — client configs, the plugin, server flags, troubleshooting
- [Tools](docs/tools.md) — every tool and MCP prompt, `use_figma`, the `--tools all` profile
- [Skills](docs/skills.md) — which skill to load when, connecting them in each client, benchmark results
- [Converters](docs/converters.md) — HTML, PSD/PSB and PPTX to Figma: output, what is supported, CLI
- [Development](docs/development.md) — building from source, the `score` command, tests
- [Benchmark](benchmark/README.md) — model runs on reference screens and how they are scored

## Related projects

- [magic-spells/figma-mcp-bridge](https://github.com/magic-spells/figma-mcp-bridge)
- [grab/cursor-talk-to-figma-mcp](https://github.com/grab/cursor-talk-to-figma-mcp)
- [gethopp/figma-mcp-bridge](https://github.com/gethopp/figma-mcp-bridge)

## Contributing

Issues and PRs are welcome.
