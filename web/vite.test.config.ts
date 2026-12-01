// Test-only Vite config: bundles the React render tests into one Node ESM file
// in a temporary directory, because Node cannot load TSX directly. The output
// directory is chosen by the caller (KONSOLAI_TEST_OUT) and never committed.
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

const outDir = process.env.KONSOLAI_TEST_OUT;
if (outDir === undefined || outDir.length === 0) {
  throw new Error("KONSOLAI_TEST_OUT must name the render-test output directory");
}

export default defineConfig({
  plugins: [react()],
  ssr: { noExternal: true },
  build: {
    outDir,
    emptyOutDir: true,
    ssr: "tests/render.test.tsx",
    target: "node22",
    minify: false,
    sourcemap: false,
    rollupOptions: {
      output: { format: "es", entryFileNames: "render.test.mjs", inlineDynamicImports: true },
    },
  },
});
