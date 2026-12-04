import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { join, dirname } from "node:path";
import { fileURLToPath } from "node:url";
import { PSD, type LayerNode } from "psd";
import { normalize } from "../src/psd-reader/normalize.ts";
import {
  applyColorOverlay,
  applyFillOpacity,
  applyGradientOverlay,
  applyPixelMask,
  renderMaskImage,
} from "../src/psd-reader/pixels.ts";

const __dir = dirname(fileURLToPath(import.meta.url));
const fixtureDir = join(__dir, "fixtures", "psd");

test("synthetic mask with density and feather", () => {
  const rgba = new Uint8ClampedArray(5 * 5 * 4);
  for (let i = 0; i < 25; i++) {
    rgba[i * 4] = 200;
    rgba[i * 4 + 1] = 100;
    rgba[i * 4 + 2] = 50;
    rgba[i * 4 + 3] = 255;
  }
  const maskGray = new Uint8Array(3 * 3);
  maskGray.fill(255);
  // Outside mask is defaultColor=0, density=0.5 -> alpha outside ~ 128
  const rgbaHalf = new Uint8ClampedArray(rgba);
  applyPixelMask(
    rgbaHalf,
    { left: 0, top: 0, right: 5, bottom: 5 },
    maskGray,
    { bounds: { left: 1, top: 1, right: 4, bottom: 4 }, defaultColor: 0, density: 0.5, feather: 0 },
  );
  assert.equal(rgbaHalf[3], 128);
  assert.equal(rgbaHalf[(2 * 5 + 2) * 4 + 3], 255);

  // With feather > 0, edge pixel (0,0) gets blurred > 0 at density 1
  const rgbaFeather = new Uint8ClampedArray(rgba);
  applyPixelMask(
    rgbaFeather,
    { left: 0, top: 0, right: 5, bottom: 5 },
    maskGray,
    { bounds: { left: 1, top: 1, right: 4, bottom: 4 }, defaultColor: 0, density: 1, feather: 1.5 },
  );
  assert.ok(rgbaFeather[3] > 0 && rgbaFeather[3] < 255);
  assert.ok(rgbaFeather[(2 * 5 + 2) * 4 + 3] > rgbaFeather[3]);

  // renderMaskImage covers union of layerBounds and maskBounds
  const rendered = renderMaskImage(
    maskGray,
    { bounds: { left: 1, top: 1, right: 4, bottom: 4 }, defaultColor: 0, density: 1, feather: 0 },
    { left: 0, top: 0, right: 5, bottom: 5 },
  );
  assert.equal(rendered.width, 5);
  assert.equal(rendered.height, 5);
  assert.equal(rendered.data[0], 0);
  assert.equal(rendered.data[(2 * 5 + 2) * 4], 255);
});

test("color overlay and fillOpacity on a single pixel", () => {
  const rgba = new Uint8ClampedArray([100, 100, 100, 200]);
  applyColorOverlay(rgba, [200, 0, 0, 255], 0.5);
  assert.equal(rgba[0], 150);
  assert.equal(rgba[1], 50);
  assert.equal(rgba[2], 50);
  assert.equal(rgba[3], 200);

  applyFillOpacity(rgba, 0.5);
  assert.equal(rgba[3], 100);
});

test("radial gradient overlay varies from center to corners", () => {
  const w = 5;
  const h = 5;
  const rgba = new Uint8ClampedArray(w * h * 4);
  for (let i = 0; i < w * h; i++) {
    rgba[i * 4 + 3] = 255;
  }
  applyGradientOverlay(
    rgba,
    w,
    h,
    {
      style: "radial",
      angle: 0,
      scale: 1,
      reverse: false,
      stops: [
        { position: 0, color: [255, 0, 0, 255] },
        { position: 1, color: [0, 0, 255, 255] },
      ],
    },
    1,
  );
  const center = (2 * w + 2) * 4;
  const corner = 0;
  assert.ok(rgba[center] > rgba[corner], "center should be redder than corner");
  assert.ok(rgba[corner + 2] > rgba[center + 2], "corner should be bluer than center");
});

test("layer-mask fixture: pixels outside mask become transparent", async () => {
  const buf = await readFile(join(fixtureDir, "layer-mask", "src.psd"));
  const psd = new PSD(buf);
  const doc = normalize(psd);
  const flat: Array<{ meta: any; node: LayerNode }> = [];
  const walk = (ls: any[], ns: any[]) => {
    for (let i = 0; i < ls.length; i++) {
      if (ns[i].type === "layer") flat.push({ meta: ls[i], node: ns[i] });
      if (ls[i].children) walk(ls[i].children, ns[i].children);
    }
  };
  walk(doc.layers, psd.tree.children);
  const target = flat.find((x) => x.meta.mask && x.meta.hasPixels);
  assert.ok(target, "expected a pixel layer with mask in layer-mask fixture");
  const rgba = await target.node.image.decode();
  const gray = await target.node.image.decodeMask();
  assert.ok(gray);
  applyPixelMask(rgba.data, target.meta.bounds, gray.data, target.meta.mask);
  let transparentCount = 0;
  for (let i = 3; i < rgba.data.length; i += 4) {
    if (rgba.data[i] === 0) transparentCount++;
  }
  assert.ok(transparentCount > 0, "expected masked-out transparent pixels");
});
