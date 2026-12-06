---
name: figma-ui-design
description: Rules and critique workflow for designing UI screens or sections in Figma from a description or on top of an existing design system (without a reference image). Load before building any new UI from text or customizing design-system components.
---

# UI Design in Figma

Pair this skill with `figma-layout` (auto-layout, `create_tree`) and `figma-components` (masters, properties, variants).

## 1. Classify surface mode and write a two-pass mini-spec

1. Pick the surface mode:
   - **Operate** (dashboards, admin, forms, tables) — precision, scanability, restraint, familiar patterns.
   - **Read** (docs, articles, feeds) — typography, measure (`45-75ch`), clean hierarchy.
   - **Persuade** (landing, marketing) — distinct visual direction and one clear focal point.
2. Lock the mini-spec before creating frames:
   - **Target `locale`:** language of all visible copy; every overridden instance text must match it.
   - **Token plan:** 4–6 named hex colors (surface, text, muted, border, accent, semantic), type roles, radii, and 4/8px spacing tiers.
   - **Row control height:** one shared height per horizontal control row (`32px`, `36px`, or `40px`).
   - **Layout concept:** brief section outline and primary alignment.
3. Self-check the mini-spec: if any choice looks like a generic template default rather than a fit for the brief, revise it before building.

## 2. Choose workflow branch

- **Existing design system in the file:** follow [references/design-system-workflow.md](references/design-system-workflow.md).
- **From scratch (no design system):** follow [references/design-foundations.md](references/design-foundations.md).

## 3. Apply component and state ergonomics

Follow [references/components-and-patterns.md](references/components-and-patterns.md) when designing forms, tables, navigation, toolbars, modals/drawers, or dashboards.

## 4. Non-negotiable quality floor

- **Contrast (WCAG):** normal/placeholder text `>= 4.5:1`; large text (`>= 24px` or `>= 18.66px` bold), icons, borders, and focus rings `>= 3.0:1` across every shown state and both light/dark themes. Never use color alone to convey state.
- **No structural bloat:** never nest cards inside cards; never add tracked ALL-CAPS eyebrow kickers above headings.
- **Consistent SVG icons:** draw icons from one stroke/weight family (never use emoji or unicode glyphs as UI icons).
- **Clear UX copy:** active voice, user vocabulary, specific action verbs, recovery guidance in errors.

## 5. Mandatory Critique Loop

1. Run `lint_layout` with `design: true` (and `locale: "<lang>"` when non-English). Fix all `A`/`B`/`D` findings.
2. Run `scan_text_nodes` on the root frame to catch remaining default DS strings or placeholder leaks.
3. Take `get_screenshot` and audit against [references/critique-checklist.md](references/critique-checklist.md). Fix all `P0` and `P1` defects, then take one confirmation screenshot.
