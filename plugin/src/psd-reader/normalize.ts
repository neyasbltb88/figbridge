import {
  descriptorColor,
  pathToSvg,
  type ChildNode,
  type Descriptor,
  type Gradient as PsdGradient,
  type GroupNode,
  type LayerInfo,
  type LayerNode,
  type PSD,
  type PathRecord,
  type RGB,
  type ShapeContent,
} from "psd";
import type {
  ArtboardInfo,
  Effect,
  Fill,
  Gradient,
  GradientStop,
  PixelMask,
  PsdDoc,
  PsdLayer,
  Rect,
  RGBA,
  ShapeInfo,
  ShapePrimitive,
  Stroke,
  SvgPath,
  TextInfo,
  TextParagraph,
  TextRunInfo,
} from "./types.ts";

const rect = (b: { left: number; top: number; right: number; bottom: number }): Rect => ({
  left: b.left,
  top: b.top,
  right: b.right,
  bottom: b.bottom,
});

const rgbToRgba = (c: RGB | undefined, a = 255): RGBA =>
  c ? [c[0], c[1], c[2], a] : [0, 0, 0, a];

const clampByte = (v: number) => Math.max(0, Math.min(255, Math.round(v)));

const enumVal = (v: any): string | undefined =>
  typeof v === "string" ? v.trim() : v?.value?.trim();

const numVal = (v: any, fallback = 0): number =>
  typeof v === "number" ? v : typeof v?.value === "number" ? v.value : fallback;

const GRADIENT_STYLES: Record<string, Gradient["style"]> = {
  Lnr: "linear",
  Rdl: "radial",
  Angl: "angle",
  Rflc: "reflected",
  Dmnd: "diamond",
};

function interpolateStops(
  colorStops: { location: number; color: RGB | undefined }[],
  opacityStops: { location: number; opacity: number }[],
): GradientStop[] {
  const cStops =
    colorStops.length > 0
      ? [...colorStops].sort((a, b) => a.location - b.location)
      : [{ location: 0, color: [0, 0, 0] as RGB }];
  const oStops =
    opacityStops.length > 0
      ? [...opacityStops].sort((a, b) => a.location - b.location)
      : [{ location: 0, opacity: 1 }];

  const locs = Array.from(
    new Set([...cStops.map((s) => s.location), ...oStops.map((s) => s.location)]),
  ).sort((a, b) => a - b);

  const sampleColor = (t: number): RGB => {
    if (t <= cStops[0].location) return cStops[0].color ?? [0, 0, 0];
    if (t >= cStops[cStops.length - 1].location)
      return cStops[cStops.length - 1].color ?? [0, 0, 0];
    for (let i = 0; i < cStops.length - 1; i++) {
      const a = cStops[i];
      const b = cStops[i + 1];
      if (t >= a.location && t <= b.location) {
        const span = b.location - a.location;
        const f = span > 0 ? (t - a.location) / span : 0;
        const ca = a.color ?? [0, 0, 0];
        const cb = b.color ?? [0, 0, 0];
        return [
          clampByte(ca[0] + (cb[0] - ca[0]) * f),
          clampByte(ca[1] + (cb[1] - ca[1]) * f),
          clampByte(ca[2] + (cb[2] - ca[2]) * f),
        ];
      }
    }
    return [0, 0, 0];
  };

  const sampleOpacity = (t: number): number => {
    if (t <= oStops[0].location) return oStops[0].opacity;
    if (t >= oStops[oStops.length - 1].location)
      return oStops[oStops.length - 1].opacity;
    for (let i = 0; i < oStops.length - 1; i++) {
      const a = oStops[i];
      const b = oStops[i + 1];
      if (t >= a.location && t <= b.location) {
        const span = b.location - a.location;
        const f = span > 0 ? (t - a.location) / span : 0;
        return a.opacity + (b.opacity - a.opacity) * f;
      }
    }
    return 1;
  };

  return locs.map((pos) => {
    const rgb = sampleColor(pos);
    const alpha = clampByte(sampleOpacity(pos) * 255);
    return { position: pos, color: [rgb[0], rgb[1], rgb[2], alpha] };
  });
}

function normalizeGradient(
  g: PsdGradient | undefined,
  opts: { style?: string; angle?: number; scale?: number; reverse?: boolean },
): Gradient | undefined {
  if (!g) return undefined;
  return {
    style: GRADIENT_STYLES[opts.style ?? "Lnr"] ?? "linear",
    angle: opts.angle ?? 90,
    scale: opts.scale ?? 1,
    reverse: !!opts.reverse,
    stops: interpolateStops(g.colorStops ?? [], g.opacityStops ?? []),
  };
}

