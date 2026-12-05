// Serializers — shared read/write helpers for converting Figma node data to JSON.

import { stripPropId, normalizeComponentPropertyDefinitions } from "./design-system.ts";

export const isMixed = (value: any) => typeof value === "symbol";

// Round floating-point pixel values to 2 decimal places.
// Figma sometimes returns values like 123.99999999999999 instead of 124.
const pixelRound = (v: number) => Math.round(v * 100) / 100;

export const toHex = (color: any) => {
  const clamp = (v: any) => Math.min(255, Math.max(0, Math.round(v * 255)));
  const [r, g, b] = [clamp(color.r), clamp(color.g), clamp(color.b)];
  return `#${[r, g, b].map((v) => v.toString(16).padStart(2, "0")).join("")}`;
};

const hexWithOpacity = (color: any, opacity: number) => {
  const hex = toHex(color);
  if (opacity === 1) return hex;
  return (
    hex +
    Math.round(opacity * 255)
      .toString(16)
      .padStart(2, "0")
  );
};

// SOLID paints as hex strings ("#rrggbb" / "#rrggbbaa"); images, gradients and the rest as
// short objects so read tools show them instead of nothing.
const serializePaint = (paint: any) => {
  const opacity = paint.opacity != null ? paint.opacity : 1;
  if (paint.type === "SOLID" && "color" in paint) return hexWithOpacity(paint.color, opacity);
  const out: any = { type: paint.type };
  if (paint.type === "IMAGE") {
    out.scaleMode = paint.scaleMode;
    if (paint.imageHash) out.imageHash = paint.imageHash;
  } else if (typeof paint.type === "string" && paint.type.indexOf("GRADIENT_") === 0 && paint.gradientStops) {
    out.stops = paint.gradientStops.map(
      (s: any) => `${hexWithOpacity(s.color, s.color.a != null ? s.color.a : 1)} ${Math.round(s.position * 100)}%`,
    );
  }
  if (opacity !== 1) out.opacity = opacity;
  if (paint.visible === false) out.visible = false;
  return out;
};

export const serializePaints = (paints: any) => {
  if (isMixed(paints)) return "mixed";

  if (!paints || !Array.isArray(paints)) return undefined;

  const result = paints.map(serializePaint);

  return result.length > 0 ? result : undefined;
};

// Auto-layout container settings, and how a child sits in an auto-layout parent.
const serializeLayout = (node: any, styles: any) => {
  if ("layoutMode" in node && node.layoutMode !== "NONE") {
    const layout: any = {
      mode: node.layoutMode,
      primaryAxisSizingMode: node.primaryAxisSizingMode,
      counterAxisSizingMode: node.counterAxisSizingMode,
      primaryAxisAlignItems: node.primaryAxisAlignItems,
      counterAxisAlignItems: node.counterAxisAlignItems,
      itemSpacing: node.itemSpacing,
    };
    if (node.layoutWrap === "WRAP") {
      layout.wrap = "WRAP";
      layout.counterAxisSpacing = node.counterAxisSpacing;
    }
    styles.layout = layout;
  }
  const parent = node.parent;
  const inAutoLayout = parent && "layoutMode" in parent && parent.layoutMode !== "NONE";
  if ((styles.layout || inAutoLayout) && "layoutSizingHorizontal" in node) {
    styles.sizing = { horizontal: node.layoutSizingHorizontal, vertical: node.layoutSizingVertical };
  }
  if (inAutoLayout && node.layoutPositioning === "ABSOLUTE") styles.layoutPositioning = "ABSOLUTE";
};

export const getBounds = (node: any) => {
  if ("x" in node && "y" in node && "width" in node && "height" in node) {
    return {
      x: pixelRound(node.x),
      y: pixelRound(node.y),
      width: pixelRound(node.width),
      height: pixelRound(node.height),
    };
  }

  return undefined;
};

