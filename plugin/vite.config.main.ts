import { defineConfig } from "vite";
import { pluginVersion } from "./plugin-version";

export default defineConfig({
  define: { __PLUGIN_VERSION__: JSON.stringify(pluginVersion()) },
  build: {
    target: "es2015",
    lib: {
      entry: "src/main.ts",
      formats: ["iife"],
      name: "code",
      fileName: () => "code.js",
    },
    outDir: "dist",
    emptyOutDir: false,
    minify: false,
  },
});
