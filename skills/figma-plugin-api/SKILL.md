---
name: figma-plugin-api
description: Rules for running JavaScript in Figma through the use_figma tool of figbridge — the call contract, the $fig plan builder, the Plugin API mistakes that waste a call, errors and retries. Load it before the first use_figma call that creates or changes anything.
---

# use_figma

## Contract

- The code is plain JS run inside an async function: top-level `await` and `return`; no IIFE, no `figma.closePlugin()`, no `figma.showUI`/`figma.ui`.
- `await` every async call; independent loads go into one `Promise.all`. Use the `*Async` APIs: `getNodeByIdAsync`, `getMainComponentAsync`, `setCurrentPageAsync`, `getLocal*StylesAsync`.
- `return` a JSON value with the ids of everything created or changed, plus counts and sizes you will need — no whole trees. `console.log` output comes back as `console`.
- Each call starts from scratch: pass ids between calls as string literals; never guess an id.
- The script runs on the page the user is on. Switch with `await figma.setCurrentPageAsync(page)`, at most once per call.
- Keep a script under ~250 lines; bigger work is one call per section. No base64 images in the code: load files with `import_image` (`filePath`) and use the `imageHash` it returns.
- If `use_figma` is not among the tools (server run with `--no-exec`), use the typed tools.

## Errors

- Before sending a long script, check it for unbalanced brackets in template strings, a missing `await` and typos in literals — a syntax error costs a whole call.
- `safeToRetryWithoutCanvasRead: true` → nothing changed: fix the script and run it again. `false` → read what the script already created (by name or id), and delete what it left on `figma.currentPage.children`, before running it again.
- The same error twice → look up the API in question instead of reshuffling the script; three times → another approach.
- `An unexpected error occurred` without a stack → never resend the same script: split it and find the failing property.

## Building: `$fig`

Describe the tree with `$fig` (see [references/fig-builder.md](references/fig-builder.md)): it loads fonts, applies properties in the right order, appends children before `FILL`, and creates everything at `await $fig.done()` or the end of the script. Repeated parts are a data array mapped through one builder function. Use the raw API only to read real state mid-script (sizes after layout) or for what `$fig` lacks.

## Raw Plugin API

- Colors are 0–1: `{r, g, b}` with opacity on the paint, or `figma.util.solidPaint('#RRGGBB')`. `fills`/`strokes` are immutable arrays: build a new array and assign it.
- The file has colour variables or paint styles → bind to them (`figma.variables.setBoundVariableForPaint`, `setFillStyleIdAsync`) instead of a hex.
- `createAutoLayout()`/`createFrame()` start with a white fill: set `fills = []` on a transparent container.
- Recolouring a vector icon: change `strokes` or `fills`, whichever it paints with.
- Append a `clone()` to its parent before anything that can fail (font loads, text changes): otherwise a failure leaves it on the page root.
- Text: `await figma.loadFontAsync(font)` before changing a text; for an existing text load the fonts it has (`getStyledTextSegments(['fontName'])`). `lineHeight` and `letterSpacing` are `{unit, value}`.
- A paragraph: `textAutoResize = 'HEIGHT'` and a width (or `FILL`), set before the characters.
- Auto-layout order: `layoutMode` → `resize()` → `appendChild` → `layoutSizingHorizontal/Vertical`. `resize()` turns both axes FIXED. `FILL` only on a child of auto-layout; `HUG` only on an auto-layout frame or a text. The frame's own `primaryAxisSizingMode`/`counterAxisSizingMode` take `FIXED`/`AUTO`; a child's `layoutSizing*` take `FIXED`/`HUG`/`FILL`.
- `counterAxisAlignItems` has no `STRETCH`: stretch children with `FILL`. A hugging parent gives no room to `FILL` children along its direction.
- `width`/`height` are read-only (`resize()`); `x`/`y` are writable and are not reset when a node moves to another parent.
- Check the type before a property: a `GROUP` has no fills or radius, a `TEXT` no padding or `layoutMode`, an instance takes no new children.
- A new top-level node lands at (0, 0) over others: place it with `figma.currentPage.findPlacement({width, height})`.
- Find nodes with `node.query('SELECTOR')` from the nearest known ancestor, not `findAll` from the page. The query descends into instances, and changes there become overrides: filter them out (`.filter(n => !n.id.startsWith('I'))`).
- Fonts that exist: `(await figma.listAvailableFontsAsync()).filter(f => /plex/i.test(f.fontName.family))` — the full list is hundreds of entries.
