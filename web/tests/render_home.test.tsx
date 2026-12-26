// The page of a new session: the title, the box, and the starters of a first visit.
import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { Home } from "../src/components/Home";
import type { HomeProps } from "../src/components/Home";
import { STARTERS } from "../src/home";
import { call, elementsOf } from "./probe";

function props(more: Partial<HomeProps> = {}): HomeProps {
  return { composer: <textarea aria-label="Message" />, starters: false, onStarter: () => undefined, ...more };
}

function render(more: Partial<HomeProps> = {}): string {
  return renderToString(<Home {...props(more)} />).replaceAll("<!-- -->", "");
}

test("home: only the title and the box", () => {
  const html = render();
  assert.match(html, /<h1[^>]*>What are we working on\?<\/h1>/);
  assert.ok(html.indexOf("What are we") < html.indexOf("<textarea"));
  assert.equal(html.replace(/<[^>]*>/g, ""), "What are we working on?", "no other text");
  assert.doesNotMatch(html, /<button|<svg| style=/);
});

test("home: the starters are there only without any session, below the box", () => {
  const html = render({ starters: true });
  assert.ok(html.indexOf("<textarea") < html.indexOf('aria-label="Things to try"'));
  for (const starter of STARTERS) {
    assert.ok(html.includes(starter.title) && html.includes(starter.note), starter.title);
  }
});

test("home: a starter gives its text", () => {
  const texts: string[] = [];
  const buttons = elementsOf(Home(props({ starters: true, onStarter: (text) => texts.push(text) }))).filter((element) => element.type === "button");
  assert.ok(buttons.every((button) => button.props["type"] === "button"));
  buttons.forEach((button) => call(button, "onClick"));
  assert.deepEqual(texts, STARTERS.map((starter) => starter.text));
});

test("home: notes stand above the box", () => {
  const html = render({ notes: <p role="alert">Could not save the flow</p> });
  assert.ok(html.indexOf("Could not save the flow") < html.indexOf("<textarea"));
});
