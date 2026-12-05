// Pure helpers for searching and formatting design system entities
// (components, styles, variables) without Figma runtime globals.

export type DesignSystemEntity = "component" | "variable" | "style";

export type NormalizedPropertyDef = {
  type: string;
  defaultValue: any;
  options?: string[];
  preferredValues?: Array<{ type: string; key: string }>;
};

export type DesignSystemComponent = {
  id: string;
  key?: string;
  type: "COMPONENT_SET" | "COMPONENT";
  name: string;
  description?: string;
  page: { id: string; name: string };
  size: { width: number; height: number };
  variantCount?: number;
  properties: Record<string, NormalizedPropertyDef>;
};

export type RawComponentNode = {
  id: string;
  key?: string;
  type: "COMPONENT" | "COMPONENT_SET";
  name: string;
  description?: string;
  parentType?: string;
  parentId?: string;
  page: { id: string; name: string };
  width: number;
  height: number;
  componentPropertyDefinitions?: Record<string, any> | null;
  variantProperties?: Record<string, string> | null;
  variantCount?: number;
  // Set by the compact scan, which does not keep the variant nodes themselves.
  variantNames?: string[];
};

export type GroupedComponent = {
  entry: DesignSystemComponent;
  searchExtras: string[];
};

export type SearchQueryItem = {
  entity: DesignSystemEntity;
  query: string;
};

export type NormalizedSearchQueries = {
  componentQueries: string[];
  variableQueries: string[];
  styleQueries: string[];
  limit: number;
};

const DEFAULT_LIMIT = 30;
const MAX_LIMIT = 100;

const round2 = (v: number) => Math.round(v * 100) / 100;

export const stripPropId = (key: string): string => {
  const idx = key.indexOf("#");
  return idx >= 0 ? key.slice(0, idx) : key;
};

export const normalizeComponentPropertyDefinitions = (
  defs: Record<string, any> | null | undefined,
): Record<string, NormalizedPropertyDef> => {
  const out: Record<string, NormalizedPropertyDef> = {};
  if (!defs || typeof defs !== "object") return out;
  for (const rawKey of Object.keys(defs)) {
    const def = defs[rawKey];
    if (!def || typeof def !== "object") continue;
    const cleanName = stripPropId(rawKey);
    const entry: NormalizedPropertyDef = {
      type: def.type,
      defaultValue: def.defaultValue,
    };
    if (Array.isArray(def.variantOptions) && def.variantOptions.length > 0) {
      entry.options = def.variantOptions.slice();
    }
    if (Array.isArray(def.preferredValues) && def.preferredValues.length > 0) {
      entry.preferredValues = def.preferredValues.map((pv: any) => ({
        type: pv.type,
        key: pv.key,
      }));
    }
    out[cleanName] = entry;
  }
  return out;
};

export const clampSearchLimit = (limit: any, fallback = DEFAULT_LIMIT): number => {
  if (typeof limit !== "number" || !isFinite(limit) || limit <= 0) return fallback;
  return Math.min(MAX_LIMIT, Math.max(1, Math.floor(limit)));
};

export const normalizeSearchQueries = (params: Record<string, any> = {}): NormalizedSearchQueries => {
  const limit = clampSearchLimit(params.limit, DEFAULT_LIMIT);
  const componentQueries: string[] = [];
  const variableQueries: string[] = [];
  const styleQueries: string[] = [];

  if (Array.isArray(params.queries) && params.queries.length > 0) {
    for (const item of params.queries) {
      if (!item || typeof item !== "object") continue;
      const q = typeof item.query === "string" ? item.query.trim() : "";
      switch (item.entity) {
        case "component":
          componentQueries.push(q);
          break;
        case "variable":
          variableQueries.push(q);
          break;
        case "style":
          styleQueries.push(q);
          break;
      }
    }
    return { componentQueries, variableQueries, styleQueries, limit };
  }

  const q = typeof params.query === "string" ? params.query.trim() : "";
  if (params.includeComponents !== false) componentQueries.push(q);
  if (params.includeVariables !== false) variableQueries.push(q);
  if (params.includeStyles !== false) styleQueries.push(q);
  return { componentQueries, variableQueries, styleQueries, limit };
};

