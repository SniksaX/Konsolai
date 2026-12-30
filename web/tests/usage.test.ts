// The numbers of the Consumption page: reading the rows, sums, groups, days,
// the steps of the axis and the words.

import test from "node:test";
import assert from "node:assert/strict";

import {
  axisTicks,
  cachedText,
  costText,
  dayName,
  daysBetween,
  dayText,
  firstMeasure,
  groupRows,
  nothingPriced,
  pickDay,
  readUsage,
  sumRows,
  tokensText,
  unpricedText,
  usageDays,
} from "../src/usage.ts";
import type { UsageRow } from "../src/usage.ts";
import { USAGE, USAGE_WITHOUT_PRICES, usageJSON } from "./fixtures/usage.ts";

function row(part: Partial<UsageRow>): UsageRow {
  return {
    day: "2026-12-25", session_id: "a", title: "A", team: "", project: "p", model: "m", turns: 1,
    input_tokens: 1000, cached_tokens: 0, output_tokens: 100, cost: 0.5, local: false, ...part,
  };
}

const labels = (highest: number, measure: "cost" | "tokens"): string[] => axisTicks(highest, measure).map((tick) => tick.label);

test("usage: the answer is read strictly, and one bad row is an error", () => {
  assert.equal(USAGE.rows.length, 21);
  assert.deepEqual([USAGE.from, USAGE.to], ["2026-11-26", "2026-12-25"]);
  assert.deepEqual(readUsage({ ...usageJSON(), rows: [] }).rows, []);
  for (const bad of [null, [], {}, { ...usageJSON(), rows: null }]) {
    assert.throws(() => readUsage(bad), /could not be read: it has no rows/);
  }
  for (const bad of [{ days: 7 }, { days: 14 }, { from: "2026-02-31" }, { to: "" }, { from: "2026-12-26" }]) {
    assert.throws(() => readUsage({ ...usageJSON(), ...bad }), /its days are not clear/);
  }
  const first = usageJSON().rows[0]!;
  for (const bad of [
    { day: "2026-11-25" }, { day: 5 }, { session_id: "" }, { title: null }, { turns: "2" }, { turns: 1.5 }, { input_tokens: -1 },
    { cached_tokens: undefined }, { output_tokens: Number.NaN }, { cost: "1" }, { cost: undefined }, { cost: -1 }, { local: 1 },
  ]) {
    assert.throws(() => readUsage({ ...usageJSON(), rows: [first, { ...first, ...bad }] }), /row 2 /, JSON.stringify(bad));
  }
});

test("usage: a missing price stays null, and a model on this machine costs 0", () => {
  const first = usageJSON().rows[0]!;
  const read = (part: Record<string, unknown>): number | null => readUsage({ ...usageJSON(), rows: [{ ...first, ...part }] }).rows[0]!.cost;
  assert.equal(read({ cost: null }), null);
  assert.equal(read({ cost: 0 }), 0);
  assert.equal(read({ cost: null, local: true }), 0);
});

test("usage: the sum of the picture", () => {
  const sum = sumRows(USAGE.rows);
  assert.equal(costText(sum.cost), "$1.13");
  assert.equal(tokensText(sum.input), "28.1M");
  assert.equal(cachedText(sum), "77%");
  assert.equal(tokensText(sum.output), "682K");
  assert.equal(sum.turns, 106);
  assert.equal(unpricedText(sum), "");
});

test("usage: every group and the days add up to the same total", () => {
  const total = sumRows(USAGE.rows);
  const parts = [
    ...(["project", "model", "session"] as const).map((by) => groupRows(USAGE.rows, by).map((group) => group.sum)),
    usageDays(USAGE).map((day) => day.sum),
  ];
  for (const sums of parts) {
    const add = (pick: (sum: (typeof sums)[number]) => number): number => sums.reduce((all, sum) => all + pick(sum), 0);
    assert.equal(add((sum) => sum.turns), total.turns);
    assert.equal(add((sum) => sum.input), total.input);
    assert.equal(add((sum) => sum.output), total.output);
    assert.ok(Math.abs(add((sum) => sum.cost ?? 0) - (total.cost ?? 0)) < 1e-9);
  }
});

test("usage: groups are named, the most expensive first", () => {
  const table = (by: "project" | "model"): string[][] =>
    groupRows(USAGE.rows, by).map((group) => [group.name, group.note, String(group.sum.turns), tokensText(group.sum.input), tokensText(group.sum.output), costText(group.sum.cost)]);
  assert.deepEqual(table("project"), [
    ["atlas", "", "44", "12.7M", "277K", "$0.52"],
    ["todo-app", "", "36", "11.3M", "286K", "$0.45"],
    ["slug-demo", "", "17", "3.0M", "78K", "$0.11"],
    ["scratch", "", "9", "950K", "41K", "$0.05"],
  ]);
  assert.deepEqual(table("model").map((line) => [line[0], line[1], line[5]]), [
    ["deepseek-flash", "", "$1.13"],
    ["qwen3-coder-30b", "this machine", "$0.00"],
  ]);
  // Two sessions with one title stay two. One session with two models is one row.
  const sessions = groupRows([row({}), row({ session_id: "b", cost: 2 }), row({ model: "n" }), row({ session_id: "c", title: "", project: "", cost: null })], "session");
  assert.deepEqual(sessions.map((group) => [group.key, group.name, group.note, group.sum.cost]), [
    ["b", "A", "p", 2],
    ["a", "A", "p", 1],
    ["c", "Untitled session", "", null],
  ]);
  assert.equal(groupRows([row({ project: "" })], "project")[0]!.name, "No project");
  assert.equal(groupRows([row({ team: "Weekly numbers" })], "session")[0]!.note, "Weekly numbers, p", "a conversation of a team says which team it is");
});

