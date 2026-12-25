// 0.7.1 A11: a request that cannot reach the server names the method, the path
// and what went wrong instead of the browser's bare "Failed to fetch".
import test from "node:test";
import assert from "node:assert/strict";

import { ApiClient, ApiError, describeApiError } from "../src/api";
import { readOpenedWorkspace } from "../src/workspace";

function withFetch(impl: typeof fetch, run: () => Promise<void>): Promise<void> {
  const original = globalThis.fetch;
  globalThis.fetch = impl;
  return run().finally(() => {
    globalThis.fetch = original;
  });
}

test("v071 api: a failed connection becomes a network ApiError with method and path", async () => {
  await withFetch(
    (async () => {
      throw new TypeError("Failed to fetch");
    }) as typeof fetch,
    async () => {
      const client = new ApiClient();
      await assert.rejects(
        client.createTurn({ text: "hi", model: "main" }),
        (error: unknown) => {
          assert.ok(error instanceof ApiError);
          assert.equal(error.code, "network");
          assert.equal(error.method, "POST");
          assert.equal(error.path, "/api/turns");
          assert.equal(error.status, 0);
          const text = describeApiError(error);
          assert.match(text, /POST \/api\/turns/);
          assert.match(text, /could not reach the Konsolai server/i);
          assert.match(text, /konsolai web/);
          assert.doesNotMatch(text, /^Failed to fetch$/);
          return true;
        },
      );
    },
  );
});

test("v071 api: a non-JSON success body is an error that names the request", async () => {
  await withFetch(
    (async () => new Response("<html>proxy</html>", { status: 200, headers: { "Content-Type": "text/html" } })) as typeof fetch,
    async () => {
      const client = new ApiClient();
      await assert.rejects(client.sessions(), (error: unknown) => {
        assert.ok(error instanceof ApiError);
        assert.equal(error.method, "GET");
        assert.match(error.path, /^\/api\/sessions/);
        assert.match(describeApiError(error), /GET \/api\/sessions.*unreadable/);
        return true;
      });
    },
  );
});

test("v071 api: a server error keeps its status and message", async () => {
  await withFetch(
    (async () =>
      new Response(JSON.stringify({ error: { code: "internal", message: "could not load session" } }), {
        status: 500,
        headers: { "Content-Type": "application/json" },
      })) as typeof fetch,
    async () => {
      const client = new ApiClient();
      await assert.rejects(client.session("abc"), (error: unknown) => {
        assert.ok(error instanceof ApiError);
        assert.equal(describeApiError(error), "GET /api/sessions/abc (500): could not load session");
        return true;
      });
    },
  );
});

// ---------------------------------------------------------------------------
// 0.7.1 A2-A8, A18-A22: the conversation rendered from REAL session details and
// SSE frames captured from a running `konsolai web` (tests/fixtures/v071).
// ---------------------------------------------------------------------------

import React from "react";
import { renderToString } from "react-dom/server";

import { ChatView, WorkCard } from "../src/components/ChatView";
import type { ChatViewProps } from "../src/components/ChatView";
import { buildConversation } from "../src/conversation";
import { beginTurn, recordAnswer, replayFrames, setOptimisticUser } from "../src/live";
import type { LiveState } from "../src/live";
import type { Question, SessionDetail } from "../src/types";
import { frames, loadJSON } from "./v071/fixtures";

const AT = Date.parse("2026-12-05T15:00:00Z");

const BOOT = {
  version: "v1",
  app: "0.7.1",
  cwd: "/work/projy",
  history: "saved",
  models: [{ name: "main", model: "fake-model", remote: false, status: "online" }],
  approval: "ask",
  capabilities: { web: true, trajectory: true, commands: true, files: true },
};

