# Research: Native Figma MCP, Its Skills, and Weak-Model Layout

**English** | [Русский](README.ru.md)

Date: 2026-11-25. Documents:

- [native-vs-ours.md](native-vs-ours.md) — comparison of native MCP and figbridge tools, with a decision on each.
- [use-figma-runtime.md](use-figma-runtime.md) — what our `use_figma` must support so Figma skills code runs unchanged (spec for [2]).
- [skills-digest.md](skills-digest.md) — 70 ideas from Figma skills in our own words, noting how to apply each here.
- [skills-coverage.md](skills-coverage.md) — mapping of the 70 ideas from `skills-digest.md` to the skills in `skills/`.
- [weak-model-landing-audit.md](weak-model-landing-audit.md) — audit of a weak model's layout and baseline run with the then-current tools.
- [score-layout-calibration.md](score-layout-calibration.md) — calibration of `score_layout` across 27 past runs: manual similarity score vs. tool score, thresholds 70 / 85 / 95 (2026-11-27).
- [psd-import.md](psd-import.md) — layout from `.psd`: market plugins, sources of visual errors, parsing libraries, and the `psd_to_tree` tool modeled on `html_to_tree` (2026-12-04).
- [`benchmark/`](../../benchmark/README.md) — references (PNG and HTML), benchmark runs, and [rubric](../../benchmark/RUBRIC.md).

## Findings

1. **Figma skills are written for `use_figma`, not for typed tools.** Compatibility requires running JS in our plugin plus API polyfills absent from the public Plugin API: `createAutoLayout`, `set`, `query`, and their environment, plus — most importantly — the `$fig` builder.
2. **Figma maintains two branches of skills.** The regular one uses raw Plugin API; the Cursor branch uses the declarative `$fig` builder, which loads fonts, applies properties in the right order, and returns IDs. `$fig` eliminates almost every mistake covered by `figma-use` rules. For weaker models this is the highest-value piece, worth building as a **shared engine**: a JS form for `use_figma` and a JSON form for typed `create_tree`.
3. **The weak model laid out the page visually accurately, but structurally poorly** — rubric A = 10 out of 70. The main cause is **tools, not knowledge**: even a strong model could not achieve FILL/HUG, alignment, width-based text wrapping, components, reparenting, or frame corner radius with the previous tools (baseline run, B1–B14). Skills alone without new tools would not fix this.
4. **Our read tools were misleading.** They omitted image and gradient fills (`styles: {}`) and auto-layout properties (`layoutMode`, sizing, alignment), so the model could not verify what it built.
5. **Screenshot export was unstable.** After a series of mutations, `save_screenshots` timed out even on a small node, and without screenshots there is no visual check. The root cause needed to be resolved in [2].
6. Out of 70 ideas in the digest, 67 apply here. The rest are cloud-only features: libraries, Code Connect, image generation, and FigJam/Slides.

## Plan Adjustments

Added to the checklists:

- **[2]** + `$fig` builder as a shared plan materialization engine; + read: non-SOLID fills and auto-layout properties in the serializer; + export timeout investigation.
- **[3]** `create_tree` — JSON form of the `$fig` plan (same engine). Plus closing B1–B11 and B14 (B12–B13 in [2]):
  - page creation;
  - honest sizing in `create_frame` — explicit sizing instead of silent HUG;
  - alignment, including space-between;
  - `cornerRadius` and transparent fill on frames;
  - per-side strokes;
  - text range styling;
  - descendant ID map in `clone_node`;
  - `import_image` from file;
  - SVG import;
  - `delete_nodes` description noting Ctrl+Z undo.
- **[4]** unchanged in scope. Runs follow [`benchmark/README.md`](../../benchmark/README.md), scored against the rubric.
