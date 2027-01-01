// SSR of the steps of a turn in every state of the design: at work, a question
// in the middle, the folded line and the open list at the end, a failed check,
// kept, dropped, no sandbox, a step on the user's machine; and its agents, its
// plan and the line at its end.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { AgentCallStep, AgentStep } from "../src/components/AgentsSection";
import { EndLine } from "../src/components/EndLine";
import { TodoPanel } from "../src/components/TodoPanel";
import { TurnView, WorkCard } from "../src/components/TurnView";
import type { TurnViewProps, WorkCardProps } from "../src/components/TurnView";
import { buildConversation } from "../src/conversation";
import { beginTurn, reduceLive } from "../src/live";
import type { LiveState } from "../src/live";
import { todoView } from "../src/todo";
import { turnEnd } from "../src/turnEnd";
import type { SessionDetail } from "../src/types";
import { call, probe } from "./probe";
import type { AnyElement } from "./probe";

const T0 = Date.parse("2026-12-08T12:00:00Z");
const nothing = (): void => undefined;
type Fields = Record<string, unknown>;

/** What a reader sees: one line for each text. */
function words(html: string): string {
  return html
    .replace(/<!--.*?-->/g, "")
    .replace(/<[^>]*>/g, "\n")
    .replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&quot;/g, '"').replace(/&#x27;/g, "'").replace(/&amp;/g, "&")
    .replace(/\s*\n\s*/g, "\n")
    .trim();
}

function hasAll(html: string, wants: readonly string[]): void {
  const shown = words(html);
  for (const want of wants) {
    assert.ok(shown.includes(want), `missing: ${want}\nin: ${shown}`);
  }
}

function hasNone(html: string, wants: readonly string[]): void {
  const shown = words(html);
  for (const want of wants) {
    assert.equal(shown.includes(want), false, `must not be there: ${want}\nin: ${shown}`);
  }
}

const EMPTY = {
  id: "s1", title: "Add tests", cwd: "/w/shop", folder: "", status: "active", created_at: "", updated_at: "",
  messages: [], actions: [], file_changes: [], turns: [],
} as unknown as SessionDetail;

function turnProps(session: SessionDetail, live: LiveState | undefined, now: number, more: Partial<TurnViewProps> = {}): TurnViewProps {
  const turns = buildConversation({ session, ...(live !== undefined ? { live } : {}), turnActive: live?.turn !== null && live !== undefined, now });
  const turn = turns[turns.length - 1];
  assert.ok(turn !== undefined);
  return {
    turn, index: 0, agents: live?.agents ?? [], hasOlder: false, approvalMode: "ask", regenerating: false, regenerateUnavailable: false,
    onRegenerate: nothing, copyValue: nothing, liveTurnCards: null, storedLeading: () => null, workNotes: [], linkProps: {},
    end: turn.running ? null : turnEnd({ flow: turn.flow, changes: turn.files.length, onMachine: turn.onMachine }),
    onUndo: nothing, onCommit: nothing,
    ...more,
  };
}

const render = (props: TurnViewProps): string => renderToString(<TurnView {...props} />).replaceAll("<!-- -->", "");

/** The same turn with its steps opened by a click. */
const opened = (props: TurnViewProps, noSandbox = false): string =>
  renderToString(<WorkCard view={props.turn.work} live={false} tryFirst={props.turn.tryFirst} noSandbox={noSandbox} defaultOpen />).replaceAll("<!-- -->", "");

let last = 0;
function feed(state: LiveState, frames: readonly (readonly [string, Fields])[], now: number): LiveState {
  return frames.reduce((current, [type, data]) => reduceLive(current, { id: String((last += 1)), type, data }, { now }), state);
}

const started = (id: string, tool: string, target: string, description: string): readonly [string, Fields] => [
  "tool_started",
  { id, tool, target, description, ...(tool === "run_shell" ? {} : { path: target }), started_at: new Date(T0 + 1000).toISOString() },
];
const finished = (id: string, more: Fields = {}): readonly [string, Fields] => ["tool_finished", { id, ok: true, duration_ns: 4_000_000, ...more }];

