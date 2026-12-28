// The apps that Konsolai runs: which one the page shows, its words and its
// address, and the turn that starts one.

import test from "node:test";
import assert from "node:assert/strict";

import { appAddress, appOf, appWords, readAppOutput, readApps, startedOf, startedWords } from "../src/apps.ts";
import type { AppInfo } from "../src/apps.ts";
import { buildConversation } from "../src/conversation.ts";
import { beginStartApp, createLiveState, reduceLive } from "../src/live.ts";
import type { LiveState } from "../src/live.ts";
import type { SessionDetail } from "../src/types.ts";

const app = (more: Partial<AppInfo> = {}): AppInfo => ({ id: "a1", sessionId: "s1", project: "/w/shop", command: "npm run dev", url: "", state: "running", exitCode: null, reason: "", ...more });

test("the apps are read, and an unknown state is left out", () => {
  const row = { id: "a1", session_id: "s1", project: "/w/shop", command: "npm run dev", url: "http://localhost:3000", state: "running", exit_code: null };
  assert.deepEqual(readApps({ apps: [row, { ...row, id: "" }, { ...row, state: "asleep" }, 3] }), [app({ url: "http://localhost:3000" })]);
  for (const bad of [null, [], {}, { apps: "x" }]) {
    assert.deepEqual(readApps(bad), []);
  }
  assert.deepEqual(readAppOutput({ output: "ready", truncated: true }), { text: "ready", truncated: true });
});

test("only an app of the same project is shown, the running one first", () => {
  const here = { id: "s9", folder: "/w/shop/", below: "" };
  assert.equal(appOf([app({ project: "/w/other" })], here), null);
  assert.equal(appOf([app()], null), null);
  assert.equal(appOf([app({ id: "old", state: "ended" }), app()], here)?.id, "a1");
  assert.equal(appOf([app()], { id: "s9", folder: "/w/shop/web", below: "web" })?.id, "a1", "a session in a folder of the project");
  assert.equal(appOf([app()], { id: "s9", folder: "/w/shop/web", below: "" }), null);
  assert.equal(appOf([app({ project: "" })], { id: "s9", folder: "", below: "" }), null);
});

test("the address is a link only on this machine", () => {
  assert.deepEqual(appAddress("http://localhost:3000"), { text: "localhost:3000", href: "http://localhost:3000" });
  assert.deepEqual(appAddress("http://127.0.0.1:8080/x"), { text: "127.0.0.1:8080", href: "http://127.0.0.1:8080/x" });
  for (const url of ["http://example.test:3000", "javascript:alert(1)//localhost", "ftp://localhost", "http://localhost@example.test", "http://me:pw@localhost:3000", "localhost:3000", "http://localhost.example.test"]) {
    assert.equal(appAddress(url)?.href, null, url);
  }
  assert.equal(appAddress(""), null);
});

test("the words of each state", () => {
  assert.equal(appWords(app({ state: "starting" })), "Your app is starting");
  assert.equal(appWords(app({ url: "http://localhost:3000" })), "Your app runs at");
  assert.equal(appWords(app()), "Your app runs, but its address is not known");
  assert.equal(appWords(app({ state: "ended", exitCode: 1 })), "Your app ended with exit code 1");
  assert.equal(appWords(app({ state: "ended" })), "Your app ended");
  const reason = "Stopped at 7.0 GB of memory after 48 s. Your computer was protected.";
  assert.equal(readApps({ apps: [{ id: "a1", state: "ended", exit_code: 137, reason }] })[0]?.reason, reason);
  assert.equal(appWords(app({ state: "ended", exitCode: 137, reason })), "Your app was stopped at 7.0 GB of memory after 48 s. Your computer was protected.");
});

test("under an answer stands how the start went that came after it", () => {
  const url = "http://localhost:3000";
  assert.deepEqual(startedWords("ok", app({ url })), { text: "Your app started. It runs at", url, ok: true });
  assert.equal(startedWords("ok", app({ state: "starting" })).text, "Your app is starting. No port has answered yet.");
  assert.equal(startedWords("ok", app()).text, "Your app is starting. No port has answered yet.");
  assert.equal(startedWords("ok", app({ state: "ended", exitCode: 1 })).text, "Your app started, and it has ended since.");
  assert.equal(startedWords("ok", null).text, "Your app was started.");
  assert.deepEqual(startedWords("error", null), { text: "Your app did not start.", url: "", ok: false });
  assert.equal(startedWords("denied", app({ url })).text, "Your app was not started.");

  const turn = (status: string | null, running = false) => ({ running, work: { rows: [{ running: false, status: "ok" }, ...(status === null ? [] : [{ app: true, running: status === "running", status }])] } });
  const words = (turns: ReturnType<typeof turn>[], now: AppInfo | null = app({ url }), session = "s1") => turns.map((_, index) => startedOf(turns, index, now, session)?.text ?? null);
  assert.deepEqual(words([turn("ok"), turn(null)]), ["Your app started. It runs at", null], "it stays after another turn");
  assert.deepEqual(words([turn("ok"), turn("error"), turn("ok")]), ["Your app was started.", "Your app did not start.", "Your app started. It runs at"], "only the last start is the app of now");
  assert.deepEqual(words([turn("ok", true)]), [null], "the turn still works");
  assert.deepEqual(words([turn("running")]), [null]);
  assert.deepEqual(words([turn("ok")], app({ url }), "s2"), ["Your app was started."], "another session started the app of now");
});

