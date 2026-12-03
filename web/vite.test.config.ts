// Test-only Vite config: bundles the React render tests into one Node ESM file
// in a temporary directory, because Node cannot load TSX directly. The output
// directory, the entry and the output file are chosen by the caller through
// KONSOLAI_TEST_OUT / KONSOLAI_RENDER_ENTRY / KONSOLAI_RENDER_OUTPUT and never
// committed. Missing entries are skipped by tests/run-render-tests.mjs.
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

const outDir = process.env.KONSOLAI_TEST_OUT;
if (outDir === undefined || outDir.length === 0) {
  throw new Error("KONSOLAI_TEST_OUT must name the render-test output directory");
}
const entry = process.env.KONSOLAI_RENDER_ENTRY ?? "tests/render.test.tsx";
const output = process.env.KONSOLAI_RENDER_OUTPUT ?? "render.test.mjs";

export default defineConfig({
  plugins: [react()],
  ssr: { noExternal: true },
  build: {
    outDir,
    emptyOutDir: true,
    ssr: entry,
    target: "node22",
    minify: false,
    sourcemap: false,
    rollupOptions: {
      output: { format: "es", entryFileNames: output, inlineDynamicImports: true },
    },
  },
});