/** A turn at work, after the first steps of the pictures. */
function working(tryFirst = true): LiveState {
  const state = feed({ ...beginTurn("s1", T0), optimisticUser: "Add tests for slug.js" }, [
    ["turn_started", { session: "s1", intent: "act", model: "m", started_at: new Date(T0).toISOString() }],
    ["turn_flow", { try_first: tryFirst }],
  ], T0);
  return feed(state, [
    started("c1", "read_file", "slug.js", ""), finished("c1"),
    started("c2", "read_file", "package.json", ""), finished("c2"),
    started("c3", "read_file", "index.js", ""), finished("c3"),
    started("c4", "run_shell", "npm install --save-dev vitest", "Install vitest"), finished("c4", { exit_code: 0, place: "network" }),
    started("c5", "write_file", "slug.test.mjs", "Write the tests"), finished("c5", { added: 14, removed: 0 }),
  ], T0 + 1000);
}

interface Stored {
  readonly place?: string | undefined;
  readonly flow?: Fields;
  readonly failed?: boolean;
}

/** The same turn after its end, as the server stores it. */
function stored({ place = "sealed", flow = { flow: "try_first", outcome: "kept", kept: 2, steps: 9 }, failed = false }: Stored = {}): SessionDetail {
  const row = (seq: number, tool: string, target: string, description: string, more: Fields = {}): Fields => ({
    seq, tool, kind: "k", decision: "allow", is_error: false, duration_ms: 4, output: "", command: target, target, description, call_id: `c${seq}`,
    started_at: new Date(T0).toISOString(), ...(tool === "run_shell" ? { exit_code: 0, ...(place === "" ? {} : { place }) } : { path: target }), ...more,
  });
  return {
    ...EMPTY,
    messages: [
      { seq: 1, role: "user", content: "Add tests for slug.js", html: null },
      { seq: 7, role: "assistant", content: "Two tests fail: the change hits only the first space.", html: null },
      { seq: 20, role: "assistant", content: "Added vitest and wrote 3 tests.", html: "<p>Added vitest and wrote 3 tests.</p>" },
    ],
    actions: [
      row(2, "read_file", "slug.js", ""), row(3, "read_file", "package.json", ""),
      row(4, "run_shell", "npm install --save-dev vitest", "Install vitest", place === "sealed" ? { place: "network" } : {}),
      row(5, "write_file", "slug.test.mjs", "Write the tests", { added: 14, removed: 0 }),
      row(6, "run_shell", "npm run test", "Run the tests", { exit_code: 1, is_error: true, output: "2 failed" }),
      row(8, "edit_file", "slug.js", "Fix slug.js", { added: 1, removed: 1 }),
      row(9, "run_shell", "npm run test", "Run the tests", failed ? { exit_code: 1, is_error: true, output: "1 failed" } : { output: "3 passed" }),
    ],
    file_changes: [
      { seq: 5, path: "slug.test.mjs", existed: false, before_hash: null, after_hash: "a", added: 20, removed: 0, diff: "@@ -0,0 +1 @@\n+one\n", is_new: true, is_deleted: false },
      { seq: 8, path: "slug.js", existed: true, before_hash: "a", after_hash: "b", added: 1, removed: 1, diff: "@@ -1 +1 @@\n-old\n+new\n", is_new: false, is_deleted: false },
    ],
    turns: [{ turn: 1, user_seq: 1, started_at: new Date(T0).toISOString(), duration_ms: 14_000, flow }],
  } as unknown as SessionDetail;
}

test("01 at work: the steps are listed, the running one says what it does, nothing can be folded", () => {
  const live = feed(working(), [started("c6", "run_shell", "npm run test", "Run the tests")], T0 + 2000);
  const html = render(turnProps(EMPTY, live, T0 + 9000));
  hasAll(html, ["Add tests for slug.js", "Working in a sealed copy", "9 s", "Read 3 files", "Install vitest", "network", "Write the tests", "slug.test.mjs", "+14", "Run the tests"]);
  hasNone(html, ["0ms", "−0", "exit 0", "Copy answer", "Regenerate", "Commands", "Jump to error", "View trajectory", "tokens"]);
  assert.match(html, /glyph--run/);
  assert.match(html, /message--user/);
  assert.match(html, /<p class="work__header">/);
});

test("at work without a description the step has its verb, and between two steps the page says what goes on", () => {
  const running = feed(working(), [started("c6", "run_shell", "npm run test", "")], T0 + 2000);
  hasAll(render(turnProps(EMPTY, running, T0 + 2000)), ["Running\nnpm run test"]);
  const between = feed(working(), [["busy", { id: "agent-step", label: "thinking", on: true }]], T0 + 2000);
  const html = render(turnProps(EMPTY, between, T0 + 2000));
  hasAll(html, ["Thinking"]);
  assert.equal(html.match(/glyph--run/g)?.length, 1);
});

