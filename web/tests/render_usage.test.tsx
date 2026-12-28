// SSR of the Consumption page: the two pictures, and each other state.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { ApiClient } from "../src/api";
import { UsagePage } from "../src/components/UsagePage";
import type { UsageStart } from "../src/components/UsagePage";
import { readUsage } from "../src/usage";
import type { UsageAnswer } from "../src/usage";
import { USAGE, USAGE_WITHOUT_PRICES, usageJSON } from "./fixtures/usage";

const nothing = (): void => undefined;

function page(initial: UsageStart, sidebarOpen = true): string {
  return renderToString(
    React.createElement(UsagePage, { load: () => new Promise<UsageAnswer>(nothing), onClose: nothing, onOpenSession: nothing, onOpenSidebar: nothing, sidebarOpen, initial } as never),
  ).replace(/<!--.*?-->/g, "");
}

const text = (html: string): string => html.replace(/<br\/?>/g, " ").replace(/<[^>]*>/g, "").replaceAll("&lt;", "<");
const part = (html: string, name: string): string => text(new RegExp(`<p class="${name}">(.*?)</p>`).exec(html)?.[1] ?? "");
const bars = (html: string): string[] => [...html.matchAll(/<button type="button" class="usage__day" aria-label="([^"]*)" aria-pressed="([^"]*)"/g)].map((match) => `${match[1]}${match[2] === "true" ? "*" : ""}`);
const steps = (html: string): string[] => [...html.matchAll(/<span class="usage__step"[^>]*>([^<]*)<\/span>/g)].map((match) => match[1]!);
const names = (html: string): string[] => [...html.matchAll(/<span class="usage__name"><span>([^<]*)<\/span>/g)].map((match) => match[1]!);
/** The lines of the table; the first one is its head. */
const table = (html: string): string[][] => [...html.matchAll(/<tr.*?<\/tr>/gs)].map((line) => [...line[0].matchAll(/<t[hd][^>]*>(.*?)<\/t[hd]>/gs)].map((cell) => text(cell[1]!)));
/** What is picked in each switch. */
const picked = (html: string): string[] => [...html.matchAll(/class="usage__choice" aria-pressed="true">([^<]*)</g)].map((match) => match[1]!);

test("usage page: 30 days, as in the picture", () => {
  const html = page({ usage: USAGE });
  assert.deepEqual(picked(html), ["30 days", "Cost", "Project"]);
  assert.equal(part(html, "usage__period"), "Last 30 days");
  assert.equal(part(html, "usage__total"), "$1.13");
  assert.equal(part(html, "usage__tokens"), "28.1M tokens in, 77% of them from cache 682K tokens out");
  assert.match(html, />Cost per day</);
  assert.deepEqual(steps(html), ["$0.00", "$0.05", "$0.10", "$0.15"]);
  assert.deepEqual(names(html), ["Nov 30", "Dec 5", "Dec 10", "Dec 15", "Dec 20", "Dec 25"]);
  assert.deepEqual(table(html), [
    ["Project", "Turns", "Tokens in", "Tokens out", "Cost"],
    ["atlas", "44", "12.7M", "277K", "$0.52"],
    ["todo-app", "36", "11.3M", "286K", "$0.45"],
    ["slug-demo", "17", "3.0M", "78K", "$0.11"],
    ["scratch", "9", "950K", "41K", "$0.05"],
  ]);
  assert.equal(part(html, "usage__about"), "Cost is an estimate from the prices in your config. Models on this machine cost nothing here. Deleted sessions are not counted.");
  assert.equal(html.includes("Show all days"), false);
  assert.equal(html.includes("usage__tip"), false);
  assert.equal(html.includes("usage__gap"), false);
});

test("usage page: a bar is a button that says its date, cost and tokens", () => {
  const html = page({ usage: USAGE });
  const all = bars(html);
  assert.equal(all.length, 30);
  assert.equal(all[0], "Nov 26, $0.00, 0 tokens");
  assert.equal(all[29], "Dec 25, $0.14, 3.6M tokens");
  // Days without a cost have no bar, the others one each.
  assert.equal(html.split('class="usage__bar"').length - 1, 16);
});

