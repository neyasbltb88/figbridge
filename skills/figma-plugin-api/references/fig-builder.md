# `$fig` plan builder

`$fig` collects a plan and creates it all at `await $fig.done()` (or when the script ends), returning `{created, updated, deleted}` — maps of id → name. After `done()` a plan node has `.id` and `.node` (the real node). Plan handles live for one call; later calls use ids.

## Creating

Every creator takes `(opts?, children?)`; only containers take children.

| Call | Creates |
|---|---|
| `$fig.autoLayout(opts, kids)` | frame with auto-layout, `HORIZONTAL` unless `layoutMode: 'VERTICAL'`, both axes hug |
| `$fig.frame(opts, kids)` | frame |
| `$fig.component(opts, kids)` | master component |
| `$fig.variants(opts, [components])` | component set; give it `layoutMode`, `itemSpacing` and padding so variants do not overlap |
| `$fig.instance(component, opts)` | instance of a plan component, a component set (default variant) or a component id |
| `$fig.text(opts)` | text |
| `$fig.rectangle`, `ellipse`, `line`, `polygon`, `star`, `vector` | shapes |
| `$fig.svg(markup, opts)` / `$fig.svgComponent(markup, opts)` | frame / component from SVG; size with `width`, `height` |
| `$fig.group`, `union`, `subtract`, `intersect`, `exclude` | group / boolean operation of its children |
| `$fig.page(opts)`, `$fig.section(opts, kids)` | page / section |

Every node created and not placed into another one becomes a node on the page — `.remove()` drafts you do not use. A node on the page cannot be `FILL`.

Defaults that differ from plain `figma.create*`:

- a frame or component inside another node has no fill unless `fills` is given; one on the page keeps the white fill;
- a frame or component with `layoutMode` and no size along an axis hugs its content there.

## Options

`opts` are Plugin API property names, applied in the right order:

- size and layout: `width`, `height`, `layoutMode`, `itemSpacing`, `counterAxisSpacing`, `layoutWrap`, `paddingTop/Right/Bottom/Left` or `padding: 16 | [vertical, horizontal] | [top, right, bottom, left]`, `primaryAxisAlignItems`, `counterAxisAlignItems`, `primaryAxisSizingMode`, `counterAxisSizingMode`, `layoutSizingHorizontal/Vertical` (`FILL` is applied after the node is inside its parent), `layoutPositioning: 'ABSOLUTE'` with `x`, `y`, `rotation`, `clipsContent`;
- paint: `fills`, `strokes` — a hex string, an array of hex strings or paints; `strokeWeight`, `strokeTopWeight`… (sides not given stay at the default weight — set all four for one side), `cornerRadius`, `topLeftRadius`…, `effects`, `opacity`;
- text: `characters`, `fontName: {family, style}`, `fontSize`, `lineHeight: {unit: 'PIXELS', value}`, `letterSpacing`, `textAutoResize`, `textAlignHorizontal`, `textDecoration`, `textCase`, `paragraphSpacing`, `ranges: [{start, end, fills, fontName, …}]`;
- instance: `props: {Name: value}` — property names without `#`, a variant by its property name, a swap property by a plan component or a component id;
- `name` everywhere.

## Component properties

Called on a layer inside `$fig.component(...)`; the default value is the layer's own:

- `text.textProp('Label')` — TEXT;
- `node.booleanProp('Show badge')` — BOOLEAN (visibility);
- `instance.instanceSwapProp('Icon')` — INSTANCE_SWAP.

Same-named properties of the variants in one set become one property.

## Existing nodes

- `$fig.get(id)` — a handle to an existing node; `$fig.query(selector, scope?)` — a result with `.set(props)`, `.remove()`, `.each(fn)`, `.map`, `.filter`, `.first()`, `.values(keys)`.
- On a handle: `.set(props)`, `.remove()`, `.moveTo(parent, index?)`, `.add(child)`, `.addAt(i, child)`, `.clone(props?)`, `.replace(node)`, `.reorderChildren([...])`, `.gradient(type, stops)`, `.image(hash, scaleMode?)`, `.screenshot()`.

## Styles and variables

- Styles: `$fig.paintStyle({name, paints})`, `$fig.textStyle({name, fontName, fontSize, …})`, `$fig.effectStyle(...)`, `$fig.getStyle(nameOrId)`. Put the handle into a property: `fills: brand`, `textStyle: heading`.
- Variables: `const c = $fig.varCollection({name, modes: ['Light']})`, `c.colorVar({name: 'color/brand', values: {Light: '#3EE0D0'}, scopes: ['FRAME_FILL', 'SHAPE_FILL']})`, also `numVar`, `boolVar`, `stringVar`; `$fig.getVar(name)`. A variable handle in a property binds it (`fills: brandVar`, `cornerRadius: radiusVar`).
- Every variable gets explicit `scopes`: fills `FRAME_FILL`/`SHAPE_FILL`, text `TEXT_FILL`, strokes `STROKE_COLOR`, gaps `GAP`, radius `CORNER_RADIUS`, primitives `[]`. Names use `/` (`space/0-5`), no dots or braces.

## Example

```js
const card = $fig.component({ name: 'Card', layoutMode: 'VERTICAL', width: 240, itemSpacing: 8, paddingTop: 16, paddingBottom: 16, paddingLeft: 16, paddingRight: 16, fills: '#FFFFFF', cornerRadius: 12 }, [
  $fig.text({ name: 'Title', characters: 'Title', fontName: { family: 'Inter', style: 'Bold' }, fontSize: 18, fills: '#111111', layoutSizingHorizontal: 'FILL', textAutoResize: 'HEIGHT' }).textProp('Title'),
]);
const items = ['One', 'Two', 'Three'];
const row = $fig.autoLayout({ name: 'Cards', itemSpacing: 24, x: 0, y: 400 }, items.map((t) => $fig.instance(card, { props: { Title: t } })));
await $fig.done();
return { componentId: card.id, rowId: row.id };
```
