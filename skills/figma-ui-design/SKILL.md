---
name: figma-ui-design
description: Rules and critique workflow for designing UI screens or sections in Figma from a description or on top of an existing design system (without a reference image). Load before building any new UI from text or customizing design-system components.
---

# UI Design in Figma

Design editable, accessible interfaces with clear hierarchy. Pair this skill with `figma-layout` (auto-layout, `create_tree`) and `figma-components` (masters, properties, variants).

## 1. Mini-spec before the first build call

Lock these decisions before creating frames:
- **Target locale:** language of all visible copy (e.g. `ru`, `en`); every overridden component text must match it.
- **Spacing & control scale:** 4/8px rhythm and one shared height per control row (e.g. `32px`, `36px`, or `40px` for buttons, inputs, selects in the same toolbar).
- **Forms & filters:** labels above fields, inline error messages directly below the control, unified hit targets for checkboxes/radios.
- **Navigation & tables:** unique icon per nav/menu item; compact icon buttons with tooltips for table row actions instead of wide text buttons; right-aligned numeric columns.

## 2. With an existing design system

1. Run `figma-read` first (`get_local_components`, `get_styles`, `get_variable_defs`) to discover components, tokens, and theme modes.
2. Bind fills, text, spacing, and radii to existing variables/styles instead of raw hex or arbitrary numbers.
3. Assemble section by section with auto-layout. Customize instances via component properties and overrides — never detach unless the component cannot express the structure.
4. Check every overridden text layer on instances so no template English defaults (`Button`, `Label`, `Placeholder`, `Cancel`) leak into a non-English layout.

## 3. From scratch (no design system)

1. Commit to a deliberate visual direction (avoid generic gradient/card-in-card defaults) and define a compact token set: surface, text, muted text, border, accent, semantic status colors, modular type scale, and radii.
2. Build reusable masters first (`figma-components`), then assemble the screen with instances.

## 4. Core UI & state rules

- **Contrast (WCAG):** normal text `>= 4.5:1`; large text (`>= 24px` or `>= 18.66px` bold), icons, and control borders `>= 3.0:1` across every shown state (`default`, `hover`, `active`, `focus`, `disabled`, `tooltip`) in both light and dark themes. Never rely on color alone for state — pair with text or icons.
- **Row alignment & sibling heights:** set `counterAxisAlignItems: "CENTER"` (or `"BASELINE"`) on horizontal control rows; give sibling cards `layoutSizingVertical: "FILL"` so row cards match height.
- **State geometry stability:** shared chrome across state variants (e.g. sidebar collapse button) must keep identical coordinates.
- **Edge states:** design explicit `empty`, `loading`, `error`, and long-text overflow states (wrap or truncate cleanly without clipping).

## 5. Critique Loop (mandatory before replying)

1. Run `lint_layout` with `design: true` (and `locale: "<lang>"` when non-English). Fix all structural (`A`/`B`) and design (`D`) findings.
2. Run `scan_text_nodes` on the root frame to catch any remaining default copy leaks or placeholder text.
3. Take `get_screenshot` and audit against [references/critique-checklist.md](references/critique-checklist.md). Fix all `P0` and `P1` defects (contrast, clipping, dead whitespace, misaligned controls, unstable state geometry), then take one confirmation screenshot.
