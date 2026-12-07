---
name: figma-edit
description: Protocol for editing or syncing an existing Figma screen with figbridge — snapshot before the change, inherit the file's components, variables, text styles and icons, run use_figma without leaving orphans, verify every changed frame with lint_layout and a screenshot. Load it before any change to a screen that already exists, however small — a block added, restyled, moved or removed, or a screen brought in line with code or another frame.
---

# Editing an existing screen

## 1. Snapshot before the change

- `get_metadata` with `depth: 1` on the page: the top-level nodes, to tell orphans from real frames afterwards.
- `get_design_context` with `detail: "compact"` on each block you will change: its auto-layout, paints, text settings and instances.
- Adding anything new → `search_design_system`, then `get_variable_defs` and `get_styles` for the tokens it needs.

## 2. Inherit, don't invent

- Icons are the file's icon components or `svg`, never emoji or text glyphs.
- Colours are bound to the file's variables (`fillVariable`/`strokeVariable`, `setBoundVariableForPaint`) or paint styles; texts use its text styles and fonts — no hard-coded hex or font when a token exists.
- A new element is an instance of a design-system component or a `clone()` of a sibling, not a frame built by hand.
- A transparent container gets `fills = []`: `figma.createAutoLayout()` and `createFrame()` start white.
- Before recolouring a vector icon, check whether it paints with `strokes` or `fills`, and change that one.

## 3. Changing safely

- Prefer the typed tools (`update_node`, `set_instance_properties`, `create_tree` with `parentId`, `delete_nodes`) and `$fig` over raw `use_figma`; raw scripts follow `figma-plugin-api`.
- Append a `clone()` to its parent before font loads or text changes on it: a failing script otherwise leaves it on the page root.
- After `safeToRetryWithoutCanvasRead: false`: compare `figma.currentPage.children` with the snapshot and delete the orphans before retrying.

## 4. Verify

1. `get_metadata` with `depth: 1` on the page: no top-level nodes the snapshot lacked, unless you meant to add them.
2. `lint_layout` with `design: true` (and `locale: "<lang>"` when the screen is not in English) on every changed frame; fix the findings on nodes you added or changed, and list the others in the answer.
3. `get_screenshot` of every changed screen and look at it: the change is there, removed blocks are gone, nothing else moved, no cut-off or overlapping text.
