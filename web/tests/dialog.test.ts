// WEB-28 Q8: the dialog focus controller must be independent of the onClose
// prop identity. The page re-renders every second during a turn and passes
// inline callbacks, so a Dialog effect that depends on onClose used to restore
// then steal focus on every render (typing in New folder lost the caret).
// These tests drive the pure controller with fake focus targets: mount focuses
// once, a new close callback changes nothing, Esc always calls the latest one,
// Tab wraps both ways and unmount restores the opener once.

import test from "node:test";
import assert from "node:assert/strict";

import { createDialogController } from "../src/components/dialogController.ts";

interface Target {
  readonly name: string;
  focuses: number;
  focus: () => void;
}

interface Harness {
  readonly targets: readonly Target[];
  readonly controller: ReturnType<typeof createDialogController>;
  readonly state: { active: Target | null };
  readonly closes: () => readonly string[];
  setClose: (name: string) => void;
  focusOrder: () => readonly string[];
}

function harness(names: readonly string[]): Harness {
  const state: { active: Target | null } = { active: null };
  const order: string[] = [];
  const targets: Target[] = names.map((name) => {
    const target: Target = {
      name,
      focuses: 0,
      focus: () => {
        target.focuses += 1;
        state.active = target;
        order.push(name);
      },
    };
    return target;
  });
  const container = {
    querySelector: (_selector: string): Target | null => targets[0] ?? null,
    // Like the NodeList of a page: numbered, but without the methods of an array.
    querySelectorAll: (_selector: string): ArrayLike<Target> => ({ length: targets.length, ...targets }),
  };
  const closed: string[] = [];
  let close = (): void => {
    closed.push("first");
  };
  const controller = createDialogController({
    getContainer: () => container,
    getActive: () => state.active,
    getOnClose: () => close,
  });
  return {
    targets,
    controller,
    state,
    closes: () => closed,
    setClose: (name: string) => {
      close = () => {
        closed.push(name);
      };
    },
    focusOrder: () => order,
  };
}

function keyEvent(key: string, shiftKey = false): { key: string; shiftKey: boolean; prevented: number; stopped: number; preventDefault: () => void; stopPropagation: () => void } {
  const event = {
    key,
    shiftKey,
    prevented: 0,
    stopped: 0,
    preventDefault: (): void => {
      event.prevented += 1;
    },
    stopPropagation: (): void => {
      event.stopped += 1;
    },
  };
  return event;
}

test("Q8 mount focuses the first control once and a re-render never refocuses it", () => {
  const h = harness(["first", "second"]);
  h.controller.mount();
  assert.deepEqual(h.focusOrder(), ["first"]);
  assert.equal(h.targets[0]?.focuses, 1);
  // The page re-renders and hands over a brand-new onClose callback: the
  // mounted dialog must not run its focus side effects again.
  h.setClose("second close");
  h.controller.mount();
  assert.deepEqual(h.focusOrder(), ["first"]);
  assert.equal(h.targets[0]?.focuses, 1);
  assert.equal(h.targets[1]?.focuses, 0);
  assert.equal(h.targets[0], h.state.active);
});

test("Q8 Esc calls the latest onClose callback", () => {
  const h = harness(["first", "second"]);
  h.controller.mount();
  h.setClose("new close");
  const escape = keyEvent("Escape");
  h.controller.onKeyDown(escape);
  assert.deepEqual(h.closes(), ["new close"]);
  assert.equal(escape.prevented, 1);
  assert.equal(escape.stopped, 1);
});

test("Q8 Tab wraps forward and Shift+Tab backward", () => {
  const h = harness(["first", "second", "third"]);
  h.controller.mount();
  assert.equal(h.state.active?.name, "first");
  const shown = (): (string | undefined) => h.state.active?.name;

  h.controller.onKeyDown(keyEvent("Tab"));
  assert.equal(shown(), "second");
  h.controller.onKeyDown(keyEvent("Tab"));
  assert.equal(shown(), "third");
  h.controller.onKeyDown(keyEvent("Tab"));
  assert.equal(shown(), "first", "Tab wraps from the last control to the first");
  h.controller.onKeyDown(keyEvent("Tab", true));
  assert.equal(shown(), "third", "Shift+Tab wraps from the first control to the last");
  h.controller.onKeyDown(keyEvent("Tab", true));
  assert.equal(shown(), "second");
  // Each handled Tab is consumed and never leaves the dialog.
  const tableEvent = keyEvent("Tab");
  h.controller.onKeyDown(tableEvent);
  assert.equal(tableEvent.prevented, 1);
});

test("Q8 Tab with no focusable control is swallowed and keeps focus", () => {
  const h = harness([]);
  h.controller.mount();
  assert.equal(h.focusOrder().length, 0);
  const tab = keyEvent("Tab");
  h.controller.onKeyDown(tab);
  assert.equal(tab.prevented, 1);
  assert.equal(h.focusOrder().length, 0);
});

test("Q8 unmount restores the opener focus exactly once", () => {
  const h = harness(["first", "second"]);
  const opener = harness(["opener"]).targets[0];
  if (opener === undefined) {
    throw new Error("missing opener target");
  }
  h.state.active = opener;
  h.controller.mount();
  assert.equal(h.targets[0]?.focuses, 1);
  assert.equal(opener.focuses, 0);
  h.controller.unmount();
  assert.equal(opener.focuses, 1);
  h.controller.unmount();
  assert.equal(opener.focuses, 1);
  // Unmounting a controller that never mounted is a no-op.
  harness(["never"]).controller.unmount();
});

test("Q8 an unrelated key is left to the page", () => {
  const h = harness(["first", "second"]);
  h.controller.mount();
  const down = keyEvent("ArrowDown");
  h.controller.onKeyDown(down);
  assert.equal(down.prevented, 0);
  assert.equal(h.targets[0], h.state.active);
});