function view(overrides: Record<string, unknown>): string {
  const props = {
    bootstrap: BOOT,
    session: null,
    loading: false,
    messages: [],
    activity: [],
    plan: null,
    question: null,
    streamText: "",
    busyLabel: null,
    stats: null,
    notices: [],
    turnActive: false,
    history: "saved",
    now: AT,
    onSend: () => undefined,
    onStop: () => undefined,
    onAnswer: () => undefined,
    onRegenerate: () => undefined,
    onOpenTrajectory: () => undefined,
    onOpenFile: () => undefined,
    onOpenChanges: () => undefined,
    ...overrides,
  } as unknown as ChatViewProps;
  return renderToString(React.createElement(ChatView, props));
}

function chat(html: string): string {
  const start = html.indexOf('class="chat"');
  const end = html.indexOf('class="composer');
  return html.slice(start, end < 0 ? html.length : end);
}

function emptied(session: SessionDetail): SessionDetail {
  return { ...session, messages: [], actions: [], file_changes: [], turns: [], turn_stats: null };
}

/** rows renders a turn's Work card expanded and returns its row lines. */
function rows(turn: ReturnType<typeof buildConversation>[number]): readonly string[] {
  const html = renderToString(
    React.createElement(WorkCard, { view: turn.work, files: turn.files, commands: turn.commands, notes: [], onOpenFile: () => undefined, defaultOpen: true }),
  );
  return [...html.matchAll(/<li><(?:div|p) class="work-row[\s\S]*?<\/li>/g)].map((match) =>
    match[0]
      .replace(/<svg[\s\S]*?<\/svg>/g, "")
      .replace(/<!--.*?-->/g, "")
      .replace(/\s+/g, " "),
  );
}

test("v071 render: a stored turn reads user, Work, answer, then one footer", () => {
  const html = chat(view({ session: loadJSON<SessionDetail>("build-detail.json") }));
  const user = html.indexOf("create a small db module");
  const work = html.indexOf('class="work work--ok"');
  const answer = html.indexOf('class="answer"');
  const footer = html.indexOf('class="answer-footer"');
  assert.ok(user >= 0 && work > user && answer > work && footer > answer, "user, Work, answer, footer");
  assert.equal((html.match(/class="answer-footer"/g) ?? []).length, 1);
  assert.match(html, /Worked for 2\.6s · 7 actions · 2 files · 4 commands/);
  assert.match(html, /work-chip work-chip--ok">done</);
  assert.match(html, /answer-footer__model">fake-model</);
  assert.match(html, /11k(<!-- -->)? prompt/);
  assert.match(html, />Regenerate</);
  assert.doesNotMatch(html, /exit not recorded/);
  assert.doesNotMatch(html, /tool-call-list|message--tool|message--summary/, "no legacy tool bubbles");
});

test("v071 render: the run summary lists files and commands with their chips", () => {
  const html = chat(view({ session: loadJSON<SessionDetail>("build-detail.json") }));
  const files = [...html.matchAll(/<tr class="work-files__row">([\s\S]*?)<\/tr>/g)].map((match) =>
    match[1]!.replace(/<!--.*?-->/g, "").replace(/<[^>]+>/g, " ").replace(/\s+/g, " ").trim(),
  );
  assert.deepEqual(files, ["src/db.ts +5 −0 new", "src/app.ts +3 −0 new"]);
  const commands = [...html.matchAll(/<li class="work-commands__row">([\s\S]*?)<\/li>/g)].map((match) =>
    match[1]!.replace(/<[^>]+>/g, " ").replace(/\s+/g, " ").trim(),
  );
  assert.deepEqual(commands, ["echo ok 4ms exit 0", "ls missing-dir 3ms exit 2", "sudo ls denied by rule privilege: sudo ls blocked", "sleep 5 1.0s timeout"]);
  assert.match(html, /work-commands__chip--ok">exit 0</);
  assert.match(html, /work-commands__chip--bad" title="denied by rule privilege: sudo ls">blocked</);
  assert.match(html, />View changes</);
});

test("v071 render: more than eight files group by folder with Show all", () => {
  const html = chat(view({ session: loadJSON<SessionDetail>("bulk-detail.json") }));
  const folders = [...html.matchAll(/<tr class="work-files__folder"><th[^>]*>([^<]*)<\/th>/g)].map((match) => match[1]);
  assert.deepEqual(folders, ["src/routes/", "src/lib/"]);
  assert.equal((html.match(/class="work-files__row"/g) ?? []).length, 8, "eight rows before Show all");
  assert.match(html, />Show all (<!-- -->)?10</);
});

test("v071 render: one row per tool call, file rows link the server path", () => {
  const [turn] = buildConversation({ session: loadJSON<SessionDetail>("build-detail.json"), turnActive: false, now: AT });
  const lines = rows(turn!).filter((line) => !line.includes("work-row--narration"));
  assert.equal(lines.length, 7);
  assert.match(lines[1]!, /work-row__verb">Created<.*class="work-row__link" title="Open src\/db\.ts">src\/db\.ts<.*work-row__added">\+5</);
  assert.match(lines[5]!, /sudo ls.*work-row__chip--blocked" title="denied by rule privilege: sudo ls">blocked</);
  assert.match(lines[6]!, /sleep 5.*work-row__chip--timeout[^>]*>timeout</);
});

test("v071 render: live rows render exactly like the stored rows", () => {
  const detail = loadJSON<SessionDetail>("build-detail.json");
  const [stored] = buildConversation({ session: detail, turnActive: false, now: AT });
  let live: LiveState = setOptimisticUser(beginTurn(detail.id, AT - 30_000), "create a small db module");
  live = replayFrames(frames("build-frames.json"), { now: AT, initial: live });
  const [fromLive] = buildConversation({ session: emptied(detail), live, turnActive: false, now: AT });
  assert.equal(fromLive?.live, true);
  // Rows and any narration between them, in the same order. Only the listing
  // differs: its output comes with the stored row, so only that one opens.
  const [listed, ...others] = rows(stored!).filter((line) => !line.includes("work-row--narration"));
  const [liveListed, ...liveOthers] = rows(fromLive!).filter((line) => !line.includes("work-row--narration"));
  assert.deepEqual(liveOthers, others);
  assert.equal(liveOthers.length, 6);
  assert.match(liveListed!, /work-row--list/);
  assert.equal(
    liveListed!
      .replace("work-row--list work-row--ok", "work-row--list work-row--ok work-row--opens")
      .replace('<span class="work-row__toggle work-row__toggle--empty"></span>', '<button type="button" class="work-row__toggle" aria-expanded="false" aria-label="Show the output of ."></button>'),
    listed,
  );
  const shape = (lines: readonly string[]): readonly string[] => lines.map((line) => (line.includes("work-row--narration") ? line : (/id="([^"]+)"/.exec(line)?.[1] ?? "")));
  assert.deepEqual(shape(rows(fromLive!)), shape(rows(stored!)));
});

test("v071 render: a plan-gate refusal is a muted waiting row, not an error", () => {
  const [turn] = buildConversation({ session: loadJSON<SessionDetail>("eager-detail.json"), turnActive: false, now: AT });
  const waiting = rows(turn!).find((line) => line.includes("notes.md") && line.includes("waiting"));
  assert.ok(waiting !== undefined);
  assert.match(waiting, /work-row--waiting/);
  assert.match(waiting, /work-row__chip--waiting[^>]*>waiting for plan approval</);
  assert.doesNotMatch(waiting, /blocked|error/);
});

test("v071 render: two turns render in order, Regenerate only on the last", () => {
  const html = chat(view({ session: loadJSON<SessionDetail>("two-turn-detail.json") }));
  const turns = html.split('<section class="turn"').slice(1);
  assert.equal(turns.length, 2);
  assert.match(turns[0]!, /create a small db module[\s\S]*Worked for[\s\S]*Added a db module/);
  assert.match(turns[1]!, /what does it do\?[\s\S]*scripted answer/);
  assert.equal(turns[0]!.includes(">Regenerate<"), false);
  assert.match(turns[1]!, />Regenerate</);
  assert.equal((html.match(/class="answer-footer"/g) ?? []).length, 2);
});

test("v071 render: a running turn ticks, keeps the stored turns above and has no footer", () => {
  const session = loadJSON<SessionDetail>("build-detail.json");
  let live: LiveState = setOptimisticUser(beginTurn(session.id, AT), "what does it do?");
  live = replayFrames(frames("answer-frames.json").slice(0, 1), { now: Date.parse("2026-12-05T14:57:09.100Z"), initial: live });
  const started = live.turnStartedAt ?? AT;
  const html = chat(view({ session, live, turnActive: true, now: started + 12_400 }));
  const turns = html.split('<section class="turn').slice(1);
  assert.equal(turns.length, 2);
  assert.match(turns[1]!, /turn--live/);
  assert.match(turns[1]!, /what does it do\?/);
  assert.match(turns[1]!, /Working for 12\.4s/);
  assert.equal(turns[1]!.includes('class="answer-footer"'), false);
});

test("v071 render: the pending plan question is one waiting card, the answer one muted line", () => {
  const detail = loadJSON<SessionDetail>("build-detail.json");
  let live: LiveState = setOptimisticUser(beginTurn(detail.id, AT - 5_000), "create a small db module");
  live = replayFrames(frames("build-frames.json").slice(0, 24), { now: AT, initial: live });
  assert.ok(live.question !== null);
  const page = view({ session: emptied(detail), live, turnActive: true, question: live.question, plan: live.plan });
  const pending = chat(page);
  assert.match(pending, /class="card card--question card--ask card--pending"/);
  assert.match(page, /role="status">Plan ready for you</);
  const buttons = /<div class="question-actions">([\s\S]*?)<\/div>/.exec(pending)?.[1] ?? "";
  assert.deepEqual([...buttons.matchAll(/<button[^>]*>([^<]*)</g)].map((match) => match[1]), ["Stop", "Reject", "Run it and ask less", "Run plan"]);
  assert.equal((pending.match(/class="button button--primary/g) ?? []).length, 1, "one primary choice");
  assert.equal((pending.match(/<section class="plan"/g) ?? []).length, 1, "the plan stands once in the chat");
  const plan = live.plan;
  assert.ok(plan !== null && plan.steps.length > 0 && plan.files.length > 0 && plan.commands.length > 0);
  for (const fact of [...plan.steps, ...plan.files, ...plan.commands]) {
    assert.ok(pending.includes(fact), `the plan shows ${fact}`);
  }
  const answered = recordAnswer(live, live.question as Question, "Yes", AT);
  const after = chat(view({ session: emptied(detail), live: answered, turnActive: true }));
  assert.equal(after.includes("card--pending"), false);
  assert.match(after, /class="answered-line"/);
  assert.match(after, /You answered: (<!-- -->)?Yes/);
});

test("v071 render: an empty session shows no answer footer", () => {
  const html = view({ session: emptied(loadJSON<SessionDetail>("build-detail.json")) });
  assert.equal(html.includes("answer-footer"), false);
  assert.equal(html.includes("Copy answer"), false);
  assert.match(html, /chat-column--home/);
  assert.match(html, /placeholder="What are we fixing today\?"/);
  assert.equal(html.includes('role="log"'), false, "no empty chat");
});

test("v071 render: a failed turn shows its reason with Retry", () => {
  const detail = loadJSON<SessionDetail>("build-detail.json");
  const failed = { ...detail, status: "failed", last_reason: "the model server returned an error", messages: detail.messages.slice(0, 1), actions: [], file_changes: [], turns: [] };
  let retried = "";
  const html = chat(view({ session: failed, onRetry: (text: string) => { retried = text; } }));
  assert.match(html, /answer__failure/);
  assert.match(html, /the model server returned an error/);
  assert.match(html, />Retry</);
  assert.equal(retried, "");
});

test("v071 render: a muted notice is a note inside the running Work card", () => {
  const detail = loadJSON<SessionDetail>("build-detail.json");
  let live: LiveState = setOptimisticUser(beginTurn(detail.id, AT - 5_000), "create a small db module");
  live = replayFrames(frames("build-frames.json").slice(0, 14), { now: AT, initial: live });
  const notice = { level: "muted", text: "MCP server root is outside the project" };
  const html = chat(view({ session: emptied(detail), live, turnActive: true, notices: [notice] }));
  const work = html.indexOf('class="work ');
  const note = html.indexOf("MCP server root is outside the project");
  assert.ok(work >= 0 && note > work, "the note is inside the Work card");
  assert.match(html, /class="work__note"/);
  assert.equal(html.includes('class="notice'), false, "no separate notice card");
});

test("v071 render: trajectory tools are titled by target and carry their timing", async () => {
  const { timingRows } = await import("../src/trajectory");
  const trajectory = loadJSON<{ events: readonly import("../src/types").TrajectoryEvent[] }>("two-turn-trajectory.json");
  const tools = trajectory.events.filter((event) => event.kind === "TOOL").map((event) => event.summary);
  assert.ok(tools.includes("list_dir ."));
  assert.ok(tools.includes("write_file src/db.ts"));
  assert.ok(tools.includes("run_shell sleep 5"));
  const sleep = trajectory.events.find((event) => event.summary === "run_shell sleep 5");
  assert.ok(sleep !== undefined);
  const rows = Object.fromEntries(timingRows(sleep).map((row) => [row.label, row.value]));
  assert.equal(rows["Total duration"], "1.0 s");
  assert.notEqual(rows["Started"], null);
  // A refused call never ran: it has no timing, and says so.
  const refused = trajectory.events.find((event) => event.summary === "run_shell sudo ls");
  assert.equal(refused?.timing ?? null, null);
});

test("v071 render: trajectory tool rows carry no token cell; model rows keep theirs", async () => {
  const { TrajectoryView } = await import("../src/components/TrajectoryView");
  const trajectory = loadJSON<import("../src/types").TrajectoryResponse>("two-turn-trajectory.json");
  const html = renderToString(
    React.createElement(TrajectoryView, {
      trajectory,
      session: loadJSON<SessionDetail>("two-turn-detail.json"),
      loading: false,
      error: null,
      onRefresh: () => undefined,
      onBackToChat: () => undefined,
    }),
  );
  const rows = html
    .split(/class="event-row(?: event-row--selected)?"/)
    .slice(1)
    .map((row) => row.slice(0, row.indexOf("</button>")));
  const tools = rows.filter((row) => row.includes(">TOOL<"));
  const users = rows.filter((row) => row.includes(">USER<"));
  const models = rows.filter((row) => row.includes(">MODEL<"));
  assert.ok(tools.length >= 8 && users.length === 2 && models.length >= 1);
  // A25: a tool call or a user message spends no tokens; "tokens not
  // recorded" on each of them was noise. A model step keeps its cell, and
  // still says "not recorded" when its tokens really were not.
  for (const row of [...tools, ...users]) {
    assert.equal(row.includes("event-row__tokens"), false);
  }
  // v0.7.2: the stored finish summary (m31) had no provider call, so it has
  // no token cell; every row backed by a recorded call keeps its cell.
  const withCall = models.filter((row) => !row.includes("Added a db module and an app entry"));
  assert.equal(models.length - withCall.length, 1);
  assert.ok(withCall.every((row) => row.includes("event-row__tokens")));
  assert.ok(models.some((row) => /event-row__tokens">[^<]*prompt/.test(row)));
  assert.equal(models.find((row) => row.includes("Added a db module and an app entry"))?.includes("event-row__tokens"), false);
});

test("v071 render: a resize handle is a focusable vertical separator with its range", async () => {
  const { ResizeHandle } = await import("../src/components/ResizeHandle");
  const html = renderToString(
    React.createElement(ResizeHandle, { side: "sidebar", width: 292, onResize: () => undefined, onCommit: () => undefined }),
  );
  assert.match(html, /role="separator"/);
  assert.match(html, /aria-orientation="vertical"/);
  assert.match(html, /aria-label="Resize the sessions sidebar"/);
  assert.match(html, /aria-valuenow="292"/);
  assert.match(html, /aria-valuemin="220"/);
  assert.match(html, /aria-valuemax="440"/);
  assert.match(html, /tabindex="0"/);
  assert.match(html, /class="resize-handle resize-handle--sidebar"/);
  const panel = renderToString(
    React.createElement(ResizeHandle, { side: "panel", width: 320, onResize: () => undefined, onCommit: () => undefined }),
  );
  assert.match(panel, /aria-label="Resize the details panel"/);
});

test("v071 render: a decided plan leads the running Work card, before the rows it allowed", () => {
  const detail = loadJSON<SessionDetail>("build-detail.json");
  let live: LiveState = setOptimisticUser(beginTurn(detail.id, AT - 5_000), "create a small db module");
  live = replayFrames(frames("build-frames.json").slice(0, 24), { now: AT, initial: live });
  live = recordAnswer(live, live.question as Question, "Yes", AT);
  live = replayFrames(frames("build-frames.json").slice(24, 64), { now: AT, initial: live });
  const answeredQuestion = live.answered[live.answered.length - 1] ?? null;
  const html = chat(view({ session: emptied(detail), live, turnActive: true, planApproved: true, plan: live.plan, answeredQuestion }));
  const approved = html.indexOf('class="card--plan-approved"');
  const firstRow = html.indexOf('class="work-row ');
  assert.ok(approved >= 0 && firstRow >= 0, "both the approved plan and rows render");
  assert.ok(approved < firstRow, "the approved plan comes before the rows");
  // A20: the approval shows once: no extra "You answered" line for the plan.
  assert.equal(html.includes('class="answered-line"'), false);
});

test("v071 render: nothing of a finished turn renders again after its footer", () => {
  const detail = loadJSON<SessionDetail>("build-detail.json");
  let live: LiveState = setOptimisticUser(beginTurn(detail.id, AT - 5_000), "create a small db module");
  live = replayFrames(frames("build-frames.json").slice(0, 24), { now: AT, initial: live });
  live = recordAnswer(live, live.question as Question, "Yes", AT);
  live = replayFrames(frames("build-frames.json").slice(24), { now: AT, initial: live });
  assert.equal(live.turn, null);
  // App drops the optimistic line once the stored session arrives.
  live = { ...live, optimisticUser: null };
  // As App passes it: the last answered question stays in the live state.
  const answeredQuestion = live.answered[live.answered.length - 1] ?? null;
  assert.ok(answeredQuestion !== null);
  const html = chat(view({ session: detail, live, turnActive: false, planApproved: true, plan: live.plan, answeredQuestion }));
  const footer = html.lastIndexOf('class="answer-footer"');
  assert.ok(footer >= 0);
  const after = html.slice(footer);
  assert.equal(after.includes("card--plan-approved"), false, "no plan card after the footer");
  assert.equal(after.includes("answered-line"), false, "no answered line after the footer");
});

test("v071 render: Retry clears the composer text it had restored, never the user's new text", async () => {
  const { applyComposerDraft } = await import("../src/components/ChatView");
  // A failed send restores the text into an empty composer.
  const restored = applyComposerDraft("", { text: "what does it do?", nonce: 1 }, null);
  assert.deepEqual(restored, { text: "what does it do?", restored: "what does it do?" });
  // Retry sends it: the empty draft clears the restored text.
  assert.deepEqual(applyComposerDraft("what does it do?", { text: "", nonce: 2 }, "what does it do?"), { text: "", restored: null });
  // The user typed something else meanwhile: it stays.
  assert.deepEqual(applyComposerDraft("new words", { text: "", nonce: 2 }, "what does it do?"), { text: "new words", restored: null });
  // A restore never overwrites text the user is typing.
  assert.deepEqual(applyComposerDraft("typing", { text: "old", nonce: 3 }, null), { text: "typing", restored: null });
});

test("new session: the chooser lists the projects and offers another folder", async () => {
  const { ProjectChooser } = await import("../src/components/ProjectChooser");
  const html = renderToString(
    React.createElement(ProjectChooser, {
      choices: [
        { path: "/work/projy", name: "projy", sessions: 1, lastAgeMs: 1879177 },
        { path: "/work/launch", name: "launch", sessions: 0, lastAgeMs: null },
      ],
      onPick: () => undefined,
      onBrowse: () => undefined,
    }),
  );
  assert.match(html, /<h2[^>]*>Where should this session work\?<\/h2>/);
  const buttons = html.match(/<button[^>]*class="project-choice"[\s\S]*?<\/button>/g) ?? [];
  assert.equal(buttons.length, 2);
  assert.match(buttons[0] ?? "", /projy[\s\S]*\/work\/projy[\s\S]*1 session · 31m ago/);
  assert.match(buttons[1] ?? "", /launch[\s\S]*\/work\/launch[\s\S]*No sessions yet/);
  assert.match(html, />Choose another folder…</);
});

test("new session: with no project yet the chooser only offers a folder", async () => {
  const { ProjectChooser } = await import("../src/components/ProjectChooser");
  const html = renderToString(React.createElement(ProjectChooser, { choices: [], onPick: () => undefined, onBrowse: () => undefined }));
  assert.equal(html.includes('class="project-choice"'), false);
  assert.match(html, /class="button button--primary"[^>]*>Choose a folder…</);
});

test("new session: an attributed draft names its folder and can change it", () => {
  const draft = (extra: Record<string, unknown>): string => {
    const html = view({
      session: { ...emptied(loadJSON<SessionDetail>("build-detail.json")), id: "draft", title: "New session" },
      draftWorkspace: { name: "projz", path: "/work/projz" },
      ...extra,
    });
    return /<button[^>]*class="composer__folder"[\s\S]*?<\/button>/.exec(html)?.[0] ?? "";
  };
  const button = draft({ onChangeDraftWorkspace: () => undefined });
  assert.match(button, /title="\/work\/projz"/);
  assert.match(button, /aria-label="New session in projz, \/work\/projz\. Change the folder"/);
  assert.match(button, /<span>projz<\/span>/);
  assert.doesNotMatch(button, /disabled/);
  assert.match(draft({}), /disabled=""/, "without a handler the folder cannot change");
});

test("mention: the @ menu lists folders and files, marks the active one and a sensitive file", async () => {
  const { MentionMenu } = await import("../src/components/ChatView");
  const html = renderToString(
    React.createElement(MentionMenu, {
      entries: [
        { path: "src/", dir: true, sensitive: false },
        { path: "AGENTS.md", dir: false, sensitive: false },
        { path: ".env", dir: false, sensitive: true },
      ],
      active: 1,
      capped: false,
      onPick: () => undefined,
    }),
  );
  assert.match(html, /role="listbox" aria-label="Files"/);
  const options = html.match(/role="option"[\s\S]*?<\/button>/g) ?? [];
  assert.equal(options.length, 3);
  assert.match(options[0] ?? "", /aria-selected="false"[\s\S]*src\/[\s\S]*folder/);
  assert.match(options[1] ?? "", /aria-selected="true"[\s\S]*AGENTS\.md/);
  assert.match(options[2] ?? "", /\.env[\s\S]*sensitive/);
});

// A file picked with @ is clickable: in the sent message, and as a chip above
// the composer while the message is written. Real captured session detail.
test("mention links: the sent @file is a button that opens the file", () => {
  const session = loadJSON<SessionDetail>("mention-detail.json");
  const opened: string[] = [];
  const html = chat(view({ session, onOpenMention: (path: string) => opened.push(path) }));
  assert.match(html, /<button type="button" class="mention-link" title="Open src\/db\.ts">@src\/db\.ts<\/button>/);
  assert.match(html, /explain (<!-- -->)?<button/);
  // Without a folder to open from, the message stays plain text.
  const plain = chat(view({ session }));
  assert.equal(plain.includes("mention-link"), false);
  assert.match(plain, /explain @src\/db\.ts please/);
});

test("mention links: each picked file is a chip above the composer", async () => {
  const { Composer } = await import("../src/components/ChatView");
  const html = renderToString(
    React.createElement(Composer, {
      bootstrap: BOOT,
      disabled: false,
      active: false,
      stopping: false,
      approvalMode: "ask",
      onApprovalChange: () => undefined,
      onSend: () => undefined,
      onStop: () => undefined,
      initialText: "explain @src/db.ts and @AGENTS.md, not @src/ ",
      onOpenMention: () => undefined,
    } as never),
  );
  assert.match(html, /class="composer__mentions" aria-label="Attached files"/);
  const chips = html.match(/class="mention-chip"[^>]*>/g) ?? [];
  assert.equal(chips.length, 2);
  assert.match(html, /title="Open src\/db\.ts"/);
  assert.match(html, /title="Open AGENTS\.md"/);
});

test("mention links: the panel reads a picked file from the workspace route", async () => {
  const { workspaceFetchFile } = await import("../src/components/FileView");
  const captured = loadJSON<{
    read: { status: number; body: { path: string; text: string } };
    climb: { status: number; body: unknown };
    unknown: { status: number; body: unknown };
  }>("mention-file.json");
  const project = loadJSON<{ body: { id: string } }>("workspace-open.json").body.id;
  const urls: string[] = [];
  const answer = (status: number, body: unknown) =>
    (async (input: RequestInfo | URL) => {
      urls.push(String(input));
      return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
    }) as typeof fetch;
  await withFetch(answer(captured.read.status, captured.read.body), async () => {
    const file = await workspaceFetchFile(project)("ignored", "src/db.ts");
    assert.equal(file.path, "src/db.ts");
    assert.equal(file.text, captured.read.body.text);
  });
  assert.deepEqual(urls, [`/api/files/read?project=${project}&path=src%2Fdb.ts`]);
  await withFetch(answer(captured.climb.status, captured.climb.body), async () => {
    await assert.rejects(workspaceFetchFile(project)("ignored", "../projy/x"), /Invalid file path/);
  });
  // An id the server does not know is the same plain refusal.
  await withFetch(answer(captured.unknown.status, captured.unknown.body), async () => {
    await assert.rejects(workspaceFetchFile("w0000000000000000")("ignored", "src/db.ts"), /Invalid file path/);
  });
});

// The @ calls reach the server by project id; the client never sends a path.
test("project ids: the client asks for mentions and registers folders by id", async () => {
  const opened = loadJSON<{ status: number; body: unknown }>("workspace-open.json");
  const mentions = loadJSON<{ root: { status: number; body: unknown } }>("mentions.json");
  const calls: { url: string; method: string; body: string }[] = [];
  const impl = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    calls.push({ url, method: init?.method ?? "GET", body: typeof init?.body === "string" ? init.body : "" });
    const answer = url.includes("/api/workspaces/open") ? opened : mentions.root;
    return new Response(JSON.stringify(answer.body), { status: answer.status, headers: { "Content-Type": "application/json" } });
  }) as typeof fetch;
  await withFetch(impl, async () => {
    const client = new ApiClient();
    const body = await client.openWorkspace("/work/projz");
    assert.deepEqual(readOpenedWorkspace(body), { id: (opened.body as { id: string }).id, path: "/work/projz", name: "projz" });
    await client.fileMentions((opened.body as { id: string }).id, "");
  });
  assert.equal(calls[0]?.method, "POST");
  assert.equal(calls[0]?.url, "/api/workspaces/open");
  assert.deepEqual(JSON.parse(calls[0]?.body ?? "{}"), { path: "/work/projz" });
  assert.equal(calls[1]?.url, `/api/files/mentions?project=${(opened.body as { id: string }).id}&q=`);
});
