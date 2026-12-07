# figbridge

**English** | [Русский](README.ru.md)

Figma MCP — Free, No Rate Limits

Open-source Figma MCP server with full read/write access via plugin — no REST API, no rate limits. Turn text, pictures, HTML, or PSD into editable Figma designs and designs into real code. Works with Claude Code, OpenCode, Cursor, VS Code, GitHub Copilot, and any MCP-compatible AI tool.

**Highlights**
- No Figma API token required
- No rate limits — free plan friendly
- **Read and Write** live Figma data via local plugin bridge
- Declarative `create_tree` builder and `use_figma` JS runtime (compatible with Figma's `figma-use` / `$fig`)
- Lay out editable screens from **plain images/screenshots** (`inspect_image`, auto-layout, components) as well as one-pass **HTML** (`html_to_tree`), **PSD/PSB** (`psd_to_tree`), and **PPTX** (`pptx_to_tree`) conversion
- Built-in layout quality checks (`lint_layout`, `score_layout`) and embedded skills
- Supports multiple AI tools simultaneously (leader election on port 1994)
- Written in Go, distributed via npm

---

## Why this exists

Most Figma MCP servers rely on the **Figma REST API**, which is read-only and imposes strict rate limits:

| Plan | Limit |
|------|-------|
| Starter / View / Collab | **6 tool calls/month** |
| Pro / Org (Dev seat) | 200 tool calls/day |
| Enterprise | 600 tool calls/day |

Experimenting with AI tools burns through that quota in minutes. `figbridge` **doesn't use the REST API at all** — it connects directly to the open Figma file through a local plugin over WebSocket for full read/write access with no API token and no rate limits.

---

## Installation & Setup

Install via `npx` — no build step required. Follow the steps below.

### 1. Configure your AI tool

**Claude Code CLI**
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
      "args": [
        "-y",
        "@neyasbltb_88/figbridge"
      ]
    }
  }
}
```

**OpenCode CLI** (add `--global` to make it available in every project)
```bash
opencode mcp add figbridge -- npx -y @neyasbltb_88/figbridge@latest
```

**opencode.json** (project root, or `~/.config/opencode/opencode.json` for every project)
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

### 2. Install the Figma plugin

1. In Figma Desktop: **Plugins → Development → Import plugin from manifest**
2. Select `manifest.json` from the [plugin.zip](https://github.com/neyasbltb88/figbridge/releases)
3. Run the plugin inside any Figma file

The plugin window follows Figma's theme and shows the connection, the plugin's and the server's versions (a banner when they differ: update the plugin), the call that is running and the last five calls with their time and errors. Writes and scripts run one at a time: one that outlives its timeout makes the next ones fail at once as "stuck", and the window shows **Stop**, which frees the queue — the abandoned call may still change the file. One Figma file holds the connection: running the plugin in a second file takes it over, and the first shows **Reconnect** instead of reconnecting by itself.

---

## Example Prompts

Once the plugin is connected, you can ask your AI tool in plain language. Examples for the main workflows:

**Lay out a screen from an image or screenshot**
> Lay out `reference.png` on a new Figma page using auto-layout and components for repeated elements. Measure the image with `inspect_image`, extract any photos from it, and verify the result with `score_layout` (target 85+).

**Convert an HTML page to Figma**
> Convert `landing.html` into an editable Figma layout via `html_to_tree`, check for any missing fonts, build the tree on the current page, and compare against the reference with `score_layout`.

**Convert a Photoshop `.psd` / `.psb` file to Figma**
> Import `design.psd` into Figma using `psd_to_tree` and `create_tree`, list any fallback warnings or missing fonts, and verify the resulting frame with `score_layout`.

**Create a UI section or component system from a description**
> Build a pricing section with 3 plan cards (Free, Pro, Enterprise) and a Monthly/Yearly toggle. Turn the card into a component with variants and text/boolean properties, and lay out the section with auto-layout.

**Inspect a Figma design and turn it into code**
> Inspect the currently selected frame in Figma (`get_design_context`, `get_styles`, `get_variable_defs`, `get_screenshot`) and implement it as a responsive React/Tailwind component matching the exact spacing, typography, and colors.

**Audit and fix an existing layout**
> Run `lint_layout` on the selected frame and fix all structural issues — replace manual x/y positioning with auto-layout (`wrap_in_auto_layout`), merge split text lines, convert repeated cards into component instances, and give layers meaningful names.

**Run bulk edits via Plugin API (`use_figma`)**
> Using `use_figma`, find all text nodes on the current page with font size 14 and color `#666666`, bind them to the `Text/Muted` local style, and rename their parent frames to match their section headings.