test("usage: a cost says what it leaves out", () => {
  const sum = sumRows([row({}), row({ model: "x", cost: null }), row({ model: "x", cost: null })]);
  assert.equal(sum.cost, 0.5);
  assert.equal(unpricedText(sum), "without 1 model that has no price");
  assert.equal(unpricedText(sumRows([row({}), row({ model: "x", cost: null }), row({ model: "y", cost: null })])), "without 2 models that have no price");
  const none = sumRows([row({ cost: null })]);
  assert.equal(costText(none.cost), "no price");
  assert.equal(unpricedText(none), "");
  assert.equal(sumRows([]).cost, 0);
});

test("usage: the bars start with the cost only when there is one", () => {
  assert.equal(firstMeasure(USAGE.rows), "cost");
  assert.equal(nothingPriced(USAGE.rows), false);
  assert.equal(firstMeasure(USAGE_WITHOUT_PRICES.rows), "tokens");
  assert.equal(nothingPriced(USAGE_WITHOUT_PRICES.rows), true);
  // Only models on this machine: no cost to show, and no price is missing.
  const local = [row({ local: true, cost: 0 })];
  assert.equal(firstMeasure(local), "tokens");
  assert.equal(nothingPriced(local), false);
});

test("usage: every day of the range is there, over the end of a month and a change of the clock", () => {
  assert.deepEqual(daysBetween("2026-02-27", "2026-03-02"), ["2026-02-27", "2026-02-28", "2026-03-01", "2026-03-02"]);
  assert.equal(daysBetween("2026-03-25", "2026-03-31").length, 7);
  assert.deepEqual(daysBetween("2026-03-02", "2026-03-01"), []);
  assert.equal(dayName("2026-03-02"), "Mar 2");
  const days = usageDays(USAGE);
  assert.equal(days.length, 30);
  assert.equal(days.filter((day) => day.used).length, 19);
  assert.equal(dayText(days[29]!), "$0.14, 3.6M tokens");
  assert.equal(dayText(days[0]!), "$0.00, 0 tokens");
});

test("usage: a click picks a day, a second click or an empty day shows all", () => {
  const days = usageDays(USAGE);
  assert.equal(pickDay(null, days[29]!), "2026-12-25");
  assert.equal(pickDay("2026-12-25", days[28]!), "2026-12-24");
  assert.equal(pickDay("2026-12-25", days[29]!), null);
  assert.equal(pickDay("2026-12-25", days[0]!), null);
});

test("usage: the steps of the axis are clean numbers", () => {
  assert.deepEqual(labels(0.139, "cost"), ["$0.00", "$0.05", "$0.10", "$0.15"]);
  assert.deepEqual(axisTicks(0.139, "cost").map((tick) => tick.value), [0, 0.05, 0.1, 0.15]);
  assert.deepEqual(labels(0.0031, "cost"), ["$0.000", "$0.001", "$0.002", "$0.003", "$0.004"]);
  assert.deepEqual(labels(37, "cost"), ["$0.00", "$10.00", "$20.00", "$30.00", "$40.00"]);
  assert.deepEqual(labels(3_614_000, "tokens"), ["0", "1M", "2M", "3M", "4M"]);
  assert.deepEqual(labels(1_800_000, "tokens"), ["0", "500K", "1M", "1.5M", "2M"]);
  assert.deepEqual(labels(2, "tokens"), ["0", "1", "2"]);
  assert.deepEqual(labels(0, "cost"), ["$0.00"]);
  assert.deepEqual(labels(0, "tokens"), ["0"]);
  for (let highest = 0.0001; highest < 1e10; highest *= 1.37) {
    for (const measure of ["cost", "tokens"] as const) {
      const ticks = axisTicks(highest, measure);
      const step = ticks[1]!.value;
      assert.ok(ticks.length >= 2 && ticks.length <= 5, `${highest} has ${ticks.length} lines`);
      assert.ok(ticks.at(-1)!.value >= highest * (1 - 1e-9), `${highest} is over the top line`);
      assert.match(step.toExponential(), /^[125]e/, `${step} is not clean`);
      assert.equal(new Set(ticks.map((tick) => tick.label)).size, ticks.length);
    }
  }
});

test("usage: the words for tokens and money", () => {
  assert.deepEqual([0, 940, 1499, 999_499, 999_500, 3_120_000, 999_949_999, 1_200_000_000].map(tokensText), ["0", "940", "1K", "999K", "1.0M", "3.1M", "999.9M", "1.2B"]);
  assert.deepEqual([null, 0, 0.0012, 0.005, 1.126, 12].map(costText), ["no price", "$0.00", "<$0.01", "$0.01", "$1.13", "$12.00"]);
  assert.equal(cachedText(sumRows([])), "0%");
});

test("usage: the chats are one group with their own name", () => {
  const groups = groupRows([row({ project: "Chats", session_id: "c1" }), row({ project: "Chats", session_id: "c2" }), row({ project: "p" })], "project");
  assert.deepEqual(groups.map((group) => [group.name, group.sum.turns]), [["Chats", 2], ["p", 1]]);
});