test("the line over the steps has the true words for each way to work", () => {
  hasAll(render(turnProps(EMPTY, working(false), T0 + 5000)), ["Working in your project"]);
  const bare = render(turnProps(EMPTY, { ...working(), tryFirst: null }, T0 + 5000, { noSandbox: true }));
  hasAll(bare, ["Working on your machine"]);
  hasNone(bare, ["sealed"]);
});

test("02 a question in the middle: the steps stay listed, and the step that waits is only in the question", () => {
  const asked = feed(working(), [
    started("c6", "run_shell", "npm publish", "Publish"),
    ["question", { question_id: "q", kind: "host_command", title: "Run it?", detail: "npm publish", choices: [{ label: "No", decision: "reject" }] }],
  ], T0 + 2000);
  const waiting: LiveState = { ...asked, activity: asked.activity.map((item) => (item.id === "c6" ? { ...item, status: "waiting" as const, reason: null } : item)) };
  const html = render(turnProps(EMPTY, waiting, T0 + 5000));
  hasAll(html, ["Working in a sealed copy", "Install vitest"]);
  hasNone(html, ["npm publish", "Thinking"]);
});

/** The turn at the question whether the changes stay. */
function reviewing(): LiveState {
  return feed(working(), [
    ["text_delta", { text: "Added vitest." }],
    ["question", { question_id: "k", kind: "keep_files", title: "Keep these changes?", detail: "slug.test.mjs", choices: [{ label: "Keep all", decision: "approve" }, { label: "Drop", decision: "reject" }], review: { files: [] } }],
  ], T0 + 14_000);
}

test("03 the question at the end: the steps are one line, and the time stands still", () => {
  const props = turnProps(EMPTY, reviewing(), T0 + 90_000);
  assert.equal(props.turn.reviewing, true);
  const html = render(props);
  hasAll(html, ["3 steps in a sealed copy", "14 s", "Added vitest."]);
  hasNone(html, ["Install vitest", "Working", "Kept"]);
  assert.doesNotMatch(html, /Copy answer/);
  assert.match(html, /<button type="button" class="work__header" aria-expanded="false">/);
});

test("a click opens the folded steps, and steps that the user opened stay open at the end", () => {
  const props = turnProps(EMPTY, reviewing(), T0 + 14_000);
  const card: WorkCardProps = { view: props.turn.work, live: false, tryFirst: true };
  const html = probe(WorkCard, card, (elements) => {
    call(elements.find((element) => element.props["aria-expanded"] === false), "onClick");
  });
  assert.match(html, /aria-expanded="true"/);
  hasAll(html, ["Install vitest"]);
  // At work the user opened the output of a step; then the turn ended.
  let live = true;
  const kept = probe((shown: WorkCardProps) => WorkCard({ ...shown, live }), card, (elements) => {
    call(elements.find((element) => element.props["onOpened"] !== undefined), "onOpened");
    live = false;
  });
  assert.match(kept, /aria-expanded="true"/);
  hasAll(kept, ["Install vitest"]);
});

test("04 the open steps: each with its own lines and its state, and what the model said between them", () => {
  const html = opened(turnProps(stored(), undefined, T0));
  hasAll(html, [
    "6 steps in a sealed copy", "14 s", "Read 2 files", "Install vitest\nnpm install --save-dev vitest", "network", "Write the tests\nslug.test.mjs", "+14",
    "Two tests fail: the change hits only the first space.", "exit 1", "Fix slug.js", "+1\n−1",
  ]);
  hasNone(html, ["exit 0", "4ms", "2 failed", "−0"]);
  assert.equal(html.match(/glyph--bad/g)?.length, 1);
  assert.match(html, /aria-label="Show the output of npm run test"/);
  assert.match(html, /aria-label="Show the diff of slug.js"/);
  assert.equal(html.includes("the diff of slug.test.mjs"), false, "that change is not this edit alone");
});

