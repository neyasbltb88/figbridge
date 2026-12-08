# Converters: HTML, PSD, PPTX

**English** | [Русский](converters.ru.md)

`html_to_tree`, `psd_to_tree` and `pptx_to_tree` turn a file into an editable Figma layout in one pass. Each writes `<file>.figma/` beside the file:

- `tree.json` — the layout, built in Figma with `create_tree`'s `treePath`;
- `summary.json` — the outline with node keys, the fonts with their status in Figma, and warnings about what did not convert;
- `reference.png` and/or `frames/` — the reference pictures `score_layout` compares against;
- `images/`, `icons/`, `fonts/` — the resources the tree uses.

With the plugin connected the tool also places the references on the current page, locked and left of the layout: one `Reference`, or one `Reference / <frame>` per slide or artboard. A repeated call replaces the reference it placed before (never a layer of yours with the same name); `placeReference: false` turns the placement off.

Fonts marked missing in the summary: install the TTF of every such face, then restart Figma.

The same converters run from the command line without an AI tool; `--help` lists every flag of a subcommand:

```bash
bin/figbridge html-to-tree page.html
bin/figbridge psd-to-tree design.psd
bin/figbridge pptx-to-tree deck.pptx
```

HTML and PSD are parsed in the installed Chrome or Edge (headless); `FIGMA_MCP_BROWSER` points at another browser.

## HTML

```bash
bin/figbridge html-to-tree page.html                      # writes page.figma/
bin/figbridge html-to-tree page.html --components=false   # plain frames without Components
bin/figbridge html-to-tree deck.html --width 1920 --height 1080 --frames 1,2
```

`reference.png` is the browser's screenshot; a board of slides gets one screenshot per frame in `frames/`.

Repeated blocks become components: masters in a `Components` frame (with "Компоненты" and "Иконки" sections), copies as instances with text, boolean and icon-swap properties. Copies that differ in more than texts, optional children and icons (a photo, a style) stay plain nodes, and the summary says why. `components: false` (`--components=false`) leaves plain frames.

**Supported:** auto-layout from flex/grid/flow geometry (uneven gaps become spacers or nested stacks), text with mixed styling as ranges, backgrounds (including repeating gradients), borders, shadows, corner radii, icons as SVG, SVG curved text (`<textPath>`) as glyph outlines (or rotated character layers when the font file is missing), rotated graphic subtrees, pictures, a board of iframes as one frame per slide.

**Not converted** (listed in the summary's warnings): rotated blocks with text are built upright, blend modes are dropped, geometry that does not line up falls back to coordinates.

> Convert only HTML you trust — your own or generated pages, not one from an unknown source: the browser runs the page's scripts with access to local files (`file://`) and the network.

## PSD / PSB

```bash
bin/figbridge psd-to-tree design.psd                 # writes design.figma/
bin/figbridge psd-to-tree design.psd --scale 0.5     # override the 72 / dpi default scale
bin/figbridge psd-to-tree deck.psd --artboards 1,2   # convert selected artboards
```

The file is parsed with `psd.js`. `reference.png` is the PSD composite (present when the file was saved with Maximize Compatibility); `frames/` holds artboard crops. Coordinates and sizes are scaled by `72 / dpi` (144 dpi → `0.5`) unless `--scale` is passed; `images/` and `reference.png` stay at full resolution.

**Supported as editable nodes:** groups and artboards (`unwrap: true` root + `Reference / <artboard>`), text with runs, alignment and rotation, vector primitives (`rectangle`, `ellipse`) and `combine` SVG paths, solid and gradient fills and strokes, drop and inner shadows, solid glows, color/gradient overlays, clipping groups, pixel and vector masks, Figma-compatible blend modes.

**Falls back to the layer's raster**, with a warning naming the node key: warped, vertical or skewed text, boolean path operations, pattern fills, bevel/satin, other blend modes; a missing Maximize Compatibility composite is reported in the warnings too.

## PPTX

```bash
bin/figbridge pptx-to-tree deck.pptx                 # writes deck.figma/
bin/figbridge pptx-to-tree deck.pptx --slides 1,3    # convert selected slides
```

Slide renders go to `frames/` when PowerPoint or LibreOffice is installed; embedded `.fntdata` fonts are unpacked to `fonts/`. The default scale is 96 DPI for standard 16:9 and 4:3 slides and 72 DPI for custom sizes; `--scale` overrides it.

**Supported as editable nodes:** text, shapes, vector paths (custGeom), groups, tables and native effects. Charts, SmartArt and EMF/WMF pictures become placeholders with a warning.