function normalizeGradientDescriptor(d: Descriptor | undefined): Gradient | undefined {
  if (!d) return undefined;
  const g = d.Grad as Descriptor | undefined;
  if (!g) return undefined;
  const clrs = Array.isArray(g.Clrs) ? g.Clrs : [];
  const trns = Array.isArray(g.Trns) ? g.Trns : [];
  const colorStops = clrs.map((s: any) => ({
    location: (s.Lctn ?? 0) / 4096,
    color: descriptorColor(s["Clr "]) as RGB | undefined,
  }));
  const opacityStops = trns.map((s: any) => ({
    location: (s.Lctn ?? 0) / 4096,
    opacity: numVal(s.Opct, 100) / 100,
  }));
  const scl = d["Scl "] !== undefined ? numVal(d["Scl "], 100) / 100 : 1;
  return {
    style: GRADIENT_STYLES[enumVal(d.Type) ?? "Lnr"] ?? "linear",
    angle: numVal(d.Angl, 90),
    scale: scl,
    reverse: !!d.Rvrs,
    stops: interpolateStops(colorStops, opacityStops),
  };
}

function normalizeShapeContent(sc: ShapeContent | undefined): Fill {
  if (!sc) return { type: "none" };
  if (sc.color) return { type: "solid", color: rgbToRgba(sc.color, 255) };
  if (sc.gradient) {
    const grad = normalizeGradient(sc.gradient, {});
    return grad ? { type: "gradient", gradient: grad } : { type: "none" };
  }
  if (sc.pattern) return { type: "pattern" };
  return { type: "none" };
}

function normalizeLayerFill(info: LayerInfo): Fill {
  if (info.vectorStrokeContent) {
    const sc = info.vectorStrokeContent;
    if (sc.gradient && sc.data) {
      const grad = normalizeGradientDescriptor(sc.data);
      if (grad) return { type: "gradient", gradient: grad };
    }
    return normalizeShapeContent(sc);
  }
  if (info.solidColor) {
    return {
      type: "solid",
      color: [info.solidColor.r, info.solidColor.g, info.solidColor.b, 255],
    };
  }
  if (info.gradientFill) {
    const grad = normalizeGradientDescriptor(info.gradientFill);
    return grad ? { type: "gradient", gradient: grad } : { type: "none" };
  }
  if (info.patternFill) return { type: "pattern" };
  return { type: "none" };
}

function toSvgPaths(records: readonly PathRecord[], width: number, height: number): SvgPath[] {
  if (!records || records.length === 0) return [];
  return pathToSvg(records, width, height)
    .filter((p) => p.operation >= 0 && p.operation <= 3 && p.d.length > 0)
    .map((p) => ({ op: p.operation as 0 | 1 | 2 | 3, d: p.d }));
}

function normalizeShape(info: LayerInfo, docW: number, docH: number): ShapeInfo {
  const paths = info.vectorMask ? toSvgPaths(info.vectorMask.paths, docW, docH) : [];

  let primitives: ShapePrimitive[] | undefined;
  const shapes = info.vectorOrigination?.shapes ?? [];
  if (shapes.length === 1 && !shapes[0].invalidated && shapes[0].type && shapes[0].bounds) {
    const s = shapes[0];
    const prim: ShapePrimitive = {
      type: s.type!,
      bounds: rect(s.bounds!),
    };
    if (s.radii) {
      prim.radii = [s.radii.topLeft, s.radii.topRight, s.radii.bottomRight, s.radii.bottomLeft];
    }
    if (s.line) {
      prim.line = {
        start: { x: s.line.start.x, y: s.line.start.y },
        end: { x: s.line.end.x, y: s.line.end.y },
        weight: s.line.weight,
      };
    }
    primitives = [prim];
  }

  const vs = info.vectorStroke;
  let fill: Fill = { type: "none" };
  if (!vs || vs.fillEnabled) {
    fill = normalizeLayerFill(info);
  }

  let stroke: Stroke | undefined;
  if (vs && vs.enabled) {
    let strokeFill: Fill;
    if (vs.gradient && vs.data?.strokeStyleContent) {
      const grad = normalizeGradientDescriptor(vs.data.strokeStyleContent as Descriptor);
      strokeFill = grad ? { type: "gradient", gradient: grad } : normalizeShapeContent(vs);
    } else {
      strokeFill = normalizeShapeContent(vs);
    }
    stroke = {
      width: vs.width,
      alignment: vs.alignment ?? "center",
      fill: strokeFill,
      opacity: vs.opacity,
    };
    if (vs.dashes && vs.dashes.length > 0) stroke.dashes = [...vs.dashes];
  }

  const out: ShapeInfo = { paths, fill };
  if (primitives) out.primitives = primitives;
  if (stroke) out.stroke = stroke;
  return out;
}

