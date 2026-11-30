import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// The Go server embeds internal/web/dist. The file names are fixed so the
// served index.html can stay stable and the committed dist diff stays readable.
export default defineConfig({
  base: "/",
  plugins: [react()],
  build: {
    outDir: "../internal/web/dist",
    emptyOutDir: true,
    assetsDir: "assets",
    cssCodeSplit: false,
    sourcemap: false,
    target: "es2022",
    rollupOptions: {
      output: {
        inlineDynamicImports: true,
        entryFileNames: "assets/app.js",
        chunkFileNames: "assets/app.js",
        assetFileNames: (assetInfo) => (assetInfo.names?.some((n) => n.endsWith(".css")) ? "assets/app.css" : "assets/[name][extname]"),
      },
    },
  },
});
