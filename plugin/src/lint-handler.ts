// lint_layout — snapshots a subtree into plain objects and runs the rules of lint.ts on it.

import { lint, flattenBoxes, type LNode, type LComponent } from "./lint";
import { toHex } from "./serializers";
import { EXPECTED_LINES_KEY, lineHeightPx } from "./text-lines";

const MAX_NODES = 5000;

const firstSolid = (paints: any) => {
  if (!Array.isArray(paints)) return null;
  const p = paints.find((x: any) => x.visible !== false && x.type === "SOLID");
  return p ? toHex(p.color) + (p.opacity != null && p.opacity < 1 ? Math.round(p.opacity * 255).toString(16).padStart(2, "0") : "") : null;
};

// The paint firstSolid reads is bound to a variable, or the node's paint style covers it.
const solidBound = (paints: any, styleId: any) => {
  if (typeof styleId === "string" && styleId !== "") return true;
  if (!Array.isArray(paints)) return false;
  const p = paints.find((x: any) => x.visible !== false && x.type === "SOLID");
  return !!(p && p.boundVariables && p.boundVariables.color);
};

const hasColorVariables = async () => {
  const vars: any = typeof figma !== "undefined" ? (figma as any).variables : null;
  if (!vars || typeof vars.getLocalVariablesAsync !== "function") return false;
  try {
    return (await vars.getLocalVariablesAsync("COLOR")).length > 0;
  } catch {
    return false;
  }
};

const textPropertyCount = (comp: any) => {
  const owner = comp.parent && comp.parent.type === "COMPONENT_SET" ? comp.parent : comp;
  try {
    const defs = owner.componentPropertyDefinitions || {};
    return Object.keys(defs).filter((k) => defs[k].type === "TEXT").length;
  } catch {
    return 0;
  }
};

const pageOf = (node: any): any => {
  let cur = node;
  while (cur && cur.type !== "PAGE") cur = cur.parent;
  return cur || null;
};

const componentInfo = (comp: any, external = false): LComponent => ({
  id: comp.id,
  name: comp.name,
  hasText: !!comp.findOne((n: any) => n.type === "TEXT"),
  textProperties: textPropertyCount(comp),
  ...(external ? { external: true } : {}),
});

