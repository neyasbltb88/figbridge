// Read handlers — all read-only Figma operations.
// Returns null for unknown request types so the caller can try write handlers next.

import {
  serializeNode,
  getBounds,
  serializeStyles,
  serializeVariableValue,
  serializePaints,
  toHex,
  serializeDesignSystemFields,
  collectInstanceTexts,
  shouldCollapseInstance,
} from "./serializers";
import { metadataXml } from "./metadata-xml";
import { exportWithTimeout, screenshotScale } from "./export-utils";
import {
  clampSearchLimit,
  groupComponentsForSearch,
  normalizeComponentPropertyDefinitions,
  normalizeSearchQueries,
  rankAndFilter,
  type RawComponentNode,
} from "./design-system";

const requireNode = async (nodeId: string) => {
  const node = await figma.getNodeByIdAsync(nodeId);
  if (!node || node.type === "DOCUMENT") throw new Error(`Node not found: ${nodeId}`);
  // Pages other than the current one are not loaded under dynamic-page.
  if (node.type === "PAGE") await (node as PageNode).loadAsync();
  return node;
};

const MAX_DEFS_NODES = 5000;
const STYLE_ID_KEYS = ["fillStyleId", "strokeStyleId", "effectStyleId", "textStyleId", "gridStyleId"];

const formatVariableValue = (value: any, type: string) => {
  if (type === "COLOR" && value && typeof value === "object" && "r" in value) {
    const a = value.a != null ? value.a : 1;
    return a === 1 ? toHex(value) : toHex(value) + Math.round(a * 255).toString(16).padStart(2, "0");
  }
  return value;
};

const formatStyle = (style: any) => {
  switch (style.type) {
    case "PAINT":
      return serializePaints(style.paints);
    case "TEXT": {
      const lh = style.lineHeight;
      const lineHeight =
        !lh || lh.unit === "AUTO" ? "auto" : lh.unit === "PERCENT" ? `${Math.round(lh.value)}%` : `${lh.value}px`;
      return `Font(family: "${style.fontName.family}", style: ${style.fontName.style}, size: ${style.fontSize}, lineHeight: ${lineHeight})`;
    }
    case "EFFECT":
      return style.effects.map((e: any) =>
        e.type === "DROP_SHADOW" || e.type === "INNER_SHADOW"
          ? `${e.type}(color: ${toHex(e.color)}, offset: ${e.offset.x},${e.offset.y}, radius: ${e.radius}, spread: ${e.spread || 0})`
          : `${e.type}(radius: ${e.radius})`,
      );
    case "GRID":
      return style.layoutGrids.map((g: any) => `${g.pattern}${g.count ? `(count: ${g.count})` : ""}`);
  }
  return style.name;
};

// Variables and styles the subtree actually uses, by name, with values resolved for that node.
const collectUsedDefs = async (root: any) => {
  const consumers = new Map<string, any>();
  const styleIds = new Set<string>();
  let visited = 0;
  const addAlias = (alias: any, node: any) => {
    if (alias && alias.type === "VARIABLE_ALIAS" && !consumers.has(alias.id)) consumers.set(alias.id, node);
  };
  const visit = (node: any) => {
    if (visited >= MAX_DEFS_NODES) return;
    visited += 1;
    const bound = node.boundVariables;
    if (bound)
      for (const key of Object.keys(bound)) {
        const v = bound[key];
        if (Array.isArray(v)) v.forEach((a) => addAlias(a, node));
        else if (v && typeof v === "object" && v.type !== "VARIABLE_ALIAS")
          Object.keys(v).forEach((k) => addAlias(v[k], node));
        else addAlias(v, node);
      }
    for (const key of STYLE_ID_KEYS) {
      const id = key in node ? node[key] : null;
      if (typeof id === "string" && id) styleIds.add(id);
    }
    if ("children" in node) for (const c of node.children) visit(c);
  };
  visit(root);
  const variables: Record<string, any> = {};
  for (const [id, consumer] of consumers) {
    const variable = await figma.variables.getVariableByIdAsync(id);
    if (!variable) continue;
    let value: any;
    try {
      const resolved = variable.resolveForConsumer(consumer);
      value = formatVariableValue(resolved.value, resolved.resolvedType);
    } catch {
      value = serializeVariableValue(Object.values(variable.valuesByMode)[0]);
    }
    variables[variable.name] = value;
  }
  const styles: Record<string, any> = {};
  for (const id of styleIds) {
    const style = await figma.getStyleByIdAsync(id);
    if (style) styles[style.name] = formatStyle(style);
  }
  const data: any = { nodeId: root.id, name: root.name, variables, styles };
  if (visited >= MAX_DEFS_NODES) data.truncated = `scanned the first ${MAX_DEFS_NODES} nodes`;
  return data;
};

