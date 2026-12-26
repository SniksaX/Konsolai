// Auto in the chat: the question about the plan, the plan after its answer, the
// question about an app, its step, and the bar of a running app.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import type { AppInfo } from "../src/apps";
import { AppBar, AppOutputDialog } from "../src/components/AppBar";
import { ChatView } from "../src/components/ChatView";
import { EndLine } from "../src/components/EndLine";
import { QuestionCard, ReviewAnswers } from "../src/components/QuestionCards";
import { ShownPlanLine } from "../src/components/ShownPlan";
import { call, elementsOf, probe } from "./probe";
import type { Question, SessionDetail } from "../src/types";

const nothing = (): void => undefined;
const plain = (element: React.ReactElement): string => renderToString(element).replaceAll("<!-- -->", "");
const read = (html: string): string => html.replace(/<[^>]*>/g, " ").replaceAll("&quot;", '"').replace(/\s+/g, " ").replace(/ ([.,])/g, "$1").trim();
const buttons = (html: string): string[] => [...html.matchAll(/<button[^>]*>(.*?)<\/button>/gs)].map((match) => read(match[1] ?? ""));

const PLAN = {
  title: "To-do app",
  steps: [{ what: "Server with login", how: "Express and SQLite" }, { what: "Tests", how: "" }],
  why: "One server is enough",
  needs_network: true,
  because: "this is a new project",
};
const CHOICES = [{ label: "Build it", decision: "approve" }, { label: "Change something", decision: "change" }, { label: "Stop", decision: "reject" }];
const ask = (more: object = {}): Question => ({ question_id: "q1", kind: "show_plan", title: "Build it like this?", detail: "1. Server with login", choices: CHOICES, plan: PLAN, ...more }) as unknown as Question;
const card = (question: Question): string => plain(React.createElement(QuestionCard, { question, plan: null, answering: false, onAnswer: nothing, onCancel: nothing }));

test("Build it like this?: the steps with what and how, why it asks, the network, and three answers", () => {
  const html = card(ask());
  const text = read(html);
  assert.match(text, /^Build it like this\? Auto asks because this is a new project Server with login Express and SQLite Tests One server is enough\. It needs packages from the network, and asks before it gets them\./);
  assert.match(html, /<ol class="plan-steps"[^>]*>(<li>.*?<\/li>){2}<\/ol>/s);
  assert.deepEqual(buttons(html), ["Stop", "Change something", "Build it"]);
  assert.equal(html.match(/button--primary/g)?.length, 1);
  assert.doesNotMatch(card(ask({ plan: { ...PLAN, because: "" } })), /card__side/);
  assert.match(read(card(ask({ plan: undefined }))), /1\. Server with login/, "without a readable plan its text is shown");
});

test("Build it answers, and Change something opens the field first", () => {
  const seen: unknown[] = [];
  const change = { typing: false, draft: "", setDraft: nothing, show: (on: boolean) => seen.push(["show", on]), form: { current: null } };
  const head = { title: "", tone: "ask" as const, buttons: [{ decision: "change" as const, label: "Change something", main: false }, { decision: "approve" as const, label: "Build it", main: true }] };
  const answers = ReviewAnswers({ head, change, answering: false, onAnswer: (decision) => seen.push(decision) });
  for (const button of answers.props.buttons as { onClick: () => void }[]) {
    button.onClick();
  }
  assert.deepEqual(seen, [["show", true], "approve"]);
});

