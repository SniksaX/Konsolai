// The page of a new session in each state, and the flow button.
import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { FlowButton } from "../src/components/FlowButton";
import type { FlowButtonProps } from "../src/components/FlowButton";
import { Home } from "../src/components/Home";
import type { HomeProps } from "../src/components/Home";
import { ProjectChooser } from "../src/components/ProjectChooser";
import { STARTERS } from "../src/home";
import type { RecentSession } from "../src/home";

type Element = React.ReactElement & { readonly type: unknown; readonly props: Record<string, unknown> };

const nothing = (): void => undefined;

const RECENT: readonly RecentSession[] = [
  { id: "w", title: "Add a test runner", state: "waiting", text: "3 files wait for your yes", age: "1m ago", action: "Review" },
  { id: "r", title: "Add a target", state: "running", text: "Running make lint", age: "2m ago", action: "Watch" },
  { id: "f", title: "Explain the budget", state: "failed", text: "Ran out of tokens", age: "1h ago", action: "Open" },
  { id: "o", title: "Notes", state: "rest", text: "", age: "1d ago", action: "Open" },
];

function props(more: Partial<HomeProps> = {}): HomeProps {
  return {
    composer: <textarea aria-label="Message" />,
    chooser: null,
    flow: "try_first",
    sandboxText: "",
    recent: RECENT,
    onStarter: nothing,
    onOpenSession: nothing,
    ...more,
  };
}

function render(more: Partial<HomeProps> = {}): string {
  return renderToString(<Home {...props(more)} />).replaceAll("<!-- -->", "");
}

/** elements walks a tree and calls the components that have no hooks. */
function elements(node: unknown): Element[] {
  if (Array.isArray(node)) {
    return node.flatMap(elements);
  }
  if (typeof node !== "object" || node === null || !("props" in node)) {
    return [];
  }
  const element = node as Element;
  if (typeof element.type === "function") {
    return elements((element.type as (value: unknown) => unknown)(element.props));
  }
  return [element, ...elements(element.props["children"])];
}

function click(element: Element | undefined): void {
  assert.ok(element !== undefined, "the button is there");
  (element.props["onClick"] as () => void)();
}

test("home: the name, the box, the promise, the starters and the sessions, in this order", () => {
  const html = render();
  const order = [
    'aria-label="Konsolai"',
    'aria-label="Message"',
    "It tries in a sealed copy. You keep what already works.",
    'aria-label="Things to try"',
    "Pick up where you left off",
  ].map((part) => html.indexOf(part));
  assert.ok(order.every((at) => at >= 0), order.join());
  assert.deepEqual(order, [...order].sort((a, b) => a - b));
  assert.equal((html.match(/<path[^>]*class="home__letter"/g) ?? []).length, 8);
  assert.doesNotMatch(html, / style=/);
});