---

## Skills

Skills teach the model how to use the tools well — above all, how to lay out a screen from a picture so that the result is editable: auto-layout instead of hand-set positions, one text node per paragraph, components and instances for everything that repeats.

| Skill | Load it |
|-------|---------|
| `figma-layout` | before laying out a screen, a section or a card from a picture, an HTML/PSD file, or a description |
| `figma-ui-design` | before designing a screen or section from a description or on top of an existing design system |
| `figma-components` | before building anything that repeats or has states |
| `figma-edit` | before changing or syncing a screen that already exists |
| `figma-plugin-api` | before the first `use_figma` call that changes the file |
| `figma-read` | before inspecting or analysing a design |

The skills live in [`skills/`](skills/). The server also serves them itself, so every client gets them:

- **MCP resources** `skill://<name>/SKILL.md` and `skill://<name>/references/<file>`;
- **MCP prompts** named after the skills;
- the server's `instructions` (sent in `initialize`) tell the model which skill to read before which work.

### Claude Code

Install the plugin — the MCP server and the skills in one step (Claude Code 2.1.275 or later):

```
/plugin install figbridge --marketplace neyasbltb88/figbridge
```

Older versions: `/plugin marketplace add neyasbltb88/figbridge`, then `/plugin install figbridge@figbridge`. The plugin starts the server with `npx`; the first start downloads the package and can take longer than Claude Code's 30-second connect timeout — run `/mcp` to reconnect. If you already added the server with `claude mcp add`, remove it, or keep it and use the plugin for the skills only.

### OpenCode

OpenCode loads skills from `.claude/skills` of the project and of your home directory, and from the paths in its config. Point it at the skills of a checkout of this repository:

**opencode.json**
```json
{
  "$schema": "https://opencode.ai/config.json",
  "skills": { "paths": ["/absolute/path/to/figbridge/skills"] }
}
```

or copy the `skills/figma-*` directories into `~/.claude/skills/`.

### Other clients

Clients without skill support read the `instructions` and fetch a skill as the resource `skill://figma-layout/SKILL.md` or the prompt `figma-layout`. Where a client shows neither, paste the skill into the conversation or the system prompt.

### Results

Three reference screens ([`benchmark/`](benchmark/README.md)) laid out from a picture, scored by `lint_layout` (structure, out of 66):

| Model | without skills | with skills |
|-------|----------------|-------------|
| Claude Sonnet 5.5 (Claude Code) | 47–51 | 64–66 |
| DeepSeek V4.1 Flash (OpenCode) | 51–66 | 66 |
| Kimi for Coding (OpenCode) | 51 | 66 |
| Claude Haiku 5.5 (Claude Code subagent) | 44–51 | 62–66 |

With the skills every finished run reused components and instances throughout and, but for two Haiku runs (catalog 1282 px tall instead of 1316, landing-bank 4979 instead of 4880), matched the reference's size; without them most runs built no components at all. Details, screenshots next to the references and what the runs cost: [`benchmark/results/legacy/2026-11-25-summary.md`](benchmark/results/legacy/2026-11-25-summary.md).

---

## Running Locally (from source)

Build the server and the plugin yourself instead of using the npm package and `plugin.zip`.

### Requirements

