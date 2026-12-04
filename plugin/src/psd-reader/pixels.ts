import type { Gradient, PixelMask, Rect, RGBA } from "./types.ts";

const clampByte = (v: number) => (v <= 0 ? 0 : v >= 255 ? 255 : Math.round(v));

function boxBlurH(src: Float32Array, dst: Float32Array, w: number, h: number, r: number) {
  const iarr = 1 / (r + r + 1);
  for (let y = 0; y < h; y++) {
    const row = y * w;
    let val = src[row] * (r + 1);
    for (let x = 0; x < r; x++) {
      val += src[row + Math.min(x, w - 1)];
    }
    for (let x = 0; x < w; x++) {
      const right = Math.min(w - 1, x + r);
      const left = Math.max(0, x - r - 1);
      if (x > 0) val += src[row + right] - src[row + left];
      else {
        // First pixel already summed [-r..r-1]; add right edge.
        val += src[row + right] - src[row];
      }
      dst[row + x] = val * iarr;
    }
  }
}

function boxBlurV(src: Float32Array, dst: Float32Array, w: number, h: number, r: number) {
  const iarr = 1 / (r + r + 1);
  for (let x = 0; x < w; x++) {
    let val = src[x] * (r + 1);
    for (let y = 0; y < r; y++) {
      val += src[Math.min(y, h - 1) * w + x];
    }
    for (let y = 0; y < h; y++) {
      const bot = Math.min(h - 1, y + r);
      const top = Math.max(0, y - r - 1);
      if (y > 0) val += src[bot * w + x] - src[top * w + x];
      else val += src[bot * w + x] - src[x];
      dst[y * w + x] = val * iarr;
    }
  }
}

// Triple box blur approximates Gaussian blur of standard deviation sigma = feather.
export function gaussianBlurGray(buf: Float32Array, w: number, h: number, feather: number): Float32Array {
  if (feather <= 0 || w <= 0 || h <= 0) return buf;
  const n = 3;
  const wIdeal = Math.sqrt((12 * feather * feather) / n + 1);
  let wl = Math.floor(wIdeal);
  if (wl % 2 === 0) wl--;
  const wu = wl + 2;
  const m = Math.round((12 * feather * feather - n * wl * wl - 4 * n * wl - 3 * n) / (-4 * wl - 4));
  let cur = new Float32Array(buf);
  let tmp = new Float32Array(buf.length);
  for (let i = 0; i < n; i++) {
    const size = i < m ? wl : wu;
    const r = Math.max(0, (size - 1) >> 1);
    if (r === 0) continue;
    boxBlurH(cur, tmp, w, h, r);
    boxBlurV(tmp, cur, w, h, r);
  }
  return cur;
}

function buildMaskBuffer(
  maskGray: Uint8Array,
  maskInfo: PixelMask,
  targetBounds: Rect,
): { width: number; height: number; data: Float32Array } {
  const tw = Math.max(0, targetBounds.right - targetBounds.left);
  const th = Math.max(0, targetBounds.bottom - targetBounds.top);
  const mw = maskInfo.bounds.right - maskInfo.bounds.left;
  const mh = maskInfo.bounds.bottom - maskInfo.bounds.top;
  const pad = maskInfo.feather > 0 ? Math.ceil(maskInfo.feather * 2) : 0;
  const bw = tw + pad * 2;
  const bh = th + pad * 2;
  const buf = new Float32Array(bw * bh);
  buf.fill(maskInfo.defaultColor);

  const bx0 = targetBounds.left - pad;
  const by0 = targetBounds.top - pad;
  for (let y = 0; y < bh; y++) {
    const docY = by0 + y;
    const my = docY - maskInfo.bounds.top;
    if (my < 0 || my >= mh) continue;
    for (let x = 0; x < bw; x++) {
      const docX = bx0 + x;
      const mx = docX - maskInfo.bounds.left;
      if (mx < 0 || mx >= mw) continue;
      buf[y * bw + x] = maskGray[my * mw + mx];
    }
  }

  const blurred = pad > 0 ? gaussianBlurGray(buf, bw, bh, maskInfo.feather) : buf;
  const out = new Float32Array(tw * th);
  const density = Math.max(0, Math.min(1, maskInfo.density));
  for (let y = 0; y < th; y++) {
    for (let x = 0; x < tw; x++) {
      const v = blurred[(y + pad) * bw + (x + pad)];
      out[y * tw + x] = 255 - (255 - v) * density;
    }
  }
  return { width: tw, height: th, data: out };
}

export function applyPixelMask(
  rgba: Uint8ClampedArray,
  layerBounds: Rect,
  maskGray: Uint8Array,
  maskInfo: PixelMask,
): void {
  const { width, height, data } = buildMaskBuffer(maskGray, maskInfo, layerBounds);
  for (let i = 0; i < width * height; i++) {
    const a = rgba[i * 4 + 3];
    if (a === 0) continue;
    rgba[i * 4 + 3] = clampByte((a * data[i]) / 255);
  }
}