export const serializeStyles = async (node: any) => {
  const styles: any = {};

  if ("fills" in node) {
    // Prefer named style over raw fill values when a style is applied.
    if (node.fillStyleId && typeof node.fillStyleId === "string") {
      const style = await figma.getStyleByIdAsync(node.fillStyleId);
      if (style) styles.fillStyle = style.name;
    }
    const fills = serializePaints(node.fills);
    if (fills !== undefined) styles.fills = fills;
  }

  if ("strokes" in node) {
    if (node.strokeStyleId && typeof node.strokeStyleId === "string") {
      const style = await figma.getStyleByIdAsync(node.strokeStyleId);
      if (style) styles.strokeStyle = style.name;
    }
    const strokes = serializePaints(node.strokes);
    if (strokes !== undefined) styles.strokes = strokes;
  }

  if ("cornerRadius" in node) {
    const cr = isMixed(node.cornerRadius) ? "mixed" : node.cornerRadius;
    if (cr !== 0) styles.cornerRadius = cr;
  }

  if ("paddingLeft" in node) {
    styles.padding = {
      top: node.paddingTop,
      right: node.paddingRight,
      bottom: node.paddingBottom,
      left: node.paddingLeft,
    };
  }

  serializeLayout(node, styles);

  return styles;
};

export const serializeLineHeight = (lineHeight: any) => {
  if (isMixed(lineHeight)) return "mixed";

  if (!lineHeight || lineHeight.unit === "AUTO") return undefined;

  return { value: lineHeight.value, unit: lineHeight.unit };
};

export const serializeLetterSpacing = (letterSpacing: any) => {
  if (isMixed(letterSpacing)) return "mixed";

  if (!letterSpacing || letterSpacing.value === 0) return undefined;

  return { value: letterSpacing.value, unit: letterSpacing.unit };
};

export const serializeText = async (node: any, base: any) => {
  let fontFamily: any;
  let fontStyle: any;

  if (typeof node.fontName === "symbol") {
    fontFamily = "mixed";
    fontStyle = "mixed";
  } else if (node.fontName) {
    fontFamily = node.fontName.family;
    fontStyle = node.fontName.style;
  }

  const textStyleName =
    node.textStyleId && typeof node.textStyleId === "string"
      ? ((await figma.getStyleByIdAsync(node.textStyleId))?.name ?? undefined)
      : undefined;

  return Object.assign({}, base, {
    characters: node.characters,
    styles: Object.assign({}, base.styles, {
      ...(textStyleName ? { textStyle: textStyleName } : {}),
      fontSize: isMixed(node.fontSize) ? "mixed" : node.fontSize,
      fontFamily,
      fontStyle,
      fontWeight: isMixed(node.fontWeight) ? "mixed" : node.fontWeight,
      textDecoration: isMixed(node.textDecoration)
        ? "mixed"
        : node.textDecoration !== "NONE"
          ? node.textDecoration
          : undefined,
      lineHeight: serializeLineHeight(node.lineHeight),
      letterSpacing: serializeLetterSpacing(node.letterSpacing),
      textAlignHorizontal: isMixed(node.textAlignHorizontal)
        ? "mixed"
        : node.textAlignHorizontal,
      textAutoResize: node.textAutoResize,
    }),
  });
};

export const serializeNode = async (node: any): Promise<any> => {
  const styles = await serializeStyles(node);
  const base: any = {
    id: node.id,
    name: node.name,
    type: node.type,
    bounds: getBounds(node),
    styles,
  };
  Object.assign(base, await serializeDesignSystemFields(node));
  if (node.type === "TEXT") return serializeText(node, base);
  if ("children" in node) {
    return Object.assign({}, base, {
      children: await Promise.all(node.children.map((child: any) => serializeNode(child))),
    });
  }
  return base;
};

// ── Design-system / component / variable metadata helpers ───────────────────

export const formatMainComponent = (main: any) => {
  if (!main) return undefined;
  const out: any = {
    id: main.id,
    key: main.key,
    name: main.name,
  };
  if (main.parent && main.parent.type === "COMPONENT_SET") {
    out.componentSetId = main.parent.id;
    out.componentSetName = main.parent.name;
  } else if (main.componentSetId || main.componentSetName) {
    if (main.componentSetId) out.componentSetId = main.componentSetId;
    if (main.componentSetName) out.componentSetName = main.componentSetName;
  }
  if (main.remote === true) out.remote = true;
  return out;
};

