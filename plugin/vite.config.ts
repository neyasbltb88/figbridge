import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { defineConfig, type Plugin } from "vite";
import { svelte } from "@sveltejs/vite-plugin-svelte";
import { viteSingleFile } from "vite-plugin-singlefile";
import { pluginVersion } from "./plugin-version";

const manifestPath = fileURLToPath(new URL("./manifest.json", import.meta.url));

// Emits manifest.json into dist/ so the plugin can be imported from there.
const copyManifest = (): Plugin => ({
  name: "copy-manifest",
  buildStart() {
    this.addWatchFile(manifestPath);
  },
  generateBundle() {
    this.emitFile({
      type: "asset",
      fileName: "manifest.json",
      source: readFileSync(manifestPath, "utf-8"),
    });
  },
});

export default defineConfig({
  define: { __PLUGIN_VERSION__: JSON.stringify(pluginVersion()) },
  plugins: [svelte(), viteSingleFile(), copyManifest()],
  root: "./src/ui",
  build: {
    target: "es2015",
    cssCodeSplit: false,
    outDir: "../../dist",
    rollupOptions: {
      output: {
        inlineDynamicImports: true,
      },
    },
    emptyOutDir: true,
  },
});
