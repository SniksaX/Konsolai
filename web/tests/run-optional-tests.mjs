// Runs the contract track's live replay and SSR render tests when they are
// present under web/tests/live/**. Those files are owned by the contract
// track, so this runner keeps `npm test` green before they land and adds them
// automatically to the same command once they do; no package.json change is
// needed after their merge.

import { spawnSync } from "node:child_process";
import { existsSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const replayTest = join(here, "live", "replay.test.ts");
const renderRunner = join(here, "live", "run-render-tests.mjs");

let status = 0;
if (existsSync(replayTest)) {
  const run = spawnSync(process.execPath, ["--test", "--experimental-strip-types", replayTest], { stdio: "inherit" });
  status = run.status ?? 1;
} else {
  console.log("web tests: tests/live/replay.test.ts is absent; skipping the contract replay tests");
}
if (status === 0) {
  if (existsSync(renderRunner)) {
    const run = spawnSync(process.execPath, [renderRunner], { stdio: "inherit" });
    status = run.status ?? 1;
  } else {
    console.log("web tests: tests/live/run-render-tests.mjs is absent; skipping the contract render tests");
  }
}
process.exit(status);