const snapshot = async (root: any, includeDesign = false) => {
  let count = 0;
  let truncated = false;
  const rootPage = pageOf(root);
  const components = new Map<string, LComponent>();
  const snap = async (node: any, parentAuto: boolean, inInstance = false): Promise<LNode | null> => {
    if (count >= MAX_NODES) {
      truncated = true;
      return null;
    }
    count += 1;
    const b = node.absoluteBoundingBox || { x: node.x || 0, y: node.y || 0, width: node.width || 0, height: node.height || 0 };
    const out: LNode = {
      id: node.id,
      name: node.name,
      type: node.type,
      x: b.x,
      y: b.y,
      width: b.width,
      height: b.height,
      visible: node.visible !== false,
    };
    if ("layoutMode" in node) {
      out.layoutMode = node.layoutMode;
      if (node.layoutMode !== "NONE") {
        out.itemSpacing = node.itemSpacing;
        if ("counterAxisAlignItems" in node) out.counterAxisAlignItems = node.counterAxisAlignItems;
      }
      out.clipsContent = node.clipsContent;
    }
    if (typeof node.opacity === "number" && node.opacity < 1) out.opacity = node.opacity;
    if (inInstance) out.inInstance = true;
    if (parentAuto && "layoutPositioning" in node) out.layoutPositioning = node.layoutPositioning;
    // Rotation on the canvas (its own and its ancestors'): a rotated node's bounding box is not its size.
    const m = node.absoluteTransform;
    if (m) {
      const deg = Math.round((Math.atan2(m[1][0], m[0][0]) * 180) / Math.PI);
      if (deg !== 0) out.rotation = deg;
    }
    if ("fills" in node && Array.isArray(node.fills)) {
      const visible = node.fills.filter((p: any) => p.visible !== false);
      out.hasFill = visible.length > 0;
      out.hasImageFill = visible.some((p: any) => p.type === "IMAGE");
      out.fill = firstSolid(node.fills);
      if (includeDesign && out.fill) out.fillBound = solidBound(node.fills, node.fillStyleId);
    }
    if ("strokes" in node && Array.isArray(node.strokes)) {
      out.stroke = firstSolid(node.strokes);
      if (includeDesign && out.stroke) out.strokeBound = solidBound(node.strokes, node.strokeStyleId);
    }
    if ("cornerRadius" in node && typeof node.cornerRadius === "number") out.cornerRadius = node.cornerRadius;
    if (node.type === "TEXT") {
      const len = node.characters.length;
      out.characters = node.characters.slice(0, 400);
      const font = typeof node.fontName === "symbol" ? (len ? node.getRangeFontName(0, 1) : null) : node.fontName;
      if (font) {
        out.fontFamily = font.family;
        out.fontStyle = font.style;
      }
      out.fontSize = typeof node.fontSize === "symbol" ? (len ? node.getRangeFontSize(0, 1) : 14) : node.fontSize;
      const lh = typeof node.lineHeight === "symbol" ? (len ? node.getRangeLineHeight(0, 1) : null) : node.lineHeight;
      out.lineHeightPx = lineHeightPx(lh, out.fontSize!);
      out.textAutoResize = node.textAutoResize;
      out.textAlign = node.textAlignHorizontal;
      if (typeof node.getPluginData === "function") {
        const raw = node.getPluginData(EXPECTED_LINES_KEY);
        const parsed = raw ? Number(raw) : 0;
        if (Number.isInteger(parsed) && parsed > 0) out.expectedLines = parsed;
      }
      if (typeof node.fills === "symbol" && len) {
        const fills = node.getRangeFills(0, 1);
        out.fill = firstSolid(fills);
        if (includeDesign && out.fill) out.fillBound = solidBound(fills, node.getRangeFillStyleId(0, 1));
      }
    }
    if (node.type === "INSTANCE") {
      const main = await node.getMainComponentAsync();
      if (main) {
        out.mainComponentId = main.parent && main.parent.type === "COMPONENT_SET" ? main.parent.id : main.id;
        if (!inInstance) {
          const external = Boolean(main.remote) || (rootPage !== null && pageOf(main) !== rootPage);
          if (!components.has(out.mainComponentId!)) components.set(out.mainComponentId!, componentInfo(main, external));
        }
      }
      if (!includeDesign) return out; // its insides come from the component
    }
    if (!inInstance && node.type === "COMPONENT") {
      const key = node.parent && node.parent.type === "COMPONENT_SET" ? node.parent.id : node.id;
      if (!components.has(key)) components.set(key, Object.assign(componentInfo(node), { id: key, name: node.parent && node.parent.type === "COMPONENT_SET" ? node.parent.name : node.name }));
    }
    if ("children" in node) {
      const auto = "layoutMode" in node && node.layoutMode !== "NONE";
      const childInInstance = inInstance || node.type === "INSTANCE";
      out.children = [];
      for (const c of node.children) {
        const s = await snap(c, auto, childInInstance);
        if (s) out.children.push(s);
      }
    }
    return out;
  };
  const tree = await snap(root, false);
  return { tree: tree!, components: Array.from(components.values()), truncated };
};

export const handleLintRequest = async (request: any) => {
  if (request.type !== "lint_layout") return null;
  const p = request.params || {};
  const nodeId = p.nodeId || (request.nodeIds && request.nodeIds[0]);
  let root: any;
  if (nodeId) {
    root = await figma.getNodeByIdAsync(nodeId);
    if (!root) throw new Error(`Node not found: ${nodeId}`);
  } else {
    const sel = figma.currentPage.selection;
    if (sel.length !== 1) throw new Error("pass nodeId, or select exactly one node in Figma");
    root = sel[0];
  }
  if (root.type === "DOCUMENT" || root.type === "PAGE") throw new Error("lint a frame or section, not a whole page");
  const design = p.design === true;
  const { tree, components, truncated } = await snapshot(root, design);
  const result = lint(tree, components, {
    components: p.components,
    design,
    locale: typeof p.locale === "string" ? p.locale : undefined,
    hasColorVariables: design ? await hasColorVariables() : false,
  });
  const max = typeof p.maxFindings === "number" && p.maxFindings > 0 ? p.maxFindings : 100;
  const data: any = {
    nodeId: root.id,
    name: root.name,
    score: result.score,
    structuralFindings: result.structural,
    ...(result.designFindings !== undefined ? { designFindings: result.designFindings } : {}),
    counts: result.counts,
    findings: result.findings.slice(0, max),
    nodesScanned: result.nodesScanned,
  };
  if (result.findings.length > max) data.findingsOmitted = result.findings.length - max;
  if (truncated) data.truncated = `only the first ${MAX_NODES} nodes were checked`;
  // score_layout: every visible node's box relative to the root, to name the node under a difference.
  if (p.withBoxes === true) data.boxes = flattenBoxes(tree);
  return { type: request.type, requestId: request.requestId, data };
};
