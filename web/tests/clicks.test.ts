// A click works the first time: nothing moves between press and release, a list
// waits for the mouse, and the app keeps the cursor only when the user gave it.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

import { CLICK_MS, TYPING_MS, whoTook } from "../src/appFocus.ts";
import { createPointerHold } from "../src/pointerHold.ts";
import { MOST_MS, REST_MS, RESTS, moved, staysAsItIs } from "../src/steady.ts";

/** A page whose time the test moves. */
function page() {
  const listeners = new Map<string, () => void>();
  let timers: { readonly id: number; readonly at: number; readonly run: () => void }[] = [];
  let now = 0;
  let last = 0;
  const target = {
    addEventListener: (type: string, run: () => void) => void listeners.set(type, run),
    setTimeout: (run: () => void, ms: number) => {
      last += 1;
      timers.push({ id: last, at: now + ms, run });
      return last;
    },
    clearTimeout: (id: number) => void (timers = timers.filter((timer) => timer.id !== id)),
  };
  return {
    hold: createPointerHold(target as unknown as Window),
    say: (type: string) => listeners.get(type)?.(),
    wait: (ms: number) => {
      now += ms;
      const due = timers.filter((timer) => timer.at <= now);
      timers = timers.filter((timer) => timer.at > now);
      due.forEach((timer) => timer.run());
    },
  };
}

test("an update waits while the button is down, and the order stays", () => {
  const { hold, say, wait } = page();
  const got: string[] = [];
  const update = (name: string): void => hold.run((waited) => void got.push(waited ? `${name} later` : name));
  update("a");
  say("pointerdown");
  update("b");
  wait(80);
  update("c");
  say("pointerup");
  assert.deepEqual(got, ["a"], "the click itself still finds the page as it was");
  wait(40);
  update("d");
  assert.deepEqual(got, ["a", "b later", "c later", "d"]);
});

test("a button that is held long, or a touch that scrolls, does not stop the updates", () => {
  for (const [type, ms] of [["", 1000], ["pointercancel", 0]] as const) {
    const { hold, say, wait } = page();
    let ran = 0;
    say("pointerdown");
    hold.run(() => void (ran += 1));
    say(type);
    wait(ms);
    assert.equal(ran, 1, type);
  }
});

test("a list stays while the mouse is on its way, and never for long", () => {
  let moves = RESTS;
  assert.equal(staysAsItIs(moves, 10_000), false);
  moves = moved(moves, 10_000);
  assert.equal(staysAsItIs(moves, 10_000 + REST_MS - 1), true);
  assert.equal(staysAsItIs(moves, 10_000 + REST_MS), false);
  for (let at = 10_000; at <= 10_000 + MOST_MS; at += 100) {
    moves = moved(moves, at);
  }
  assert.equal(staysAsItIs(moves, 10_000 + MOST_MS), false, "it moves all the time");
  assert.equal(moved(moves, 20_000).since, 20_000);
});

test("the sidebar and Trajectory wait for the mouse", () => {
  for (const name of ["Sidebar", "TrajectoryView"]) {
    const text = readFileSync(new URL(`../src/components/${name}.tsx`, import.meta.url), "utf8");
    assert.match(text, /onMove\] = useSteady\(/, name);
    assert.match(text, /onPointerMove=\{onMove\}/, name);
  }
});

test("a click just beside a thin mark of the time line counts, and covers no other mark", () => {
  const css = readFileSync(new URL("../src/styles/app.css", import.meta.url), "utf8");
  assert.match(css, /\.timeline__track \{[^}]*isolation: isolate/);
  assert.match(css, /\.timeline__bar::after \{[^}]*inset: -4px -6px;[^}]*z-index: -1;/);
  assert.match(css, /\.timeline__bar--selected::after \{\s*content: none;/);
});

test("the app has the cursor only after a click in it, or a Tab", () => {
  const long = 60_000;
  assert.ok(CLICK_MS < TYPING_MS);
  // The pointer is elsewhere: whatever happened, the app took it.
  assert.equal(whoTook({ sinceOver: null, sinceKey: long, sinceTab: long }), "app");
  // It rests over the app while the user types here.
  assert.equal(whoTook({ sinceOver: 5000, sinceKey: 100, sinceTab: long }), "app");
  // It went there after the last key: the browser says whether there was a click.
  assert.equal(whoTook({ sinceOver: 50, sinceKey: 200, sinceTab: long }), "ask");
  assert.equal(whoTook({ sinceOver: 5000, sinceKey: long, sinceTab: long }), "ask");
  assert.equal(whoTook({ sinceOver: null, sinceKey: 20, sinceTab: 20 }), "user");
});
