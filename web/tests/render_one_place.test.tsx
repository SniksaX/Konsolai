// Each fact and each button has exactly one place. There is a test for each row
// of that table: the sidebar, the header and the open page stand together as in
// the app, and the fact is on them once.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import type { AppInfo } from "../src/apps";
import { AppBar } from "../src/components/AppBar";
import { ChangesView } from "../src/components/ChangesView";
import { ChatView } from "../src/components/ChatView";
import { Sidebar } from "../src/components/Sidebar";
import { TopBar } from "../src/components/TopBar";
import { UsagePage } from "../src/components/UsagePage";
import { changedFileCount } from "../src/changeCount";
import { attachActiveTurn, beginTurn, recordAnswer, reduceLive } from "../src/live";
import type { LiveState } from "../src/live";
import { readReview } from "../src/review";
import type { Question, SessionDetail } from "../src/types";
import type { RunningTurnView } from "../src/turns";

const T0 = Date.parse("2026-12-08T12:00:00Z");
const nothing = (): void => undefined;
type Fields = Record<string, unknown>;

const count = (html: string, part: string): number => html.split(part).length - 1;

/** What a reader sees: one line for each text. */
function words(html: string): string {
  return html
    .replace(/<[^>]*>/g, "\n")
    .replace(/&quot;/g, '"').replace(/&#x27;/g, "'").replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&amp;/g, "&")
    .replace(/\s*\n\s*/g, "\n");
}

const seen = (html: string, text: string): number => count(words(html), text);

const BOOTSTRAP = {
  version: "v1", app: "test", cwd: "/w/shop", history: "saved", approval: "ask",
  models: [{ name: "main", model: "qwen-test", remote: false, status: "online" }],
  capabilities: { web: true, trajectory: true, commands: true, files: true },
};

const FILES = [
  { seq: 4, path: "slug.js", existed: true, before_hash: "a", after_hash: "b", diff: "--- a/slug.js\n+++ b/slug.js\n@@ -1 +1 @@\n-old\n+new\n", added: 1, removed: 1, is_new: false, is_deleted: false },
  { seq: 5, path: "slug.test.mjs", existed: false, before_hash: "", after_hash: "c", diff: "--- /dev/null\n+++ b/slug.test.mjs\n@@ -0,0 +1 @@\n+test\n", added: 1, removed: 0, is_new: true, is_deleted: false },
];

const REVIEW = readReview({
  check: { command: "npm run test", folder: "", again: false, why: "", result: "passed", text: "in the sandbox, exit 0", exit: 0, output: "ok", notes: [] },
  files: [{ path: "slug.js", kind: "changed", added: 1, removed: 1 }, { path: "slug.test.mjs", kind: "new", added: 1, removed: 0 }],
  installs: [], parts: [], locks: [], stays: [], left_out: [], refused: [], refused_parts: [], commands: [], size: ["2 files"], added: 2, removed: 1, packages: 0,
});

const KEEP = {
  question_id: "q", kind: "keep_files", title: "Keep these changes?", detail: "", diff: "",
  choices: [{ label: "Yes", decision: "approve" }, { label: "No", decision: "reject" }], review: REVIEW,
} as unknown as Question;

const action = (seq: number, tool: string, target: string, more: Fields = {}): Fields => ({
  seq, tool, target, display: target, kind: tool === "run_shell" ? "shell" : "write", decision: "auto", is_error: false, duration_ms: 1200, output: "", ...more,
});

/** One finished turn: a file, a new file and a command on the user's machine. */
const ENDED = {
  id: "s1", title: "Add tests for slug", cwd: "/w/shop", status: "finished", created_at: "", updated_at: "", branch: "main",
  messages: [
    { seq: 1, role: "user", content: "Add tests", html: null, tool_calls: null, tool_call_id: null, cwd: "/w/shop" },
    { seq: 9, role: "assistant", content: "The tests are there.", html: "<p>The tests are there.</p>", tool_calls: null, tool_call_id: null, cwd: null },
  ],
  actions: [
    action(4, "edit_file", "slug.js", { path: "slug.js", lines_added: 1, lines_removed: 1 }),
    action(5, "write_file", "slug.test.mjs", { path: "slug.test.mjs", lines_added: 1, lines_removed: 0 }),
    action(6, "run_shell", "npm run test", { exit_code: 0, place: "host" }),
  ],
  file_changes: FILES,
  turns: [{ user_seq: 1, duration_ms: 42_000, prompt_tokens: 48_213, completion_tokens: 1_377, cached_tokens: 40_111, flow: { flow: "try_first", outcome: "kept", kept: 2, steps: 3 } }],
} as unknown as SessionDetail;

/** Home: App has a draft session until the first message is sent. */
const DRAFT = { ...ENDED, id: "draft", title: "", messages: [], actions: [], file_changes: [], turns: [] } as unknown as SessionDetail;

const EMPTY = { ...ENDED, status: "active", messages: [], actions: [], file_changes: [], turns: [] } as unknown as SessionDetail;

let last = 0;
function feed(state: LiveState, frames: readonly (readonly [string, Fields])[]): LiveState {
  return frames.reduce((current, [type, data]) => reduceLive(current, { id: String((last += 1)), type, data }, { now: T0 + 3000 }), state);
}

/** A turn at work: a file is written, a command has run, an agent works. */
function working(): LiveState {
  return feed({ ...beginTurn("s1", T0), optimisticUser: "Add tests" }, [
    ["turn_started", { session: "s1", intent: "act", model: "m", started_at: new Date(T0).toISOString() }],
    ["turn_flow", { try_first: true }],
    ["tool_started", { id: "c1", tool: "write_file", target: "slug.test.mjs", path: "slug.test.mjs" }],
    ["tool_finished", { id: "c1", ok: true, duration_ns: 4_000_000, added: 1, removed: 0 }],
    ["tool_started", { id: "c2", tool: "run_shell", target: "npm run test" }],
    ["tool_finished", { id: "c2", ok: true, duration_ns: 4_000_000, exit_code: 0, place: "network" }],
    ["tool_started", { id: "c3", tool: "scout", target: "find the loader" }],
    ["agent_started", { agent: "a1", name: "repo-scan", call_id: "c3", task: "find the loader", started_at: new Date(T0).toISOString() }],
  ]);
}

const running = (id: string, more: Partial<RunningTurnView> = {}): RunningTurnView => ({
  turnId: `turn-${id}`, sessionId: id, workspace: "/w/shop", model: "qwen-test", phase: "working", tokens: null, elapsedMs: 1000,
  waitingForAnswer: false, pendingQuestion: null, stopping: false, tools: [], ...more,
});

const row = (id: string, title: string): Fields => ({ id, title, status: "active", age_ms: 0, updated_at: new Date(T0).toISOString() });

interface Page {
  readonly session?: SessionDetail;
  readonly live?: LiveState;
  readonly views?: readonly RunningTurnView[];
  readonly question?: Question | null;
  readonly tab?: "chat" | "changes";
  readonly sidebarOpen?: boolean;
  readonly sandbox?: string;
  readonly end?: unknown;
  readonly app?: AppInfo;
}

/** The parts of the window, as App puts them together. */
function parts({ session = ENDED, live, views = [], question = null, tab = "chat", sidebarOpen = true, sandbox = "", end = null, app }: Page = {}): { readonly side: string; readonly head: string; readonly page: string; readonly all: string } {
  const active = live !== undefined && live.turn !== null;
  const plain = (element: React.ReactElement): string => renderToString(element).replaceAll("<!-- -->", "");
  const side = plain(React.createElement(Sidebar, {
    side: "code",
    onSide: () => undefined,
    projects: [{ id: "/w/shop", name: "shop", path: "/w/shop", sessions: [row("s1", "Add tests for slug"), row("s2", "Explain the retry")] }],
    selectedId: session === DRAFT ? null : "s1", search: "", page: session === DRAFT ? "home" : null, runningViews: views,
    onSearch: nothing, onSelect: nothing, onNewSession: nothing, onClose: nothing, onOpenHome: nothing, onOpenUsage: nothing, onOpenSettings: nothing,
    onStopTurn: nothing, onRenameSession: nothing, onDeleteSession: nothing,
  } as never));
  const head = plain(React.createElement(TopBar, {
    session, folder: session === DRAFT ? "" : "shop", folderPath: "/w/shop", branch: "main", tab, onTab: nothing, sidebarOpen, onOpenSidebar: nothing, connection: null,
    changeCount: changedFileCount(session, question?.kind === "keep_files" ? question.review : undefined, active ? live.liveFileChanges : []),
  } as never));
  const page = tab === "changes"
    ? plain(React.createElement(ChangesView, { session, onRefresh: nothing, onAnswer: nothing, question, end, onBringBack: nothing, onStart: nothing } as never))
    : plain(React.createElement(ChatView, {
        bootstrap: BOOTSTRAP, models: BOOTSTRAP.models, session, loading: false, activity: live?.activity ?? [], plan: null, question, streamText: "", busyLabel: null,
        stats: null, notices: [], turnActive: active, history: "saved", sandbox, approvalMode: "ask", effort: "medium", flow: "try_first", now: T0 + 3000,
        ...(live !== undefined ? { live, agents: live.agents } : {}),
        ...(session === DRAFT ? { folder: { current: { name: "shop", path: "/w/shop" }, recent: [], onPick: nothing, onBrowse: nothing } } : {}),
        onSend: nothing, onStop: nothing, onAnswer: nothing, onRegenerate: nothing, onEffortChange: nothing, onApprovalChange: nothing, onFlowChange: nothing,
        onOpenAgent: nothing, onStopAgent: nothing, onRenameAgent: nothing, onUndo: nothing, onBringBack: nothing, onStart: nothing,
        ...(app !== undefined ? { onStart: undefined, appBar: React.createElement(AppBar, { app, onOutput: nothing, onStop: () => Promise.resolve() }) } : {}),
      } as never));
  return { side, head, page, all: side + head + page };
}

test("open or close the sidebar: in its head, and in the header only while it is closed", () => {
  const open = parts();
  assert.equal(count(open.side, 'aria-label="Close the sidebar"'), 1);
  assert.equal(count(open.head + open.page, "the sidebar"), 0);
  // The closed sidebar is hidden, so its own button is not there to press.
  assert.equal(count(parts({ sidebarOpen: false }).head, 'aria-label="Open the sidebar"'), 1);
});

test("New session is in the sidebar", () => {
  const { side, all } = parts();
  assert.equal(seen(side, "New session"), 1);
  assert.equal(seen(all, "New session"), 1);
});

test("Settings is in the sidebar, and there is no menu for more actions", () => {
  const { side, all } = parts();
  assert.equal(seen(side, "\nSettings\n"), 1);
  assert.equal(seen(all, "\nSettings\n"), 1);
  assert.equal(all.includes("More actions"), false);
});

test("Stop is in the message box, and in the row of another session", () => {
  const live = working();
  const own = parts({ session: EMPTY, live, views: [running("s1")] });
  assert.equal(count(own.page, 'aria-label="Stop"'), 1);
  assert.equal(count(own.side + own.head, 'aria-label="Stop'), 0);
  const both = parts({ session: EMPTY, live, views: [running("s1"), running("s2")] });
  assert.equal(count(both.side, 'aria-label="Stop the turn in Explain the retry"'), 1);
  assert.equal(count(both.side + both.head, 'aria-label="Stop'), 1);
});

test("waiting and running are said by the row of the session", () => {
  const { side, head } = parts({ session: EMPTY, live: working(), views: [running("s1"), running("s2", { waitingForAnswer: true, pendingQuestion: KEEP })] });
  assert.equal(seen(side, "Working"), 1);
  assert.equal(seen(side, "Waits for your yes"), 1);
  assert.equal(/Working|Waits|running|waiting/.test(words(head)), false);
});

test("the folder of a new session is in the message box on Home", () => {
  const { head, page } = parts({ session: DRAFT });
  assert.equal(count(page, 'aria-label="Folder: shop"'), 1);
  assert.equal(seen(page, "shop"), 1);
  assert.equal(seen(head, "shop"), 0);
});

test("flow, questions, effort and model are menus of the message box", () => {
  for (const page of [parts(), parts({ session: DRAFT }), parts({ session: EMPTY, live: working(), views: [running("s1")] })]) {
    for (const text of ["Try first", "Medium", "qwen-test"]) {
      assert.equal(seen(page.all, text), 1, text);
      assert.equal(seen(page.page, text), 1, text);
    }
    assert.equal(count(page.page, 'aria-haspopup="menu"') >= 3, true);
    assert.equal(count(page.all, "<select"), 0, "no native dropdown");
  }
});

test("the context is one percent in the message box", () => {
  const live = { ...working(), contextWindow: 100_000, lastPromptTokens: 34_000 };
  const { all, page } = parts({ session: EMPTY, live, views: [running("s1")] });
  assert.equal(seen(page, "34%"), 1);
  assert.equal(seen(all, "34%"), 1);
});

test("the ring takes the numbers of the last call, also after Go on and after a reload", () => {
  const call = (id: number, used: number, window: number): unknown => ({ id: String(id), type: "model_call", data: { model: "m", duration_ms: 10, prompt_tokens: used, context_window: window } });
  const shown = (live: LiveState): string => parts({ session: EMPTY, live, views: [running("s1")] }).page;
  const started = { id: "1", type: "turn_started", data: { turn: "t1", session: "s1", started_at: new Date(T0).toISOString() } };
  const frames = [started, call(2, 40_000, 128_000), call(3, 72_105, 128_000)];
  let live = beginTurn("s1", T0);
  for (const frame of frames) {
    live = reduceLive(live, frame, { now: T0 + 1000 });
  }
  assert.equal(seen(shown(live), "56%"), 1);
  // "Go on" at the question goes on in the same turn.
  live = reduceLive(live, { id: "4", type: "question", data: KEEP }, { now: T0 + 1500 });
  live = reduceLive(live, call(5, 20_000, 128_000), { now: T0 + 2000 });
  assert.equal(seen(shown(live), "16%"), 1);
  // A reload attaches to the running turn and reads its frames again.
  let again = attachActiveTurn({ turn_id: "t1", session_id: "s1", started_at: new Date(T0).toISOString(), pending_question: null, last_event_id: "" } as never, T0 + 3000);
  for (const frame of [...frames, call(5, 20_000, 128_000)]) {
    again = reduceLive(again, frame, { now: T0 + 3000 });
  }
  assert.equal(seen(shown(again), "16%"), 1);
  // "go on" as a message is a new turn: no old number, then that of its first call.
  const next = beginTurn("s1", T0 + 4000);
  assert.equal(/\d+%/.test(shown(next)), false);
  assert.equal(seen(shown(reduceLive(next, call(1, 74_000, 128_000), { now: T0 + 5000 })), "58%"), 1);
});

test("steps and commands of a turn are its steps, without lists under it", () => {
  const live = parts({ session: EMPTY, live: working(), views: [running("s1")] });
  assert.equal(seen(live.all, "npm run test"), 1);
  assert.equal(seen(live.all, "slug.test.mjs"), 1);
  const ended = parts();
  assert.equal(seen(ended.all, "3 steps"), 1);
  assert.equal(/\n(Commands|Files|Steps)\n/.test(words(ended.page)), false);
});

test("changed files are in the question while it waits, then on the Changes tab", () => {
  const waiting = parts({ session: EMPTY, live: { ...working(), activity: [], question: KEEP }, views: [running("s1", { waitingForAnswer: true, pendingQuestion: KEEP })], question: KEEP });
  assert.equal(seen(waiting.all, "slug.js"), 1);
  const after = parts();
  assert.equal(after.all.includes("slug.js"), false);
  assert.equal(words(after.page).includes("Changes of this turn"), false);
  const changes = parts({ tab: "changes" });
  assert.ok(seen(changes.page, "slug.js") >= 1);
  assert.equal(seen(changes.side + changes.head, "slug.js"), 0);
});

test("the number of changed files stands on the Changes tab", () => {
  for (const page of [parts(), parts({ tab: "changes" }), parts({ session: EMPTY, question: KEEP, live: { ...working(), question: KEEP } })]) {
    assert.equal(count(page.all, '<span class="tab__count">2</span>'), 1);
    assert.equal(/\b2 (new |changed )?files\b/.test(words(page.all)), false);
  }
});

test("where a command ran is the note of its step", () => {
  const live = parts({ session: EMPTY, live: working(), views: [running("s1")] });
  assert.equal(seen(live.all, "network"), 1);
  // The folded steps of a turn that ran something on the user's machine say so.
  const ended = parts();
  assert.equal(seen(ended.all, "on your machine"), 1);
  assert.equal(ended.all.includes("Where commands ran"), false);
});

test("tokens, speed, cache and cost are not on the page of a session", () => {
  for (const page of [parts(), parts({ tab: "changes" }), parts({ session: EMPTY, live: working(), views: [running("s1")] })]) {
    assert.equal(/token|tok\/s|cached|\$\d|48[,.]?2|1[,.]?377/i.test(words(page.all)), false);
    assert.equal(seen(page.side, "Consumption"), 1, "the way to them");
  }
  const usage = words(renderToString(React.createElement(UsagePage, {
    load: () => new Promise(() => undefined), sidebarOpen: true, onOpenSidebar: nothing, onOpenSession: nothing, onClose: nothing,
  } as never)));
  assert.equal(count(usage, "Consumption"), 1);
});

test("the agents of a turn are steps of the chat", () => {
  const { all, page, head } = parts({ session: EMPTY, live: working(), views: [running("s1")] });
  assert.equal(seen(page, "repo-scan"), 1);
  assert.equal(seen(all, "repo-scan"), 1);
  assert.equal(/Lead|agents?/i.test(words(head)), false);
});

test("no sandbox is one line above the message box, only when there is none", () => {
  for (const session of [ENDED, DRAFT]) {
    const { all, page } = parts({ session, sandbox: "without the sandbox" });
    assert.equal(seen(page, "No sandbox."), 1);
    assert.equal(/sandbox/i.test(words(all).replace("No sandbox. Commands run on your machine. Unless you skip the questions, nothing changes without your yes, to the plan or to the command. Commands that only look may run without asking.", "")), false);
    assert.ok(page.indexOf("No sandbox.") < page.indexOf("<textarea"));
    assert.equal(/no sandbox/i.test(parts({ session }).all), false);
  }
});

test("add a picture is one button of the message box, and a sent picture stands in its message", () => {
  const picture = { hash: "ab12", type: "image/png", name: "header.png", width: 1200, height: 800 };
  const messages = ENDED.messages.map((message) => (message.role === "user" ? { ...message, attachments: [picture] } : message));
  for (const session of [{ ...ENDED, messages }, DRAFT] as SessionDetail[]) {
    const { all, page } = parts({ session });
    assert.equal(count(all, 'aria-label="Add a picture"'), 1);
    assert.equal(count(page, 'alt="header.png"'), session === DRAFT ? 0 : 1);
    assert.equal(count(all, "<img"), session === DRAFT ? 0 : 1);
  }
});

const PLAN = {
  title: "To-do app", steps: [{ what: "Server with login", how: "passwords hashed" }, { what: "Tests for login", how: "" }],
  why: "One server is enough", needs_network: true, because: "this is a new project",
};

test("the plan of Auto is in its question, and after a stop in the chat", () => {
  const question = {
    question_id: "q", kind: "show_plan", title: "Build it like this?", detail: "Server with login", plan: PLAN,
    choices: [{ label: "Build it", decision: "approve" }, { label: "Change something", decision: "change" }, { label: "Stop", decision: "reject" }],
  } as unknown as Question;
  const live = feed({ ...beginTurn("s1", T0), optimisticUser: "Build it" }, [["question", question as unknown as Fields]]);
  const waiting = parts({ session: EMPTY, live, question, views: [running("s1", { waitingForAnswer: true, pendingQuestion: question })] });
  for (const text of ["Build it like this?", "Server with login", "Auto asks because this is a new project"]) {
    assert.equal(seen(waiting.all, text), 1, text);
  }
  assert.equal(seen(waiting.side, "Asks about the plan"), 1);
  const stopped = parts({ session: EMPTY, live: { ...recordAnswer(live, question, "Stop", T0, "reject"), turn: null } });
  for (const text of ["Server with login", 'Not built. Write "continue" to see this plan again.']) {
    assert.equal(seen(stopped.all, text), 1, text);
  }
  assert.equal(seen(stopped.all, "Build it like this?"), 0);
});

test("the running app is one line above the message box, and Start it is in the line about the end", () => {
  const built = { ...ENDED, turns: [{ user_seq: 1, flow: { flow: "auto", outcome: "kept", kept: 2, start: { command: "npm run dev", port: 3000 } } }] } as unknown as SessionDetail;
  const before = parts({ session: built });
  assert.equal(seen(before.all, "Start it"), 1);
  assert.equal(seen(before.all, "Your app"), 0);
  const app: AppInfo = { id: "a1", sessionId: "s1", project: "/w/shop", command: "npm run dev", url: "http://localhost:3000", state: "running", exitCode: null, reason: "" };
  const after = parts({ session: built, app });
  assert.equal(seen(after.all, "Start it"), 0);
  assert.equal(seen(after.all, "Your app runs at"), 1);
  assert.equal(seen(after.all, "localhost:3000"), 1);
  assert.ok(after.page.indexOf("Your app runs at") < after.page.indexOf("<textarea"));
});

test("Bring it back is in the line about the end, on the page that is open", () => {
  const dropped = { ...ENDED, bring_back: true, file_changes: [], actions: [], turns: [{ user_seq: 1, flow: { flow: "try_first", outcome: "dropped" } }] } as unknown as SessionDetail;
  const line = { kind: "dropped", text: "Nothing was kept. The project is unchanged.", commit: false, undo: false, bring: true };
  for (const tab of ["chat", "changes"] as const) {
    const { all, page } = parts({ session: dropped, tab, end: line });
    for (const text of ["Bring it back", "Nothing was kept. The project is unchanged."]) {
      assert.equal(seen(page, text), 1, `${tab}: ${text}`);
      assert.equal(seen(all, text), 1, `${tab}: ${text}`);
    }
  }
});
