// Colors and paints from shorthand values. Pure module (unit-tested without Figma).

export type RGBAColor = { r: number; g: number; b: number; a: number };

// "#rgb", "#rgba", "#rrggbb", "#rrggbbaa" → channels in 0–1.
export const hexToRgba = (hex: string): RGBAColor => {
  const clean = String(hex).trim().replace(/^#/, "");
  const full =
    clean.length === 3 || clean.length === 4
      ? clean
          .split("")
          .map((c) => c + c)
          .join("")
      : clean;
  if (!/^[0-9a-f]{6}([0-9a-f]{2})?$/i.test(full)) throw new Error(`Invalid hex color: ${hex}`);
  return {
    r: parseInt(full.slice(0, 2), 16) / 255,
    g: parseInt(full.slice(2, 4), 16) / 255,
    b: parseInt(full.slice(4, 6), 16) / 255,
    a: full.length === 8 ? parseInt(full.slice(6, 8), 16) / 255 : 1,
  };
};

export const hexToPaint = (hex: string) => {
  const { r, g, b, a } = hexToRgba(hex);
  const paint: any = { type: "SOLID", color: { r, g, b } };
  if (a !== 1) paint.opacity = a;
  return paint;
};

// A hex string or {r,g,b[,a]} → RGBA.
export const toRgba = (color: any): RGBAColor => {
  if (typeof color === "string") return hexToRgba(color);
  if (color && typeof color === "object" && typeof color.r === "number")
    return { r: color.r, g: color.g, b: color.b, a: typeof color.a === "number" ? color.a : 1 };
  throw new Error(`Invalid color: ${JSON.stringify(color)}`);
};

const GRADIENT_TYPES = ["LINEAR", "RADIAL", "ANGULAR", "DIAMOND"];

// Stops as [{position, color}] or as bare colors spread evenly; default transform runs left → right.
export const gradientPaint = (type: string, stops: any[], transform?: number[][]) => {
  const t = String(type || "").toUpperCase().replace(/^GRADIENT_/, "");
  if (GRADIENT_TYPES.indexOf(t) < 0)
    throw new Error(`gradient type must be one of ${GRADIENT_TYPES.join(", ")}, got "${type}"`);
  if (!Array.isArray(stops) || stops.length < 2) throw new Error("gradient needs at least two stops");
  const gradientStops = stops.map((s, i) => {
    const bare = typeof s === "string" || (s && typeof s.r === "number");
    return {
      position: bare ? i / (stops.length - 1) : typeof s.position === "number" ? s.position : i / (stops.length - 1),
      color: toRgba(bare ? s : s.color),
    };
  });
  return {
    type: `GRADIENT_${t}`,
    gradientStops,
    gradientTransform: transform || [
      [1, 0, 0],
      [0, 1, 0],
    ],
  };
};