const ALIGN_MAP: Record<number, string> = {
  0: "left",
  1: "right",
  2: "center",
  3: "justify",
  4: "justify-all",
  5: "justify-center",
  6: "justify-right",
};

function normalizeText(info: LayerInfo): TextInfo | undefined {
  const tt = info.typeTool;
  if (!tt) return undefined;
  const text = tt.text ?? "";

  let offset = 0;
  const runs: TextRunInfo[] = [];
  for (const r of tt.runs) {
    const len = r.length ?? 0;
    const start = offset;
    const end = Math.min(text.length, offset + len);
    offset = end;
    runs.push({
      start,
      end,
      font: r.font ?? tt.fonts[0] ?? "",
      size: r.size ?? tt.sizes[0] ?? 12,
      color: r.color ? [r.color[0], r.color[1], r.color[2], r.color[3]] : [0, 0, 0, 255],
      leading: r.leading ?? "auto",
      tracking: r.tracking ?? 0,
      fauxBold: !!r.fauxBold,
      fauxItalic: !!r.fauxItalic,
      underline: !!r.underline,
      strikethrough: !!r.strikethrough,
      caps: r.caps ?? "normal",
      baseline: r.baseline ?? "normal",
      baselineShift: r.baselineShift ?? 0,
    });
  }
  if (runs.length === 0 && text.length > 0) {
    runs.push({
      start: 0,
      end: text.length,
      font: tt.fonts[0] ?? "",
      size: tt.sizes[0] ?? 12,
      color: tt.colors[0] ?? [0, 0, 0, 255],
      leading: "auto",
      tracking: 0,
      fauxBold: false,
      fauxItalic: false,
      underline: false,
      strikethrough: false,
      caps: "normal",
      baseline: "normal",
      baselineShift: 0,
    });
  }

  const paragraphs: TextParagraph[] = [];
  try {
    const ed = tt.engineData as any;
    const pRun = ed?.EngineDict?.ParagraphRun;
    const runArr: any[] | undefined = pRun?.RunArray;
    const lenArr: number[] | undefined = pRun?.RunLengthArray;
    if (Array.isArray(runArr) && Array.isArray(lenArr) && runArr.length === lenArr.length) {
      let pOff = 0;
      for (let i = 0; i < lenArr.length; i++) {
        const len = lenArr[i] ?? 0;
        const start = pOff;
        const end = Math.min(text.length, pOff + len);
        pOff = end;
        const just = runArr[i]?.ParagraphSheet?.Properties?.Justification;
        const align =
          typeof just === "number"
            ? ALIGN_MAP[just] ?? "left"
            : tt.alignment[paragraphs.length] ?? tt.alignment[0] ?? "left";
        paragraphs.push({ start, end, align });
      }
    }
  } catch {
    // Fallback below when EngineData has no ParagraphRun.
  }
  if (paragraphs.length === 0) {
    paragraphs.push({
      start: 0,
      end: text.length,
      align: tt.alignment[0] ?? "left",
    });
  }

  const warpStyle = enumVal((tt.warpData as any)?.warpStyle);
  const warped = !!warpStyle && warpStyle !== "warpNone";
  const ornt = enumVal((tt.textData as any)?.Ornt);
  const vertical = ornt === "Vrtc";

  const out: TextInfo = {
    text,
    transform: { ...tt.transform },
    runs,
    paragraphs,
    warped,
    vertical,
  };
  if (
    tt.left !== undefined &&
    tt.top !== undefined &&
    tt.right !== undefined &&
    tt.bottom !== undefined
  ) {
    out.frame = { left: tt.left, top: tt.top, right: tt.right, bottom: tt.bottom };
  }
  if (tt.boxBounds) out.box = rect(tt.boxBounds);
  if (tt.boundingBox) out.bbox = rect(tt.boundingBox);
  return out;
}

const STROKE_POS_MAP: Record<string, string> = {
  InsF: "inside",
  OutF: "outside",
  CtrF: "center",
};

const GLOW_SOURCE_MAP: Record<string, string> = {
  SrcC: "center",
  SrcE: "edge",
};

