// The running app beside the chat, and the element picked in it.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { ApiError, describeApiError } from "../src/api";
import { AppBar } from "../src/components/AppBar";
import { AppView } from "../src/components/AppView";
import { Composer } from "../src/components/Composer";
import { buildConversation } from "../src/conversation";
import { createLiveState, setOptimisticUser } from "../src/live";
import { PICK_TEXT_NEEDED } from "../src/pick";
import type { Picked } from "../src/pick";
import type { AppInfo } from "../src/apps";
import { PickCard } from "../src/components/PickCard";
import type { Bootstrap, SessionDetail } from "../src/types";
import { call, probe } from "./probe";
import type { AnyElement } from "./probe";

const nothing = (): void => undefined;
const never = (): Promise<unknown> => new Promise(() => undefined);
const APP: AppInfo = { id: "a", sessionId: "s", project: "/p", command: "npm run dev", url: "http://localhost:5173", state: "running", exitCode: null, reason: "" };
const PICK: Picked = { element: "button", text: "Save", selector: "#root > button", components: ["Card"], file: "src/App.tsx", line: 12, code: "<button onClick={save}>Save</button>" };

type Props = Parameters<typeof Composer>[0];
const props = (more: Partial<Props> = {}): Props => ({
  bootstrap: { models: [{ name: "main", model: "m", remote: false, status: "up" }] } as unknown as Bootstrap,
  disabled: false, active: false, stopping: false, approvalMode: "ask", onApprovalChange: nothing, onSend: nothing, onStop: nothing, ...more,
});
const labelled = (all: AnyElement[], label: string): AnyElement | undefined => all.find((element) => element.props["aria-label"] === label);
const clean = (html: string): string => html.replaceAll("<!-- -->", "");

test("the pick stands above the text with a short name and its line; all else that is sent is one click away", () => {
  const html = clean(renderToString(<Composer {...props({ picked: { ...PICK, name: "Save button", text: "Save now or later" } })} />));
  const short = html.slice(html.indexOf("Picked element"), html.indexOf("<details"));
  assert.ok(short.includes(">Save button<") && short.includes("src/App.tsx:12") && !short.includes("Save now"), short);
  assert.doesNotMatch(html, /<details[^>]*open/);
  assert.ok(html.indexOf("Picked element") < html.indexOf("<textarea"));
  for (const part of ["&lt;button&gt;", "Text: Save now or later", "src/App.tsx:12", "&lt;button onClick={save}&gt;Save&lt;/button&gt;", "in Card · #root &gt; button"]) {
    assert.ok(html.includes(part), part);
  }
  assert.doesNotMatch(clean(renderToString(<Composer {...props()} />)), /Picked element/);
});

test("a pick never sends itself: it needs a text and Send, and it can be removed", () => {
  const sent: unknown[][] = [];
  const onSend = (...parts: unknown[]): void => void sent.push(parts);
  let removed = 0;
  const after = probe(Composer, props({ picked: PICK, onSend }), (all) => call(labelled(all, "Send"), "onClick"));
  assert.equal(sent.length, 0);
  assert.ok(after.includes(PICK_TEXT_NEEDED));
  probe(Composer, props({ picked: PICK, onSend, onRemovePick: () => void (removed += 1) }), (all) => {
    const card = all.find((element) => element.props["picked"] === PICK);
    call(card, "onRemove");
  });
  assert.equal(removed, 1);
  assert.equal(sent.length, 0);
  probe(Composer, props({ picked: PICK, onSend, initialText: "Make it red" }), (all) => call(labelled(all, "Send"), "onClick"));
  assert.deepEqual(sent, [["Make it red", "main"]]);
});

test("the pick stays with its message, sent and stored", () => {
  const session = {
    id: "s", kind: "code", messages: [
      { seq: 1, role: "user", content: "Make it red", html: "", tool_calls: [], tool_call_id: "", cwd: "", picked: { ...PICK } },
      { seq: 2, role: "assistant", content: "Done", html: "<p>Done</p>", tool_calls: [], tool_call_id: "", cwd: "" },
    ], actions: [], file_changes: [], turns: [],
  } as unknown as SessionDetail;
  assert.deepEqual(buildConversation({ session, live: undefined, turnActive: false, now: 0 }).map((turn) => [turn.userText, turn.picked]), [["Make it red", PICK]]);
  const live = setOptimisticUser(createLiveState(), "And blue", [], PICK);
  const turns = buildConversation({ session, live, turnActive: true, now: 0 });
  assert.deepEqual(turns.at(-1)?.picked, PICK);
});

