// Builds the TSX render tests with Vite's SSR build into a temporary directory
// (Node cannot load TSX directly) and runs each entry with node --test.
// Called by `npm test` after the pure node:test files; no dependency is added.
//
// WEB-27: the render tests are split into one entry per UI area so parallel
// tracks can own disjoint files. Missing entries are skipped, so the list is a
// forward contract.
import { spawnSync } from "node:child_process";
import { existsSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const entries = [
  ["render.test.tsx", "tests/render.test.tsx", "render.test.mjs"],
  ["render_sidebar.test.tsx", "tests/render_sidebar.test.tsx", "render_sidebar.test.mjs"],
  ["render_topbar.test.tsx", "tests/render_topbar.test.tsx", "render_topbar.test.mjs"],
  ["render_theme.test.tsx", "tests/render_theme.test.tsx", "render_theme.test.mjs"],
  ["render_settings.test.tsx", "tests/render_settings.test.tsx", "render_settings.test.mjs"],
  ["render_picker.test.tsx", "tests/render_picker.test.tsx", "render_picker.test.mjs"],
  ["render_boot.test.tsx", "tests/render_boot.test.tsx", "render_boot.test.mjs"],
  ["render_file.test.tsx", "tests/render_file.test.tsx", "render_file.test.mjs"],
  ["render_v071.test.tsx", "tests/render_v071.test.tsx", "render_v071.test.mjs"],
  ["render_agents.test.tsx", "tests/render_agents.test.tsx", "render_agents.test.mjs"],
  ["render_clarify.test.tsx", "tests/render_clarify.test.tsx", "render_clarify.test.mjs"],
  ["render_v083.test.tsx", "tests/render_v083.test.tsx", "render_v083.test.mjs"],
  ["render_group5.test.tsx", "tests/render_group5.test.tsx", "render_group5.test.mjs"],
  ["render_v083_fixes.test.tsx", "tests/render_v083_fixes.test.tsx", "render_v083_fixes.test.mjs"],
  ["render_v090.test.tsx", "tests/render_v090.test.tsx", "render_v090.test.mjs"],
  ["render_setup.test.tsx", "tests/render_setup.test.tsx", "render_setup.test.mjs"],
  ["render_sandbox.test.tsx", "tests/render_sandbox.test.tsx", "render_sandbox.test.mjs"],
  ["render_chat.test.tsx", "tests/render_chat.test.tsx", "render_chat.test.mjs"],
  ["render_steps.test.tsx", "tests/render_steps.test.tsx", "render_steps.test.mjs"],
  ["render_ask.test.tsx", "tests/render_ask.test.tsx", "render_ask.test.mjs"],
  ["render_changes.test.tsx", "tests/render_changes.test.tsx", "render_changes.test.mjs"],
  ["render_home.test.tsx", "tests/render_home.test.tsx", "render_home.test.mjs"],
  ["render_menu.test.tsx", "tests/render_menu.test.tsx", "render_menu.test.mjs"],
  ["render_composer.test.tsx", "tests/render_composer.test.tsx", "render_composer.test.mjs"],
  ["render_pictures.test.tsx", "tests/render_pictures.test.tsx", "render_pictures.test.mjs"],
  ["render_usage.test.tsx", "tests/render_usage.test.tsx", "render_usage.test.mjs"],
  ["render_auto.test.tsx", "tests/render_auto.test.tsx", "render_auto.test.mjs"],
  ["render_one_place.test.tsx", "tests/render_one_place.test.tsx", "render_one_place.test.mjs"],
  ["render_pick.test.tsx", "tests/render_pick.test.tsx", "render_pick.test.mjs"],
  ["render_plain_chat.test.tsx", "tests/render_plain_chat.test.tsx", "render_plain_chat.test.mjs"],
  ["render_projects.test.tsx", "tests/render_projects.test.tsx", "render_projects.test.mjs"],
  ["render_teams.test.tsx", "tests/render_teams.test.tsx", "render_teams.test.mjs"],
  ["mounted.test.tsx", "tests/mounted.test.tsx", "mounted.test.mjs"],
];

let exitCode = 0;
for (const [file, entry, output] of entries) {
  if (!existsSync(join(here, file))) {
    if (file === "render.test.tsx") {
      console.error("web render tests: the base render.test.tsx entry is missing");
      exitCode = 1;
    }
    continue;
  }
  const outDir = mkdtempSync(join(tmpdir(), "konsolai-web-render-"));
  process.env.KONSOLAI_TEST_OUT = outDir;
  process.env.KONSOLAI_RENDER_ENTRY = entry;
  process.env.KONSOLAI_RENDER_OUTPUT = output;
  try {
    // Imported after the env is set: the config reads it on load.
    const { build } = await import("vite");
    await build({ configFile: join(here, "..", "vite.test.config.ts"), logLevel: "warn" });
    const result = spawnSync(process.execPath, ["--test", join(outDir, output)], { stdio: "inherit" });
    if (result.error) {
      console.error(`web render tests: could not run node --test for ${entry}:`, result.error.message);
      exitCode = 1;
    } else if ((result.status ?? 1) !== 0) {
      exitCode = result.status ?? 1;
    }
  } catch (error) {
    console.error(`web render tests: the Vite SSR build failed for ${entry}:`, error instanceof Error ? error.message : String(error));
    exitCode = 1;
  } finally {
    rmSync(outDir, { recursive: true, force: true });
  }
}
process.exit(exitCode);