- [Go](https://go.dev/dl/) 1.26.1 or newer
- [Node.js](https://nodejs.org/) 18 or newer
- Figma Desktop (development plugins can't be imported in the browser)

### 1. Build

From the repository root, install the plugin dependencies once:

```bash
npm run install:plugin
```

Then build:

```bash
npm run build          # server + plugin
npm run build:server   # server only → bin/figbridge (bin/figbridge.exe on Windows)
npm run build:plugin   # plugin only → plugin/dist/ (manifest.json, code.js, index.html)
```

On Windows, `build:server` also writes two launchers next to the binary: `bin/figbridge.cmd` (cmd, PowerShell) and `bin/figbridge` (Git Bash). They hold the binary's absolute path, so you can copy them into any folder on your `PATH` and run `figbridge` from any console. Rebuilding updates the binary in place, so copied launchers keep working; copy them again only if you move the repository.

### 2. Configure your AI tool

Point it at the built binary instead of `npx`, using its absolute path.

**Claude Code CLI**
```bash
claude mcp add -s user figbridge -- /absolute/path/to/figbridge/bin/figbridge
```

**.mcp.json**
```json
{
  "mcpServers": {
    "figbridge": {
      "command": "/absolute/path/to/figbridge/bin/figbridge"
    }
  }
}
```

**OpenCode CLI**
```bash
opencode mcp add --global figbridge -- /absolute/path/to/figbridge/bin/figbridge
```

**opencode.json**
```json
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "servers": {
      "figbridge": {
        "type": "local",
        "command": ["/absolute/path/to/figbridge/bin/figbridge"]
      }
    }
  }
}
```

On Windows, add `.exe` to the path, e.g. `C:/path/to/figbridge/bin/figbridge.exe`.

### 3. Install the Figma plugin

1. In Figma Desktop: **Plugins → Development → Import plugin from manifest**
2. Select `plugin/dist/manifest.json`
3. Run the plugin inside any Figma file and restart your AI tool

The plugin shows **Connected** once the server is running. Keep the plugin open while you work: closing it drops the connection. The server listens on port `1994`, so the port must be free.

After pulling changes, run `npm run build` again. Figma picks up the rebuilt plugin the next time you run it.

### 4. Score a screen from the command line

`figbridge score` runs `score_layout` without an AI tool — for benchmarks and calibration. Figma has to be open with the plugin running; the command talks to the server already on port `1994` or becomes it.

```bash
bin/figbridge score --node 92:4788 --ref benchmark/sources/catalog.png --out .claude/tmp/score
bin/figbridge score --page "Catalog" --ref benchmark/sources/catalog.png
```

`--node` is the root frame, or `--page` takes the largest top-level frame of that page other than `Components`. The report is printed as JSON; `--out` also saves `score.json` and `result.png` (the root rendered at the reference's width; a reference 2× or 3× wider than the root is a Retina picture and counts at 1×). Exit code 1 on an error, 2 on wrong flags.

### 5. Lay out a page from HTML

An HTML file becomes a Figma layout in one converter pass — the `html_to_tree` tool in the AI tool, or the same converter from the command line:

```bash
bin/figbridge html-to-tree page.html                      # writes page.figma/ beside the file
bin/figbridge html-to-tree page.html --components=false   # plain frames without Components
bin/figbridge html-to-tree deck.html --width 1920 --height 1080 --frames 1,2
```

The converter renders the file in the installed Chrome or Edge (headless; `FIGMA_MCP_BROWSER` points at another browser) and writes `page.figma/`: `tree.json` (built in Figma with `create_tree`'s `treePath`), `reference.png` (the browser's screenshot — the reference picture `score_layout` compares against), `summary.json` and the `icons/`, `images/`, `fonts/` the tree uses. With the plugin connected `html_to_tree` also places the references on the current page itself, locked and left of the layout: one `Reference` the size of reference.png, or — for a board of slides — one `Reference / <frame>` per frame, each with its own screenshot in `frames/`; a repeated call replaces the reference it placed before (never a layer of yours with the same name), and `placeReference: false` turns the placement off. The summary lists the outline of the tree with node keys, the fonts with their status in Figma (install the TTF of every face marked missing, then restart Figma), the components built from repeated blocks — masters in a `Components` frame (with "Компоненты" and "Иконки" sections), copies as instances with text, boolean and icon-swap properties — and the repeats left as plain copies, with the reason; `components: false` skips building components and leaves plain frames.

Convert only HTML you trust — your own or generated pages, not one from an unknown source: the browser runs the page's scripts with access to the local files (`file://`) and to the network.

Supported: auto-layout from flex/grid/flow geometry (uneven gaps become spacers or nested stacks), text with mixed styling as ranges, backgrounds (including repeating gradients), borders, shadows, corner radii, icons as SVG, SVG curved text (`<textPath>`) as glyph outlines (or rotated character layers when the font file is missing), rotated graphic subtrees, pictures, a board of iframes as one frame per slide. The summary's warnings name what did not convert: rotated blocks with text are built upright, blend modes are dropped, geometry that does not line up falls back to coordinates. Copies that differ in more than texts, optional children and icons (a photo, a style) stay plain nodes.

### 6. Lay out a page from PSD

A Photoshop file (`.psd` / `.psb`) converts in one pass with `psd_to_tree` or from the command line:

```bash
bin/figbridge psd-to-tree design.psd                 # writes design.figma/ beside the file
bin/figbridge psd-to-tree design.psd --scale 0.5     # override 72 / dpi default scale
bin/figbridge psd-to-tree deck.psd --artboards 1,2   # convert selected artboards
```

A PowerPoint presentation (`.pptx`) converts in one pass with `pptx_to_tree` or from the command line:

```bash
bin/figbridge pptx-to-tree deck.pptx                 # writes deck.figma/ beside the file
bin/figbridge pptx-to-tree deck.pptx --slides 1,3    # convert selected slides
```

The converter parses the file in headless Chrome or Edge (`psd.js`) and writes `design.figma/`: `tree.json`, `summary.json`, `reference.png` (the PSD composite, when saved with Maximize Compatibility), `frames/` (artboard crops), `images/` and `icons/`. Coordinates and node sizes are scaled by `72 / dpi` (144 dpi → `0.5`) unless `--scale` is passed, while `images/` and `reference.png` stay at full resolution.

Supported as editable Figma nodes: groups and artboards (`unwrap: true` root + `Reference / <artboard>`), text with runs/alignment/rotation, vector primitives (`rectangle`, `ellipse`) and `combine` SVG paths, solid/gradient fills and strokes, drop/inner shadows, solid glows, color/gradient overlays, clipping groups, pixel/vector masks, and Figma-compatible blend modes. Unsupported features (warped/vertical text, skewed text, boolean path operations, pattern fills, bevel/satin, unsupported blend modes, missing Maximize Compatibility composite) fall back to layer raster and appear in `warnings` with the node key.

---

## Available Tools

### Tool profiles — `--tools all`

By default the server leaves out ten single-purpose tools whose work `create_tree` and `update_node` do: `create_frame`, `create_rectangle`, `create_ellipse`, `create_text`, `set_text`, `set_fills`, `set_strokes`, `move_nodes`, `resize_nodes`, `rename_node`. The model chooses among fewer tools with no near-duplicates, and the tool list sent with every request is a quarter shorter (about 55 KB instead of 73 KB); the tool descriptions, prompts and skills never point at the ten. `--tools all` (or `FIGMA_MCP_TOOLS=all`) adds them back, for prompts and scripts written for them; `--tools core` is the default. Any other value stops the server with an error naming the allowed ones.

```json
"args": ["-y", "@neyasbltb_88/figbridge", "--tools", "all"]
```

### Run code — `use_figma`

| Tool | Description |
|------|-------------|
| `use_figma` | Run JavaScript against the Figma Plugin API in the open file |

`use_figma` follows the contract of Figma's own MCP tool of the same name, so scripts written by the rules of Figma's `figma-use` skills run here unchanged:

- the code is plain JS with top-level `await` and `return`; the returned value comes back as JSON, nodes as `{id, name, type}`, `console.log` output as a separate block;
- the runtime adds Figma's conveniences over the public Plugin API: `figma.createAutoLayout()`, `node.set()`, `node.query()` / `node.matches()` with CSS-like selectors, `node.tree()`, `await node.screenshot()` and `figma.io.write()` (images come back in the response), `node.placeholder`, `page.findPlacement()`;
- the `$fig` plan builder from the Cursor variant of the skills is there too: it loads fonts, applies properties in the right order and builds the whole tree in one pass;
- a failed call reports `safeToRetryWithoutCanvasRead` — whether the script may have changed the document before failing;
- one call is one undo step (Ctrl+Z).

Differences from Figma's own tool: the script runs in the file open in Figma (`fileKey` is ignored), on the page the user is on; only ids from this file are accepted — no library keys.

Turning it off: start the server with `--no-exec` (or set `FIGMA_MCP_NO_EXEC=1`) and this client is not offered the tool at all — other clients connected to the same Figma (each runs its own server process) still are; untick **Allow code execution** in the plugin window and calls from every client are refused.

Screenshots (`node.screenshot()`, `get_screenshot`, `save_screenshots`) need the Figma window on screen: while it is minimized or covered by other windows Figma does not render exports, and the call fails after 20 s with a hint.

### Write — Create

| Tool | Description |
|------|-------------|
| `create_tree` | Build a whole section or screen in one call from a JSON tree of nodes — or from `treePath`, a tree.json on disk (from `html_to_tree`, `psd_to_tree`, or `pptx_to_tree`), with a short answer and `keys` picking the ids to return; repeated items as components and instances; optional `unwrap: true` on the root promotes its children directly onto the parent; optional `lines` on text nodes checks line-wrap count (`text-wrap-mismatch` in `lint_layout`) |
| `create_frame` | Create a frame with optional auto-layout, fill, and parent — only with `--tools all` |
| `create_rectangle` | Create a rectangle with optional fill and corner radius — only with `--tools all` |
| `create_ellipse` | Create an ellipse or circle — only with `--tools all` |
| `create_text` | Create a text node (font loaded automatically) — only with `--tools all` |
| `import_image` | Import a PNG/JPG/GIF from disk or base64 as a rectangle or a node's fill; a picture over Figma's 4096px limit comes in as a frame of tiles (a fill is scaled down); `locked` and `replace` for reference pictures — `replace` swaps the reference placed before under the same parent, not the user's layers of that name |
| `import_svg` | Create vector layers from SVG markup or an `.svg` file (`filePath` or `path`) — icons, logos, simple graphics |
| `create_page` | Create a page, with an optional canvas `background`, and switch to it |
| `create_style` | Create a local paint, text or effect style, applied by name in `create_tree` and `update_node` |

### Components

| Tool | Description |
|------|-------------|
| `create_component` | Make a component from a frame (`nodeId`) or from a tree in the `create_tree` format (`tree`); `textProperties` turns text layers into text properties |
| `create_instance` | Place instances of a component — several in one call with `items`, each with its own `texts` and `props` |
| `set_instance_properties` | Set component properties (`props`: text, boolean, variant) and texts by layer name (`texts`) on one or several instances |
| `combine_as_variants` | Join components named `Property=Value` into a component set laid out as an auto-layout row; `variantNames` renames them in the same call |

### Write — Modify

| Tool | Description |
|------|-------------|
| `update_node` | Change existing nodes — geometry, auto-layout, sizing, fills, strokes and stroke sides, corner radius, effects, opacity, visibility, `locked`, name, text and its styling; instances also take `texts` and `props`; `nodeIds` changes several nodes the same way |
| `set_text` | Update text content of an existing TEXT node — only with `--tools all` |
| `set_fills` | Set solid fill color (hex) on a node — only with `--tools all` |
| `set_strokes` | Set solid stroke color and weight on a node — only with `--tools all` |
| `move_nodes` | Move nodes to an absolute x/y position — only with `--tools all` |
| `resize_nodes` | Resize nodes by width and/or height — only with `--tools all` |
| `rename_node` | Rename a node — only with `--tools all` |
| `clone_node` | Clone a node, optionally repositioning or reparenting |
| `reparent_nodes` | Move nodes into another parent and/or to a position among its children — also to reorder them |
| `wrap_in_auto_layout` | Wrap siblings placed by x/y into a new auto-layout frame in their place, the direction and gap read from how they are arranged |
| `set_effects` | Replace the shadows and blurs of nodes (`[]` removes them) |

### Write — Delete

| Tool | Description |
|------|-------------|
| `delete_nodes` | Delete one or more nodes permanently |

### Document & Selection

| Tool | Description |
|------|-------------|
| `get_document` | Full current page tree |
| `get_metadata` | File name, pages, current page; with `nodeId` — the subtree as XML (id, name, type, position, size) |
| `get_pages` | All pages (IDs + names) — lightweight, no tree loading |
| `set_current_page` | Switch the current page by id or name |
| `get_selection` | Currently selected nodes |
| `get_node` | Single node by ID |
| `get_nodes_info` | Multiple nodes by ID |
| `get_design_context` | Depth-limited tree of a node (`nodeId`), the selection or the page, with `detail` level (`minimal`/`compact`/`full`) and `expandInstances`; shows auto-layout, sizing, component metadata, bound variables |
| `search_nodes` | Find nodes by name substring and/or type within a subtree |
| `scan_text_nodes` | All text nodes in a subtree |
| `scan_nodes_by_types` | Nodes matching given type list |
| `get_viewport` | Current viewport center, zoom, and visible bounds |

### Styles & Variables

| Tool | Description |
|------|-------------|
| `get_styles` | Paint, text, effect, and grid styles |
| `get_variable_defs` | Variable collections and values; with `nodeId` — the variables and styles that subtree uses |
| `search_design_system` | Search components (grouped by `COMPONENT_SET` with properties), styles, and variables (local + team library) |
| `get_local_components` | Components in the file (`COMPONENT_SET` + standalone `COMPONENT` with property definitions by default; supports `query`, `pageId`, `limit`, `includeVariants`) |
| `get_annotations` | Dev-mode annotations |
| `get_fonts` | All fonts used on the current page, sorted by frequency |
| `get_reactions` | Prototype/interaction reactions on a node |

### Export

| Tool | Description |
|------|-------------|
| `get_screenshot` | Image export of a node (`nodeId`), several nodes or the selection, returned as images with a caption; without `scale` the long side is at most 1600 px (scale up to 2), a given `scale` is lowered past 7680 px and the caption says so |
| `save_screenshots` | Export images of nodes to files inside the working directory (server-side, the images do not pass through the model); an existing image file is replaced only with `overwrite: true` |
| `inspect_image` | Measure a reference picture on disk: size, section bands, palette, text lines with line height; crop a part (with boxes painted over) to look at it or to import it as a photo |
| `html_to_tree` | Convert an HTML file (`filePath` or `path`) into a create_tree tree on disk — tree.json, reference.png (the browser's screenshot), icons, images, fonts to install — place the references on the current page, and return the summary: outline with keys, fonts with their Figma status, components built from repeats (`components: false` skips components); only for HTML you trust — the page's scripts run with access to local files and the network |
| `psd_to_tree` | Convert a Photoshop `.psd`/`.psb` file (`filePath` or `path`) into a create_tree tree on disk — tree.json, reference.png (PSD composite), images, icons — place the references on the current page, and return the summary with keys, fonts, and fallback warnings |
| `pptx_to_tree` | Convert a PowerPoint `.pptx` file (`filePath` or `path`) into a create_tree tree on disk — tree.json, slide renders in `frames/` (when PowerPoint or LibreOffice is available), images, icons, unpacked `.fntdata` fonts — place the slide references on the current page, and return the summary with keys, fonts, and warnings |

### Check

| Tool | Description |
|------|-------------|
| `lint_layout` | Audit a layout's structure — rows placed by hand, a paragraph cut into lines, text lying on a rectangle, repeats that are not components, default names, clipped text… — each finding with its node and the tool that fixes it |
| `score_layout` | Score a built screen against its reference (a file or a node on the canvas): `total` 0–100 = structure (`lint_layout`, pass `components: false` when built without components) + similarity (sections, elements, sizes, colours, type, SSIM), and the differences to fix with the nodes they are in |

### MCP Prompts

| Prompt | Description |
|--------|-------------|
| `figma-layout`, `figma-ui-design`, `figma-components`, `figma-edit`, `figma-plugin-api`, `figma-read` | The [skills](#skills) |
| `text_replacement_strategy` | Chunked approach for replacing text across a design |
| `annotation_conversion_strategy` | Convert manual annotations to native Figma annotations |
| `swap_overrides_instances` | Transfer overrides between component instances |
| `reaction_to_connector_strategy` | Map prototype reactions into interaction flow diagrams |

---

## Related Projects

- [magic-spells/figma-mcp-bridge](https://github.com/magic-spells/figma-mcp-bridge)
- [grab/cursor-talk-to-figma-mcp](https://github.com/grab/cursor-talk-to-figma-mcp)
- [gethopp/figma-mcp-bridge](https://github.com/gethopp/figma-mcp-bridge)

---

## Contributing

Issues and PRs are welcome.
