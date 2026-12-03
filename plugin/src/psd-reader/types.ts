export type RGBA = [number, number, number, number];

export interface Rect {
  left: number;
  top: number;
  right: number;
  bottom: number;
}

export interface SvgPath {
  op: 0 | 1 | 2 | 3;
  d: string;
}

export interface GradientStop {
  position: number;
  color: RGBA;
}

export interface Gradient {
  style: "linear" | "radial" | "angle" | "reflected" | "diamond";
  angle: number;
  scale: number;
  reverse: boolean;
  stops: GradientStop[];
}

export interface Fill {
  type: "solid" | "gradient" | "pattern" | "none";
  color?: RGBA;
  gradient?: Gradient;
}

export interface Stroke {
  width: number;
  alignment: "inside" | "center" | "outside";
  fill: Fill;
  dashes?: number[];
  opacity: number;
}

export interface TextTransform {
  xx: number;
  xy: number;
  yx: number;
  yy: number;
  tx: number;
  ty: number;
}

export interface TextRunInfo {
  start: number;
  end: number;
  font: string;
  size: number;
  color: RGBA;
  leading: number | "auto";
  tracking: number;
  fauxBold: boolean;
  fauxItalic: boolean;
  underline: boolean;
  strikethrough: boolean;
  caps: string;
  baseline: string;
  baselineShift: number;
}

export interface TextParagraph {
  start: number;
  end: number;
  align: string;
}

export interface TextInfo {
  text: string;
  transform: TextTransform;
  frame?: Rect;
  box?: Rect;
  bbox?: Rect;
  runs: TextRunInfo[];
  paragraphs: TextParagraph[];
  warped: boolean;
  vertical: boolean;
}

export interface ShapePrimitive {
  type: "rectangle" | "roundedRectangle" | "ellipse" | "line";
  bounds: Rect;
  radii?: [number, number, number, number];
  line?: {
    start: { x: number; y: number };
    end: { x: number; y: number };
    weight: number;
  };
}

export interface ShapeInfo {
  primitives?: ShapePrimitive[];
  paths: SvgPath[];
  fill: Fill;
  stroke?: Stroke;
}

export type EffectType =
  | "dropShadow"
  | "innerShadow"
  | "outerGlow"
  | "innerGlow"
  | "stroke"
  | "colorOverlay"
  | "gradientOverlay"
  | "bevel"
  | "satin"
  | "patternOverlay";

export interface Effect {
  type: EffectType;
  blendMode: string;
  opacity: number;
  color?: RGBA;
  gradient?: Gradient;
  angle?: number;
  distance?: number;
  size?: number;
  spread?: number;
  choke?: number;
  position?: string;
  source?: string;
  glowGradient?: Gradient;
}

export interface PixelMask {
  bounds: Rect;
  defaultColor: 0 | 255;
  density: number;
  feather: number;
}

export interface ArtboardInfo {
  bounds: Rect;
  background?: RGBA;
}

export type LayerKind =
  | "group"
  | "text"
  | "shape"
  | "smartObject"
  | "adjustment"
  | "fill"
  | "pixel";

export interface PsdLayer {
  id: number;
  name: string;
  kind: LayerKind;
  visible: boolean;
  opacity: number;
  fillOpacity: number;
  blendMode: string;
  clipped: boolean;
  bounds: Rect;
  hasPixels: boolean;
  mask?: PixelMask;
  vectorMask?: { paths: SvgPath[] };
  effects: Effect[];
  text?: TextInfo;
  shape?: ShapeInfo;
  fill?: Fill;
  adjustment?: string;
  artboard?: ArtboardInfo;
  children?: PsdLayer[];
}

export interface PsdDoc {
  width: number;
  height: number;
  dpi: number;
  mode: string;
  depth: number;
  hasComposite: boolean;
  iccProfile: "" | "srgb" | "other";
  globalAngle: number;
  layers: PsdLayer[];
}