test("a click on a step opens its output, on an edit its diff, and on a group its steps", () => {
  const card: WorkCardProps = { view: turnProps(stored(), undefined, T0).turn.work, live: false, tryFirst: true, defaultOpen: true };
  const open = (label: string): string => {
    let html = "";
    const items: AnyElement[] = [];
    probe(WorkCard, card, (elements) => {
      items.push(...elements.filter((element) => element.props["onOpened"] !== undefined));
    });
    for (const item of items) {
      const shown = probe(item.type as (props: Record<string, unknown>) => React.ReactElement, item.props, (elements) => {
        const toggle = elements.find((element) => element.props["aria-label"] === label);
        if (toggle !== undefined) {
          call(toggle, "onClick");
        }
      });
      html = shown.includes('aria-expanded="true"') && html === "" ? shown : html;
    }
    return html;
  };
  hasAll(open("Show the output of npm run test"), ["2 failed"]);
  const diff = open("Show the diff of slug.js");
  assert.match(diff, /class="work-row__diff"/);
  hasAll(diff, ["old", "new"]);
  hasAll(open("Show: Read 2 files"), ["Read 2 files", "slug.js", "package.json"]);
});

test("05 a failed check: the fold line stays quiet, and the open list has both failed steps", () => {
  const props = turnProps(stored({ failed: true }), undefined, T0);
  const html = render(props);
  hasAll(html, ["6 steps in a sealed copy"]);
  hasNone(html, ["exit 1", "Jump to error"]);
  assert.equal(opened(props).match(/glyph--bad/g)?.length, 2);
});

test("a failed turn shows its reason and Retry", () => {
  const session = { ...stored({ flow: { flow: "try_first", outcome: "not finished" } }), status: "failed", last_reason: "The model did not answer" } as SessionDetail;
  const html = render(turnProps(session, undefined, T0, { onRetry: nothing, end: null }));
  hasAll(html, ["Turn failed", "The model did not answer", "Retry", "6 steps"]);
});

test("a failed turn whose model is not on the server offers the one that is", () => {
  const session = { ...stored({ flow: { flow: "try_first", outcome: "not finished" } }), status: "failed", last_reason: "The saved model is not on the server." } as SessionDetail;
  const use = { entry: "main", model: "org/model-large" };
  const asked: unknown[] = [];
  const props = turnProps(session, undefined, T0, { onRetry: nothing, end: null, useModel: use, onUseModel: (offer, text) => asked.push([offer, text]) });
  probe(TurnView, props, (elements) => {
    const button = elements.find((element) => element.type === "button" && element.props["children"] === "Use this model");
    assert.ok(button !== undefined);
    call(button, "onClick");
  });
  assert.deepEqual(asked[0], [use, props.turn.userText]);
  hasAll(render(props), ["Turn failed", "org/model-large", "Use this model", "Retry"]);
  hasNone(render({ ...props, useModel: null }), ["Use this model"]);
  hasNone(render(turnProps(stored(), undefined, T0, { useModel: use, onUseModel: nothing })), ["Use this model"]);
});

test("a turn whose connection dropped has one button, and it goes on from there", () => {
  const session = { ...stored({ flow: { flow: "try_first", outcome: "not finished" } }), status: "failed", last_reason: "The connection to the provider dropped and did not come back. The work so far stays." } as SessionDetail;
  const asked: unknown[] = [];
  const props = turnProps(session, undefined, T0, { onRetry: nothing, end: null, onGoOn: (text, worked) => asked.push([text, worked]) });
  probe(TurnView, props, (elements) => {
    const button = elements.find((element) => element.type === "button" && element.props["children"] === "Go on");
    assert.ok(button !== undefined);
    call(button, "onClick");
  });
  assert.deepEqual(asked, [[props.turn.userText, true]]);
  hasAll(render(props), ["Turn failed", "The connection to the provider dropped", "The work so far stays", "Go on"]);
  hasNone(render(props), ["Retry"]);
});

test("06 kept: the end says it with Undo, and the answer has only Copy and Regenerate", () => {
  const html = render(turnProps(stored(), undefined, T0));
  hasAll(html, ["6 steps in a sealed copy\n14 s", "Added vitest and wrote 3 tests.", "Kept in your project", "Undo"]);
  hasNone(html, ["Commit", "Open changes", "View trajectory", "Install vitest", "prompt", "Files"]);
  assert.match(html, /aria-label="Copy answer"/);
  assert.match(html, /aria-label="Copy message"/);
  assert.equal(html.match(/<button/g)?.length, 7, "the steps, Undo, Copy and Regenerate twice, and the menu of the answer");
  const live = turnEnd({ kept: { size: ["2 files"], commit: true, undo: true }, changes: 2 });
  hasAll(render(turnProps(stored(), undefined, T0, { end: live })), ["Undo\nCommit"]);
});