test("usage page: one day by session, as in the picture", () => {
  const html = page({ usage: USAGE, day: "2026-12-25", group: "session" });
  assert.deepEqual(picked(html), ["30 days", "Cost", "Session"]);
  assert.equal(part(html, "usage__period"), "Dec 25");
  assert.equal(part(html, "usage__total"), "$0.14");
  assert.equal(part(html, "usage__tokens"), "3.5M tokens in, 85% of them from cache 85K tokens out");
  assert.match(html, />Show all days<\/button>/);
  assert.deepEqual(bars(html).filter((bar) => bar.endsWith("*")), ["Dec 25, $0.14, 3.6M tokens*"]);
  assert.equal(html.split("usage__bar--faded").length - 1, 15);
  assert.equal(html.split('class="usage__bar"').length - 1, 1);
  assert.deepEqual(table(html), [
    ["Session", "Turns", "Tokens in", "Tokens out", "Cost"],
    ["Build a to-do app todo-app", "9", "3.1M", "74K", "$0.12"],
    ["Add vitest and fix slug.js slug-demo", "2", "410K", "11K", "$0.02"],
  ]);
});

test("usage page: only the rows of the session table have a button that opens the session", () => {
  assert.equal(page({ usage: USAGE, group: "session" }).split('<button type="button" class="usage__open">').length - 1, 21);
  for (const group of ["project", "model"] as const) {
    assert.equal(page({ usage: USAGE, group }).includes("usage__open"), false);
  }
});

test("usage page: the tip of a day, and none for the day that is picked", () => {
  const tip = (over: string, day?: string): string => {
    const html = page({ usage: USAGE, over, ...(day !== undefined ? { day } : {}) });
    return text(/<div class="usage__tip"[^>]*>(.*?)<\/div>/.exec(html)?.[1] ?? "none");
  };
  assert.equal(tip("2026-12-25"), "Dec 25$0.14, 3.6M tokens");
  assert.equal(tip("2026-11-26"), "Nov 26Nothing");
  assert.equal(tip("2026-12-25", "2026-12-25"), "none");
  assert.equal(tip("2026-12-24", "2026-12-25"), "Dec 24$0.06, 1.8M tokens");
});

test("usage page: the bars show tokens", () => {
  const html = page({ usage: USAGE, measure: "tokens" });
  assert.match(html, />Tokens per day</);
  assert.deepEqual(steps(html), ["0", "1M", "2M", "3M", "4M"]);
  assert.equal(part(html, "usage__total"), "$1.13");
});

test("usage page: 7 days have 7 bars, each with its name", () => {
  const json = usageJSON();
  const html = page({ range: 7, usage: readUsage({ ...json, days: 7, from: "2026-12-19", rows: json.rows.filter((row) => String(row["day"]) >= "2026-12-19") }) });
  assert.deepEqual(picked(html), ["7 days", "Cost", "Project"]);
  assert.equal(part(html, "usage__period"), "Last 7 days");
  assert.deepEqual(names(html), ["Dec 19", "Dec 20", "Dec 21", "Dec 22", "Dec 23", "Dec 24", "Dec 25"]);
});

test("usage page: no model has a price", () => {
  const html = page({ usage: USAGE_WITHOUT_PRICES, group: "model" });
  assert.deepEqual(picked(html), ["30 days", "Tokens", "Model"]);
  assert.equal(part(html, "usage__total"), "28.7M tokens");
  assert.equal(part(html, "usage__gap"), "Set prices in Settings to see the cost.");
  assert.deepEqual(table(html).slice(1).map((line) => [line[0], line[4]]), [["qwen3-coder-30b this machine", "$0.00"], ["deepseek-flash", "no price"]]);
});

