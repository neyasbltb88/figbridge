---
name: figma-read
description: How to read and analyse a Figma file with figbridge in few, small calls — pages, structure, texts, components, styles and variables, screenshots, and a structural audit with lint_layout. Load it before inspecting a design, answering questions about it, or reading an existing screen you are about to change.
---

# Reading a Figma file

## Order

1. `get_metadata` — the file, its pages and the current page; with `nodeId` and `depth` — the cheapest outline of a subtree (ids, names, types, boxes).
2. `get_design_context` on the selection, a node or the page for properties: `depth` 2 and `detail: "compact"` first (`minimal` — ids, names, types, bounds; `full` — everything; `compact` collapses instances to `mainComponent`, `componentProperties`, `texts` unless `expandInstances: true`). It shows auto-layout, sizing, alignment, paints (images and gradients too) and text settings.
3. Find nodes with `search_nodes` (by name or type) or `scan_nodes_by_types`, then read them with `get_nodes_info` — one call for several ids, not `get_node` one by one.
4. All texts of a subtree at once: `scan_text_nodes`.
5. The design system, once per task: `search_design_system` (components, styles, variables by query, grouping variants under sets), `get_local_components`, `get_styles`, `get_variable_defs`, `get_fonts`.
6. `get_screenshot` last, once, of the node in question — it is the most expensive call.

## Rules

- Node ids are `12:34`; a layer inside an instance is `I12:34;56:78`. Never guess an id: take it from a previous result.
- An instance's insides come from its master: read the master (`get_local_components`) rather than every instance.
- Read only the subtree the task is about; raise `depth` on one node rather than on the page.
- To judge whether a layout is editable (auto-layout, split paragraphs, copies instead of instances, layer order, default names), run `lint_layout` on its root instead of reading the tree by hand.
- Prototype links: `get_reactions`; annotations: `get_annotations`; what the user is looking at: `get_selection`, `get_viewport`.
- A large read that needs filtering or counting → `use_figma` with `node.query(selector)` or `node.tree({maxDepth, fields})`, returning only what you need (load `figma-plugin-api`).
