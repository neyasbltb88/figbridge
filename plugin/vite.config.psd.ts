import { defineConfig } from "vite";

export default defineConfig({
  build: {
    target: "es2020",
    lib: {
      entry: "src/psd-reader/entry.ts",
      formats: ["iife"],
      name: "psdReader",
      fileName: () => "reader.js",
    },
    outDir: "../internal/psdconv",
    emptyOutDir: false,
    minify: false,
  },
});