function normalizeEffects(info: LayerInfo, globalAngle: number): Effect[] {
  const st = info.objectEffects;
  if (!st || !st.enabled) return [];
  const out: Effect[] = [];

  for (const s of st.dropShadows ?? []) {
    if (!s.enabled) continue;
    out.push({
      type: "dropShadow",
      blendMode: s.blendMode ?? "multiply",
      opacity: s.opacity,
      color: rgbToRgba(s.color, 255),
      angle: s.useGlobalLight ? globalAngle : s.angle,
      distance: s.distance,
      size: s.size,
      spread: s.spread,
    });
  }
  for (const s of st.innerShadows ?? []) {
    if (!s.enabled) continue;
    out.push({
      type: "innerShadow",
      blendMode: s.blendMode ?? "multiply",
      opacity: s.opacity,
      color: rgbToRgba(s.color, 255),
      angle: s.useGlobalLight ? globalAngle : s.angle,
      distance: s.distance,
      size: s.size,
      choke: s.spread,
    });
  }
  for (const g of st.outerGlows ?? []) {
    if (!g.enabled) continue;
    const fx: Effect = {
      type: "outerGlow",
      blendMode: g.blendMode ?? "screen",
      opacity: g.opacity,
      size: g.size,
      spread: g.spread,
    };
    if (g.color) fx.color = rgbToRgba(g.color, 255);
    if (g.gradient) fx.glowGradient = normalizeGradient(g.gradient, {});
    out.push(fx);
  }
  for (const g of st.innerGlows ?? []) {
    if (!g.enabled) continue;
    const fx: Effect = {
      type: "innerGlow",
      blendMode: g.blendMode ?? "screen",
      opacity: g.opacity,
      size: g.size,
      choke: g.spread,
      source: GLOW_SOURCE_MAP[g.source ?? "SrcE"] ?? g.source ?? "edge",
    };
    if (g.color) fx.color = rgbToRgba(g.color, 255);
    if (g.gradient) fx.glowGradient = normalizeGradient(g.gradient, {});
    out.push(fx);
  }
  for (const sk of st.strokes ?? []) {
    if (!sk.enabled) continue;
    const fx: Effect = {
      type: "stroke",
      blendMode: sk.blendMode ?? "normal",
      opacity: sk.opacity,
      size: sk.size,
      position: STROKE_POS_MAP[sk.position ?? "OutF"] ?? sk.position ?? "outside",
    };
    if (sk.color) fx.color = rgbToRgba(sk.color, 255);
    if (sk.gradient) {
      fx.gradient = normalizeGradient(sk.gradient, {
        style: sk.gradientStyle,
        angle: sk.gradientAngle,
        scale: sk.gradientScale,
        reverse: sk.gradientReverse,
      });
    }
    out.push(fx);
  }
  for (const co of st.colorOverlays ?? []) {
    if (!co.enabled) continue;
    out.push({
      type: "colorOverlay",
      blendMode: co.blendMode ?? "normal",
      opacity: co.opacity,
      color: rgbToRgba(co.color, 255),
    });
  }
  for (const go of st.gradientOverlays ?? []) {
    if (!go.enabled) continue;
    out.push({
      type: "gradientOverlay",
      blendMode: go.blendMode ?? "normal",
      opacity: go.opacity,
      gradient: normalizeGradient(go.gradient, {
        style: go.style,
        angle: go.angle,
        scale: go.scale,
        reverse: go.reverse,
      }),
    });
  }
  for (const b of st.bevels ?? []) {
    if (!b.enabled) continue;
    out.push({
      type: "bevel",
      blendMode: b.highlight?.blendMode ?? "screen",
      opacity: b.highlight?.opacity ?? 1,
      size: b.size,
      angle: b.useGlobalLight ? globalAngle : b.angle,
    });
  }
  for (const sa of st.satins ?? []) {
    if (!sa.enabled) continue;
    out.push({
      type: "satin",
      blendMode: sa.blendMode ?? "multiply",
      opacity: sa.opacity,
      color: rgbToRgba(sa.color, 255),
      angle: sa.angle,
      distance: sa.distance,
      size: sa.size,
    });
  }
  for (const po of st.patternOverlays ?? []) {
    if (!po.enabled) continue;
    out.push({
      type: "patternOverlay",
      blendMode: po.blendMode ?? "normal",
      opacity: po.opacity,
    });
  }
  return out;
}

const ADJUSTMENT_KEYS = [
  "brightnessContrast",
  "contentGenerator",
  "levels",
  "curves",
  "exposure",
  "vibrance",
  "hueSaturation",
  "colorBalance",
  "blackWhite",
  "photoFilter",
  "channelMixer",
  "colorLookup",
  "invert",
  "posterize",
  "threshold",
  "gradientMap",
  "selectiveColor",
] as const;

