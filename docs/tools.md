# Tools

**English** | [Русский](tools.ru.md)

By default the server offers the **core** profile below. Ten single-purpose tools whose work `create_tree` and `update_node` do are left out — see [Extra tools](#extra-tools---tools-all).

## Read — document and selection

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

## Read — styles and variables

| Tool | Description |
|------|-------------|
| `get_styles` | Paint, text, effect, and grid styles |
| `get_variable_defs` | Variable collections and values; with `nodeId` — the variables and styles that subtree uses |
| `search_design_system` | Search components (grouped by `COMPONENT_SET` with properties), styles, and variables (local + team library) |
| `get_local_components` | Components in the file (`COMPONENT_SET` + standalone `COMPONENT` with property definitions by default; supports `query`, `pageId`, `limit`, `includeVariants`) |
| `get_annotations` | Dev-mode annotations |
| `get_fonts` | All fonts used on the current page, sorted by frequency |
| `get_reactions` | Prototype/interaction reactions on a node |

## Create

| Tool | Description |
|------|-------------|
| `create_tree` | Build a whole section or screen in one call from a JSON tree of nodes — or from `treePath`, a tree.json on disk written by a [converter](converters.md), with a short answer and `keys` picking the ids to return; repeated items as components and instances; `unwrap: true` on the root promotes its children onto the parent; `lines` on text nodes checks the line-wrap count (`text-wrap-mismatch` in `lint_layout`) |
| `import_image` | Import a PNG/JPG/GIF from disk or base64 as a rectangle or a node's fill; a picture over Figma's 4096px limit comes in as a frame of tiles (a fill is scaled down); `locked` and `replace` for reference pictures — `replace` swaps the reference placed before under the same parent, not the user's layers of that name |
| `import_svg` | Create vector layers from SVG markup or an `.svg` file (`filePath` or `path`) — icons, logos, simple graphics |
| `create_page` | Create a page, with an optional canvas `background`, and switch to it |
| `create_style` | Create a local paint, text or effect style, applied by name in `create_tree` and `update_node` |

## Components

| Tool | Description |
|------|-------------|
| `create_component` | Make a component from a frame (`nodeId`) or from a tree in the `create_tree` format (`tree`); `textProperties` turns text layers into text properties |
| `create_instance` | Place instances of a component — several in one call with `items`, each with its own `texts` and `props` |
| `set_instance_properties` | Set component properties (`props`: text, boolean, variant) and texts by layer name (`texts`) on one or several instances |
| `combine_as_variants` | Join components named `Property=Value` into a component set laid out as an auto-layout row; `variantNames` renames them in the same call |

## Modify and delete

| Tool | Description |
|------|-------------|
| `update_node` | Change existing nodes — geometry, auto-layout, sizing, fills, strokes and stroke sides, corner radius, effects, opacity, visibility, `locked`, name, text and its styling; instances also take `texts` and `props`; `nodeIds` changes several nodes the same way |
| `clone_node` | Clone a node, optionally repositioning or reparenting |
| `reparent_nodes` | Move nodes into another parent and/or to a position among its children — also to reorder them |
| `wrap_in_auto_layout` | Wrap siblings placed by x/y into a new auto-layout frame in their place, the direction and gap read from how they are arranged |
| `set_effects` | Replace the shadows and blurs of nodes (`[]` removes them) |
| `delete_nodes` | Delete one or more nodes permanently |

## Images and conversion

| Tool | Description |
|------|-------------|
| `get_screenshot` | Image export of a node (`nodeId`), several nodes or the selection, returned as images with a caption; without `scale` the long side is at most 1600 px (scale up to 2), a given `scale` is lowered past 7680 px and the caption says so |
| `save_screenshots` | Export images of nodes to files inside the working directory (server-side, the images do not pass through the model); an existing image file is replaced only with `overwrite: true` |
| `inspect_image` | Measure a reference picture on disk: size, section bands, palette, text lines with line height; crop a part (with boxes painted over) to look at it or to import it as a photo |
| `html_to_tree` | Convert an HTML file into a `create_tree` tree on disk, place the references on the current page and return the summary — [details](converters.md#html); only for HTML you trust |
| `psd_to_tree` | Convert a Photoshop `.psd`/`.psb` file the same way — [details](converters.md#psd--psb) |
| `pptx_to_tree` | Convert a PowerPoint `.pptx` file the same way — [details](converters.md#pptx) |

Screenshots (`get_screenshot`, `save_screenshots`, `node.screenshot()` in `use_figma`) need the Figma window on screen: while it is minimized or covered, Figma does not render exports and the call fails after 20 s with a hint.

## Check

| Tool | Description |
|------|-------------|
| `lint_layout` | Audit a layout's structure — rows placed by hand, a paragraph cut into lines, text lying on a rectangle, repeats that are not components, default names, clipped text… — each finding with its node and the tool that fixes it |
| `score_layout` | Score a built screen against its reference (a file or a node on the canvas): `total` 0–100 = structure (`lint_layout`, pass `components: false` when built without components) + similarity (sections, elements, sizes, colours, type, SSIM), and the differences to fix with the nodes they are in |

## Run code — `use_figma`

| Tool | Description |
|------|-------------|
| `use_figma` | Run JavaScript against the Figma Plugin API in the open file |

`use_figma` follows the contract of Figma's own MCP tool of the same name, so scripts written by the rules of Figma's `figma-use` skills run unchanged:

- plain JS with top-level `await` and `return`; the returned value comes back as JSON, nodes as `{id, name, type}`, `console.log` output as a separate block;
- Figma's runtime conveniences over the public Plugin API: `figma.createAutoLayout()`, `node.set()`, `node.query()` / `node.matches()` with CSS-like selectors, `node.tree()`, `await node.screenshot()` and `figma.io.write()` (images come back in the response), `node.placeholder`, `page.findPlacement()`;
- the `$fig` plan builder from the Cursor variant of the skills: loads fonts, applies properties in the right order and builds the whole tree in one pass;
- a failed call reports `safeToRetryWithoutCanvasRead` — whether the script may have changed the document before failing;
- one call is one undo step (Ctrl+Z).

Unlike Figma's tool, the script runs in the file open in Figma (`fileKey` is ignored), on the page the user is on, and accepts only ids from this file — no library keys. To turn it off see [`--no-exec`](installation.md#server-options).

## Extra tools (`--tools all`)

Offered only with `--tools all` (or `FIGMA_MCP_TOOLS=all`), for prompts and scripts written for them. Without them the tool list sent with every request is a quarter shorter (about 55 KB instead of 73 KB) and has no near-duplicates; tool descriptions, prompts and skills never point at them.

| Tool | Description | Use instead |
|------|-------------|-------------|
| `create_frame` | Create a frame with optional auto-layout, fill, and parent | `create_tree` |
| `create_rectangle` | Create a rectangle with optional fill and corner radius | `create_tree` |
| `create_ellipse` | Create an ellipse or circle | `create_tree` |
| `create_text` | Create a text node (font loaded automatically) | `create_tree` |
| `set_text` | Update text content of an existing TEXT node | `update_node` |
| `set_fills` | Set solid fill color (hex) on a node | `update_node` |
| `set_strokes` | Set solid stroke color and weight on a node | `update_node` |
| `move_nodes` | Move nodes to an absolute x/y position | `update_node` |
| `resize_nodes` | Resize nodes by width and/or height | `update_node` |
| `rename_node` | Rename a node | `update_node` |

## MCP prompts

| Prompt | Description |
|--------|-------------|
| `figma-layout`, `figma-ui-design`, `figma-components`, `figma-edit`, `figma-plugin-api`, `figma-read` | The [skills](skills.md) |
| `text_replacement_strategy` | Chunked approach for replacing text across a design |
| `annotation_conversion_strategy` | Convert manual annotations to native Figma annotations |
| `swap_overrides_instances` | Transfer overrides between component instances |
| `reaction_to_connector_strategy` | Map prototype reactions into interaction flow diagrams |
