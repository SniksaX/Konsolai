// Builds the TSX render tests with Vite's SSR build into a temporary
// directory (Node cannot load TSX directly) and runs them with node --test.
// Called by `npm test` after the pure node:test files; no dependency is added.

import { spawnSync } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const outDir = mkdtempSync(join(tmpdir(), "konsolai-web-render-"));
process.env.KONSOLAI_TEST_OUT = outDir;

let exitCode = 1;
try {
  // Imported after KONSOLAI_TEST_OUT is set: the config reads it on load.
  const { build } = await import("vite");
  await build({ configFile: join(here, "..", "vite.test.config.ts"), logLevel: "warn" });
  const bundle = join(outDir, "render.test.mjs");
  const result = spawnSync(process.execPath, ["--test", bundle], { stdio: "inherit" });
  if (result.error) {
    console.error("web render tests: could not run node --test:", result.error.message);
  } else {
    exitCode = result.status ?? 1;
  }
} catch (error) {
  console.error("web render tests: the Vite SSR build failed:", error instanceof Error ? error.message : error);
} finally {
  rmSync(outDir, { recursive: true, force: true });
}
process.exit(exitCode);
