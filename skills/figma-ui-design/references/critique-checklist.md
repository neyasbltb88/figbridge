# UI Critique & Audit Checklist

## Cognitive load check (<= 4 items rule)

Count distinct options or info chunks at each decision point (`<= 4` good, `5–7` group/disclose, `>= 8` overloaded):
- **Single focus & chunking:** primary task is unobstructed; related items are grouped (`<= 4` items per group).
- **Clear hierarchy:** one primary element, `2–3` secondary, everything else muted; no visual noise floor.
- **No memory bridge:** context from earlier steps stays visible where needed; current location is unmistakable.
- **Progressive disclosure & consistency:** advanced options stay tucked away; identical actions use identical UI patterns.

## Severity rubric

- **P0 (blocking — must fix):** contrast `< 4.5:1` (text) or `< 3.0:1` (icons/borders/focus), broken light/dark/hover/tooltip contrast, clipped or overlapping text, untranslated DS default strings (`Button`, `Label`, `Cancel`), missing primary action or brief requirement.
- **P1 (major — must fix):** mixed control heights in a horizontal row, unaligned toggles/badges (`MIN`/`MAX` instead of `CENTER`), duplicate icons on distinct nav/menu items, jumping chrome coordinates across states, uneven sibling card heights (`FILL` missing), ungrouped wall of `> 5` actions, missing edge states (`empty`, `loading`, `error`).
- **P2 (ergonomics & craft):** dead empty bands, inconsistent form label/error placement, wide text buttons in table rows, left-aligned numeric columns, AI-slop defaults (nested cards, eyebrow kickers, emoji icons), vague copy (`"Submit"`).
- **P3 (polish):** minor spacing rhythm or visual weight refinements.

## Pre-delivery pass

1. Verify light and dark modes independently; check realistic short and overflowing copy.
2. Confirm `lint_layout(design: true)` and `scan_text_nodes` report zero unresolved `A`/`B`/`D` or copy-leak issues.
3. Audit one batched `get_screenshot` against `P0`–`P3`; fix all `P0`/`P1` items before taking one confirmation screenshot.
