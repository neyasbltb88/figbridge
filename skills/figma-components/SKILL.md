---
name: figma-components
description: Rules for components in Figma with figbridge — when an element becomes a component, variants, text/boolean/swap properties, where masters live, placing instances and overriding what is inside them. Load it when building or changing anything that repeats (cards, list items, buttons, table rows, menu items) or comes in states.
---

# Components, variants, instances

## Reuse first (design system / UI kit)

- Before building components from scratch, call `search_design_system` (`queries` or `query`) to find existing components, styles, and variables in the file.
- Place ready UI-kit components as instances via `create_tree` (`type: "instance"`) or `create_instance` with `props` and `nestedProps`; bind theme colors with `fillVariable` / `strokeVariable`.
- Create local masters only for project-specific composite blocks that the kit lacks.

## What becomes what

- An element that appears two or more times (card, list item, row, button, menu item, KPI tile) → one component; every copy on the screen is its instance. Built in the first pass, never left as copies to convert later.
- Visual states of one element (On/Off, Default/Active/Current, Up/Down) → variants of one set, named `Property=Value`. More than ~30 combinations → split into smaller components.
- Per copy:
    - text that differs → TEXT property: `textProperty` on the text node in a tree, or `textProperties` in `create_component`;
    - a part some copies lack (badge, old price) → BOOLEAN property: `visibleProperty` on that node;
    - an icon that differs → each icon its own component with the icon's `width` and `height`; the master holds an `instance` of one of them with `swapProperty: "Icon"`;
    - a different number of parts (2 or 3 lines) → the maximum number of slots, each with a BOOLEAN property.
- Give variants of one set the same property names: `combine_as_variants` merges them into one property.

## Masters

- All masters sit in one `autoLayout` frame `Components` beside the screen; the screen holds only instances.
- Build a master before the screen that uses it (`create_tree` with `type: "component"` nodes, or `create_component` with `tree`).
- `create_component` with `nodeId` turns the frame into the master where it stands. Then move it into `Components` (`reparent_nodes`), put `create_instance` in its old place (`parentId`, `index`) and delete the leftover copies.
- A master that only lines up its children still needs `layoutMode`: `type: "component"` is not auto-layout by itself.

## Instances

- Place them with `instance` nodes in `create_tree`, or `create_instance` with `items` — one entry per copy.
- `props` sets properties by name without the `#` suffix, and the variant by its property name: `{"State": "Active", "Label": "Orders", "Icon": "54:321"}`. A swap property takes a component id, or inside `create_tree` the `key` of a component in the same tree.
- `texts` sets text layers by layer name when no property covers them; `nestedProps` overrides exposed/nested instances by name (`{"LeadingIcon": {"props": ..., "texts": ...}}`).
- A layer inside an instance has the id `I<instance id>;<layer id>` (from `get_design_context` on the instance). `update_node` with that id overrides it (colour of an icon, a hidden part); `set_instance_properties` with the id of a nested instance changes its variant.
- Inside auto-layout give instances `layoutSizingHorizontal: "FILL"` where copies share the width.
- A size set on an instance stays when the master changes: after resizing a master, check its instances.

## Check

`lint_layout` reports copies that should be instances (`repeated-not-component`) and components without text properties (`component-without-properties`). `get_local_components` lists the masters and their variant properties.
