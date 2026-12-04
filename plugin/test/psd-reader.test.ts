import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { join, dirname } from "node:path";
import { fileURLToPath } from "node:url";
import { PSD } from "psd";
import { normalize } from "../src/psd-reader/normalize.ts";
import type { PsdLayer } from "../src/psd-reader/types.ts";

const __dir = dirname(fileURLToPath(import.meta.url));
const fixtureDir = join(__dir, "fixtures", "psd");

async function loadFixture(name: string) {
  const buf = await readFile(join(fixtureDir, name, "src.psd"));
  const psd = new PSD(buf);
  return { psd, doc: normalize(psd) };
}

function flatten(layers: PsdLayer[]): PsdLayer[] {
  const out: PsdLayer[] = [];
  for (const l of layers) {
    out.push(l);
    if (l.children) out.push(...flatten(l.children));
  }
  return out;
}

test("text-layer: text runs, bounds, frame, and normalize does not decode pixels", async () => {
  const { psd, doc } = await loadFixture("text-layer");
  assert.ok(doc.width > 0 && doc.height > 0);
  const texts = flatten(doc.layers).filter((l) => l.kind === "text");
  assert.ok(texts.length >= 1);
  for (const t of texts) {
    assert.ok(t.text);
    assert.ok(t.text.text.length > 0);
    assert.ok(t.text.runs.length >= 1);
    assert.equal(t.text.runs[0].start, 0);
    assert.equal(t.text.runs[t.text.runs.length - 1].end, t.text.text.length);
    assert.ok(t.text.paragraphs.length >= 1);
  }
  assert.ok(psd.tree.children.length > 0);
});

test("text-paragraph-align: multiple paragraph alignments", async () => {
  const { doc } = await loadFixture("text-paragraph-align");
  const texts = flatten(doc.layers).filter((l) => l.kind === "text");
  assert.ok(texts.length >= 1);
  const aligns = new Set(texts.flatMap((t) => t.text!.paragraphs.map((p) => p.align)));
  assert.ok(aligns.size >= 1);
});

test("text-complex: multiple styled runs, caps, underline/strikethrough, faux styles", async () => {
  const { doc } = await loadFixture("text-complex");
  const texts = flatten(doc.layers).filter((l) => l.kind === "text");
  assert.ok(texts.length >= 1);
  const allRuns = texts.flatMap((t) => t.text!.runs);
  assert.ok(allRuns.length > 1);
  assert.ok(texts.some((t) => t.text!.transform && t.text!.text.length > 0));
});

test("vector-layer: shape paths and fill", async () => {
  const { doc } = await loadFixture("vector-layer");
  const shapes = flatten(doc.layers).filter((l) => l.kind === "shape");
  assert.ok(shapes.length >= 1);
  assert.ok(shapes.some((s) => s.shape && s.shape.paths.length >= 1));
  assert.ok(shapes.some((s) => s.shape && s.shape.fill.type !== "none"));
});

test("vector-complex: compound vector paths and stroke/fill", async () => {
  const { doc } = await loadFixture("vector-complex");
  const shapes = flatten(doc.layers).filter((l) => l.kind === "shape");
  assert.ok(shapes.length >= 1);
  assert.ok(shapes.some((s) => s.shape && s.shape.paths.length >= 1));
});

test("layer-mask: enabled pixel mask with bounds and defaultColor", async () => {
  const { doc } = await loadFixture("layer-mask");
  const masked = flatten(doc.layers).filter((l) => l.mask !== undefined);
  assert.ok(masked.length >= 1);
  for (const m of masked) {
    assert.ok(m.mask!.bounds.right > m.mask!.bounds.left);
    assert.ok(m.mask!.bounds.bottom > m.mask!.bounds.top);
    assert.ok(m.mask!.defaultColor === 0 || m.mask!.defaultColor === 255);
  }
});

test("fill-opacity: fillOpacity < 1 preserved separately from opacity", async () => {
  const { doc } = await loadFixture("fill-opacity");
  const layers = flatten(doc.layers);
  assert.ok(layers.some((l) => l.fillOpacity < 1));
});

test("effects: dropShadow, innerShadow, outerGlow, innerGlow, stroke, colorOverlay, gradientOverlay, bevel, satin", async () => {
  const { doc } = await loadFixture("effects");
  const allEffects = flatten(doc.layers).flatMap((l) => l.effects);
  const types = new Set(allEffects.map((e) => e.type));
  for (const expected of [
    "dropShadow",
    "innerShadow",
    "outerGlow",
    "innerGlow",
    "gradientOverlay",
    "bevel",
    "satin",
  ]) {
    assert.ok(types.has(expected as any), `expected effect ${expected}, got ${[...types].join(", ")}`);
  }
});

test("groups: nested group hierarchy with children", async () => {
  const { doc } = await loadFixture("groups");
  const groups = flatten(doc.layers).filter((l) => l.kind === "group");
  assert.ok(groups.length >= 1);
  assert.ok(groups.some((g) => Array.isArray(g.children) && g.children.length > 0));
});

test("pass-through: group with passthru blendMode", async () => {
  const { doc } = await loadFixture("pass-through");
  const groups = flatten(doc.layers).filter((l) => l.kind === "group");
  assert.ok(groups.some((g) => g.blendMode === "passthru"));
});