function detectAdjustment(info: LayerInfo): string {
  for (const k of ADJUSTMENT_KEYS) {
    if ((info as any)[k] !== undefined) return k;
  }
  return "adjustment";
}

function normalizeArtboard(info: LayerInfo): ArtboardInfo | undefined {
  const ab = info.artboard;
  if (!ab) return undefined;
  const out: ArtboardInfo = { bounds: rect(ab.coords) };
  const bgType = (ab.data as any)?.artboardBackgroundType;
  if (bgType === 1) out.background = [255, 255, 255, 255];
  else if (bgType === 2) out.background = [0, 0, 0, 255];
  else if (bgType === 4) {
    const c = descriptorColor((ab.data as any)?.["Clr "]);
    if (c) out.background = [c[0], c[1], c[2], 255];
  }
  return out;
}

function detectIccProfile(icc: Uint8Array | undefined): "" | "srgb" | "other" {
  if (!icc || icc.length === 0) return "";
  const text = new TextDecoder("latin1").decode(icc);
  return /srgb/i.test(text) ? "srgb" : "other";
}

function detectHasComposite(psd: PSD): boolean {
  if (psd.width <= 0 || psd.height <= 0) return false;
  const ver = psd.resources.bytes(1057);
  if (ver && ver.length >= 5) {
    return ver[4] !== 0;
  }
  return true;
}

export function normalize(psd: PSD): PsdDoc {
  const docW = psd.width;
  const docH = psd.height;
  const dpi = psd.resources.resolutionInfo?.hRes || 72;
  const globalAngle = psd.resources.globalAngle ?? 90;

  let synthId = -1;
  const seenIds = new Set<number>();
  const allocId = (raw: number | undefined): number => {
    if (raw !== undefined && !seenIds.has(raw)) {
      seenIds.add(raw);
      return raw;
    }
    while (seenIds.has(synthId)) synthId--;
    seenIds.add(synthId);
    return synthId--;
  };

  const walk = (node: ChildNode): PsdLayer => {
    const info = node.info;
    const isLayer = node.type === "layer";
    const layer = isLayer ? (node as LayerNode) : null;
    const group = !isLayer ? (node as GroupNode) : null;

    const hasPixels =
      !!layer &&
      layer.width > 0 &&
      layer.height > 0 &&
      layer.layer.channels.some((c) => c.length > 0);

    const out: PsdLayer = {
      id: allocId(node.id),
      name: node.name,
      kind: node.kind,
      visible: node.layer.visible,
      opacity: node.opacity,
      fillOpacity: node.fillOpacity,
      blendMode: node.blendMode ?? "normal",
      clipped: node.layer.clipped,
      bounds: {
        left: node.left,
        top: node.top,
        right: node.right,
        bottom: node.bottom,
      },
      hasPixels,
      effects: normalizeEffects(info, globalAngle),
    };

    if (layer && layer.layer.mask) {
      const m = layer.layer.mask;
      if (!m.disabled && m.width > 0 && m.height > 0) {
        const mask: PixelMask = {
          bounds: rect(m),
          defaultColor: m.defaultColor ? 255 : 0,
          density: m.density,
          feather: m.feather,
        };
        out.mask = mask;
      }
    }

    if (node.kind !== "shape" && info.vectorMask && !info.vectorMask.disable && info.vectorMask.paths?.length) {
      const paths = toSvgPaths(info.vectorMask.paths, docW, docH);
      if (paths.length > 0) out.vectorMask = { paths };
    }

    if (node.kind === "text") {
      const t = normalizeText(info);
      if (t) out.text = t;
    } else if (node.kind === "shape") {
      out.shape = normalizeShape(info, docW, docH);
    } else if (node.kind === "fill") {
      out.fill = normalizeLayerFill(info);
    } else if (node.kind === "adjustment") {
      out.adjustment = detectAdjustment(info);
    }

    const ab = normalizeArtboard(info);
    if (ab) out.artboard = ab;

    if (group) {
      out.children = group.children.map(walk);
    }

    return out;
  };

  return {
    width: docW,
    height: docH,
    dpi,
    mode: psd.header.modeName,
    depth: psd.header.depth,
    hasComposite: detectHasComposite(psd),
    iccProfile: detectIccProfile(psd.resources.iccProfile),
    globalAngle,
    layers: psd.tree.children.map(walk),
  };
}
