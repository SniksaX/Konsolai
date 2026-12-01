// Builds the contract replay+render tests (tests/live/render.test.tsx) with
// Vite's SSR build into a temporary directory and runs them with node --test.
// Node cannot load TSX; the bundle imports the real components and the pure
// reducer. Called by `npm test` through tests/run-optional-tests.mjs; no
// dependency is added and the output directory is never committed.

import { spawnSync } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const webDir = resolve(here, "..", "..");
const entry = "tests/live/render.test.tsx";
const outDir = mkdtempSync(join(tmpdir(), "konsolai-live-render-"));
// The bundle lives outside the repo, so it cannot find the fixtures by itself.
process.env.KONSOLAI_LIVE_FIXTURES = resolve(here, "..", "fixtures", "live");

let exitCode = 1;
try {
  // Resolve the build tools from the web package so the runner does not depend
  // on the current working directory (npm may run it from anywhere).
  const requireFromWeb = createRequire(join(webDir, "package.json"));
  const load = async (id) => import(pathToFileURL(requireFromWeb.resolve(id)).href);
  const { build } = await load("vite");
  const reactPlugin = await load("@vitejs/plugin-react");
  const react = reactPlugin.default ?? reactPlugin;
  await build({
    configFile: false,
    logLevel: "warn",
    root: webDir,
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
        output: { format: "es", entryFileNames: "live-render.test.mjs", inlineDynamicImports: true },
      },
    },
  });
  const bundle = join(outDir, "live-render.test.mjs");
  const result = spawnSync(process.execPath, ["--test", bundle], { stdio: "inherit" });
  if (result.error) {
    console.error("web live render tests: could not run node --test:", result.error.message);
  } else {
    exitCode = result.status ?? 1;
  }
} catch (error) {
  console.error("web live render tests: the Vite SSR build failed:", error instanceof Error ? error.message : error);
} finally {
  rmSync(outDir, { recursive: true, force: true });
}
process.exit(exitCode);