test("the bar shows the app only while it runs at an address", () => {
  const bar = (app: AppInfo, shown = false): string => clean(renderToString(<AppBar app={app} onOutput={nothing} onStop={async () => undefined} onShow={nothing} shown={shown} />));
  assert.match(bar(APP), />Show app</);
  assert.match(bar(APP, true), /aria-pressed="true"[^>]*>Hide app</);
  assert.doesNotMatch(bar({ ...APP, state: "ended", url: "" }), /Show app/);
  assert.doesNotMatch(clean(renderToString(<AppBar app={APP} onOutput={nothing} onStop={async () => undefined} />)), /Show app/);
});

test("a line that changed is said in plain words, without the name of the request", () => {
  const text = "The picked line changed, or its file is gone. Pick the element again.";
  assert.equal(describeApiError(new ApiError("pick_changed", text, 409, "POST", "/api/turns")), text);
});

test("without an address there is no frame and nothing to pick", () => {
  const html = clean(renderToString(<AppView app={APP} hidden={false} alone={false} show={never} find={never} onPicked={nothing} onClose={nothing} />));
  assert.doesNotMatch(html, /<iframe/);
  assert.match(html, /<button[^>]*app-view__pick[^>]*disabled=""/);
  assert.match(clean(renderToString(<AppView app={APP} hidden alone show={never} find={never} onPicked={nothing} onClose={nothing} />)), /<aside[^>]*hidden=""/);
});

test("a click on a name around the element picks that one", () => {
  const chosen: number[] = [];
  const levels = { names: ["Dashboard", "Views", "Sidebar"], up: 0, onChoose: (up: number) => void chosen.push(up) };
  const html = probe(PickCard, { picked: PICK, levels, onRemove: nothing }, (all) => {
    const buttons = all.filter((element) => element.type === "button" && element.props["aria-pressed"] !== undefined);
    assert.deepEqual(buttons.map((element) => [element.props["children"], element.props["aria-pressed"]]), [["Sidebar", false], ["Views", false], ["Dashboard", true]]);
    call(buttons[0], "onClick");
  });
  assert.deepEqual(chosen, [2]);
  assert.ok(html.indexOf(">Sidebar<") < html.indexOf(">Views<"));
  assert.doesNotMatch(clean(renderToString(<PickCard picked={PICK} />)), /pick-card__levels/, "a sent pick stays as it is");
});

test("nothing lies over the app but the glass of pick mode, and one click ends that", () => {
  const source = readFileSync("src/components/AppView.tsx", "utf8");
  assert.doesNotMatch(source, /sheet"/);
  // Every layer of the stage comes from here: the box that was picked lets clicks through.
  const stage = source.slice(source.indexOf("onLoad={loaded}"));
  assert.deepEqual([...stage.matchAll(/\{(.*) \? \(\n\s+<(?:div className="|>)/g)].map((match) => match[1]), ["shown !== null && !picking", "picking", "box !== null"]);
  assert.match(source, /onPointerUp=[\s\S]{0,300}stopPicking\(\);\s+void take\(/, "it ends before the app is asked");
  const css = readFileSync("src/styles/appview.css", "utf8");
  assert.match(css, /\.app-view__shown \{\s*pointer-events: none;/);
  assert.match(css, /\.app-view__stage--picking \.app-view__frame \{\s*outline: 3px solid var\(--accent\);/);
  assert.match(source, /Pick mode is on\. Click one element\. Esc ends it\./);
});

test("the frame is closed, and its border is never left out", () => {
  const source = readFileSync("src/components/AppView.tsx", "utf8");
  assert.equal(source.match(/<iframe/g)?.length, 1);
  assert.match(source, /sandbox="allow-scripts allow-same-origin allow-forms"\n/);
  assert.match(source, /referrerPolicy="no-referrer"/);
  assert.match(source, /event\.isTrusted/);
  assert.match(source, /guardFocus\(\(\) => frame\.current\)/);
  const css = readFileSync("src/styles/appview.css", "utf8");
  assert.match(css, /body:has\(\.resize-handle:active\) \.app-view__frame \{\s*pointer-events: none;/);
  assert.match(css, /\.app-view__frame \{[^}]*border: 2px solid var\(--accent\);/);
  assert.equal(css.match(/border: (0|none)/g)?.length, 2, "only the two buttons of the card have no border");
});
