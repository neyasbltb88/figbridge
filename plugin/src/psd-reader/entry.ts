import { encodePng, PSD, type ChildNode, type LayerNode } from "psd";
import { normalize } from "./normalize.ts";
import {
  applyColorOverlay,
  applyFillOpacity,
  applyGradientOverlay,
  applyPixelMask,
  renderMaskImage,
} from "./pixels.ts";
import type { PsdDoc, PsdLayer } from "./types.ts";

function toBase64(bytes: Uint8Array): string {
  let bin = "";
  const chunk = 0x8000;
  for (let i = 0; i < bytes.length; i += chunk) {
    bin += String.fromCharCode(...bytes.subarray(i, i + chunk));
  }
  return btoa(bin);
}

let currentPsd: PSD | null = null;
let currentDoc: PsdDoc | null = null;
const nodeById = new Map<number, LayerNode>();
const metaById = new Map<number, PsdLayer>();

function indexLayers(docLayers: PsdLayer[], treeNodes: ChildNode[]) {
  for (let i = 0; i < docLayers.length && i < treeNodes.length; i++) {
    const dl = docLayers[i];
    const tn = treeNodes[i];
    metaById.set(dl.id, dl);
    if (tn.type === "layer") {
      nodeById.set(dl.id, tn as LayerNode);
    }
    if (dl.children && tn.type === "group") {
      indexLayers(dl.children, tn.children);
    }
  }
}

export const psdApi = {
  async open(url: string): Promise<{ ok: true }> {
    const res = await fetch(url);
    if (!res.ok) throw new Error(`fetch ${url}: HTTP ${res.status}`);
    const buf = await res.arrayBuffer();
    currentPsd = new PSD(buf);
    currentDoc = null;
    nodeById.clear();
    metaById.clear();
    return { ok: true };
  },

  doc(): PsdDoc {
    if (!currentPsd) throw new Error("no PSD opened");
    if (!currentDoc) {
      currentDoc = normalize(currentPsd);
      nodeById.clear();
      metaById.clear();
      indexLayers(currentDoc.layers, currentPsd.tree.children);
    }
    return currentDoc;
  },

  async image(id: number, variant: "layer" | "mask" | "raw"): Promise<string | null> {
    if (!currentPsd) throw new Error("no PSD opened");
    if (!currentDoc) psdApi.doc();
    const layerNode = nodeById.get(id);
    const meta = metaById.get(id);
    if (!layerNode || !meta) return null;

    if (variant === "mask") {
      if (!meta.mask || !layerNode.image.hasMask) return null;
      const gray = await layerNode.image.decodeMask();
      if (!gray) return null;
      const rendered = renderMaskImage(gray.data, meta.mask, meta.bounds);
      const png = await encodePng({ width: rendered.width, height: rendered.height, data: rendered.data });
      return toBase64(png);
    }

    if (!meta.hasPixels) return null;
    const rgba = await layerNode.image.decode();
    if (rgba.width <= 0 || rgba.height <= 0) return null;

    const bakeLayer = variant === "layer" && (meta.kind === "pixel" || meta.kind === "smartObject");
    if (bakeLayer) {
      if (meta.mask && layerNode.image.hasMask) {
        const gray = await layerNode.image.decodeMask();
        if (gray) applyPixelMask(rgba.data, meta.bounds, gray.data, meta.mask);
      }
      for (const fx of meta.effects) {
        if (fx.type === "colorOverlay" && fx.color) {
          applyColorOverlay(rgba.data, fx.color, fx.opacity);
        } else if (fx.type === "gradientOverlay" && fx.gradient) {
          applyGradientOverlay(rgba.data, rgba.width, rgba.height, fx.gradient, fx.opacity);
        }
      }
      if (meta.fillOpacity < 1) {
        applyFillOpacity(rgba.data, meta.fillOpacity);
      }
    }

    const png = await encodePng({ width: rgba.width, height: rgba.height, data: rgba.data });
    return toBase64(png);
  },

  async composite(): Promise<string | null> {
    if (!currentPsd) throw new Error("no PSD opened");
    if (!currentDoc) psdApi.doc();
    if (!currentDoc?.hasComposite) return null;
    const png = await currentPsd.image.toPng({ embedProfile: false });
    return toBase64(png);
  },
};

(globalThis as any).__psd = psdApi;
