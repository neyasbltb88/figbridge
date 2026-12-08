---
name: figma-layout
description: Process for laying out a screen in Figma with figbridge from a picture, a screenshot, an HTML, PSD, or PPTX file, or a description — an HTML, PSD, or PPTX file converts with html_to_tree / psd_to_tree / pptx_to_tree; a picture is measured and built with auto-layout and instances; either result is checked with lint_layout and score_layout against a threshold; a picture the user gives only as material for a layout of their own (a logo, a photo) is put in with import_image, not measured or scored. Load it before creating any layout in Figma, even a single section or card.
---

# Layout from a picture, an HTML file or a description

The result must be editable, not a picture made of layers: sections are auto-layout frames, a paragraph is one text node, everything repeated is an instance of one component, layers have meaningful names and follow reading order.

## A file the user gave

Sort it before opening it or calling anything with it:
- The user asks to lay out the file itself, or gives it with nothing else described → it is the source. An HTML, PSD or PPTX file → its section below, with the user's file as is: never read, unpack or rebuild it into another file. A picture → the reference file of "Before the first call". Changes asked on top of it (other colours, a new block) → lay the file out and pass "Check and stop" first, then change the built screen by `figma-edit`.
- The user asks for a layout of their own and the file is material for it — a logo, photo, illustration or background to put in, a page to take copy from → a layout from a description: a picture goes in with `import_image` (`filePath`), an SVG with `import_svg`; no converter, no `Reference`, no `score_layout` against it.
- Neither ("something like this", "in this style") → ask the user which of the two it is.

## Before the first call

1. A new layout, before any other call: ask the user what the task does not name, each as a separate question with its own options — never combine their options:
    - the page background: dark (`#1E1E1E`), light (`#D0D0D0`) or Figma's default;
    - a layout from a picture, the threshold for `score_layout`'s `total` ("threshold 85", «порог 85»): 70 (no gross defects), 85 (editable structure; the default) or 95 (also close to the reference);
    - whether to use components and instances for repeated elements: yes (default) or no (plain frames without a `Components` frame).

    Nobody to ask → the default background, 85 and components. The picture only in the conversation, not a file → along with them ask the user to paste it into Figma, then `save_screenshots` it at `scale: 1` into the working folder: that file is the reference file. A layout from a description (no reference image) → also load `figma-ui-design` before building.
2. Right after it, before reading the picture or the file: `create_page` for the layout, with `background` unless the answer is the default. A reference file → `inspect_image` on the whole picture (size, section bands with their backgrounds, palette), then at once `import_image` of it onto the page with that `width`, `height` and `x: -(width + 100)`, named `Reference`, `locked: true` and `replace: true`. Never skip it or put it off.
3. A file with work in it: read its components, styles and variables once (`figma-read`) and reuse what matches instead of building it again.
4. List the sections top to bottom (header, hero, blocks, footer) and the elements of each (buttons, fields, cards, list items).
5. List what repeats or comes in states and plan a component for each, as `figma-components` describes: what changes between copies is a text, boolean or swap property; a state is a variant.
6. Take sizes in pixels of the original with `inspect_image` on the reference file: besides the whole-picture call of step 2, one call with `region` per kind of text — a heading, a paragraph, a label, a button — for its `lineHeight` and font size. Six calls cover a page. Never write image scripts and never look through crops one by one: one `mode: "crop"` view of a part you cannot make out is enough.
7. Name the font and check it exists: in `create_tree` a missing family fails with the nearest available names; in `use_figma`, filter `figma.listAvailableFontsAsync()` by a regex. A plain sans-serif you cannot name is Arial on a web page and Segoe UI in a Windows-style app — not Inter, Manrope, Golos or Roboto. Not available → the nearest one, and say so in the answer.
8. Photos: `inspect_image` with `mode: "crop"`, the photo's `region`, `outputPath`, and `erase` boxes over everything the reference draws on top of it (text, logos, cards, badges) — those are built as layers. Import the file with `import_image` (`filePath`), or `imageHash` from its result in `create_tree`. Never use the whole reference, or a piece containing UI, as an image. A layout from a description → the photo the user gave, with `import_image` (`filePath`); none → a frame with a neutral fill named `Photo / <what>`, listed in the answer.