const readComponentDefs = (n: any): Record<string, any> | undefined => {
  if (n.type === "COMPONENT" && n.parent && n.parent.type === "COMPONENT_SET") return undefined;
  try {
    return "componentPropertyDefinitions" in n ? n.componentPropertyDefinitions : undefined;
  } catch {
    return undefined;
  }
};

// A component set may carry Figma errors; reading a variant's properties then throws and would
// abort the scan of the whole file. Leave the field out for such nodes instead.
const readVariantProperties = (n: any): Record<string, string> | undefined => {
  try {
    return "variantProperties" in n ? (n as any).variantProperties : undefined;
  } catch {
    return undefined;
  }
};

// The compact scan keeps only the set's variant names: enough for search, without reading the
// properties of every variant (thousands of nodes on a real UI kit).
const readVariantNames = (n: any): string[] | undefined => {
  try {
    return n.children.filter((c: any) => c.type === "COMPONENT").map((c: any) => c.name);
  } catch {
    return undefined;
  }
};

type ScanComponentsOptions = { includeVariants?: boolean };

// A whole-file scan of a large kit takes a while; reuse its compact result for a short time.
// Any change clears it: the documentchange handler is registered once all pages are loaded
// (dynamic-page requires figma.loadAllPagesAsync before it), and main.ts clears the cache after
// a write. The TTL is the fallback for a page-scoped scan made before that.
const COMPACT_SCAN_CACHE_TTL_MS = 60 * 1000;
const compactScanCache = new Map<string, { at: number; raw: RawComponentNode[] }>();
let documentGeneration = 0;
let documentChangeRegistered = false;

const registerDocumentChange = () => {
  if (documentChangeRegistered) return;
  try {
    figma.on("documentchange", () => {
      documentGeneration++;
      compactScanCache.clear();
    });
    documentChangeRegistered = true;
  } catch {
    // Incremental mode without all pages loaded: the TTL below is the only invalidation.
  }
};

// Written requests go through main.ts, which calls this after a successful (or partial) change.
export const clearComponentScanCache = () => compactScanCache.clear();

const scanRawComponents = async (
  pageId?: string,
  requestId?: string,
  options: ScanComponentsOptions = {},
): Promise<RawComponentNode[]> => {
  const includeVariants = options.includeVariants === true;
  const cacheKey = includeVariants ? null : pageId || "*";
  if (cacheKey) {
    const cached = compactScanCache.get(cacheKey);
    if (cached && Date.now() - cached.at < COMPACT_SCAN_CACHE_TTL_MS) return cached.raw;
  }
  // Do not cache a scan that overlapped an edit: its pages may come from two document states.
  const startGeneration = documentGeneration;
  let pages: PageNode[];
  if (pageId) {
    const target = await requireNode(pageId);
    if (target.type !== "PAGE") throw new Error(`pageId ${pageId} is a ${target.type}, not a PAGE`);
    await (target as PageNode).loadAsync();
    pages = [target as PageNode];
  } else {
    // One bulk load instead of page.loadAsync() per page: the latter dominated a cold scan.
    await figma.loadAllPagesAsync();
    registerDocumentChange();
    pages = figma.root.children.slice();
  }
  const raw: RawComponentNode[] = [];
  for (let i = 0; i < pages.length; i++) {
    const page = pages[i];
    const nodes = page.findAllWithCriteria({ types: ["COMPONENT", "COMPONENT_SET"] });
    for (const n of nodes) {
      // Variants are grouped under their COMPONENT_SET; the compact scan skips them entirely.
      if (!includeVariants && n.type === "COMPONENT" && n.parent && n.parent.type === "COMPONENT_SET") continue;
      const variantNames = n.type === "COMPONENT_SET" ? readVariantNames(n) : undefined;
      raw.push({
        id: n.id,
        key: "key" in n ? (n as any).key : undefined,
        type: n.type as "COMPONENT" | "COMPONENT_SET",
        name: n.name,
        description: "description" in n && (n as any).description ? (n as any).description : undefined,
        parentType: n.parent ? n.parent.type : undefined,
        parentId: n.parent ? n.parent.id : undefined,
        page: { id: page.id, name: page.name },
        width: "width" in n ? (n as any).width : 0,
        height: "height" in n ? (n as any).height : 0,
        componentPropertyDefinitions: readComponentDefs(n),
        variantProperties: includeVariants ? readVariantProperties(n) : undefined,
        variantCount: n.type === "COMPONENT_SET" && variantNames ? variantNames.length : undefined,
        variantNames: includeVariants ? undefined : variantNames,
      });
    }
    if (requestId) {
      figma.ui.postMessage({
        type: "progress_update",
        requestId,
        progress: Math.round(((i + 1) / pages.length) * 90) + 1,
        message: `Scanned ${page.name}: ${raw.length} components so far`,
      });
    }
    await new Promise((r) => setTimeout(r, 0));
  }
  if (cacheKey && startGeneration === documentGeneration)
    compactScanCache.set(cacheKey, { at: Date.now(), raw });
  return raw;
};

