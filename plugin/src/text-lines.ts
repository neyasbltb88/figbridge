// Pure helpers for counting rendered text lines in Figma and comparing them against
// browser-measured line counts (h2t.lines).

export const EXPECTED_LINES_KEY = "h2t.lines";

export const lineHeightPx = (lh: any, fontSize: number): number => {
  if (!lh || typeof lh === "symbol") return fontSize * 1.2;
  if (lh.unit === "PIXELS" && lh.value > 0) return lh.value;
  if (lh.unit === "PERCENT" && lh.value > 0) return (lh.value / 100) * fontSize;
  return fontSize * 1.2;
};

export const countTextLines = (height: number, lineHeight: number): number => {
  if (!(height > 0) || !(lineHeight > 0)) return 0;
  return Math.max(1, Math.round(height / lineHeight));
};

export const nodeLineCount = (node: any): number => {
  if (!node || typeof node.height !== "number") return 0;
  const len = typeof node.characters === "string" ? node.characters.length : 0;
  const fs =
    typeof node.fontSize === "symbol"
      ? len && typeof node.getRangeFontSize === "function"
        ? node.getRangeFontSize(0, 1)
        : 14
      : typeof node.fontSize === "number" && node.fontSize > 0
        ? node.fontSize
        : 14;
  const lh =
    typeof node.lineHeight === "symbol"
      ? len && typeof node.getRangeLineHeight === "function"
        ? node.getRangeLineHeight(0, 1)
        : null
      : node.lineHeight;
  return countTextLines(node.height, lineHeightPx(lh, fs));
};

export const checkExpectedLines = (entries: { node: { node: any }; lines: number }[]): string[] => {
  const warnings: string[] = [];
  for (const { node, lines } of entries) {
    const real = node.node;
    if (!real || real.type !== "TEXT") continue;
    if (typeof real.setPluginData === "function") real.setPluginData(EXPECTED_LINES_KEY, String(lines));
    const actual = nodeLineCount(real);
    if (actual > 0 && actual !== lines) {
      warnings.push(
        `"${real.name}" (${real.id}): ${actual} ${actual === 1 ? "line" : "lines"} in Figma, ${lines} in the browser — font or width differs`,
      );
    }
  }
  return warnings;
};
