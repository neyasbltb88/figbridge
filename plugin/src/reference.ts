// Which nodes a re-imported reference picture (import_image with replace) may replace.

export const REFERENCE_DATA_KEY = "figma-mcp-go";
export const REFERENCE_DATA_VALUE = "reference";

const TILE_NAME = /^Tile \d+$/;

const hasImageFill = (node: any) =>
  Array.isArray(node.fills) && node.fills.some((f: any) => f && f.type === "IMAGE");

// A node import_image marked as a reference; or, placed before the mark existed, a locked image
// rectangle or a locked frame of "Tile N" image tiles. An unlocked node without the mark is never
// replaced: it is the user's.
export const isReplaceableReference = (node: any): boolean => {
  if (!node) return false;
  if (typeof node.getPluginData === "function" && node.getPluginData(REFERENCE_DATA_KEY) === REFERENCE_DATA_VALUE)
    return true;
  if (!node.locked) return false;
  if (node.type === "RECTANGLE") return hasImageFill(node);
  if (node.type === "FRAME") {
    const kids = node.children || [];
    return kids.length > 0 && kids.every((c: any) => TILE_NAME.test(c.name) && hasImageFill(c));
  }
  return false;
};

// The nodes under parent that a reference named name replaces.
export const replaceableReferences = (parent: any, name: string): any[] =>
  ((parent && parent.children) || []).filter((n: any) => n.name === name && isReplaceableReference(n));