test("Start this app on your machine?: the command in full, the folder, the port and what it replaces", () => {
  const app = { command: "npm run dev -- --port 3000", folder: "web", port: 3000, replaces: "npm run old" };
  const question = ask({ kind: "start_app", title: "Start this app on your machine?", plan: undefined, app, choices: [{ label: "Start it", decision: "approve" }, { label: "Do not start", decision: "reject" }] });
  const html = card(question);
  assert.match(html, /class="card card--question card--warn/);
  assert.match(html, /<pre class="card__command">npm run dev -- --port 3000<\/pre>/);
  assert.match(read(html), /It runs in web, on port 3000, outside the sandbox and with your access to files and the network\. It keeps running until you stop it or Konsolai ends\. It takes the place of the app that runs now: npm run old/);
  assert.deepEqual(buttons(html), ["Do not start", "Start it"]);
  assert.match(html, /button--primary[^>]*>Start it</);
  const root = read(card({ ...question, app: { command: "make run", folder: ".", port: 0, replaces: "" } } as Question));
  assert.match(root, /It runs in the folder of the project, outside/);
  assert.doesNotMatch(root, /port|takes the place/);
});

const BOOTSTRAP = {
  version: "v1", app: "test", cwd: "/w/shop", history: "saved", approval: "ask", models: [{ name: "main", model: "m", remote: false, status: "online" }],
  capabilities: { web: true, trajectory: true, commands: true, files: true },
};
const message = (seq: number, role: string, content: string, more: object = {}): object => ({ seq, role, content, html: null, tool_calls: null, tool_call_id: null, cwd: null, ...more });
const planCall = message(2, "assistant", "", { tool_calls: [{ id: "c1", type: "function", function: { name: "show_plan", arguments: JSON.stringify(PLAN) } }] });
const planAction = (decision: string, output = ""): object => ({ seq: 3, tool: "show_plan", target: "", call_id: "c1", decision, output, is_error: false, duration_ms: 0 });
const chat = (session: object, more: object = {}): string =>
  plain(React.createElement(ChatView, {
    bootstrap: BOOTSTRAP, session: { id: "s1", title: "t", status: "finished", created_at: "", updated_at: "", file_changes: [], turns: [], ...session } as unknown as SessionDetail,
    loading: false, activity: [], plan: null, question: null, streamText: "", busyLabel: null, stats: null, notices: [], turnActive: false, history: "saved",
    onSend: nothing, onStop: nothing, onAnswer: nothing, onRegenerate: nothing, ...more,
  } as never));

test("after Build it the plan is one quiet line, which opens it", () => {
  const html = chat({ messages: [message(1, "user", "Build it"), planCall, message(9, "assistant", "Done.")], actions: [planAction("approved")] });
  assert.match(read(html), /Plan approved To-do app Show/);
  assert.doesNotMatch(html, /Server with login|Not built/);
  const shown = { id: "c1", plan: PLAN, answer: "approved" as const, text: "" };
  const open = probe(ShownPlanLine, { shown }, (all) => call(all.find((element) => element.type === "button"), "onClick"));
  assert.match(open, /aria-expanded="true"/);
  assert.match(read(open), /Server with login Express and SQLite/);
  assert.match(read(plain(React.createElement(ShownPlanLine, { shown: { ...shown, answer: "changed", text: "use Go" } }))), /You asked for another plan use Go/);
});

test("after Stop the plan stays open without buttons, until another turn comes", () => {
  const messages = [message(1, "user", "Build it"), planCall];
  const actions = [planAction("rejected", "The user stopped the turn at this plan.")];
  const turns = [{ user_seq: 1, flow: { flow: "auto", outcome: "stopped" } }];
  const html = chat({ messages, actions, turns });
  const block = /<section class="plan plan--stopped".*?<\/section>/s.exec(html)?.[0] ?? "";
  assert.match(read(block), /^To-do app Server with login Express and SQLite Tests .* Not built\. Write "continue" to see this plan again\.$/);
  assert.doesNotMatch(block, /<button/);
  assert.doesNotMatch(html, /Nothing was kept|Stopped before it was done|Summary generated/);
  const later = chat({ messages: [...messages, message(10, "user", "continue"), message(11, "assistant", "Fine.")], actions, turns });
  assert.doesNotMatch(later, /plan--stopped/);
  assert.match(read(later), /Plan not built To-do app/);
});

test("the step of a started app: its command, and on your machine in the color of a warning", () => {
  const start = (more: object = {}): object => ({ seq: 2, tool: "start_app", target: "npm run dev", display: "npm run dev", kind: "shell", decision: "approved", is_error: false, duration_ms: 900, output: "", place: "host", ...more });
  const messages = [message(1, "user", "Start it on port 3000."), message(9, "assistant", "")];
  const html = chat({ messages, actions: [start()] });
  assert.match(html, /<span class="work-row__verb"[^>]*>Start the app<\/span><code class="work-row__target">npm run dev<\/code>/);
  assert.match(html, /<span class="work-row__place">on your machine<\/span>/);
  assert.doesNotMatch(html, /1 step/, "the line over one start would say it twice");
  const refused = chat({ messages, actions: [start({ decision: "rejected", is_error: true, output: "the user said no", place: undefined })] });
  assert.doesNotMatch(refused, /work-row__place/);
});

test("Start it stands beside Undo and Commit, and names the command", () => {
  const asked: string[] = [];
  const end = { kind: "kept" as const, text: "Kept in your project", commit: true, undo: true, start: { command: "npm run dev", port: 3000 } };
  const props = { end, onUndo: nothing, onCommit: nothing, onStart: () => asked.push("start") };
  const html = plain(React.createElement(EndLine, props));
  assert.deepEqual(buttons(html), ["Undo", "Start it", "Commit"]);
  assert.match(html, /title="npm run dev"/);
  call(elementsOf(EndLine(props)).find((element) => element.props["children"] === "Start it"), "onClick");
  assert.deepEqual(asked, ["start"]);
  assert.doesNotMatch(plain(React.createElement(EndLine, { end })), /Start it/);
});

const APP: AppInfo = { id: "a1", sessionId: "s1", project: "/w/shop", command: "npm run dev", url: "http://localhost:3000", state: "running", exitCode: null, reason: "" };
const bar = (more: Partial<AppInfo> = {}): string => plain(React.createElement(AppBar, { app: { ...APP, ...more }, onOutput: nothing, onStop: () => Promise.resolve() }));

test("the bar of the app: a link only on this machine, and each state", () => {
  assert.equal(read(bar()), "Your app runs at localhost:3000 Show output Stop");
  assert.match(bar(), /<a class="app-bar__link" href="http:\/\/localhost:3000" target="_blank" rel="noopener">/);
  assert.doesNotMatch(bar({ url: "http://example.test:3000" }), /<a /);
  assert.equal(read(bar({ state: "starting", url: "" })), "Your app is starting Show output Stop");
  assert.equal(read(bar({ url: "" })), "Your app runs, but its address is not known Show output Stop");
  assert.equal(read(bar({ state: "ended", exitCode: 1 })), "Your app ended with exit code 1 Show output Close");
});

test("an app that the memory limit stopped can start again", () => {
  const app: AppInfo = { ...APP, url: "", state: "ended", exitCode: 137, reason: "Stopped at 7.0 GB of memory after 48 s. Your computer was protected." };
  const text = "Your app was stopped at 7.0 GB of memory after 48 s. Your computer was protected.";
  let asked = 0;
  const props = { app, onOutput: nothing, onStop: () => Promise.resolve(), onAgain: () => { asked += 1; } };
  assert.equal(read(plain(React.createElement(AppBar, props))), `${text} Start again Show output Close`);
  probe(AppBar, props, (all) => call(all.find((element) => element.props["children"] === "Start again"), "onClick"));
  assert.equal(asked, 1);
  assert.equal(read(bar(app)), `${text} Show output Close`, "not while a turn runs");
  assert.doesNotMatch(plain(React.createElement(AppBar, { ...props, app: { ...app, reason: "" } })), /Start again/);
});

test("Show output and Stop call the page, and the output opens in a dialog", () => {
  const asked: string[] = [];
  probe(AppBar, { app: APP, onOutput: () => asked.push("output"), onStop: () => { asked.push("stop"); return Promise.resolve(); } }, (all) => {
    for (const button of all.filter((element) => element.type === "button")) {
      call(button, "onClick");
    }
  });
  assert.deepEqual(asked, ["output", "stop"]);
  const dialog = plain(React.createElement(AppOutputDialog, { command: "npm run dev", alive: true, load: () => new Promise(() => undefined), onClose: nothing }));
  assert.match(dialog, /role="dialog"/);
  assert.equal(read(dialog), "Output of your app npm run dev");
});
