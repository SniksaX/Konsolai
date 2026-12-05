// Loads the 0.7.1 fixtures captured from a running `konsolai web` (a fake
// OpenAI-compatible provider, a project folder that is not the launch folder)
// and sanitized: the workspace is /work/projy, no home path, no token.
import { existsSync, readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

// Run directly (node --test) the module sits in tests/v071; bundled by the
// render runner it runs from a temporary directory, with npm's cwd at web/.
const besideModule = join(dirname(fileURLToPath(import.meta.url)), "..", "fixtures", "v071");
const dir = existsSync(besideModule) ? besideModule : join(process.cwd(), "tests", "fixtures", "v071");

export interface CapturedFrame {
  readonly id: string | null;
  readonly event: string;
  readonly data: { readonly version: number; readonly type: string; readonly data: Record<string, unknown> };
}

export function loadJSON<T>(name: string): T {
  return JSON.parse(readFileSync(join(dir, name), "utf8")) as T;
}

/** frames returns the captured SSE frames in the reducer's input shape. */
export function frames(name: string): readonly unknown[] {
  return loadJSON<CapturedFrame[]>(name).map((frame) => ({ id: frame.id, ...frame.data }));
}