const collectLibraryVariableCollections = async () => {
  try {
    const tl = (figma as any).teamLibrary;
    if (!tl || typeof tl.getAvailableLibraryVariableCollectionsAsync !== "function") return [];
    const cols = await tl.getAvailableLibraryVariableCollectionsAsync();
    if (!Array.isArray(cols) || cols.length === 0) return [];
    const out: any[] = [];
    for (const col of cols) {
      try {
        const vars = await tl.getVariablesInLibraryCollectionAsync(col.key);
        out.push({
          key: col.key,
          name: col.name,
          libraryName: col.libraryName,
          variables: Array.isArray(vars)
            ? vars.map((v: any) => ({ key: v.key, name: v.name, resolvedType: v.resolvedType }))
            : [],
        });
      } catch {
        // Skip individual inaccessible library collection.
      }
    }
    return out;
  } catch {
    return [];
  }
};

export const handleReadRequest = async (request: any) => {
  switch (request.type) {
    case "get_document":
      return {
        type: request.type,
        requestId: request.requestId,
        data: await serializeNode(figma.currentPage),
      };

    case "get_selection":
      return {
        type: request.type,
        requestId: request.requestId,
        data: await Promise.all(figma.currentPage.selection.map((node) => serializeNode(node))),
      };

    case "get_node": {
      const nodeId = request.nodeIds && request.nodeIds[0];
      if (!nodeId) throw new Error("nodeIds is required for get_node");
      const node = await figma.getNodeByIdAsync(nodeId);
      if (!node || node.type === "DOCUMENT")
        throw new Error(`Node not found: ${nodeId}`);
      return {
        type: request.type,
        requestId: request.requestId,
        data: await serializeNode(node),
      };
    }

    case "get_styles": {
      const [paintStyles, textStyles, effectStyles, gridStyles] =
        await Promise.all([
          figma.getLocalPaintStylesAsync(),
          figma.getLocalTextStylesAsync(),
          figma.getLocalEffectStylesAsync(),
          figma.getLocalGridStylesAsync(),
        ]);
      return {
        type: request.type,
        requestId: request.requestId,
        data: {
          paints: paintStyles.map((s) => ({
            id: s.id,
            name: s.name,
            paints: s.paints,
          })),
          text: textStyles.map((s) => ({
            id: s.id,
            name: s.name,
            fontSize: s.fontSize,
            fontFamily: s.fontName ? s.fontName.family : undefined,
            fontStyle: s.fontName ? s.fontName.style : undefined,
            textDecoration:
              s.textDecoration !== "NONE" ? s.textDecoration : undefined,
            lineHeight: (s as any).lineHeight,
            letterSpacing: (s as any).letterSpacing,
          })),
          effects: effectStyles.map((s) => ({
            id: s.id,
            name: s.name,
            effects: s.effects,
          })),
          grids: gridStyles.map((s) => ({
            id: s.id,
            name: s.name,
            layoutGrids: s.layoutGrids,
          })),
        },
      };
    }

    case "get_metadata":
      if (request.params && request.params.nodeId) {
        const root = await requireNode(request.params.nodeId);
        return {
          type: request.type,
          requestId: request.requestId,
          data: {
            xml: metadataXml(root, {
              maxDepth: request.params.depth != null ? request.params.depth : undefined,
            }),
          },
        };
      }
      return {
        type: request.type,
        requestId: request.requestId,
        data: {
          fileName: figma.root.name,
          currentPageId: figma.currentPage.id,
          currentPageName: figma.currentPage.name,
          pageCount: figma.root.children.length,
          pages: figma.root.children.map((page) => ({
            id: page.id,
            name: page.name,
          })),
        },
      };

    case "get_design_context": {
      const depth =
        request.params && request.params.depth != null
          ? request.params.depth
          : 2;
      const detail = (request.params && request.params.detail) || "full";
      const expandInstances =
        request.params && typeof request.params.expandInstances === "boolean"
          ? request.params.expandInstances
          : undefined;
      const focusId = request.params && request.params.nodeId;

      const serializeForDetail = async (n: any) => {
        const base = { id: n.id, name: n.name, type: n.type, bounds: getBounds(n) };
        if (detail === "minimal") return base;
        const styles = await serializeStyles(n);
        const result: any = Object.assign({}, base);
        if (Object.keys(styles).length > 0) result.styles = styles;
        if ("opacity" in n && n.opacity !== 1) result.opacity = n.opacity;
        if ("visible" in n && !n.visible) result.visible = false;
        Object.assign(result, await serializeDesignSystemFields(n));
        if (detail === "compact") return result;
        return await serializeNode(n);
      };

      const collapseInstance = (node: any, serialized: any) => {
        const texts = collectInstanceTexts(node);
        const out = Object.assign({}, serialized, {
          children: undefined,
          childCount: "children" in node && Array.isArray(node.children) ? node.children.length : 0,
        });
        if (texts) out.texts = texts;
        return out;
      };

      const serializeWithDepth = async (node: any, currentDepth: number): Promise<any> => {
        if (detail === "full") {
          const serialized = await serializeNode(node);
          if (node.type === "INSTANCE" && shouldCollapseInstance(detail, expandInstances, currentDepth, Boolean(focusId))) {
            return collapseInstance(node, serialized);
          }
          if (currentDepth >= depth && serialized.children) {
            return Object.assign({}, serialized, {
              children: undefined,
              childCount: node.children ? node.children.length : 0,
            });
          }
          if (serialized.children) {
            const childNodes = await Promise.all(
              serialized.children.map((child: any) =>
                figma.getNodeByIdAsync(child.id),
              ),
            );
            const serializedChildren = await Promise.all(
              childNodes
                .filter((n) => n !== null && n.type !== "DOCUMENT")
                .map((n) => serializeWithDepth(n, currentDepth + 1)),
            );
            return Object.assign({}, serialized, { children: serializedChildren });
          }
          return serialized;
        }

        const serialized = await serializeForDetail(node);
        const hasChildren = "children" in node && node.children.length > 0;
        if (node.type === "INSTANCE" && shouldCollapseInstance(detail, expandInstances, currentDepth, Boolean(focusId))) {
          return collapseInstance(node, serialized);
        }
        if (!hasChildren) return serialized;
        if (currentDepth >= depth) {
          return Object.assign({}, serialized, { childCount: node.children.length });
        }
        const serializedChildren = await Promise.all(
          node.children
            .filter((n: any) => n.type !== "DOCUMENT")
            .map((n: any) => serializeWithDepth(n, currentDepth + 1)),
        );
        return Object.assign({}, serialized, { children: serializedChildren });
      };

      const selection = figma.currentPage.selection;
      const contextNodes = focusId
        ? [await serializeWithDepth(await requireNode(focusId), 0)]
        : selection.length > 0
          ? await Promise.all(
              selection.map((node) => serializeWithDepth(node, 0)),
            )
          : [await serializeWithDepth(figma.currentPage, 0)];
      return {
        type: request.type,
        requestId: request.requestId,
        data: {
          fileName: figma.root.name,
          currentPage: {
            id: figma.currentPage.id,
            name: figma.currentPage.name,
          },
          selectionCount: selection.length,
          context: contextNodes,
        },
      };
    }

    case "get_variable_defs": {
      if (request.params && request.params.nodeId) {
        return {
          type: request.type,
          requestId: request.requestId,
          data: await collectUsedDefs(await requireNode(request.params.nodeId)),
        };
      }
      const collections =
        await figma.variables.getLocalVariableCollectionsAsync();
      const variableData = await Promise.all(
        collections.map(async (collection) => {
          const variables = await Promise.all(
            collection.variableIds.map((id) =>
              figma.variables.getVariableByIdAsync(id),
            ),
          );
          return {
            id: collection.id,
            name: collection.name,
            modes: collection.modes.map((mode) => ({
              modeId: mode.modeId,
              name: mode.name,
            })),
            variables: variables
              .filter((v) => v !== null)
              .map((variable) => ({
                id: variable!.id,
                name: variable!.name,
                resolvedType: variable!.resolvedType,
                valuesByMode: Object.fromEntries(
                  Object.entries(variable!.valuesByMode).map(
                    ([modeId, value]) => [
                      modeId,
                      serializeVariableValue(value),
                    ],
                  ),
                ),
              })),
          };
        }),
      );
      const libraryCollections = await collectLibraryVariableCollections();
      const data: any = { collections: variableData };
      if (libraryCollections.length > 0) data.libraryCollections = libraryCollections;
      return {
        type: request.type,
        requestId: request.requestId,
        data,
      };
    }

    case "search_design_system": {
      const params = request.params || {};
      const { componentQueries, variableQueries, styleQueries, limit } = normalizeSearchQueries(params);

      let components: any[] = [];
      let compTruncated = false;
      if (componentQueries.length > 0) {
        const raw = await scanRawComponents(params.pageId, request.requestId, { includeVariants: false });
        const grouped = groupComponentsForSearch(raw);
        const res = rankAndFilter(
          grouped,
          componentQueries,
          (g) => ({ name: g.entry.name, extra: g.searchExtras }),
          limit,
        );
        components = res.items.map((g) => g.entry);
        compTruncated = res.truncated;
      }

      let styles: any[] = [];
      let styleTruncated = false;
      if (styleQueries.length > 0) {
        const [paintStyles, textStyles, effectStyles, gridStyles] = await Promise.all([
          figma.getLocalPaintStylesAsync(),
          figma.getLocalTextStylesAsync(),
          figma.getLocalEffectStylesAsync(),
          figma.getLocalGridStylesAsync(),
        ]);
        const allStyles = [...paintStyles, ...textStyles, ...effectStyles, ...gridStyles].map((s: any) => ({
          id: s.id,
          key: s.key,
          styleType: s.type,
          name: s.name,
          preview: formatStyle(s),
        }));
        const res = rankAndFilter(
          allStyles,
          styleQueries,
          (s) => ({ name: s.name, extra: [s.styleType] }),
          limit,
        );
        styles = res.items;
        styleTruncated = res.truncated;
      }

      let variables: any[] = [];
      let varTruncated = false;
      if (variableQueries.length > 0) {
        const collections = await figma.variables.getLocalVariableCollectionsAsync();
        const localVars: any[] = [];
        for (const col of collections) {
          const modeNames = new Map(col.modes.map((m) => [m.modeId, m.name]));
          const vars = await Promise.all(col.variableIds.map((id) => figma.variables.getVariableByIdAsync(id)));
          for (const v of vars) {
            if (!v) continue;
            const valuesByMode: Record<string, any> = {};
            for (const [modeId, val] of Object.entries(v.valuesByMode)) {
              const modeName = modeNames.get(modeId) || modeId;
              valuesByMode[modeName] = formatVariableValue(val, v.resolvedType);
            }
            localVars.push({
              id: v.id,
              key: v.key,
              name: v.name,
              collection: col.name,
              resolvedType: v.resolvedType,
              source: "local",
              valuesByMode,
            });
          }
        }
        const libCols = await collectLibraryVariableCollections();
        for (const libCol of libCols) {
          for (const v of libCol.variables) {
            localVars.push({
              id: v.key,
              key: v.key,
              name: v.name,
              collection: libCol.name,
              resolvedType: v.resolvedType,
              source: "library",
              libraryName: libCol.libraryName,
            });
          }
        }
        const res = rankAndFilter(
          localVars,
          variableQueries,
          (v) => ({ name: v.name, extra: [v.collection, v.libraryName] }),
          limit,
        );
        variables = res.items;
        varTruncated = res.truncated;
      }

      return {
        type: request.type,
        requestId: request.requestId,
        data: {
          components,
          styles,
          variables,
          truncated: {
            components: compTruncated,
            styles: styleTruncated,
            variables: varTruncated,
          },
        },
      };
    }

    case "get_screenshot": {
      const format =
        request.params && request.params.format
          ? request.params.format
          : "PNG";
      const askedScale =
        request.params && request.params.scale != null
          ? request.params.scale
          : undefined;
      // get_screenshot sends the size limits; save_screenshots does not and keeps scale 2.
      const fitSide = (request.params && request.params.fitSide) || 0;
      const maxSide = (request.params && request.params.maxSide) || 0;
      let targetNodes: any[];
      if (request.nodeIds && request.nodeIds.length > 0) {
        const nodes = await Promise.all(
          request.nodeIds.map((id: string) => figma.getNodeByIdAsync(id)),
        );
        targetNodes = nodes.filter(
          (n) => n !== null && n.type !== "DOCUMENT" && n.type !== "PAGE",
        );
      } else {
        targetNodes = figma.currentPage.selection.slice();
      }
      if (targetNodes.length === 0)
        throw new Error(
          "No nodes to export. Select nodes or provide nodeIds.",
        );
      const exports = await Promise.all(
        targetNodes.map(async (node: any) => {
          const { scale, scaledDown } = screenshotScale(node.width, node.height, askedScale, fitSide, maxSide);
          const settings: any =
            format === "SVG"
              ? { format: "SVG" }
              : format === "PDF"
                ? { format: "PDF" }
                : format === "JPG"
                  ? {
                      format: "JPG",
                      constraint: { type: "SCALE", value: scale },
                    }
                  : {
                      format: "PNG",
                      constraint: { type: "SCALE", value: scale },
                    };
          const bytes = await exportWithTimeout(node, settings);
          const base64 = figma.base64Encode(bytes);
          const box = node.absoluteBoundingBox || { x: node.x, y: node.y };
          return {
            nodeId: node.id,
            nodeName: node.name,
            format,
            base64,
            width: node.width,
            height: node.height,
            x: box.x,
            y: box.y,
            scale,
            // SVG and PDF ignore the scale.
            scaledDown: scaledDown && format !== "SVG" && format !== "PDF",
          };
        }),
      );
      return {
        type: request.type,
        requestId: request.requestId,
        data: { exports },
      };
    }

    case "get_nodes_info": {
      if (!request.nodeIds || request.nodeIds.length === 0)
        throw new Error("nodeIds is required for get_nodes_info");
      const nodes = await Promise.all(
        request.nodeIds.map((id: string) => figma.getNodeByIdAsync(id)),
      );
      return {
        type: request.type,
        requestId: request.requestId,
        data: await Promise.all(
          nodes
            .filter((n) => n !== null && n.type !== "DOCUMENT")
            .map((n) => serializeNode(n)),
        ),
      };
    }

    case "get_local_components": {
      const params = request.params || {};
      const includeVariants = params.includeVariants === true;
      const query = typeof params.query === "string" ? params.query.trim() : "";
      const limit = typeof params.limit === "number" && params.limit > 0
        ? Math.min(200, Math.floor(params.limit))
        : clampSearchLimit(undefined, 50);
      const raw = await scanRawComponents(params.pageId, request.requestId, { includeVariants });

      if (!includeVariants) {
        const grouped = groupComponentsForSearch(raw);
        const res = rankAndFilter(
          grouped,
          [query],
          (g) => ({ name: g.entry.name, extra: g.searchExtras }),
          limit,
        );
        const components = res.items.map((g) => g.entry);
        return {
          type: request.type,
          requestId: request.requestId,
          data: {
            count: components.length,
            components,
            truncated: res.truncated,
          },
        };
      }

      const allComponents: any[] = [];
      const componentSets: any[] = [];
      for (const n of raw) {
        if (n.type === "COMPONENT_SET") {
          componentSets.push({
            id: n.id,
            name: n.name,
            key: n.key || null,
            page: n.page,
            properties: normalizeComponentPropertyDefinitions(n.componentPropertyDefinitions),
          });
        } else {
          const isVariant = n.parentType === "COMPONENT_SET";
          allComponents.push({
            id: n.id,
            name: n.name,
            key: n.key || null,
            page: n.page,
            componentSetId: isVariant ? n.parentId : null,
            variantProperties: n.variantProperties || null,
            properties: isVariant ? undefined : normalizeComponentPropertyDefinitions(n.componentPropertyDefinitions),
          });
        }
      }
      const res = rankAndFilter(
        allComponents,
        [query],
        (c) => ({ name: c.name }),
        limit,
      );
      return {
        type: request.type,
        requestId: request.requestId,
        data: {
          count: res.items.length,
          components: res.items,
          componentSets,
          truncated: res.truncated,
        },
      };
    }

    case "get_pages":
      return {
        type: request.type,
        requestId: request.requestId,
        data: {
          currentPageId: figma.currentPage.id,
          pages: figma.root.children.map((page) => ({
            id: page.id,
            name: page.name,
          })),
        },
      };

    case "get_viewport":
      return {
        type: request.type,
        requestId: request.requestId,
        data: {
          center: { x: figma.viewport.center.x, y: figma.viewport.center.y },
          zoom: figma.viewport.zoom,
          bounds: {
            x: figma.viewport.bounds.x,
            y: figma.viewport.bounds.y,
            width: figma.viewport.bounds.width,
            height: figma.viewport.bounds.height,
          },
        },
      };

    case "get_available_fonts": {
      // Every font Figma can use (installed or from the organization), optionally filtered to
      // the given families — the html_to_tree tool checks the page's fonts against it.
      const wanted =
        request.params && Array.isArray(request.params.families)
          ? request.params.families.map((f: any) => String(f).toLowerCase())
          : null;
      const fonts = await figma.listAvailableFontsAsync();
      const list = fonts
        .map((f) => ({ family: f.fontName.family, style: f.fontName.style }))
        .filter((f) => !wanted || wanted.indexOf(f.family.toLowerCase()) >= 0);
      return {
        type: request.type,
        requestId: request.requestId,
        data: { count: list.length, fonts: list },
      };
    }

    case "get_fonts": {
      const fontMap = new Map<string, any>();
      const collectFonts = (n: any) => {
        if (n.type === "TEXT") {
          const fontName = n.fontName;
          if (typeof fontName !== "symbol" && fontName) {
            const key = `${fontName.family}::${fontName.style}`;
            if (!fontMap.has(key)) {
              fontMap.set(key, { family: fontName.family, style: fontName.style, nodeCount: 0 });
            }
            fontMap.get(key).nodeCount++;
          }
        }
        if ("children" in n) n.children.forEach(collectFonts);
      };
      collectFonts(figma.currentPage);
      const fonts = Array.from(fontMap.values()).sort((a, b) => b.nodeCount - a.nodeCount);
      return {
        type: request.type,
        requestId: request.requestId,
        data: { count: fonts.length, fonts },
      };
    }

    case "search_nodes": {
      const query = request.params && request.params.query
        ? request.params.query.toLowerCase()
        : "";
      const scopeNodeId = request.params && request.params.nodeId;
      const types = request.params && request.params.types ? request.params.types : [];
      const limit = request.params && request.params.limit ? request.params.limit : 50;
      const root = scopeNodeId
        ? await figma.getNodeByIdAsync(scopeNodeId)
        : figma.currentPage;
      if (!root) throw new Error(`Node not found: ${scopeNodeId}`);
      const results: any[] = [];
      const search = async (n: any) => {
        if (results.length >= limit) return;
        if (n !== root) {
          const nameMatch = !query || n.name.toLowerCase().includes(query);
          const typeMatch = types.length === 0 || types.includes(n.type);
          if (nameMatch && typeMatch) {
            results.push({
              id: n.id,
              name: n.name,
              type: n.type,
              bounds: getBounds(n),
            });
          }
        }
        if (results.length < limit && "children" in n) {
          for (const child of n.children) await search(child);
        }
      };
      await search(root);
      return {
        type: request.type,
        requestId: request.requestId,
        data: { count: results.length, nodes: results },
      };
    }

    case "get_reactions": {
      const nodeId = request.nodeIds && request.nodeIds[0];
      if (!nodeId) throw new Error("nodeId is required for get_reactions");
      const node = await figma.getNodeByIdAsync(nodeId);
      if (!node || node.type === "DOCUMENT") throw new Error(`Node not found: ${nodeId}`);
      const reactions = "reactions" in node ? node.reactions : [];
      return {
        type: request.type,
        requestId: request.requestId,
        data: { nodeId: node.id, name: node.name, reactions },
      };
    }

    case "get_annotations": {
      const nodeId = request.params && request.params.nodeId;
      const nodeAnnotations = (n: any) => {
        const anns = n.annotations;
        return Array.isArray(anns) ? anns : null;
      };
      if (nodeId) {
        const node = await figma.getNodeByIdAsync(nodeId);
        if (!node) throw new Error(`Node not found: ${nodeId}`);
        const mergedAnnotations: any[] = [];
        const collect = async (n: any) => {
          const anns = nodeAnnotations(n);
          if (anns)
            for (const a of anns)
              mergedAnnotations.push({ nodeId: n.id, annotation: a });
          if ("children" in n)
            for (const child of n.children) await collect(child);
        };
        await collect(node);
        return {
          type: request.type,
          requestId: request.requestId,
          data: {
            nodeId: node.id,
            name: node.name,
            annotations: mergedAnnotations,
          },
        };
      }
      const annotated: any[] = [];
      const processNode = async (n: any) => {
        const anns = nodeAnnotations(n);
        if (anns && anns.length > 0)
          annotated.push({ nodeId: n.id, name: n.name, annotations: anns });
        if ("children" in n)
          for (const child of n.children) await processNode(child);
      };
      await processNode(figma.currentPage);
      return {
        type: request.type,
        requestId: request.requestId,
        data: { annotatedNodes: annotated },
      };
    }

    case "scan_text_nodes": {
      const nodeId = request.params && request.params.nodeId;
      if (!nodeId) throw new Error("nodeId is required for scan_text_nodes");
      const root = await figma.getNodeByIdAsync(nodeId);
      if (!root) throw new Error(`Node not found: ${nodeId}`);
      const textNodes: any[] = [];
      const findText = async (n: any) => {
        if (n.type === "TEXT") {
          textNodes.push({
            id: n.id,
            name: n.name,
            characters: n.characters,
            fontSize: n.fontSize,
            fontName: n.fontName,
          });
        }
        if ("children" in n)
          for (const child of n.children) await findText(child);
      };
      figma.ui.postMessage({
        type: "progress_update",
        requestId: request.requestId,
        progress: 10,
        message: "Scanning text nodes...",
      });
      await new Promise((r) => setTimeout(r, 0));
      await findText(root);
      return {
        type: request.type,
        requestId: request.requestId,
        data: { count: textNodes.length, textNodes },
      };
    }

    case "scan_nodes_by_types": {
      const nodeId = request.params && request.params.nodeId;
      const types =
        request.params && request.params.types ? request.params.types : [];
      if (!nodeId)
        throw new Error("nodeId is required for scan_nodes_by_types");
      if (types.length === 0)
        throw new Error("types must be a non-empty array");
      const root = await figma.getNodeByIdAsync(nodeId);
      if (!root) throw new Error(`Node not found: ${nodeId}`);
      const matchingNodes: any[] = [];
      const findByTypes = async (n: any) => {
        if ("visible" in n && !n.visible) return;
        if (types.includes(n.type)) {
          matchingNodes.push({
            id: n.id,
            name: n.name,
            type: n.type,
            bbox: {
              x: "x" in n ? n.x : 0,
              y: "y" in n ? n.y : 0,
              width: "width" in n ? n.width : 0,
              height: "height" in n ? n.height : 0,
            },
          });
        }
        if ("children" in n)
          for (const child of n.children) await findByTypes(child);
      };
      figma.ui.postMessage({
        type: "progress_update",
        requestId: request.requestId,
        progress: 10,
        message: `Scanning for types: ${types.join(", ")}...`,
      });
      await new Promise((r) => setTimeout(r, 0));
      await findByTypes(root);
      return {
        type: request.type,
        requestId: request.requestId,
        data: {
          count: matchingNodes.length,
          matchingNodes,
          searchedTypes: types,
        },
      };
    }

    default:
      return null;
  }
};
