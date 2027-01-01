// The message box in each state of the pictures, and what its parts do.
import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { Composer } from "../src/components/Composer";
import { MenuButton } from "../src/components/Menu";
import type { Bootstrap, ModelInfo } from "../src/types";
import { call, probe } from "./probe";
import type { AnyElement } from "./probe";

type Props = Parameters<typeof Composer>[0];

const nothing = (): void => undefined;

const MODELS: readonly ModelInfo[] = [
  { name: "main", model: "deepseek-flash", remote: true, status: "up" },
  { name: "local", model: "qwen3-coder-30b", remote: false, status: "offline" },
];

function props(more: Partial<Props> = {}): Props {
  return {
    bootstrap: { models: MODELS } as unknown as Bootstrap,
    disabled: false,
    active: false,
    stopping: false,
    approvalMode: "ask",
    onApprovalChange: nothing,
    effort: "medium",
    onEffortChange: nothing,
    flow: "try_first",
    onFlowChange: nothing,
    onSend: nothing,
    onStop: nothing,
    ...more,
  };
}

function render(more: Partial<Props> = {}): string {
  return renderToString(<Composer {...props(more)} />).replaceAll("<!-- -->", "");
}

/** The buttons of the row in their order, by what a screen reader says. */
function row(html: string): string[] {
  const tools = html.slice(html.indexOf('class="composer__tools"'));
  return [...tools.matchAll(/<(?:button|span)[^>]*aria-label="([^"]*)"/g)].map((match) => match[1] ?? "");
}

const menuOf = (elements: AnyElement[], label: string): AnyElement | undefined =>
  elements.find((element) => element.type === MenuButton && element.props["label"] === label);
const boxOf = (elements: AnyElement[]): AnyElement | undefined => elements.find((element) => element.type === "textarea");
const sendOf = (elements: AnyElement[]): AnyElement | undefined => elements.find((element) => element.props["aria-label"] === "Send");

const FOLDERS = [
  { name: "slug-demo", path: "/work/slug-demo" },
  { name: "todo-app", path: "/work/todo-app" },
];

function folder(more: Partial<NonNullable<Props["folder"]>> = {}): NonNullable<Props["folder"]> {
  return { current: null, recent: FOLDERS, onPick: nothing, onBrowse: nothing, ...more };
}

test("the box after a turn: flow, effort, context, model, Send, and no native select", () => {
  const html = render({ context: { used: 7_800, window: 128_000 } });
  assert.deepEqual(row(html), ["Add a picture", "How it works: Try first", "Effort: Medium effort", "6 percent of the context is used", "Model: deepseek-flash, remote", "Send"]);
  assert.match(html, /placeholder="Ask a follow-up"/);
  assert.match(html, />6%</);
  assert.doesNotMatch(html, /<select|composer-line|status-dot|style=/);
});

test("the context is only there when it is known", () => {
  assert.doesNotMatch(render(), /of the context|composer__context/);
  assert.doesNotMatch(render({ context: null }), /composer__context/);
});