## From an HTML file

A layout whose source is an HTML file on disk is converted, not measured: never read, unpack or rewrite the HTML, nor read the tree.json — the converter's summary carries the outline with keys, fonts, components and warnings.

1. "Before the first call" as usual, but its step 2 ends at `create_page`: the converter places the references itself.
2. `html_to_tree` with the path of the user's file — a page packed into scripts or a board of iframes included: the browser renders them, and `<file>.figma/` lands beside it (pass `components: false` if the user chose no components); a fixed-size page (a 1920×1080 deck) needs its `width`/`height`. It puts the references on the page, locked and left of the layout — one `Reference` the size of reference.png (the summary prints the size: no `inspect_image` of the whole picture), for a board one `Reference / <frame>` per frame — and names their ids. No plugin or `placeReference: false` → place them with the `import_image` calls the summary prints.
3. Fonts: install every face the summary marks NOT in Figma (a TTF in fonts/ beside the tree) and restart Figma, or agree on a substitute with the user. NOT in Figma with no file → look the family up in `figma.listAvailableFontsAsync()` (`use_figma`, filtered by a regex) first, then ask the user. "Figma not checked" → go on: a missing font fails `create_tree` with the nearest real names.
4. Build with one `create_tree`: `treePath` from the summary, `keys` = the screen (and Components, when `components` is on) key(s) it names. Repeated blocks are already components with instances when enabled — no `create_component` pass.
5. "Check and stop" on the screen frame (its id from the `keys` answer), `score_layout` with `referencePath` = reference.png (and `components: false` when built without components); a board is scored frame by frame — each frame against its own `frames/NN.png` from the summary, the threshold holding on every one. Fix with `update_node` by id; a node's full subtree comes from `html_to_tree` with `key`. A repeat the summary left as copies stays copies.

## From a PSD file

1. `create_page` for the layout, then `psd_to_tree` with the `.psd`/`.psb` path (or `artboards` to pick specific artboards). It places `Reference` (or `Reference / <artboard>` per artboard) left of the layout.
2. Install any fonts marked NOT in Figma (the summary names local TTF/OTF files found beside the PSD or in system fonts) and restart Figma, or agree on a substitute.
3. Build with `create_tree` using `treePath` and `keys` from the summary.
4. "Check and stop" on the root frame (or each artboard against its `frames/NN.png`), using `psd_to_tree` with `key` to inspect any node in full.

## From a PPTX file

1. `create_page` for the layout, then `pptx_to_tree` with the `.pptx` path (or `slides` to pick specific slides). When PowerPoint or LibreOffice is available, it renders slide PNGs into `frames/` and places `Reference / <slide>` left of each slide.
2. Install any fonts marked NOT in Figma (the summary lists TTF files unpacked from `.fntdata` into `fonts/` or found in system fonts) and restart Figma, or agree on a substitute.
3. Build with `create_tree` using `treePath` and `keys` from the summary.
4. "Check and stop" on each slide frame against its `frames/NN.png` (when rendered), using `pptx_to_tree` with `key` to inspect any node in full.

## Path

Use the typed tools: `create_page`, `create_tree`, `create_component`, `combine_as_variants`, `create_instance`, `set_instance_properties`, `update_node`, `reparent_nodes`, `delete_nodes`, `html_to_tree`, `psd_to_tree`, `pptx_to_tree`, `inspect_image`, `import_image`, `import_svg`, `save_screenshots`, `get_fonts`, `get_design_context`, `get_local_components`, `lint_layout`, `score_layout`, `get_screenshot` — load exactly these when the client asks which tools to load. Use `use_figma` (load `figma-plugin-api`) only for what they cannot do: variables, gradients, boolean operations, changes to many nodes found by a selector, reading a measured value in the middle of a build.