export const formatComponentProperties = (props: Record<string, any> | null | undefined) => {
  if (!props || typeof props !== "object") return undefined;
  const out: Record<string, any> = {};
  const keys = Object.keys(props);
  if (keys.length === 0) return undefined;
  for (const rawKey of keys) {
    const entry = props[rawKey];
    const clean = stripPropId(rawKey);
    out[clean] = entry && typeof entry === "object" && "value" in entry ? entry.value : entry;
  }
  return out;
};

export const formatExposedInstances = (
  instances: Array<{ id: string; name: string; mainComponent?: any; componentProperties?: Record<string, any> }>,
) => {
  if (!Array.isArray(instances) || instances.length === 0) return undefined;
  return instances.map((inst) => {
    const mc = formatMainComponent(inst.mainComponent);
    const out: any = {
      id: inst.id,
      name: inst.name,
    };
    if (mc) {
      out.mainComponent = {
        id: mc.id,
        name: mc.name,
        ...(mc.componentSetName ? { componentSetName: mc.componentSetName } : {}),
      };
    }
    const cp = formatComponentProperties(inst.componentProperties);
    if (cp) out.componentProperties = cp;
    return out;
  });
};

export const formatBoundVariables = (
  bound: Record<string, any> | null | undefined,
  resolveName: (id: string) => string | undefined,
) => {
  if (!bound || typeof bound !== "object") return undefined;
  const out: Record<string, string> = {};
  const extractId = (val: any): string | undefined => {
    if (!val || typeof val !== "object") return undefined;
    if (val.type === "VARIABLE_ALIAS" && typeof val.id === "string") return val.id;
    if (Array.isArray(val) && val.length > 0) return extractId(val[0]);
    for (const k of Object.keys(val)) {
      const nested = extractId(val[k]);
      if (nested) return nested;
    }
    return undefined;
  };
  for (const field of Object.keys(bound)) {
    const id = extractId(bound[field]);
    if (!id) continue;
    const name = resolveName(id);
    if (name) out[field] = name;
  }
  return Object.keys(out).length > 0 ? out : undefined;
};

export const formatExplicitVariableModes = (
  explicitModes: Record<string, string> | null | undefined,
  resolveCollectionAndMode: (collectionId: string, modeId: string) => { collectionName: string; modeName: string } | undefined,
) => {
  if (!explicitModes || typeof explicitModes !== "object") return undefined;
  const out: Record<string, string> = {};
  for (const colId of Object.keys(explicitModes)) {
    const modeId = explicitModes[colId];
    const resolved = resolveCollectionAndMode(colId, modeId);
    if (resolved) out[resolved.collectionName] = resolved.modeName;
    else out[colId] = modeId;
  }
  return Object.keys(out).length > 0 ? out : undefined;
};

export const collectInstanceTexts = (node: any): Record<string, string> | undefined => {
  const texts: Record<string, string> = {};
  const walk = (n: any) => {
    if (!n) return;
    if (n.type === "TEXT" && typeof n.characters === "string") {
      if (!(n.name in texts)) texts[n.name] = n.characters;
    }
    if (Array.isArray(n.children)) {
      for (const c of n.children) walk(c);
    }
  };
  if (Array.isArray(node && node.children)) {
    for (const c of node.children) walk(c);
  }
  return Object.keys(texts).length > 0 ? texts : undefined;
};

export const shouldCollapseInstance = (
  detail: string,
  expandInstances: boolean | undefined,
  depth: number,
  isFocusTarget: boolean,
): boolean => {
  if (expandInstances === false) return true;
  if (expandInstances === true) return false;
  if (detail === "compact") return !(depth === 0 && isFocusTarget);
  return false;
};