test("usage page: no model has a price, by project, on one day and with the bars of the cost", () => {
  const html = page({ usage: USAGE_WITHOUT_PRICES });
  assert.match(html, />Tokens per day</);
  assert.equal(html.split('class="usage__bar"').length - 1, bars(html).filter((bar) => !bar.endsWith(", 0 tokens")).length, "each day with tokens has a bar");
  assert.equal(/NaN|Infinity|undefined|null/.test(html), false);
  for (const line of table(html).slice(1)) {
    assert.match(line[4]!, /^(no price|\$0\.00)$/, line[0]);
  }
  const day = page({ usage: USAGE_WITHOUT_PRICES, day: "2026-12-25", over: "2026-12-24", group: "session" });
  assert.equal(part(day, "usage__total"), "3.6M tokens");
  assert.equal(part(day, "usage__gap"), "Set prices in Settings to see the cost.");
  // The user can still ask for the cost: there is no bar, and nothing breaks.
  const cost = page({ usage: USAGE_WITHOUT_PRICES, measure: "cost" });
  assert.deepEqual(steps(cost), ["$0.00"]);
  assert.equal(cost.includes('class="usage__bar"'), false);
  assert.equal(/NaN|Infinity/.test(cost), false);
});

test("usage page: one of the models has no price", () => {
  const json = usageJSON();
  const usage = readUsage({ ...json, rows: json.rows.map((row, index) => (index === 0 ? { ...row, model: "new-model", cost: null } : row)) });
  const html = page({ usage, group: "model" });
  assert.deepEqual(picked(html), ["30 days", "Cost", "Model"]);
  assert.equal(part(html, "usage__total"), "$1.01");
  assert.equal(part(html, "usage__gap"), "without 1 model that has no price");
  assert.deepEqual(table(html).at(-1), ["new-model", "9", "3.1M", "74K", "no price"]);
  // A day without that model leaves nothing out.
  assert.equal(page({ usage, day: "2026-12-24" }).includes("usage__gap"), false);
});

test("usage page: loading, an error with Retry, and no session yet are one line, without a chart", () => {
  const loading = page({});
  assert.match(loading, /role="status">Loading the consumption…</);
  const failed = page({ error: "the connection failed" });
  assert.match(failed, /role="alert"><p>Could not load the consumption\. the connection failed<\/p><button type="button" class="button">Retry<\/button>/);
  const empty = page({ usage: { ...USAGE, rows: [] } });
  assert.equal(part(empty, "usage__state"), "No session used a model in the last 30 days.");
  for (const html of [loading, failed, empty]) {
    assert.equal(/usage__chart|usage__table|usage__total/.test(html), false);
    assert.match(html, /<h1>Consumption<\/h1>/);
    assert.deepEqual(picked(html), ["30 days"]);
  }
});

test("usage page: the header opens the sidebar only while it is closed", () => {
  assert.equal(page({ usage: USAGE }).includes("Open the sidebar"), false);
  assert.match(page({ usage: USAGE }, false), /aria-label="Open the sidebar"/);
});

test("usage: the client asks for the days and the time zone, and reads the answer", async () => {
  const asked: string[] = [];
  const before = globalThis.fetch;
  globalThis.fetch = (async (path: string) => {
    asked.push(String(path));
    return new Response(JSON.stringify(usageJSON()), { status: 200, headers: { "Content-Type": "application/json" } });
  }) as never;
  try {
    const answer = await new ApiClient().getUsage(30, "Europe/Paris");
    assert.deepEqual(answer, USAGE);
  } finally {
    globalThis.fetch = before;
  }
  assert.deepEqual(asked, ["/api/usage?days=30&tz=Europe%2FParis"]);
});

test("usage page: what the shared files of projects took, in the total and below the name", () => {
  const raw = usageJSON();
  raw.rows = raw.rows.map((row, index) => (index === 0 ? { ...row, project: "Shop", local: false, shared_tokens: 120_000, shared_cost: 0.02 } : row));
  const html = page({ usage: readUsage(raw) });
  assert.match(part(html, "usage__tokens"), /tokens out Shared files took 120K tokens, \$0\.02$/);
  assert.ok(table(html).some((line) => line[0] === "ShopShared files: 120K tokens, $0.02"), JSON.stringify(table(html)));
  assert.match(part(html, "usage__about"), /What the shared files of a project took is a part of the tokens in/);
});