## Build

1. Masters first (skip when the user chose no components — build repeated elements as plain frames), in one `create_tree` whose root is an `autoLayout` named `Components`; then `combine_as_variants` for each set of states.
2. The screen in one `create_tree`: root `autoLayout` `VERTICAL` with the reference's width, sections as its children in reading order, repeated elements as `instance` with `props`. Give a `key` to every node you may change later — the result maps keys to ids.
3. Layout rules:
    - children that line up (row, column, grid) → `autoLayout`; `x`/`y` only for `layoutPositioning: "ABSOLUTE"` children — background shapes, ornaments, elements overlapping other blocks or rotated;
    - a paragraph → one `text` with `width` or `layoutSizingHorizontal: "FILL"`; differently styled words inside it → `ranges`;
    - button, badge, input, tag → `autoLayout` with `padding`, `cornerRadius`, `fillColor` and the text inside;
    - divider → a stroke side (`strokeBottomWeight`, `strokeTopWeight`, `strokeLeftWeight`), not a rectangle;
    - two items at opposite edges → `primaryAxisAlignItems: "SPACE_BETWEEN"`; more items with one gap → an empty `autoLayout` `Spacer` with `layoutSizingHorizontal: "FILL"` at the gap;
    - equal columns → `FILL` on each; a grid of cards → `layoutWrap: "WRAP"` with fixed-width items; a column as tall as its row → `layoutSizingVertical: "FILL"`;
    - an icon or simple graphic → `svg` with `viewBox`, `width`, `height` and real colours (`currentColor` imports as black); never assembled from rectangles;
    - a name says what the layer is: `Header`, `Card / Price`, `Nav / Orders`.
4. A failed `create_tree` creates nothing: fix the node named in the error and send the tree again. A timeout is not a failure — the build may still be running: `get_metadata` of the parent before sending again. The same error twice → reread the tool description; a third time → build that part another way.

## Check and stop

1. `lint_layout` on the root (with `components: false` when built without components); fix every finding with the tool its `fix` names without asking the user — except `image-placeholder` on a photo frame you could not fill; repeat until `structuralFindings` is 0.
2. A layout with a reference file: `score_layout` on the root with `referencePath` = the reference file (and `components: false` when built without components).
    - If `findings` only has `visual_diff` without a named element or differences under 8 px → stop and list them; never write image comparisons of your own.
    - `total` below the threshold and fewer than 3 scorings done → fix what `findings` and `lintFindings` name (several nodes with one change in one `update_node` via `nodeIds`) and score again; ask or report a shortfall only after the 3rd scoring.
    - `total` at or above the threshold → fix any `text-wrap-mismatch` in `lintFindings` and any `element_missing`, `element_position` or `element_size` on a `TEXT` node in `findings` in one pass, then go to step 3 (no further `score_layout`). Fix findings, not the number: never nudge layers to raise it.
3. One `get_screenshot` of the root without `scale` after the last scoring (its longer side comes at most 1600px; a page taller than 3200px — one screenshot per half), checked for what the score does not see: wrong, cut-off or overlapping text, placeholders. The font family is checked with `get_fonts`, not by eye. A layout from a description → run `figma-ui-design`'s Critique Loop (`lint_layout` with `design: true`, `scan_text_nodes`, `get_screenshot`).
4. Answer with what was built (page, `Reference` id when there is one, root id, components), the score when scored (`total`, the threshold, reached or not), the findings left and the font substitutions.

## Changing an existing screen

Load `figma-edit` and follow it. Read the screen first (`figma-read`), then change it in place — `update_node`, instance `props`, `reparent_nodes`, `delete_nodes` by exact id for what is obsolete, `create_tree` with `parentId` and `index` for what is new — and finish with `figma-edit`'s checks. Never rebuild the whole screen for a local change.