export const rankAndFilter = <T>(
  items: T[],
  queries: string[],
  getFields: (item: T) => { name: string; extra?: Array<string | undefined> },
  limit: number,
): { items: T[]; truncated: boolean } => {
  if (queries.length === 0) return { items: [], truncated: false };
  const normalizedQueries = queries.map((q) => q.toLowerCase());
  const scored: Array<{ item: T; rank: number; name: string }> = [];

  for (const item of items) {
    const fields = getFields(item);
    const name = fields.name || "";
    const nameLower = name.toLowerCase();
    const extras = (fields.extra || [])
      .filter((e): e is string => typeof e === "string" && e.length > 0)
      .map((e) => e.toLowerCase());

    let bestRank = Infinity;
    for (const q of normalizedQueries) {
      if (q === "") {
        bestRank = Math.min(bestRank, 4);
        continue;
      }
      if (nameLower === q) {
        bestRank = Math.min(bestRank, 0);
      } else if (nameLower.startsWith(q)) {
        bestRank = Math.min(bestRank, 1);
      } else if (nameLower.includes(q)) {
        bestRank = Math.min(bestRank, 2);
      } else if (extras.some((e) => e.includes(q))) {
        bestRank = Math.min(bestRank, 3);
      }
    }

    if (bestRank < Infinity) {
      scored.push({ item, rank: bestRank, name });
    }
  }

  scored.sort((a, b) => {
    if (a.rank !== b.rank) return a.rank - b.rank;
    if (a.name.length !== b.name.length) return a.name.length - b.name.length;
    return a.name.localeCompare(b.name);
  });

  const truncated = scored.length > limit;
  return {
    items: scored.slice(0, limit).map((s) => s.item),
    truncated,
  };
};

export const groupComponentsForSearch = (rawNodes: RawComponentNode[]): GroupedComponent[] => {
  const sets = new Map<string, { node: RawComponentNode; variants: RawComponentNode[] }>();
  const standalones: RawComponentNode[] = [];
  const orphanVariants: RawComponentNode[] = [];

  for (const n of rawNodes) {
    if (n.type === "COMPONENT_SET") {
      sets.set(n.id, { node: n, variants: [] });
    }
  }

  for (const n of rawNodes) {
    if (n.type !== "COMPONENT") continue;
    if (n.parentType === "COMPONENT_SET" && n.parentId) {
      const group = sets.get(n.parentId);
      if (group) group.variants.push(n);
      else orphanVariants.push(n);
    } else {
      standalones.push(n);
    }
  }

  const result: GroupedComponent[] = [];

  for (const { node, variants } of sets.values()) {
    const entry: DesignSystemComponent = {
      id: node.id,
      type: "COMPONENT_SET",
      name: node.name,
      page: node.page,
      size: { width: round2(node.width), height: round2(node.height) },
      variantCount: node.variantCount !== undefined ? node.variantCount : variants.length,
      properties: normalizeComponentPropertyDefinitions(node.componentPropertyDefinitions),
    };
    if (node.key) entry.key = node.key;
    if (node.description) entry.description = node.description;

    const searchExtras: string[] = [node.description || "", node.page.name];
    for (const name of node.variantNames || []) searchExtras.push(name);
    for (const [propName, def] of Object.entries(entry.properties)) {
      searchExtras.push(propName);
      for (const option of def.options || []) searchExtras.push(option);
    }
    for (const v of variants) {
      searchExtras.push(v.name);
      if (v.variantProperties) {
        for (const [k, val] of Object.entries(v.variantProperties)) {
          searchExtras.push(`${k}=${val}`, val);
        }
      }
    }
    result.push({ entry, searchExtras });
  }

  for (const node of standalones.concat(orphanVariants)) {
    const entry: DesignSystemComponent = {
      id: node.id,
      type: "COMPONENT",
      name: node.name,
      page: node.page,
      size: { width: round2(node.width), height: round2(node.height) },
      properties: normalizeComponentPropertyDefinitions(node.componentPropertyDefinitions),
    };
    if (node.key) entry.key = node.key;
    if (node.description) entry.description = node.description;
    result.push({
      entry,
      searchExtras: [node.description || "", node.page.name],
    });
  }

  return result;
};