test("the end line: dropped, undone and undone in part", () => {
  const line = (end: ReturnType<typeof turnEnd>, undoNote?: string): string => {
    assert.ok(end !== null);
    return renderToString(<EndLine end={end} undoNote={undoNote} onUndo={nothing} onCommit={nothing} />);
  };
  const dropped = line(turnEnd({ decision: "reject", changes: 0 }));
  assert.equal(words(dropped), "Nothing was kept. The project is unchanged.");
  assert.match(dropped, /role="status"/);
  assert.equal(words(line(turnEnd({ changes: 2, pageUndo: { skipped: 0 } }))), "Undone. The project is as it was before.");
  assert.equal(words(line(turnEnd({ changes: 2, pageUndo: { skipped: 1 } }), "a.ts changed since.")), "Undone, but 1 path was left as it is.\nUndo\na.ts changed since.");
});

test("09 without a sandbox: every step was on the machine, and no step says it again", () => {
  const props = turnProps(stored({ place: "host", flow: { flow: "plan_first", outcome: "finished" } }), undefined, T0, { noSandbox: true });
  const html = render(props);
  hasAll(html, ["6 steps on your machine", "Changed in your project"]);
  hasNone(html, ["sealed"]);
  assert.equal(/work__title--warn/.test(html), false);
  assert.equal(words(opened(props, true)).match(/your machine/g)?.length, 1);
});

test("10 a step on the machine: the folded line says it in the warn color, and so does the step", () => {
  const session = stored();
  const actions = session.actions.map((action, index) => (index === 6 ? { ...action, place: "host" as const } : action));
  const props = turnProps({ ...session, actions }, undefined, T0);
  const html = render(props);
  hasAll(html, ["6 steps, 1 on your machine"]);
  hasNone(html, ["sealed"]);
  assert.match(html, /class="work__title work__title--warn"/);
  assert.match(opened(props), /<span class="work-row__place">your machine<\/span>/);
});

test("an old turn, whose commands have no place, does not claim a sealed copy", () => {
  const html = render(turnProps(stored({ place: "" }), undefined, T0));
  hasAll(html, ["6 steps\n14 s"]);
  hasNone(html, ["sealed", "machine"]);
});

test("a turn without steps has no line over them", () => {
  const session = { ...stored(), actions: [], file_changes: [], messages: [stored().messages[0], stored().messages[2]] } as SessionDetail;
  hasNone(render(turnProps(session, undefined, T0)), ["step"]);
});

test("a stopped turn without an end says that it was not done", () => {
  const live = feed(working(false), [["turn_ended", { status: "aborted", exit_code: 130 }]], T0 + 3000);
  hasAll(render(turnProps(EMPTY, live, T0 + 4000, { end: null })), ["Stopped before it was done."]);
});

test("the agents of a call are one step, and a click opens their view", () => {
  const live = feed(working(), [
    started("c6", "scout", "2 tasks", ""),
    ["agent_started", { agent: "a1", name: "repo-scan", call_id: "c6", task: "find the loader", started_at: new Date(T0).toISOString() }],
    ["tool_started", { agent: "a1", id: "x1", tool: "list_dir", target: ".", description: "List the files" }],
    ["agent_started", { agent: "a2", name: "deps", call_id: "c6", task: "check the packages" }],
    ["agent_ended", { agent: "a2", status: "done" }],
  ], T0 + 2000);
  const html = render(turnProps(EMPTY, live, T0 + 5000, { onOpenAgent: nothing }));
  hasAll(html, ["2 sub-agents read the code\nrepo-scan, deps\n1 of 2 done"]);
  hasNone(html, ["2 tasks", "tokens"]);
  const ran: string[] = [];
  probe(AgentCallStep, { agents: live.agents, onOpen: () => ran.push("open") }, (elements) => {
    call(elements.find((element) => element.type === "button"), "onClick");
  });
  assert.deepEqual(ran, ["open"]);
});

