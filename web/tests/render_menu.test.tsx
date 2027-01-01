// The one menu of the page: its roles, its states, and what a pick does.
import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { MenuButton, MenuList, MenuSwitch } from "../src/components/Menu";
import type { MenuButtonProps, MenuListProps } from "../src/components/Menu";
import { call, elementsOf, probe } from "./probe";
import type { AnyElement } from "./probe";

type Effort = "low" | "medium" | "max";

const nothing = (): void => undefined;

function props(more: Partial<MenuButtonProps<Effort>> = {}): MenuButtonProps<Effort> {
  return {
    label: "Effort",
    text: "Medium effort",
    value: "medium",
    choices: [
      { value: "low", name: "Low", note: "No thinking, fewer steps." },
      { value: "medium", name: "Medium", note: "The normal way." },
      { value: "max", name: "Max", disabled: true },
    ],
    onPick: nothing,
    ...more,
  };
}

function render(more: Partial<MenuButtonProps<Effort>> = {}): string {
  return renderToString(<MenuButton {...props(more)} />).replaceAll("<!-- -->", "");
}

const list = (more: Partial<MenuListProps<Effort>> = {}): MenuListProps<Effort> => {
  const { label, value, choices, onPick } = props();
  return { label, plain: false, value, choices, onPick, onClose: nothing, place: () => null, align: "left", ...more };
};

const isButton = (element: AnyElement): boolean => element.props["aria-haspopup"] === "menu";
const entry = (elements: AnyElement[], index: number): AnyElement | undefined =>
  elements.filter((element) => element.props["role"] === "menuitemradio")[index];

test("menu: closed it is one button that says what is chosen", () => {
  const html = render();
  assert.match(html, /<button type="button"[^>]*aria-haspopup="menu" aria-expanded="false" aria-label="Effort: Medium effort"/);
  assert.doesNotMatch(html, /role="menu"|<select|style=/);
  assert.match(render({ detail: "offline" }), /aria-label="Effort: Medium effort, offline"/);
  assert.match(render({ accent: true }), /menu-button__button--accent/);
});

test("menu: open it has a name and a line for each choice, and a mark on the current one", () => {
  const html = render({ open: true });
  assert.match(html, /aria-expanded="true"/);
  assert.match(html, /role="menu" aria-label="Effort"/);
  const items = html.match(/<button[^>]*role="menuitemradio"[\s\S]*?<\/button>/g) ?? [];
  assert.equal(items.length, 3);
  assert.deepEqual(items.map((item) => /aria-checked="true"/.test(item)), [false, true, false]);
  assert.deepEqual(items.map((item) => /glyph--ok/.test(item)), [false, true, false]);
  assert.deepEqual(items.map((item) => /aria-disabled="true"/.test(item)), [false, false, true]);
  assert.ok(items.every((item) => /tabindex="-1"/.test(item)), "Tab does not walk through the entries");
  assert.match(items[0] ?? "", /menu__name">Low<\/span> <span class="menu__note">No thinking, fewer steps\.</);
  assert.doesNotMatch(items[2] ?? "", /menu__note/);
  assert.doesNotMatch(render({ open: true, disabled: true }), /role="menu"/, "a disabled button has no open menu");
});

test("menu: a click and the arrow keys open it", () => {
  assert.match(probe(MenuButton<Effort>, props(), (all) => call(all.find(isButton), "onClick")), /role="menu"/);
  for (const key of ["ArrowDown", "ArrowUp"]) {
    let stopped = 0;
    const html = probe(MenuButton<Effort>, props(), (all) => call(all.find(isButton), "onKeyDown", { key, preventDefault: () => (stopped += 1) }));
    assert.match(html, /role="menu"/, key);
    assert.equal(stopped, 1, "the page does not scroll");
  }
  assert.doesNotMatch(probe(MenuButton<Effort>, props(), (all) => call(all.find(isButton), "onKeyDown", { key: "a", preventDefault: nothing })), /role="menu"/);
});

test("menu: a pick closes it; the current and a disabled choice pick nothing", () => {
  const picked: string[] = [];
  const states: boolean[] = [];
  const press = (index: number): void => {
    probe(MenuList<Effort>, list({ onPick: (value) => picked.push(value), onClose: () => states.push(false) }), (all) =>
      call(entry(all, index), "onClick"),
    );
  };
  press(0);
  assert.deepEqual([picked, states], [["low"], [false]]);
  press(1);
  assert.deepEqual([picked, states], [["low"], [false, false]]);
  press(2);
  assert.deepEqual([picked, states], [["low"], [false, false]], "a disabled choice leaves the menu open");
});

test("menu: Escape, Tab and a click outside close it", () => {
  const closes = (step: (all: AnyElement[]) => void): boolean => {
    const states: boolean[] = [];
    probe(MenuList<Effort>, list({ onClose: () => states.push(false) }), step);
    return states.length === 1 && states[0] === false;
  };
  const key = (name: string, more: Record<string, unknown> = {}) => (all: AnyElement[]): void =>
    call(all.find((element) => element.props["role"] === "menu"), "onKeyDown", { key: name, preventDefault: nothing, stopPropagation: nothing, ...more });
  let stopped = 0;
  assert.ok(closes(key("Escape", { stopPropagation: () => (stopped += 1) })));
  assert.equal(stopped, 1, "Escape does not stop the turn as well");
  assert.ok(closes(key("Tab")));
  assert.ok(closes((all) => call(all.find((element) => element.props["className"] === "menu-outside"), "onClick")));
});

test("menu: what takes something away stands last, in red, below a line", () => {
  const html = renderToString(<MenuList {...list({ plain: true, value: null, choices: [{ value: "low", name: "Rename" }, { value: "max", name: "Delete", danger: true }] })} />);
  assert.match(html, /Rename.*role="separator".*menu__item--danger.*Delete/s);
  assert.doesNotMatch(html, /menuitemradio|menu__mark/);
});

test("menu: a switch is a checkbox entry below a line", () => {
  const changes: boolean[] = [];
  const entryOf = (on: boolean, disabled = false): React.ReactElement => (
    <MenuSwitch name="Skip" note="Some still ask." on={on} disabled={disabled} onChange={(next) => changes.push(next)} />
  );
  const html = render({ open: true, children: entryOf(true) });
  assert.ok(html.indexOf('role="separator"') < html.indexOf('role="menuitemcheckbox"'));
  assert.match(html, /role="menuitemcheckbox"[^>]*aria-checked="true"/);
  assert.doesNotMatch(render({ open: true, choices: [], children: entryOf(false) }), /role="separator"/);
  for (const [on, disabled] of [[true, false], [false, false], [false, true]] as const) {
    const [button] = elementsOf(MenuSwitch(entryOf(on, disabled).props as never));
    call(button, "onClick");
  }
  assert.deepEqual(changes, [false, true]);
});
