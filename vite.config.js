import { resolve } from "node:path";
import { defineConfig } from "vite";

const extensionRoot = resolve(import.meta.dirname, "extension");

export default defineConfig({
  root: extensionRoot,
  base: "./",
  publicDir: false,
  build: {
    target: "chrome116",
    outDir: resolve(extensionRoot, "../dist/extension"),
    emptyOutDir: true,
    rollupOptions: {
      input: resolve(extensionRoot, "popup.html")
    }
  }
});