test("home: the line follows the flow and the sandbox", () => {
  assert.match(render({ flow: "plan_first" }), /class="home__line">You approve the plan\. Linux keeps every command inside it\.</);
  assert.doesNotMatch(render({ flow: null }), /home__line/);
  const off = render({ sandboxText: "no sandbox" });
  assert.match(off, /class="home__line home__line--warn">No sandbox: commands run on your machine</);
  assert.doesNotMatch(off, /sealed copy/);
  assert.match(render({ sandboxText: "container, no inner sandbox" }), /home__line--warn">[^<]*the container is the only wall</);
});

test("home: without a folder the question stands in the place of the box", () => {
  const html = render({
    composer: null,
    chooser: (
      <ProjectChooser choices={[{ path: "/work/a", name: "a", sessions: 2, lastAgeMs: 0 }]} onPick={nothing} onBrowse={nothing} />
    ),
  });
  assert.match(html, /Where should this session work\?/);
  assert.doesNotMatch(html, /Things to try|home__line|<textarea/);
  assert.ok(html.indexOf("Where should") < html.indexOf("Pick up where"));
});

test("home: a starter gives its text, a row gives its session", () => {
  const texts: string[] = [];
  const opened: string[] = [];
  const buttons = elements(<Home {...props({ onStarter: (text) => texts.push(text), onOpenSession: (id) => opened.push(id) })} />).filter(
    (element) => element.type === "button",
  );
  assert.equal(buttons.length, STARTERS.length + RECENT.length);
  assert.ok(buttons.every((button) => button.props["type"] === "button"));
  buttons.forEach(click);
  assert.deepEqual(texts, STARTERS.map((starter) => starter.text));
  assert.deepEqual(opened, ["w", "r", "f", "o"]);
});

test("home: each recent session says its state, its text and what a click does", () => {
  const rows = (render().match(/<button[^>]*class="home-recent__row"[\s\S]*?<\/button>/g) ?? []).map((row) => ({
    label: /<svg[^>]*aria-label="([^"]*)"/.exec(row)?.[1] ?? null,
    text: row.replace(/<[^>]*>/g, ""),
  }));
  assert.deepEqual(rows, [
    { label: "Waiting for you", text: "Add a test runner 3 files wait for your yes Review" },
    { label: "Running", text: "Add a target Running make lint Watch" },
    { label: "Failed", text: "Explain the budget Ran out of tokens Open" },
    { label: null, text: "Notes 1d ago Open" },
  ]);
});

test("home: no recent sessions, no heading; notes stand above the box", () => {
  assert.doesNotMatch(render({ recent: [] }), /Pick up where you left off|home-recent/);
  const html = render({ notes: <p role="alert">Could not save the flow</p> });
  assert.ok(html.indexOf("Could not save the flow") < html.indexOf("<textarea"));
});

function flow(more: Partial<FlowButtonProps>): FlowButtonProps {
  return { flow: "try_first", onChange: nothing, ...more };
}

test("flow button: says what it is and what a click does, and tells the new state", () => {
  const html = renderToString(<FlowButton {...flow({})} />).replaceAll("<!-- -->", "");
  assert.match(html, /<button type="button"[^>]*aria-label="Flow: Try first\. Click to switch to Plan first"[^>]*>Try first<\/button>/);
  assert.match(html, /role="status">Flow: Try first</);
  const plan = renderToString(<FlowButton {...flow({ flow: "plan_first" })} />).replaceAll("<!-- -->", "");
  assert.match(plan, /aria-label="Flow: Plan first\. Click to switch to Try first"[^>]*>Plan first</);
  assert.match(plan, /role="status">Flow: Plan first</);
});

test("flow button: without a sandbox the default Try first is a plan, and there is nothing to switch", () => {
  const html = renderToString(<FlowButton {...flow({ noSandbox: true })} />);
  assert.match(html, /<button[^>]*aria-label="Flow: Plan first\. Try first needs the sandbox"[^>]*disabled=""[^>]*>Plan first</);
  const set = renderToString(<FlowButton {...flow({ flow: "plan_first", noSandbox: true })} />);
  assert.match(set, /Click to switch to Try first/);
});

test("flow button: not there when the flow is unknown", () => {
  assert.equal(renderToString(<FlowButton {...flow({ flow: null })} />), "");
});

test("flow button: a click asks for the other flow, not while it saves", () => {
  const asked: string[] = [];
  const press = (more: Partial<FlowButtonProps>): Element | undefined => {
    const button = elements(<FlowButton {...flow({ onChange: (next) => asked.push(next), ...more })} />).find((element) => element.type === "button");
    click(button);
    return button;
  };
  press({});
  press({ flow: "plan_first" });
  assert.deepEqual(asked, ["plan_first", "try_first"]);
  const saving = press({ saving: true });
  assert.equal(asked.length, 2);
  assert.equal(saving?.props["aria-disabled"], true);
  assert.equal(saving?.props["disabled"], false, "the focused button must keep the focus");
  assert.match(renderToString(<FlowButton {...flow({ disabled: true })} />), /<button[^>]* disabled=""/);
});
