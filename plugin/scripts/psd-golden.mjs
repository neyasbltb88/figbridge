import { readdir, readFile, writeFile, mkdir } from "node:fs/promises";
import { join, dirname } from "node:path";
import { fileURLToPath } from "node:url";
import { PSD } from "psd";
import { normalize } from "../src/psd-reader/normalize.ts";

const __dir = dirname(fileURLToPath(import.meta.url));
const fixturesDir = join(__dir, "..", "test", "fixtures", "psd");
const outDir = join(__dir, "..", "..", "internal", "psdconv", "testdata");

await mkdir(outDir, { recursive: true });
const entries = await readdir(fixturesDir, { withFileTypes: true });
for (const e of entries) {
  if (!e.isDirectory()) continue;
  const psdPath = join(fixturesDir, e.name, "src.psd");
  const buf = await readFile(psdPath);
  const doc = normalize(new PSD(buf));
  await writeFile(join(outDir, `${e.name}.json`), JSON.stringify(doc, null, 2) + "\n");
  console.log(`wrote ${e.name}.json (${doc.width}x${doc.height}, ${doc.layers.length} top layers)`);
}