export const serializeDesignSystemFields = async (node: any): Promise<Record<string, any>> => {
  const extra: Record<string, any> = {};

  if (node.type === "INSTANCE") {
    try {
      const main = typeof node.getMainComponentAsync === "function" ? await node.getMainComponentAsync() : node.mainComponent;
      const mc = formatMainComponent(main);
      if (mc) extra.mainComponent = mc;
    } catch {
      // ignore
    }
    const cp = formatComponentProperties(node.componentProperties);
    if (cp) extra.componentProperties = cp;
    if (Array.isArray(node.exposedInstances) && node.exposedInstances.length > 0) {
      const resolvedExposed = await Promise.all(
        node.exposedInstances.map(async (inst: any) => {
          let main: any;
          try {
            main = typeof inst.getMainComponentAsync === "function" ? await inst.getMainComponentAsync() : inst.mainComponent;
          } catch {
            main = undefined;
          }
          return {
            id: inst.id,
            name: inst.name,
            mainComponent: main,
            componentProperties: inst.componentProperties,
          };
        }),
      );
      const formatted = formatExposedInstances(resolvedExposed);
      if (formatted) extra.exposedInstances = formatted;
    }
  }

  if (node.type === "COMPONENT" || node.type === "COMPONENT_SET") {
    if ("key" in node && node.key) extra.key = node.key;
    if ("description" in node && node.description) extra.description = node.description;
    if (!(node.type === "COMPONENT" && node.parent && node.parent.type === "COMPONENT_SET")) {
      try {
        const defs = normalizeComponentPropertyDefinitions(node.componentPropertyDefinitions);
        if (Object.keys(defs).length > 0) extra.componentPropertyDefinitions = defs;
      } catch {
        // ignore
      }
    }
  }

  if (node.boundVariables && typeof node.boundVariables === "object" && Object.keys(node.boundVariables).length > 0) {
    const varNames = new Map<string, string>();
    const collectIds = (val: any) => {
      if (!val || typeof val !== "object") return;
      if (val.type === "VARIABLE_ALIAS" && typeof val.id === "string") {
        varNames.set(val.id, val.id);
        return;
      }
      if (Array.isArray(val)) val.forEach(collectIds);
      else Object.values(val).forEach(collectIds);
    };
    collectIds(node.boundVariables);
    if (varNames.size > 0 && typeof figma !== "undefined" && figma.variables) {
      await Promise.all(
        Array.from(varNames.keys()).map(async (id) => {
          try {
            const v = await figma.variables.getVariableByIdAsync(id);
            if (v) varNames.set(id, v.name);
          } catch {
            // keep id fallback
          }
        }),
      );
    }
    const bv = formatBoundVariables(node.boundVariables, (id) => varNames.get(id));
    if (bv) extra.boundVariables = bv;
  }

  if (node.explicitVariableModes && typeof node.explicitVariableModes === "object" && Object.keys(node.explicitVariableModes).length > 0) {
    const resolved = new Map<string, { collectionName: string; modeName: string }>();
    if (typeof figma !== "undefined" && figma.variables) {
      await Promise.all(
        Object.entries(node.explicitVariableModes).map(async ([colId, modeId]) => {
          try {
            const col = await figma.variables.getVariableCollectionByIdAsync(colId);
            if (col) {
              const mode = col.modes.find((m) => m.modeId === modeId);
              resolved.set(colId, {
                collectionName: col.name,
                modeName: mode ? mode.name : String(modeId),
              });
            }
          } catch {
            // fallback to ids
          }
        }),
      );
    }
    const em = formatExplicitVariableModes(node.explicitVariableModes, (colId) => resolved.get(colId));
    if (em) extra.explicitVariableModes = em;
  }

  return extra;
};

export const serializeVariableValue = (value: any) => {
  if (typeof value !== "object" || value === null) return value;

  if ("type" in value && value.type === "VARIABLE_ALIAS") {
    return { type: "VARIABLE_ALIAS", id: value.id };
  }

  if ("r" in value && "g" in value && "b" in value) {
    return {
      type: "COLOR",
      r: value.r,
      g: value.g,
      b: value.b,
      a: "a" in value ? value.a : 1,
    };
  }

  return value;
};
