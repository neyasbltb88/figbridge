# Component & State Ergonomics

## Interactive states

- **Priority order:** `disabled > loading > active > focus > hover > default`.
- **Prominence:** `hover`, `active`, and `focus` must have visibly higher contrast/prominence than the resting state.
- **Focus visibility:** show a clear focus ring (e.g. `2px` ring + `2px` offset) unobstructed by sticky headers, footers, or overlays.
- **Disabled & loading:** render disabled clearly muted (`~50%` opacity, `>= 3.0:1` where readable) and non-interactive; show loading spinners inside the button/trailing input without shifting layout bounds.
- **Geometry stability:** shared chrome across state variants (e.g. sidebar collapse button) must keep identical coordinates.

## Forms and filters

- **Labels & placeholders:** always place visible labels above controls (never placeholder-only); distinguish required vs. optional fields; placeholders show format examples ending with `…`.
- **Hit targets:** checkboxes and radios share one unified hit target with their label (no dead zones). Desktop controls `>= 32-36px` tall; touch targets `>= 44×44px` with `>= 8px` spacing.
- **Validation:** render inline errors directly below the invalid field (error border + icon + recovery hint) without shifting neighboring columns; pair multi-error submits with a top summary; require confirmation modal or undo for destructive actions.

## Tables and data lists

- **Structure:** sticky or distinct header row, scannable row padding, right-aligned numeric/currency columns (`tabular-nums`).
- **Overflow & actions:** truncate long cell text with ellipsis + tooltip (never clip or overlap); use compact icon buttons with tooltips (`ActionIcon` + `Tooltip`) for row actions instead of wide text buttons.
- **Edge states:** design explicit `empty`, `filtered-empty`, `loading/skeleton`, and `error` states.

## Navigation and toolbars

- **Navigation hierarchy:** keep top-level nav `<= 5` items (group overflow); assign a unique icon to every nav/menu item; always show current location (active state, breadcrumbs).
- **Horizontal toolbars:** unify control height (`32`, `36`, or `40px`) across buttons, inputs, and selects; set `counterAxisAlignItems: "CENTER"` (or `"BASELINE"`); follow `1` primary + `1–2` secondary + overflow menu.

## Modals, drawers, and dashboards

- **Modals & drawers:** use modals only for tasks requiring interruption or protected focus; isolate background with a dark scrim; separate primary action from cancel/destructive footer buttons; include a visible close control.
- **Dashboards:** place primary KPIs at the top, followed by charts and granular feeds; include clear legends and tooltips on charts without relying on color alone.