test("in its own view an agent has its name and state, and a running one can be stopped and renamed", () => {
  const live = feed(working(), [
    ["agent_started", { agent: "a1", name: "repo-scan", call_id: "c6", task: "find the loader" }],
    ["tool_started", { agent: "a1", id: "x1", tool: "list_dir", target: ".", description: "List the files" }],
  ], T0 + 2000);
  const agent = live.agents[0];
  assert.ok(agent !== undefined);
  const ran: string[] = [];
  const props = { agent, turnRunning: true, onOpen: (id: string) => ran.push(`open ${id}`), onStop: (id: string) => ran.push(`stop ${id}`), onRename: nothing };
  const html = renderToString(<AgentStep {...props} />);
  hasAll(html, ["repo-scan\nList the files\nrunning"]);
  assert.ok(html.includes('aria-label="Rename repo-scan"'));
  probe(AgentStep, props, (elements) => {
    call(elements.find((element) => element.props["aria-label"] === "Open repo-scan"), "onClick");
    call(elements.find((element) => element.props["aria-label"] === "Stop repo-scan"), "onClick");
  });
  assert.deepEqual(ran, ["open a1", "stop a1"]);
});

test("the plan is one line in the running steps, and a click lists its points", () => {
  const plan = todoView(["Write `slug.js`", "Run the tests"], [{ step: 1, status: "done" }, { step: 2, status: "in_progress" }] as never, false);
  assert.ok(plan !== null);
  const html = render(turnProps(EMPTY, working(), T0 + 5000, { todo: plan }));
  hasAll(html, ["Plan, step 2 of 2: Run the tests"]);
  hasNone(html, ["Write \n"]);
  const list = renderToString(<TodoPanel view={plan} defaultOpen />);
  hasAll(list, ["slug.js", "Run the tests"]);
  assert.match(list, /todo__item--done/);
});

test("Copy takes the text of the answer, and a generated one cannot be made again", () => {
  const props = turnProps(stored(), undefined, T0);
  const again = render({ ...props, turn: { ...props.turn, last: false } });
  hasNone(again, ["Regenerate"]);
  hasNone(render({ ...props, turn: { ...props.turn, answerGenerated: true } }), ["Regenerate"]);
  hasAll(render({ ...props, regenerating: true }), ["Regenerating…"]);
});

test("the line of a started app stands under the answer that was written before it", () => {
  const props = turnProps(stored(), undefined, T0, { started: { text: "Your app started. It runs at", url: "http://localhost:3000", ok: true } });
  const html = render(props);
  assert.ok(html.indexOf("Added vitest and wrote 3 tests.") < html.indexOf("Your app started. It runs at"));
  assert.match(html, /<a href="http:\/\/localhost:3000"[^>]*>localhost:3000<\/a>/);
  assert.ok(html.indexOf("Your app started") < html.indexOf("Kept in your project"));
  assert.doesNotMatch(render(turnProps(stored(), undefined, T0)), /turn-end--started/);
});

test("the time stands under the message and the answer, live and stored", () => {
  const times = (html: string): string[] => [...html.matchAll(/<time[^>]*dateTime="([^"]*)"/gi)].map((match) => match[1] ?? "");
  const bare = stored();
  assert.deepEqual(times(render(turnProps(bare, undefined, T0))), [], "an old message without a time");
  const session = {
    ...bare,
    messages: bare.messages.map((message, index) => ({ ...message, created_at: new Date(T0 + index * 60_000).toISOString() })),
  } as SessionDetail;
  const answer = session.messages.findLast((message) => message.role === "assistant");
  assert.deepEqual(times(render(turnProps(session, undefined, T0))), [session.messages[0]?.created_at, answer?.created_at]);

  // At work only the message has one. It is the time of the server.
  const sent = new Date(T0).toISOString();
  const live = working();
  assert.deepEqual(times(render(turnProps(EMPTY, live, T0 + 5000))), [sent]);
  const writing = feed(live, [["text_delta", { text: "Added vitest" }]], T0 + 60_000);
  assert.deepEqual(times(render(turnProps(EMPTY, writing, T0 + 60_000))), [sent]);
  const done = feed(writing, [["answer_ended", { text: "Added vitest.", kind: "final" }], ["turn_ended", { status: "finished", exit_code: 0 }]], T0 + 120_000);
  assert.deepEqual(times(render(turnProps(EMPTY, done, T0 + 500_000))), [sent, new Date(T0 + 120_000).toISOString()]);
});
