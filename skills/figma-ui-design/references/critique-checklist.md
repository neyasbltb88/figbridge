# UI Critique & Ergonomics Checklist

## Critique severity rubric

- **P0 (blocking — must fix):** unreadable text/icon contrast (`< 4.5:1` text, `< 3.0:1` icons/borders), broken dark/light theme or hover/tooltip contrast, clipped/overlapping text, untranslated DS default strings (`Button`, `Label`, `Cancel`), missing primary action.
- **P1 (major — must fix):** mixed control heights in a row, unaligned toggles/badges in horizontal bars, duplicate icons on different nav/menu items, jumping coordinates of shared chrome between states, uneven sibling card heights.
- **P2 (ergonomics & density):** dead empty bands, inconsistent form label/error placement, wide text buttons in table rows instead of icon actions, left-aligned numeric table columns, missing empty/error/overflow states.
- **P3 (polish):** minor spacing rhythm tweaks, subtle visual hierarchy refinements.

## Component ergonomics

- **Forms:** clickable/clear labels above controls; placeholders show format hints ending with `…`, never replace labels; inline errors below the invalid field without shifting neighboring columns.
- **Tables & lists:** sticky or clear header row, scannable row padding, right-aligned numbers/currency, row actions as compact icon buttons + tooltip, explicit empty state.
- **Navigation:** distinct icon per item, unmistakable active vs. hover vs. disabled states, visible focus indicator in interactive specs.
- **Toolbars & filters:** uniform control height (`32`/`36`/`40px`), `CENTER` cross-axis alignment, clear grouping between filters and primary actions.
- **Modals & drawers:** clear title, concise body, primary action separated from destructive/cancel actions, visible close control.
