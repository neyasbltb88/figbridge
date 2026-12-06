# Working with an Existing Design System

1. **Discover before building:** run `figma-read` (`get_local_components`, `get_styles`, `get_variable_defs`) and inspect existing screens to learn naming, widths, density, and theme modes.
2. **Search unresolved gaps with synonyms:** query one concept per entry (e.g. `"pill"`, `"nav"`, `"tab"`, `"chip"`) rather than combining terms into one string.
3. **Bind tokens, not raw values:** attach fills, strokes, spacing, radii, and typography to existing variables and styles instead of hardcoded hex or pixel numbers.
4. **Componentize by default:** prefer DS instances over manual frames. When a new repeated element is needed, build its master first (`figma-components`), then place instances.
5. **Assemble in retry-safe phases:** build section by section (app shell → header/toolbar → main content → overlays/states) with auto-layout and `FILL` height on sibling row cards.
6. **Keep overrides clean:** customize instances via component properties and nested overrides without detaching; verify rendered fonts with `get_fonts` and check every overridden text layer against target `locale`.