export function renderMaskImage(
  maskGray: Uint8Array,
  maskInfo: PixelMask,
  layerBounds: Rect,
): { width: number; height: number; bounds: Rect; data: Uint8ClampedArray } {
  const union: Rect = {
    left: Math.min(layerBounds.left, maskInfo.bounds.left),
    top: Math.min(layerBounds.top, maskInfo.bounds.top),
    right: Math.max(layerBounds.right, maskInfo.bounds.right),
    bottom: Math.max(layerBounds.bottom, maskInfo.bounds.bottom),
  };
  const { width, height, data } = buildMaskBuffer(maskGray, maskInfo, union);
  const rgba = new Uint8ClampedArray(width * height * 4);
  for (let i = 0; i < width * height; i++) {
    const v = clampByte(data[i]);
    const o = i * 4;
    rgba[o] = v;
    rgba[o + 1] = v;
    rgba[o + 2] = v;
    rgba[o + 3] = 255;
  }
  return { width, height, bounds: union, data: rgba };
}

export function applyColorOverlay(
  rgba: Uint8ClampedArray,
  color: RGBA,
  opacity: number,
): void {
  const op = Math.max(0, Math.min(1, opacity * (color[3] / 255)));
  if (op <= 0) return;
  const inv = 1 - op;
  for (let i = 0; i < rgba.length; i += 4) {
    if (rgba[i + 3] === 0) continue;
    rgba[i] = clampByte(rgba[i] * inv + color[0] * op);
    rgba[i + 1] = clampByte(rgba[i + 1] * inv + color[1] * op);
    rgba[i + 2] = clampByte(rgba[i + 2] * inv + color[2] * op);
  }
}

export function sampleGradient(gradient: Gradient, tRaw: number): RGBA {
  let t = Math.max(0, Math.min(1, tRaw));
  if (gradient.reverse) t = 1 - t;
  const stops = gradient.stops;
  if (!stops || stops.length === 0) return [0, 0, 0, 255];
  if (t <= stops[0].position) return stops[0].color;
  if (t >= stops[stops.length - 1].position) return stops[stops.length - 1].color;
  for (let i = 0; i < stops.length - 1; i++) {
    const a = stops[i];
    const b = stops[i + 1];
    if (t >= a.position && t <= b.position) {
      const span = b.position - a.position;
      const f = span > 0 ? (t - a.position) / span : 0;
      return [
        clampByte(a.color[0] + (b.color[0] - a.color[0]) * f),
        clampByte(a.color[1] + (b.color[1] - a.color[1]) * f),
        clampByte(a.color[2] + (b.color[2] - a.color[2]) * f),
        clampByte(a.color[3] + (b.color[3] - a.color[3]) * f),
      ];
    }
  }
  return stops[stops.length - 1].color;
}

export function applyGradientOverlay(
  rgba: Uint8ClampedArray,
  width: number,
  height: number,
  gradient: Gradient,
  opacity: number,
): void {
  if (opacity <= 0 || width <= 0 || height <= 0) return;
  const cx = width / 2;
  const cy = height / 2;
  const rad = (-gradient.angle * Math.PI) / 180;
  const ux = Math.cos(rad);
  const uy = Math.sin(rad);
  const scale = Math.max(0.01, gradient.scale || 1);
  const halfSpan = Math.max(1e-6, ((Math.abs(ux) * width + Math.abs(uy) * height) / 2) * scale);
  const rMax = Math.max(1e-6, Math.hypot(cx, cy) * scale);
  const dMax = Math.max(1e-6, Math.max(cx, cy) * scale);

  for (let y = 0; y < height; y++) {
    const dy = y + 0.5 - cy;
    for (let x = 0; x < width; x++) {
      const o = (y * width + x) * 4;
      if (rgba[o + 3] === 0) continue;
      const dx = x + 0.5 - cx;
      let t = 0;
      switch (gradient.style) {
        case "radial":
          t = Math.hypot(dx, dy) / rMax;
          break;
        case "reflected":
          t = Math.abs(dx * ux + dy * uy) / halfSpan;
          break;
        case "diamond":
          t = (Math.abs(dx) + Math.abs(dy)) / dMax;
          break;
        case "angle": {
          let a = Math.atan2(dy, dx) - rad;
          a = ((a % (2 * Math.PI)) + 2 * Math.PI) % (2 * Math.PI);
          t = a / (2 * Math.PI);
          break;
        }
        default: // linear
          t = (dx * ux + dy * uy) / (2 * halfSpan) + 0.5;
          break;
      }
      const gc = sampleGradient(gradient, t);
      const op = Math.max(0, Math.min(1, opacity * (gc[3] / 255)));
      const inv = 1 - op;
      rgba[o] = clampByte(rgba[o] * inv + gc[0] * op);
      rgba[o + 1] = clampByte(rgba[o + 1] * inv + gc[1] * op);
      rgba[o + 2] = clampByte(rgba[o + 2] * inv + gc[2] * op);
    }
  }
}

export function applyFillOpacity(rgba: Uint8ClampedArray, fillOpacity: number): void {
  if (fillOpacity >= 1) return;
  const f = Math.max(0, fillOpacity);
  for (let i = 3; i < rgba.length; i += 4) {
    rgba[i] = clampByte(rgba[i] * f);
  }
}