const BUILT = {
  id: "s1", title: "t", status: "finished", created_at: "", updated_at: "", actions: [], file_changes: [],
  messages: [
    { seq: 1, role: "user", content: "Build it", html: null, tool_calls: null, tool_call_id: null, cwd: null },
    { seq: 2, role: "assistant", content: "It is ready.", html: null, tool_calls: null, tool_call_id: null, cwd: null },
  ],
  turns: [{ user_seq: 1, flow: { flow: "auto", outcome: "kept", start: { command: "npm run dev", port: 3000 } } }],
} as unknown as SessionDetail;

test("Start it: the turn before keeps its end above the question and the step", () => {
  const kept = { size: ["2 files"], commit: true, undo: true };
  const start = beginStartApp("s1", { ...createLiveState(0), kept, contextWindow: 32000, lastPromptTokens: 2300 }, 0);
  assert.deepEqual([start.contextWindow, start.lastPromptTokens], [32000, 2300], "no model works here, so the ring stays");
  const frame = (state: LiveState, id: number, type: string, data: unknown): LiveState => reduceLive(state, { id: String(id), type, data }, { now: 1000 });
  const views = (live: LiveState) => buildConversation({ session: BUILT, live, turnActive: true, now: 1000 });
  const asked = frame(frame(start, 1, "turn_started", { session: "s1", intent: "act", model: "m" }), 2, "question", {
    question_id: "q1", kind: "start_app", title: "Start this app on your machine?", detail: "x", app: { command: "npm run dev", folder: ".", port: 3000, replaces: "" },
    choices: [{ label: "Start it", decision: "approve" }, { label: "Do not start", decision: "reject" }],
  });
  assert.deepEqual(asked.kept, kept);
  assert.deepEqual(asked.question?.app, { command: "npm run dev", folder: ".", port: 3000, replaces: "" });
  const [before, now] = views(asked);
  assert.equal(before?.answerText, "It is ready.");
  assert.notEqual(before?.broughtBack, true);
  assert.equal(now?.reviewing, true, "no steps yet, so no empty line of work");
  const done = frame(frame(asked, 3, "tool_started", { id: "c1", tool: "start_app", target: "npm run dev" }), 4, "tool_finished", { id: "c1", tool: "start_app", ok: true, place: "host" });
  const row = views(done).at(-1)?.work.rows[0];
  assert.deepEqual([row?.description, row?.target, row?.kind, row?.app], ["Start the app", "npm run dev", "run", true]);
});

test("a note about the app is said once: by its step, or by the note when nothing was started", () => {
  const note = { seq: 3, role: "system", content: "App of this project: It was not started, because the changes were not kept.", html: null, tool_calls: null, tool_call_id: null, cwd: null };
  const actions = [{ seq: 4, tool: "start_app", target: "npm run dev", decision: "approved", is_error: false, place: "host" }];
  const notes = (more: object) => buildConversation({ session: { ...BUILT, messages: [...BUILT.messages, note], ...more } as unknown as SessionDetail, live: undefined, turnActive: false, now: 0 })[0]?.notes;
  assert.deepEqual(notes({}), ["The app was not started, because the changes were not kept."]);
  assert.deepEqual(notes({ actions }), []);
});

test("a note about a look says what the agent got", () => {
  const note = { seq: 3, role: "system", content: "Look at the page: Konsolai opened the page of these changes in a browser in the sandbox, and found 2 things. You got that.", html: null, tool_calls: null, tool_call_id: null, cwd: null };
  const [turn] = buildConversation({ session: { ...BUILT, messages: [...BUILT.messages, note] } as unknown as SessionDetail, live: undefined, turnActive: false, now: 0 });
  assert.deepEqual(turn?.notes, ["Konsolai opened the page of these changes in a browser in the sandbox, and found 2 things. The agent got that."]);
});

test("a stored start is a step too", () => {
  const actions = [{ seq: 2, tool: "start_app", target: "npm run dev", display: "npm run dev", kind: "shell", decision: "approved", is_error: false, duration_ms: 900, output: "", place: "host" }];
  const [turn] = buildConversation({ session: { ...BUILT, actions } as unknown as SessionDetail, live: undefined, turnActive: false, now: 0 });
  assert.deepEqual(turn?.work.rows.map((row) => [row.description, row.target, row.place, row.app]), [["Start the app", "npm run dev", "host", true]]);
});
