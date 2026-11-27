---
name: figma-layout
description: Process for laying out a screen in Figma with figma-mcp-go from a picture, a screenshot or a description — splitting it into sections and components, measuring, building with auto-layout and instances, then checking with lint_layout and score_layout against a threshold. Load it before creating any layout in Figma, even a single section or card.
---

# Layout from a picture or a description

The result must be editable, not a picture made of layers: sections are auto-layout frames, a paragraph is one text node, everything repeated is an instance of one component, layers have meaningful names and follow reading order.

## Before the first call

1. A layout from a picture, before any other call: the threshold for `score_layout`'s `total` is the one the task names ("threshold 85", «порог 85»); none → ask the user, offering 70 (no gross defects), 85 (editable structure; the default) and 95 (also close to the reference); nobody to ask → 85. The picture only in the conversation, not a file → in the same question ask the user to paste it into Figma, then `save_screenshots` it at `scale: 1` into the working folder: that file is the reference file.
2. A file with work in it: read its components, styles and variables once (`figma-read`) and reuse what matches instead of building it again.
3. List the sections top to bottom (header, hero, blocks, footer) and the elements of each (buttons, fields, cards, list items).
4. List what repeats or comes in states and plan a component for each, as `figma-components` describes: what changes between copies is a text, boolean or swap property; a state is a variant.
5. Take sizes in pixels of the original with `inspect_image` on the reference file: one call on the whole picture (size, section bands with their backgrounds, palette), then one call with `region` per kind of text — a heading, a paragraph, a label, a button — for its `lineHeight` and font size. Six calls cover a page. Never write image scripts and never look through crops one by one: one `mode: "crop"` view of a part you cannot make out is enough.
6. Name the font and check it exists: in `create_tree`/`create_text` a missing family fails with the nearest available names; in `use_figma`, filter `figma.listAvailableFontsAsync()` by a regex. A plain sans-serif you cannot name is Arial on a web page and Segoe UI in a Windows-style app — not Inter, Manrope, Golos or Roboto. Not available → the nearest one, and say so in the answer.
7. Photos: `inspect_image` with `mode: "crop"`, the photo's `region`, `outputPath`, and `erase` boxes over everything the reference draws on top of it (text, logos, cards, badges) — those are built as layers. Import the file with `import_image` (`filePath`), or `imageHash` from its result in `create_tree`. Never use the whole reference, or a piece containing UI, as an image. A layout from a description → leave the photo frame with a neutral fill named `Photo / <what>` and list it in the answer.

## Path

Use the typed tools: `create_page`, `create_tree`, `create_component`, `combine_as_variants`, `create_instance`, `set_instance_properties`, `update_node`, `reparent_nodes`, `delete_nodes`, `inspect_image`, `import_image`, `save_screenshots`, `get_fonts`, `get_design_context`, `get_local_components`, `lint_layout`, `score_layout`, `get_screenshot` — load exactly these when the client asks which tools to load. Use `use_figma` (load `figma-plugin-api`) only for what they cannot do: variables, gradients, boolean operations, changes to many nodes found by a selector, reading a measured value in the middle of a build.

## Build

1. A new layout goes on its own page: `create_page`. A reference file you were given goes on it too, left of the screen: `import_image` with its `width`, `height` and `x: -(width + 100)`, named `Reference`, then `update_node` `locked: true`.
2. Masters first, in one `create_tree` whose root is an `autoLayout` named `Components`; then `combine_as_variants` for each set of states.
3. The screen in one `create_tree`: root `autoLayout` `VERTICAL` with the reference's width, sections as its children in reading order, repeated elements as `instance` with `props`. Give a `key` to every node you may change later — the result maps keys to ids.
4. Layout rules:
    - children that line up (row, column, grid) → `autoLayout`; `x`/`y` only for `layoutPositioning: "ABSOLUTE"` children — background shapes, ornaments, elements overlapping other blocks or rotated;
    - a paragraph → one `text` with `width` or `layoutSizingHorizontal: "FILL"`; differently styled words inside it → `ranges`;
    - button, badge, input, tag → `autoLayout` with `padding`, `cornerRadius`, `fillColor` and the text inside;
    - divider → a stroke side (`strokeBottomWeight`, `strokeTopWeight`, `strokeLeftWeight`), not a rectangle;
    - two items at opposite edges → `primaryAxisAlignItems: "SPACE_BETWEEN"`; more items with one gap → an empty `autoLayout` `Spacer` with `layoutSizingHorizontal: "FILL"` at the gap;
    - equal columns → `FILL` on each; a grid of cards → `layoutWrap: "WRAP"` with fixed-width items; a column as tall as its row → `layoutSizingVertical: "FILL"`;
    - an icon or simple graphic → `svg` with `viewBox`, `width`, `height` and real colours (`currentColor` imports as black); never assembled from rectangles;
    - a name says what the layer is: `Header`, `Card / Price`, `Nav / Orders`.
5. A failed `create_tree` creates nothing: fix the node named in the error and send the tree again. The same error twice → reread the tool description; a third time → build that part another way.

## Check and stop

1. `lint_layout` on the root; fix every finding with the tool its `fix` names — except `image-placeholder` on a photo frame you could not fill; repeat until `structuralFindings` is 0.
2. `score_layout` on the root with `referencePath` = the reference file. `total` below the threshold → fix what its `findings` and `lintFindings` name — several nodes with one change in one `update_node` (`nodeIds`) — and score again; at most 3 scorings. `total` at or above the threshold → stop: go to step 3, no further `score_layout`. Fix findings, not the number: never nudge layers to raise it, never write image comparisons of your own.
3. One `get_screenshot` of the root after the last scoring, with `scale` so its longer side is at most 1600px (0.5 for a 1280-wide screen; a page taller than 3200px — one screenshot per half), checked for what the score does not see: wrong, cut-off or overlapping text, placeholders. The font family is checked with `get_fonts`, not by eye. A layout from a description → this screenshot is the whole check: missing or extra elements, sizes and gaps; fix with `update_node` and take one more.
4. Answer with what was built (page, root id, components), the score (`total`, the threshold, reached or not), the findings left and the font substitutions.

## Changing an existing screen

Read it first (`figma-read`), then change it in place — `update_node`, instance `props`, `reparent_nodes`, `delete_nodes` by exact id for what is obsolete, `create_tree` with `parentId` and `index` for what is new — and finish with the same checks. Never rebuild the whole screen for a local change.
