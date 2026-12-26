// The rows behind the two pictures of the Consumption page: 30 days up to
// Dec 25, one model with a price and one on this machine.

import { readUsage } from "../../src/usage.ts";
import type { UsageAnswer } from "../../src/usage.ts";

// Days ago, session, project, model, turns, thousand tokens in, share of them from the cache, thousand tokens out.
const CALLS: readonly (readonly [number, string, string, string, number, number, number, number])[] = [
  [0, "Build a to-do app", "todo-app", "deepseek-flash", 9, 3120, 0.86, 74],
  [0, "Add vitest and fix slug.js", "slug-demo", "deepseek-flash", 2, 410, 0.78, 11],
  [1, "Dark theme for the task list", "todo-app", "deepseek-flash", 5, 1480, 0.84, 38],
  [1, "Add a Makefile target", "slug-demo", "qwen3-coder-30b", 3, 260, 0, 9],
  [2, "Retry the flaky upload test", "atlas", "deepseek-flash", 7, 2240, 0.81, 52],
  [3, "Explain the retry budget", "atlas", "deepseek-flash", 2, 520, 0.7, 9],
  [4, "Move the config to YAML", "atlas", "deepseek-flash", 6, 1890, 0.83, 47],
  [6, "Notes on SSE retry", "scratch", "qwen3-coder-30b", 4, 190, 0, 12],
  [7, "Login with a magic link", "todo-app", "deepseek-flash", 8, 2650, 0.85, 66],
  [8, "Rename the slug package", "slug-demo", "deepseek-flash", 3, 640, 0.8, 14],
  [9, "Find the slow query", "atlas", "deepseek-flash", 5, 1730, 0.82, 33],
  [11, "First version of the API", "todo-app", "deepseek-flash", 10, 2980, 0.87, 81],
  [13, "Read the old migrations", "atlas", "qwen3-coder-30b", 6, 880, 0, 17],
  [14, "Paginate the task list", "todo-app", "deepseek-flash", 4, 1120, 0.8, 27],
  [16, "Update the packages", "atlas", "deepseek-flash", 3, 930, 0.76, 15],
  [17, "Try a trie for slugs", "scratch", "deepseek-flash", 5, 760, 0.74, 29],
  [20, "Cache the avatar images", "atlas", "deepseek-flash", 6, 2010, 0.84, 41],
  [22, "Shell completion", "slug-demo", "qwen3-coder-30b", 5, 470, 0, 13],
  [24, "Fix the date in exports", "atlas", "deepseek-flash", 2, 580, 0.77, 8],
  [27, "Split the settings page", "atlas", "deepseek-flash", 7, 1960, 0.82, 55],
  [28, "Port the tests to vitest", "slug-demo", "deepseek-flash", 4, 1240, 0.81, 31],
];

/** usageJSON is the answer of the server, with a price for the remote model or without one. */
export function usageJSON(priced = true): { days: number; tz: string; from: string; to: string; rows: Record<string, unknown>[] } {
  return {
    days: 30,
    tz: "Europe/Paris",
    from: "2026-11-26",
    to: "2026-12-25",
    rows: CALLS.map(([ago, title, project, model, turns, input, share, output], index) => {
      const local = model !== "deepseek-flash";
      return {
        day: new Date(Date.UTC(2026, 11, 25 - ago)).toISOString().slice(0, 10),
        session_id: `s${index}`,
        title,
        project,
        model,
        turns,
        input_tokens: input * 1000,
        cached_tokens: Math.round(input * 1000 * share),
        output_tokens: output * 1000,
        cost: local ? 0 : priced ? (input * (1 - share) * 0.15 + input * share * 0.003 + output * 0.6) / 1000 : null,
        local,
      };
    }),
  };
}

export const USAGE: UsageAnswer = readUsage(usageJSON());
export const USAGE_WITHOUT_PRICES: UsageAnswer = readUsage(usageJSON(false));