test("the box while a turn runs: Stop, and a text that is true", () => {
  const html = render({ active: true, disabled: true });
  assert.equal(row(html).at(-1), "Stop");
  assert.doesNotMatch(html, /aria-label="Send"/);
  assert.match(html, /placeholder="You can write again when this turn ends"/);
  assert.match(html, /<textarea[^>]*disabled=""/);
  assert.match(html, /<button[^>]*disabled=""[^>]*>(?:(?!<\/button>).)*Medium effort/);
  // The flow counts from the next turn, so it can be changed now.
  assert.doesNotMatch(/<button[^>]*aria-label="How it works[^>]*>/.exec(html)?.[0] ?? "", /disabled/);
  // A box that can send while a turn runs says what the text is for.
  assert.match(render({ active: true }), /placeholder="Add something for the next step"/);
  const stopping = render({ active: true, disabled: true, stopping: true });
  assert.match(stopping, /<button[^>]*aria-label="Stopping…"[^>]*disabled=""[^>]*aria-busy="true"/);
});

test("without a sandbox one line stands above the box, and the flow is Plan first", () => {
  const html = render({ noSandbox: "no sandbox" });
  const line = "No sandbox. Commands run on your machine. Unless you skip the questions, nothing changes without your yes, to the plan or to the command.";
  assert.equal(html.split(line).length, 2, "once");
  assert.ok(html.indexOf(line) < html.indexOf("<textarea"));
  assert.match(html, /<p class="composer-line" role="status">/);
  assert.doesNotMatch(html, /To fix it/);
  const why = render({ noSandbox: "no sandbox", sandboxWhy: "bubblewrap is not installed", sandboxFix: "install it" });
  assert.match(why, /No sandbox: bubblewrap is not installed\. [\s\S]*To fix it: (<!-- -->)?install it</);
  assert.doesNotMatch(render({ noSandbox: "", sandboxWhy: "x", sandboxFix: "y" }), /To fix it/);
  assert.equal(row(html)[1], "How it works: Plan first");
  assert.match(render({ noSandbox: "container, no inner sandbox" }), /composer-line[\s\S]*inside this container/);
});

/** openMenu renders the content of one menu of the box. */
function openMenu(label: string, more: Partial<Props> = {}): string {
  let html = "";
  probe(Composer, props(more), (all) => {
    const menu = menuOf(all, label);
    assert.ok(menu !== undefined, `the menu ${label} is there`);
    html = renderToString(React.cloneElement(menu, { open: true })).replaceAll("<!-- -->", "");
  });
  return html;
}

/** items are the entries of an open menu: name, line, on. */
function items(html: string): [string, string, boolean][] {
  return (html.match(/<button[^>]*role="menuitem[\s\S]*?<\/button>/g) ?? []).map((item) => [
    /menu__name">([^<]*)</.exec(item)?.[1] ?? "",
    /menu__note">([^<]*)</.exec(item)?.[1] ?? "",
    item.includes('aria-checked="true"'),
  ]);
}

test("the flow menu has three ways and the switch for the ordinary questions", () => {
  assert.deepEqual(items(openMenu("How it works")), [
    ["Auto", "Starts at once. Shows a plan first when the job is big or unclear.", false],
    ["Try first", "Never stops for a plan. Asks once, at the end.", true],
    ["Plan first", "Always shows the plan before it changes a file.", false],
    ["Skip the ordinary questions", "Files that run code still ask. With the sandbox, the network and your machine do too.", false],
  ]);
  const skips = openMenu("How it works", { approvalMode: "all_safe" });
  assert.equal(items(skips)[3]?.[2], true);
  assert.match(skips, /aria-label="How it works: Try first, ordinary questions are skipped"/);
  // The questions of a running turn do not change under it.
  assert.match(openMenu("How it works", { active: true, disabled: true }), /role="menuitemcheckbox"[^>]*aria-disabled="true"/);
});

test("the effort menu and the model menu say what each choice means", () => {
  assert.deepEqual(items(openMenu("Effort")), [
    ["Low", "No thinking, fewer steps.", false],
    ["Medium", "The normal way.", true],
    ["Max", "Thinks longer, twice the steps.", false],
  ]);
  assert.deepEqual(items(openMenu("Model")), [
    ["deepseek-flash", "Remote.", true],
    ["qwen3-coder-30b", "On this machine. Offline.", false],
  ]);
  assert.doesNotMatch(render({ onEffortChange: undefined } as never), /Effort/);
});

test("a model that is not up has a dot in the button, and its name says so", () => {
  const html = render({ chosen: "local" });
  assert.match(html, /aria-label="Model: qwen3-coder-30b, this machine, offline"/);
  assert.match(html, /status-dot status-dot--offline/);
  assert.doesNotMatch(render(), /status-dot/);
  assert.match(render({ models: [] }), /aria-label="Model: No model"[^>]*disabled=""/);
});

test("the box says next to the name where the model runs", () => {
  assert.match(render(), /menu-button__text">deepseek-flash<\/span><span class="menu-button__tail">remote</);
  assert.match(render({ chosen: "local" }), /menu-button__text">qwen3-coder-30b<\/span><span class="menu-button__tail">this machine</);
});

test("a chosen model that is gone stops the box; only the user takes another one", () => {
  const models: ModelInfo[] = [{ name: "main", entry: "big", model: "deepseek-flash", remote: true, status: "up" }];
  const picked: string[] = [];
  const sent: string[] = [];
  const more: Partial<Props> = { models, chosen: "entry:old", initialText: "hello", onChoose: (model) => picked.push(model), onSend: (_text, model) => sent.push(model) };
  const html = render(more);
  assert.match(html, /menu-button__button--warn[^>]*aria-label="Model: old, not in the settings"/);
  assert.match(html, /old is not in the settings any more/);
  assert.match(html, /<button[^>]*aria-label="Send"[^>]*disabled=""/);
  probe(Composer, props(more), (all) => {
    call(all.find((element) => element.type === "button" && element.props["children"] !== undefined && String(element.props["children"]).startsWith("Use ")), "onClick");
  });
  assert.deepEqual(picked, ["entry:big"]);
  probe(Composer, props({ ...more, chosen: "entry:big" }), (all) => call(sendOf(all), "onClick"));
  assert.deepEqual(sent, ["entry:big"], "the entry goes to the server, not the label");
});

test("the menus change the flow, the questions, the effort and the model", () => {
  const asked: unknown[] = [];
  const pick = (label: string, value: string, more: Partial<Props> = {}): string =>
    probe(
      Composer,
      props({
        onFlowChange: (flow) => asked.push(flow),
        onEffortChange: (effort) => asked.push(effort),
        onChoose: (model) => asked.push(model),
        ...more,
      }),
      (all) => call(menuOf(all, label), "onPick", value),
    );
  pick("How it works", "plan_first");
  pick("Effort", "max");
  assert.match(pick("Model", "local"), /aria-label="Model: qwen3-coder-30b, this machine, offline"/);
  assert.deepEqual(asked, ["plan_first", "max", "local"]);
  pick("How it works", "plan_first", { flowSaving: true });
  assert.equal(asked.length, 3, "one save at a time");
  for (const mode of ["ask", "all_safe"] as const) {
    probe(Composer, props({ approvalMode: mode, onApprovalChange: (next) => asked.push(next) }), (all) => {
      const more = menuOf(all, "How it works")?.props["children"] as readonly AnyElement[];
      call(more.at(-1), "onChange", mode === "ask");
    });
  }
  assert.deepEqual(asked.slice(3), ["all_safe", "ask"]);
});

test("Sub-agents: one row below the flows, with Auto, Offer always and Off", () => {
  const picked: string[] = [];
  const more = { subAgents: "auto", onSubAgentsChange: (mode: string) => picked.push(mode) } as Partial<Props>;
  const html = openMenu("How it works", more);
  assert.ok(html.indexOf("Plan first") < html.indexOf(">Sub-agents<") && html.indexOf(">Sub-agents<") < html.indexOf("Skip the ordinary questions"));
  assert.match(html, /role="group" aria-label="Sub-agents"/);
  assert.match(html, /aria-checked="true"[^>]*>Auto<.*aria-checked="false"[^>]*>Offer always<.*aria-checked="false"[^>]*>Off</);
  probe(Composer, props(more), (all) => {
    const row = (menuOf(all, "How it works")?.props["children"] as readonly AnyElement[])[0];
    call(row, "onPick", "off");
    const choices = row?.props["choices"] as readonly { value: string; name: string }[];
    call(row, "onPick", choices.find((choice) => choice.name === "Offer always")!.value);
  });
  assert.deepEqual(picked, ["off", "on"], "only the name changed, not the value");
  assert.match(openMenu("How it works", { ...more, effort: "low" }), /None with low effort\./);
  assert.doesNotMatch(openMenu("How it works"), /Sub-agents/, "an older server does not say the setting");
  assert.doesNotMatch(render({ ...more, chat: true }), /How it works|Sub-agents/);
});

test("the switch stays when the server does not say the flow", () => {
  for (const html of [render({ flow: null }), render({ onFlowChange: undefined } as never)]) {
    assert.match(html, /aria-label="Ordinary questions: Ask"/);
    assert.doesNotMatch(html, /How it works/);
  }
  assert.deepEqual(items(openMenu("Ordinary questions", { flow: null, approvalMode: "all_safe" })).map((item) => [item[0], item[2]]), [["Skip the ordinary questions", true]]);
});

test("on Home the folder is the first menu: the recent ones, then another folder", () => {
  const html = render({ folder: folder({ current: FOLDERS[0]! }) });
  assert.equal(row(html)[1], "Folder: slug-demo");
  assert.match(html, /placeholder="Describe it, or paste a screenshot"/);
  assert.deepEqual(items(openMenu("Folder", { folder: folder({ current: FOLDERS[0]! }) })), [
    ["slug-demo", "/work/slug-demo", true],
    ["todo-app", "/work/todo-app", false],
    ["Open another folder", "Any folder on this machine.", false],
  ]);
  assert.doesNotMatch(render(), /Folder:/, "a session has its folder in the header");
});

test("without a folder the button asks for one, in the accent color, and one can type", () => {
  const html = render({ folder: folder() });
  assert.match(html, /<button[^>]*menu-button__button--accent[^>]*aria-label="Folder: Choose a folder"/);
  assert.doesNotMatch(/<textarea[^>]*>/.exec(html)?.[0] ?? "", /disabled/);
});

test("Send without a folder opens the folder menu and keeps the text", () => {
  const sent: string[] = [];
  const steps: ((all: AnyElement[]) => void)[] = [
    (all) => call(sendOf(all), "onClick"),
    (all) => call(boxOf(all), "onKeyDown", { key: "Enter", shiftKey: false, nativeEvent: {}, preventDefault: nothing }),
  ];
  for (const step of steps) {
    const html = probe(Composer, props({ folder: folder(), initialText: "Fix the test", onSend: (text) => sent.push(text) }), step);
    assert.match(html, /role="menu" aria-label="Folder"/);
    assert.match(html, /<textarea[^>]*>Fix the test<\/textarea>/);
  }
  assert.deepEqual(sent, []);
});

test("the folder menu gives the path, or opens the picker", () => {
  const picked: string[] = [];
  let browsed = 0;
  const own = folder({ onPick: (path) => picked.push(path), onBrowse: () => (browsed += 1) });
  probe(Composer, props({ folder: own }), (all) => call(menuOf(all, "Folder"), "onPick", "/work/todo-app"));
  assert.deepEqual([picked, browsed], [["/work/todo-app"], 0]);
  probe(Composer, props({ folder: own }), (all) => call(menuOf(all, "Folder"), "onPick", ""));
  assert.deepEqual([picked, browsed], [["/work/todo-app"], 1]);
});

test("Send gives the text and the model, and empties the box; an empty box sends nothing", () => {
  const sent: string[][] = [];
  const onSend = (text: string, model: string): void => void sent.push([text, model]);
  const html = probe(Composer, props({ initialText: " go on ", onSend, folder: folder({ current: FOLDERS[0]! }) }), (all) => call(sendOf(all), "onClick"));
  assert.deepEqual(sent, [["go on", "main"]]);
  assert.match(html, /<textarea[^>]*><\/textarea>/);
  probe(Composer, props({ initialText: "  ", onSend }), (all) => call(sendOf(all), "onClick"));
  probe(Composer, props({ initialText: "two", onSend }), (all) => call(boxOf(all), "onKeyDown", { key: "Enter", shiftKey: true, nativeEvent: {}, preventDefault: nothing }));
  // The Enter that ends a word of an input method.
  probe(Composer, props({ initialText: "two", onSend }), (all) => call(boxOf(all), "onKeyDown", { key: "Enter", shiftKey: false, nativeEvent: { isComposing: true }, preventDefault: nothing }));
  assert.equal(sent.length, 1);
});

test("the box of a chat: no folder, no flow, no questions, no files", () => {
  const html = render({ chat: true, placeholder: "Ask anything. No folder needed." });
  assert.deepEqual(row(html), ["Add a picture", "Effort: Medium effort", "Model: deepseek-flash, remote", "Send"]);
  assert.match(html, /placeholder="Ask anything\. No folder needed\."/);
  assert.doesNotMatch(html, /@ for files/);
  // Without the flow of an older server the box would ask about ordinary questions.
  assert.doesNotMatch(render({ chat: true, flow: undefined } as never), /Ordinary questions/);
});
