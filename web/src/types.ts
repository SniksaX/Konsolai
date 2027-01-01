// Types for the versioned web API contract in docs/web-api.md. The Go server
// is the source of truth; the fixtures in ./fixtures mirror every endpoint and
// event type and this file mirrors their JSON shape.

import type { Picked } from "./pick.ts";

export const API_VERSION = "v1" as const;

export type HistoryMode = "saved" | "not-saved";
export type SessionStatus = "finished" | "failed" | "active";
export type ModelStatus = "up" | "checking" | "online" | "degraded" | "offline" | "unknown";
export type ApprovalPolicy = "ask" | "all_safe";
export type TurnIntent = "answer" | "lookup" | "act" | "build";
export type EventKind = "USER" | "ASSISTANT" | "TOOL" | "CONTEXT";
export type Lane = "input" | "model" | "tools";

export interface ModelInfo {
  readonly name: string;
  readonly model: string;
  readonly remote: boolean;
  readonly status: ModelStatus;
  /** Its name in the settings; name is only a label, such as "main". */
  readonly entry?: string;
  /** What its server offers, when the settings have no model id. */
  readonly served?: string;
  /** It can read pictures. */
  readonly vision?: boolean;
}

export interface StatusModel {
  readonly name: string;
  readonly model: string;
  readonly remote: boolean;
  readonly status: ModelStatus;
  readonly entry?: string;
  readonly served?: string;
  readonly vision?: boolean;
  readonly checked_at: string;
}

export interface StatusResponse {
  /** The badge text when shell commands run without the sandbox; absent otherwise. */
  readonly sandbox?: string;
  /** Why there is no sandbox, and what the user can do about it. */
  readonly sandbox_why?: string;
  readonly sandbox_fix?: string;
  /** The check has answered and commands run in the sandbox. */
  readonly sandbox_on?: boolean;
  readonly models: readonly StatusModel[];
}

export interface Capabilities {
  readonly web: boolean;
  readonly trajectory: boolean;
  readonly commands: boolean;
  readonly files: boolean;
}

export interface Bootstrap {
  readonly version: typeof API_VERSION;
  readonly app: string;
  readonly cwd: string;
  /** The home folder of the user, to write a path as "~/shop". */
  readonly home?: string;
  readonly history: HistoryMode;
  readonly models: readonly ModelInfo[];
  readonly approval: ApprovalPolicy;
  readonly capabilities: Capabilities;
  /** Present when a turn is running, so a reload can reattach to it. */
  readonly active_turn?: ActiveTurn | null;
  /** v0.8: every running turn in this process (possibly several sessions). */
  readonly active_turns?: readonly ActiveTurn[];
  /** v0.8 R11: terminal palettes exported by the server (amber first). */
  readonly themes?: readonly ThemeInfo[];
  /** WEB-24 F13: the effective theme from bootstrap (symmetric with appearance). */
  readonly theme?: ThemePreference;
  /** v0.8 R11: appearance mode from the current config. */
  readonly appearance?: AppearanceInfo;
  /** v0.8 R3: the process default approval mode. */
  readonly approval_mode?: ApprovalPolicy;
  /** WEB-30 T2: the runtime store-disabled banner line; absent when healthy. */
  readonly store_warning?: string;
  /** The badge text when shell commands run without the sandbox; absent otherwise. */
  readonly sandbox?: string;
  /** Why there is no sandbox, and what the user can do about it. */
  readonly sandbox_why?: string;
  readonly sandbox_fix?: string;
  /** The check has answered and commands run in the sandbox. */
  readonly sandbox_on?: boolean;
  /** True while no config file exists: the page offers the first-run setup. */
  readonly setup_needed?: boolean;
}

/** A code session works in a folder; a chat has none. */
export type SessionKind = "code" | "chat";

export interface SessionSummary {
  readonly id: string;
  /** Absent on an older server: a code session. */
  readonly kind?: SessionKind;
  readonly title: string;
  readonly status: SessionStatus;
  readonly age_ms: number | null;
  readonly updated_at: string | null;
  /** v0.8 R3: the session's approval mode; absent on older adapters. */
  readonly approval_mode?: ApprovalPolicy;
  /** The model of this session, by its name in the settings; absent before the first turn. */
  readonly model?: string;
  /** When its turns may use sub-agents, when the user chose it here. */
  readonly sub_agents?: string;
  /** v0.8 R5: the session workspace (cwd). */
  readonly cwd?: string;
  /** WEB-30 T2: sanitized reason of the session's last failed turn. */
  readonly last_reason?: string;
  /** The project with shared files and rules; absent for a chat by itself. */
  readonly project_id?: number;
  /** The project of its folder, when the user put the session into another one. */
  readonly project_home?: number;
}

export interface ProjectGroup {
  readonly id: string;
  readonly name: string;
  readonly sessions: readonly SessionSummary[];
  /** v0.8 R5: the workspace directory of the group, when the server sends it. */
  readonly workspace?: string;
  /** The server's project id for that folder (the @ routes take it, never a path). */
  readonly workspaceId?: string;
  /** WEB-24 F4: display label from project prefs (display only). */
  readonly label?: string;
  /** WEB-24 F4: hidden by project prefs; the page toggle reveals it. */
  readonly hidden?: boolean;
  /** WEB-24 F4: 1 when nested under another project (one level only). */
  readonly depth?: number;
  /** The group of the chats. It is no project. */
  readonly chats?: boolean;
}

export interface SessionsResponse {
  readonly projects: readonly ProjectGroup[];
}

export type Role = "user" | "assistant" | "tool" | "system";

export interface ToolCallFunction {
  readonly name: string;
  readonly arguments: string;
}

export interface ToolCall {
  readonly id: string;
  readonly type?: string;
  readonly function: ToolCallFunction;
}

/** One stored picture of a message. */
export interface Attachment {
  readonly hash: string;
  readonly type: string;
  readonly name: string;
  readonly width: number;
  readonly height: number;
}

export interface Message {
  readonly seq: number;
  readonly role: Role;
  readonly content: string;
  readonly html: string | null;
  readonly tool_calls: readonly ToolCall[] | null;
  readonly tool_call_id: string | null;
  readonly cwd: string | null;
  /** R2: tool-role content is capped server-side and carries the marker. */
  readonly content_truncated?: boolean;
  /** Original byte size, present with content_truncated. */
  readonly content_bytes?: number;
  /** When it was stored (RFC 3339); absent when the server does not know it. */
  readonly created_at?: string;
  /** The pictures of a user message; absent without any. */
  readonly attachments?: readonly Attachment[];
  /** The element of the running app that went with a user message, see readPicked. */
  readonly picked?: unknown;
}

export interface TurnStatsDetail {
  readonly turn?: number | string;
  /** 0.7.1: the seq of the turn's user message (turn attribution). */
  readonly user_seq?: number;
  /** 0.7.1: the user message time (RFC 3339). */
  readonly started_at?: string;
  /** 0.7.1: the model id that served the turn's last provider call. */
  readonly model?: string;
  readonly duration_ms?: number;
  readonly prompt_tokens?: number;
  readonly completion_tokens?: number;
  readonly model_calls?: number;
  readonly actions?: number;
  readonly files_changed?: number;
  /** v0.8.3: the 429 waits of the turn's model calls; absent when none. */
  readonly rate_limits?: readonly TrajectoryRateLimit[];
  /** v0.8.3: cached prompt tokens and the prompt tokens of the calls that
   * reported them; generation time and its completion tokens. */
  readonly cached_tokens?: number;
  readonly cache_prompt_tokens?: number;
  readonly generation_ms?: number;
  readonly generation_tokens?: number;
  /** How an act or build turn ended; absent when the server does not know it. */
  readonly flow?: TurnFlow;
  /** The shared files that the model read (read with readTurnShared). */
  readonly shared?: unknown;
}

/** The stored end of a turn: which flow it used and what became of its files. */
export interface TurnFlow {
  readonly flow: "auto" | "try_first" | "plan_first";
  /** kept, dropped, stopped, no changes, finished, not finished. */
  readonly outcome: string;
  /** The files that were kept; only a try-first turn has it. */
  readonly kept?: number;
  readonly check?: string;
  readonly steps?: number;
  /** Files were kept and all of them were taken back since. */
  readonly undone?: boolean;
  /** How the app that the turn built can be started. */
  readonly start?: AppStart;
}

/** The command that keeps an app running, and its port, 0 when it is not known. */
export interface AppStart {
  readonly command: string;
  readonly port: number;
}

export interface SessionAction {
  readonly seq: number;
  readonly tool: string;
  readonly kind: string;
  readonly decision: string;
  readonly is_error: boolean;
  readonly duration_ms: number | null;
  readonly output: string | null;
  /** WEB-31: the process exit status when the action recorded one. */
  readonly exit_code?: number | null;
  /** WEB-31: display command of a shell action (workspace root as "."). */
  readonly command?: string;
  /** R2: output is capped server-side and carries the marker. */
  readonly output_truncated?: boolean;
  readonly output_bytes?: number;
  /** WEB-33: outcome details the backend records for a refused/timed-out action. */
  readonly blocked?: boolean;
  readonly denied?: boolean;
  readonly timeout?: boolean;
  readonly timed_out?: boolean;
  readonly reason?: string | null;
  /** 0.7.1: the model's tool call id (matches the live tool frames). */
  readonly call_id?: string;
  /** 0.7.1: the one display target (path, command, pattern or URL). */
  readonly target?: string;
  /** 0.7.1: workspace-relative file the row links to (absent: no link). */
  readonly path?: string;
  /** 0.7.1: when the call started (RFC 3339); absent on legacy rows. */
  readonly started_at?: string;
  /** 0.7.1: refused by the plan gate; it runs once a plan is approved. */
  readonly waiting?: boolean;
  /** The command already succeeded in this turn, so it was not repeated. */
  readonly repeated?: boolean;
  /** v0.8.3: the model's short description of the call, when it gave one. */
  readonly description?: string;
  /** v0.8.3: the folder a shell call named; absent for the workspace root. */
  readonly cwd?: string;
  /** Where a shell command ran; absent when it was not recorded. */
  readonly place?: CommandPlace;
  /** The lines of exactly this edit; absent when they are not known. */
  readonly added?: number;
  readonly removed?: number;
}

export interface FileChange {
  readonly path: string;
  readonly existed: boolean;
  readonly before_hash: string | null;
  readonly after_hash: string | null;
  readonly diff: string | null;
  /** R2: diff is capped server-side; the page must not cap it again. */
  readonly diff_truncated?: boolean;
  /** Original byte size, present with diff_truncated. */
  readonly diff_bytes?: number;
  /** 0.7.1: the stored seq (turn attribution) and the +N -M line counts. */
  readonly seq?: number;
  readonly added?: number;
  readonly removed?: number;
  readonly is_new?: boolean;
  readonly is_deleted?: boolean;
  /** Set when path is a new folder kept as one change. */
  readonly file_count?: number;
}

export interface SessionDetail {
  readonly id: string;
  readonly kind?: SessionKind;
  readonly title: string;
  readonly status: SessionStatus;
  readonly created_at: string;
  readonly updated_at: string;
  readonly messages: readonly Message[];
  readonly actions: readonly SessionAction[];
  readonly file_changes: readonly FileChange[];
  /** Older file changes exist and are not in file_changes. */
  readonly file_changes_more?: boolean;
  /** The session's folder below the project root, when it is not the root. */
  readonly folder?: string;
  /** The branch or short commit there; null without git, absent when unknown. */
  readonly branch?: string | null;
  /** R2: more (older) messages exist before this page. */
  readonly has_more?: boolean;
  /** R2: opaque cursor for the next older page (null on the oldest page). */
  readonly next_cursor?: string | null;
  /** Present while a turn is running in this session. */
  readonly active_turn?: ActiveTurn | null;
  /** WEB-33 C: stored per-turn totals for the finished turn footer. */
  readonly turn_stats?: TurnStatsDetail | null;
  /** v0.8: the session's stored read-only scouts (read with readAgentRuns). */
  readonly agent_runs?: readonly unknown[];
  /** v0.10.0 group 4: the session's task board (read with readAgentTasks). */
  readonly agent_tasks?: readonly unknown[];
  /** 0.7.1: stats of every loaded turn, keyed by user_seq. */
  readonly turns?: readonly TurnStatsDetail[];
  /**
   * WEB-32b: a generated summary of the recorded actions, used as the Answer
   * when the turn produced no final assistant message.
   */
  readonly answer_fallback?: { readonly text: string; readonly generated: boolean } | null;
  /** v0.8 R3: the session's approval mode, used by the composer selector. */
  readonly approval_mode?: ApprovalPolicy;
  /** The model of this session, by its name in the settings; absent before the first turn. */
  readonly model?: string;
  /** When its turns may use sub-agents, when the user chose it here. */
  readonly sub_agents?: string;
  /** v0.8 R5: the session workspace (cwd). */
  readonly cwd?: string;
  /** WEB-30 T2: sanitized reason of the session's last failed turn. */
  readonly last_reason?: string;
  /** The work of the last "Keep nothing" is still there and can come back. */
  readonly bring_back?: boolean;
  /** The last turn failed, and this model would have served it. */
  readonly use_model?: UseModel;
  /** The last turn failed only because of the connection to the model. */
  readonly go_on?: boolean;
  /** The project of the session; null for a chat by itself. */
  readonly project?: { readonly id: number; readonly name: string } | null;
  /** The team that works in it. */
  readonly team?: { readonly id: number; readonly name: string; readonly general: boolean; readonly project_id: number | null } | null;
}

/** The one model that a server offers when it does not have the saved one. */
export interface UseModel {
  /** Its name in the settings. */
  readonly entry: string;
  /** The full id that the server names. */
  readonly model: string;
}

/** WEB-25 G3: request timing for one model call / tool call. */
export interface TrajectoryTiming {
  readonly started_at: string | null;
  readonly duration_ms: number | null;
  readonly first_token_ms: number | null;
  readonly generation_ms: number | null;
  readonly throughput_tps: number | null;
  /** v0.8.1: total 429 wait before the call answered, apart from duration_ms. */
  readonly rate_limit_wait_ms?: number;
}

/** v0.8.1: one 429 wait of a model call. */
export interface TrajectoryRateLimit {
  readonly attempt: number;
  readonly retry_after_s: number;
  readonly waited_ms: number;
}

/** WEB-25 G3: token breakdown; absent fields are "not recorded". */
export interface TrajectoryTokens {
  readonly prompt: number | null;
  readonly completion: number | null;
  readonly reasoning: number | null;
  /** v0.8.3: prompt tokens served from the provider's cache; absent when unknown. */
  readonly cached?: number;
}

/** WEB-25 G3: one tool-call block kept by the model call. */
export interface TrajectoryToolCall {
  readonly id: string;
  readonly name: string;
  readonly arguments: string;
}

export interface TrajectoryEvent {
  readonly id: string;
  readonly kind: EventKind;
  readonly lane: Lane;
  readonly summary: string;
  readonly detail: string | null;
  readonly start: string | null;
  readonly duration_ms: number | null;
  /** Historic numeric count or the WEB-24 token breakdown object. */
  readonly tokens: number | TrajectoryTokens | null;
  readonly result: string | null;
  /** WEB-24 extended fields; all optional for old/partial servers. */
  readonly turn?: number | null;
  readonly step?: number | null;
  readonly schema?: string | null;
  readonly result_preview?: string | null;
  readonly timing?: TrajectoryTiming | null;
  readonly reasoning?: string | null;
  readonly tool_calls?: readonly TrajectoryToolCall[] | null;
  /** v0.7.2: the process exit status of a tool row, absent when it has none. */
  readonly exit_code?: number | null;
  /** v0.7.2: "denied: <reason>" on a refused tool row only. */
  readonly decision?: string | null;
  /** v0.8.1: the 429 waits of the step's model call; absent when none. */
  readonly rate_limits?: readonly TrajectoryRateLimit[];
  /** v0.7.2: the row predates the recorded timing/tokens (migrations 0014/0016). */
  readonly legacy?: boolean;
  /** v0.8.3: a tool row's short description, shown instead of the summary. */
  readonly description?: string;
  /** v0.9.0: the agent id of an agent's model call or tool event; absent for the lead. */
  readonly agent?: string;
}

export interface TrajectoryResponse {
  readonly events: readonly TrajectoryEvent[];
  /** The server's real event count; present on WEB-29+ servers. */
  readonly total_count?: number;
}

export interface TurnRequest {
  readonly text: string;
  readonly intent?: TurnIntent;
  readonly model?: string;
  /** Continue this session. Absent starts a new one. */
  readonly session_id?: string;
  /** Per-turn approval mode: ask, or all_safe to auto-approve safe questions. */
  readonly approval?: ApprovalPolicy;
  /** v0.9.0: the turn's effort preset (low, medium or max). */
  readonly effort?: "low" | "medium" | "max";
  /** When this turn may use sub-agents; omitted keeps the setting. */
  readonly sub_agents?: "auto" | "on" | "off";
  /** v0.8 R5/R8: absolute workspace directory for a NEW session. */
  readonly workspace?: string;
  /** Only for a new session. A chat has no workspace. */
  readonly kind?: SessionKind;
  /** The element that the user picked in the running app. The server reads its line again. */
  readonly pick?: Picked;
  /** Only for a new session: the project that it belongs to. */
  readonly project?: number;
  /** Only for a new session: the team that works in it. */
  readonly team?: number;
  /** The conversation of the general lead from which the user sends it. It hears of the end. */
  readonly from_general?: string;
  /** Only with from_general and for a new session: its short name. */
  readonly title?: string;
}

export interface TurnCreated {
  readonly turn_id: string;
  readonly session_id: string;
}

export type QuestionKind =
  | "plan_approval"
  | "outside_plan"
  | "remote_confirm"
  | "mcp_private"
  | "set_confirm"
  | "index_confirm"
  | "run_confirm"
  | "undo_confirm"
  | "sensitive_write"
  | "run_written_file"
  | "clarify"
  | "host_command"
  | "keep_files"
  | "show_plan"
  | "start_app"
  | "start_teams"
  // The last check of a turn runs. The question goes away when it ends.
  | "check_running";

/** The wire answer values the core offers; yes/no cover remote and MCP
 * confirmations, which the server maps onto approve/reject. */
export type Decision =
  | "approve"
  | "reject"
  | "approve_all"
  | "quit"
  | "yes"
  | "no"
  // v0.8.2: the clarifying question's options 1 to 3, something else (4) and skip.
  | "option_1"
  | "option_2"
  | "option_3"
  | "option_4"
  | "skip"
  // Some groups of a keep_files question; text holds their numbers.
  | "keep_some"
  // The keep_files question of a turn that worked first: go on with what the
  // user typed, or as before.
  | "change"
  | "continue"
  // A remote model for every chat, until it is taken back in the settings.
  | "always"
  // A check that failed because a service on this machine does not answer.
  | "Start it and retry"
  | "Continue without this check"
  | "Stop";

export interface QuestionChoice {
  readonly label: string;
  readonly decision: Decision;
}

/** Where a shell command ran. "host" is outside the sandbox. */
export type CommandPlace = "sealed" | "network" | "host";

/** One file of a question. `files` is above zero for a folder, which has no diff. */
export interface ReviewFile {
  readonly path: string;
  readonly kind: "changed" | "new" | "deleted" | "link" | "packages";
  readonly added: number;
  readonly removed: number;
  readonly files?: number;
  readonly deleted?: number;
  readonly test?: boolean;
  readonly approved?: boolean;
  readonly runs_later?: boolean;
  /** Why to look at it first, such as "can run code later, 808 lines". */
  readonly matters?: string;
  readonly why?: string;
  readonly scripts?: string;
  readonly hidden?: string;
}

export interface ReviewItem {
  readonly path: string;
  readonly text?: string;
  readonly added?: number;
  readonly removed?: number;
  readonly approved?: boolean;
}

export interface ReviewCheck {
  readonly command: string;
  readonly folder?: string;
  readonly again: boolean;
  readonly why?: string;
  readonly result: "passed" | "failed" | "unclear";
  readonly text: string;
  readonly exit: number;
  /** The same command failed earlier in this turn; only on a check that passed. */
  readonly failed_before?: boolean;
  readonly millis?: number;
  readonly output?: string;
  readonly notes?: readonly string[];
}

export interface ReviewFolder {
  readonly path: string;
  readonly packages: number;
  readonly files: number;
  readonly programs: number;
  readonly old?: number;
  readonly replaced?: number;
  readonly deleted?: number;
}

export interface ReviewInstall {
  readonly command: string;
  readonly packages: number;
  readonly files: number;
  readonly programs: number;
  readonly replaced?: number;
  readonly deleted?: number;
  readonly folders?: readonly ReviewFolder[];
  readonly lock?: readonly ReviewItem[];
}

export interface ReviewParts {
  readonly why: string;
  readonly what: string;
  readonly names?: readonly string[];
}

export interface ReviewStay {
  readonly path: string;
  readonly why: string;
  readonly text: string;
  readonly command: string;
}

export interface ReviewCommand {
  readonly command: string;
  readonly place: CommandPlace;
  readonly exit: number;
  readonly no_exit?: boolean;
  readonly note?: string;
  readonly partly?: boolean;
}

/**
 * One folder of build output, such as ".next", or what test commands left. Its
 * files are not in the files of the review, and it is kept only when the answer
 * keep_some has its number, which counts from 1.
 */
export interface ReviewExtra {
  readonly folder: string;
  /** It is what test commands left, and names has every file. */
  readonly tests?: boolean;
  readonly files: number;
  /** How many of them no diff can show. */
  readonly no_diff?: number;
  /** How many more cannot be copied in any case. */
  readonly left?: number;
  readonly network?: boolean;
  readonly command: string;
  readonly names: readonly string[];
  /** Git ignores the folder, so its files are in no diff of git. */
  readonly ignored?: boolean;
}

/** The facts of the question at the end of a try-first turn. `detail` says the same as text. */
/** What Konsolai saw when it opened the page of the changes, or why nobody looked. */
export interface ReviewLook {
  readonly why?: string;
  /** The end of what the app wrote, when it did not start. */
  readonly output?: string;
  readonly page?: string;
  readonly found?: readonly string[];
  readonly notes?: readonly string[];
  readonly views?: readonly ReviewView[];
  readonly millis?: number;
}

/** The page on one screen. Without a hash there is no picture. */
export interface ReviewView {
  readonly name: string;
  readonly width: number;
  readonly hash?: string;
  readonly picture_width?: number;
  readonly picture_height?: number;
}

export interface Review {
  readonly stopped?: string;
  /** It stopped the same way as before the last "go on". */
  readonly same_again?: boolean;
  /** Says of a turn that stopped early that nobody checked the whole. */
  readonly not_whole?: string;
  /** The user stopped the turn, and this asks about the work so far. */
  readonly by_user?: boolean;
  /** What is ready while the turn still works on the rest. Then no answer throws work away. */
  readonly part?: string;
  readonly problem?: string;
  readonly check?: ReviewCheck;
  readonly not_tested?: string;
  readonly look?: ReviewLook;
  readonly files?: readonly ReviewFile[];
  readonly extras?: readonly ReviewExtra[];
  readonly installs?: readonly ReviewInstall[];
  readonly parts?: readonly ReviewParts[];
  readonly locks?: readonly ReviewItem[];
  readonly stays?: readonly ReviewStay[];
  readonly left_out?: readonly ReviewItem[];
  readonly links?: string;
  readonly refused?: readonly ReviewItem[];
  readonly refused_parts?: readonly ReviewParts[];
  readonly conflicts?: readonly string[];
  readonly commands?: readonly ReviewCommand[];
  readonly size?: readonly string[];
  readonly added: number;
  readonly removed: number;
  readonly packages: number;
}

/** The facts of a host_command question. */
export interface Access {
  readonly command: string;
  readonly folder?: string;
  readonly network?: boolean;
  readonly host?: boolean;
  readonly no_sandbox?: boolean;
  readonly install_scripts?: boolean;
  readonly why?: string;
  readonly notes?: readonly string[];
  readonly lent?: readonly ReviewFile[];
  readonly unseen?: readonly string[];
  readonly downloads?: readonly string[];
}

/** The plan of a show_plan question. */
export interface ShowPlan {
  readonly title: string;
  readonly steps: readonly { readonly what: string; readonly how: string }[];
  /** One sentence why it is done like this. */
  readonly why: string;
  readonly needs_network: boolean;
  /** Why it is asked, "" when the model chose to. */
  readonly because: string;
}

/** What a start_app question asks about. */
export interface StartApp {
  readonly command: string;
  /** Relative to the project, "." for its root. */
  readonly folder: string;
  /** 0 when it is not known. */
  readonly port: number;
  /** The command of the app that is stopped first, or "". */
  readonly replaces: string;
}

/** What a general lead wants to start, or the message that goes back to a team. */
export interface TeamsPlan {
  readonly parts: readonly { readonly team: string; readonly message: string; readonly after: readonly string[]; readonly money: number }[];
  /** The most that the teams can use together, and that the general lead can use itself. */
  readonly teams: number;
  readonly lead: number;
  readonly back: boolean;
}

export interface Question {
  readonly question_id: string;
  readonly kind: QuestionKind;
  readonly title: string;
  readonly detail: string;
  readonly choices: readonly QuestionChoice[];
  readonly default?: string;
  /** The clarifying question's three option texts, or the groups of a keep_files question. */
  readonly options?: readonly string[];
  /** The diffs a keep_files question is about, one file after the other. */
  readonly diff?: string;
  /** The detail is a diff or Konsolai's own text, so it gets no line numbers. */
  readonly plain?: boolean;
  /** A keep_files question of a try-first turn has review, a host_command question access. */
  readonly review?: Review;
  /** The files of a keep_files question with groups to look at first. */
  readonly matters?: readonly ReviewFile[];
  readonly access?: Access;
  readonly plan?: ShowPlan;
  readonly app?: StartApp;
  readonly teams?: TeamsPlan;
  /** What a remote_confirm question about the shared files of a project is about. */
  readonly shared?: SharedCard;
}

/** The files of a project that would go to a remote host. */
export interface SharedCard {
  readonly project: string;
  readonly host: string;
  readonly files: readonly string[];
}

export interface AnswerRequest {
  readonly question_id: string;
  /** The stable decision id of one offered choice; the label is presentation only. */
  readonly decision: Decision;
  /** The typed answer of a clarifying question's option_4, the group numbers of keep_some, or the text of change. */
  readonly text?: string;
}

// Event payloads, mirroring internal/event's JSON. Durations are nanoseconds.
export interface TurnStartedData {
  readonly session?: string;
  readonly intent?: string;
  readonly model?: string;
  readonly role?: string;
  readonly remote?: boolean;
}

export interface BusyData {
  readonly id: string;
  readonly label?: string;
  readonly on: boolean;
}

export interface TextDeltaData {
  readonly text: string;
}

export type AnswerKind = "stream" | "final";

export interface AnswerEndedData {
  readonly text: string;
  readonly kind: AnswerKind;
}

export interface ToolStartedData {
  readonly id: string;
  readonly tool: string;
  readonly summary?: string;
  readonly in_plan?: boolean;
  readonly outside_plan?: boolean;
  readonly approved_all?: boolean;
  readonly skipped?: string;
  readonly notes?: boolean;
  /** v0.8.3: the model's short description of the call, when it gave one. */
  readonly description?: string;
}

export interface ToolFinishedData {
  readonly id: string;
  readonly ok: boolean;
  readonly summary?: string;
  readonly meta?: string;
  readonly duration_ns: number;
  /** Where a shell command ran. */
  readonly place?: CommandPlace;
  /** The lines of exactly this edit; absent when they are not known. */
  readonly added?: number;
  readonly removed?: number;
}

export interface ToolRejectedData {
  readonly id: string;
  readonly tool: string;
  readonly reason: string;
  readonly args?: string;
  /** The command already succeeded in this turn, so it was not repeated. */
  readonly repeated?: boolean;
}

export interface PlanData {
  readonly summary: string;
  readonly preview?: string;
  readonly steps?: readonly string[];
  readonly files?: readonly string[];
  readonly commands?: readonly string[];
  readonly mcp_tools?: readonly string[];
  readonly absolute_paths?: readonly string[];
  /** The files that run code later: each of them asks again. */
  readonly later?: readonly string[];
  /** The commands run in the sandbox. */
  readonly sealed?: boolean;
}

export interface PlanShownData {
  readonly plan: PlanData;
}

export interface ConfirmRequiredData {
  readonly question: Question;
}

export interface DiffStatData {
  readonly files: readonly string[];
}

export interface FileChangedData {
  readonly path: string;
  readonly kind?: string;
  readonly additions?: number;
  readonly deletions?: number;
  /** v0.8 R6: live file_changed carries the stored-change fields. */
  readonly is_new?: boolean;
  readonly is_deleted?: boolean;
  /** Set when path is a new folder kept as one change. */
  readonly file_count?: number;
  readonly lines_added?: number;
  readonly lines_removed?: number;
  readonly diff?: string;
  readonly truncated?: boolean;
  readonly original_bytes?: number;
}

export interface ServingModel {
  readonly name?: string;
  readonly id?: string;
  readonly role?: string;
  readonly remote?: boolean;
}

export interface Pricing {
  readonly remote?: boolean;
  readonly price_in?: number;
  readonly price_out?: number;
}

export interface TurnStats {
  readonly steps: number;
  readonly rejects: number;
  readonly outside_plan: number;
  readonly mcp_calls?: number;
  readonly reasoning_tokens?: number;
  readonly max_step_ns: number;
  readonly prompt_tokens?: number;
  readonly completion_tokens?: number;
  readonly model_time_ns?: number;
  readonly tool_time_ns?: number;
  readonly intent?: string;
  readonly serving: ServingModel;
  readonly pricing: Pricing;
}

export interface StatsReadyData {
  readonly stats: TurnStats;
}

export type NoticeLevel = "info" | "warn" | "error" | "muted";

/** What a yes at the end of a turn kept. */
export interface KeptData {
  /** Names it, such as "3 files" and "35 packages". */
  readonly size: readonly string[];
  /** The project is a git repository. */
  readonly commit: boolean;
  /** An undo can take it back. */
  readonly undo: boolean;
}

export interface NoticeData {
  readonly level: NoticeLevel;
  readonly text: string;
  readonly kept?: KeptData;
  /** The line about an extra try, which goes when the call went through. */
  readonly retry?: boolean;
}

/** Says whether the turn works in a sealed copy and asks at the end. */
export interface TurnFlowData {
  readonly try_first: boolean;
}

export interface TurnEndedData {
  /**
   * The shipped server maps exit 6 to "refused" and exit 7 to
   * "done_with_warnings" (stopped after a passing check); older adapters may not.
   */
  readonly status: "finished" | "aborted" | "failed" | "refused" | "done_with_warnings";
  readonly exit_code: number;
  /** Sanitized human reason, sent by the server for failed and aborted turns. */
  readonly reason?: string;
  /** WEB-32b: server-generated summary when the model produced no final text. */
  readonly fallback_summary?: string;
  readonly generated?: boolean;
  /** WEB-33 C: turn wall time and the summed provider-call tokens. */
  readonly duration_ms?: number;
  readonly prompt_tokens?: number;
  readonly completion_tokens?: number;
  /** How the app that the turn built can be started. */
  readonly start?: AppStart;
}

/** The final frame of a turn, kept for the footer after the stream ends. */
export interface TurnOutcome {
  readonly status: TurnEndedData["status"];
  readonly exitCode: number;
  /** Sanitized reason from turn_ended, shown next to the exit badge. */
  readonly reason?: string;
  /** WEB-33 C: wall time and summed tokens from the live turn_ended frame. */
  readonly durationMs?: number;
  readonly promptTokens?: number;
  readonly completionTokens?: number;
  readonly start?: AppStart;
  readonly useModel?: UseModel;
  /** Only the connection to the model failed, so the same work can go on. */
  readonly goOn?: boolean;
}

/**
 * One running turn as reported by GET /api/turns/active and as embedded in
 * bootstrap and session detail. This is the reattach contract: the pending
 * question is the same shape as the SSE question data, last_event_id is the
 * newest ring id at snapshot time.
 */
export interface ActiveTurn {
  readonly turn_id: string;
  readonly session_id: string;
  readonly status: string;
  readonly started_at: string;
  /** The seq of the stored user message the turn answers. */
  readonly user_seq?: number;
  readonly intent: string;
  readonly model: string;
  readonly pending_question: Question | null;
  /** Newest ring id at snapshot time; the server sends a JSON number and the
   * client normalizes it to a decimal string. */
  readonly last_event_id: string;
  /** v0.8 R8/R13: the session cwd and the running details. All optional so an
   * older adapter (or a recorded pre-0.8 fixture) still parses. */
  readonly workspace?: string;
  readonly running?: boolean;
  readonly model_state?: ActiveModelState | null;
  readonly running_tools?: readonly RunningTool[];
  /** v0.8.3: the approved plan and its reported steps, for the to-do panel. */
  readonly plan?: { readonly summary: string; readonly steps: readonly string[] };
  readonly plan_progress?: readonly ActivePlanStep[];
  /** The turn works in a sealed copy and asks at the end. Absent until known. */
  readonly try_first?: boolean;
  /** How long the user's questions waited so far, the open one too. */
  readonly waited_ms?: number;
}

/** v0.8 R13: the model call phase of one running turn. */
export type ModelPhase = "waiting_first_token" | "thinking" | "streaming";

export interface ActiveModelState {
  readonly phase: ModelPhase | string;
  /** Streamed delta count once the model produces tokens. */
  readonly tokens: number | null;
  readonly elapsed_ms: number | null;
}

/** v0.8 R13: one running tool of one active turn. */
export interface RunningTool {
  readonly id: string;
  readonly tool: string;
  readonly summary: string;
  readonly started_at: string;
  readonly elapsed_ms: number | null;
  readonly waiting_for_answer: boolean;
  /** Live stdout/stderr so far, capped by the server. */
  readonly output: string;
  readonly truncated: boolean;
}

export interface QuestionData {
  readonly question_id: string;
  readonly kind: QuestionKind;
  readonly title: string;
  readonly detail: string;
  readonly choices: readonly QuestionChoice[];
  readonly default?: string;
  readonly options?: readonly string[];
  readonly review?: Review;
  readonly access?: Access;
  readonly plan?: ShowPlan;
  readonly app?: StartApp;
}

export interface ContextResetData {
  readonly reason?: string;
}

export interface StreamClosedData {
  readonly reason?: string;
}

export type WireEventType =
  | "turn_started"
  | "busy"
  | "text_delta"
  | "answer_ended"
  | "tool_started"
  | "tool_finished"
  | "tool_rejected"
  | "plan_shown"
  | "confirm_required"
  | "diff_stat"
  | "file_changed"
  | "stats_ready"
  | "notice"
  | "turn_ended"
  | "model_status"
  | "tool_output"
  | "model_call"
  | "agent_started"
  | "agent_ended"
  | "agent_spawn"
  | "agent_wait"
  | "reasoning_delta"
  | "model_retry"
  | "plan_progress";

export type StreamEventType = WireEventType | "turn_flow" | "team_run" | "agent_now" | "question" | "question_ended" | "context_reset" | "stream_closed";

export interface StreamEventMap {
  readonly turn_started: TurnStartedData;
  readonly turn_flow: TurnFlowData;
  readonly busy: BusyData;
  readonly text_delta: TextDeltaData;
  readonly answer_ended: AnswerEndedData;
  readonly tool_started: ToolStartedData;
  readonly tool_finished: ToolFinishedData;
  readonly tool_rejected: ToolRejectedData;
  readonly plan_shown: PlanShownData;
  readonly confirm_required: ConfirmRequiredData;
  readonly diff_stat: DiffStatData;
  readonly file_changed: FileChangedData;
  readonly stats_ready: StatsReadyData;
  readonly notice: NoticeData;
  readonly turn_ended: TurnEndedData;
  readonly model_status: ModelStatusData;
  readonly tool_output: ToolOutputData;
  readonly model_call: ModelCallData;
  readonly agent_started: AgentStartedData;
  readonly agent_ended: AgentEndedData;
  readonly agent_spawn: AgentSpawnData;
  readonly agent_wait: AgentWaitData;
  readonly reasoning_delta: ReasoningDeltaData;
  readonly model_retry: ModelRetryData;
  readonly plan_progress: PlanProgressData;
  readonly team_run: TeamRunData;
  readonly agent_now: AgentNowData;
  readonly question: QuestionData;
  readonly question_ended: { readonly question_id: string };
  readonly context_reset: ContextResetData;
  readonly stream_closed: StreamClosedData;
}

/** The state of the run of a team, see teamBoard.ts. */
export interface TeamRunData {
  readonly board: unknown;
  readonly report: string;
}

/** What a worker of a team does between two steps, see memberNow.ts. */
export interface AgentNowData {
  readonly agent: string;
  readonly phase: string;
  readonly tokens: number;
  readonly text: string;
  /** When a command or a look began. */
  readonly since?: number;
}

/** A model call failed on its way and is made again. What came of it is void. */
export interface ModelRetryData {
  readonly reason: string;
  readonly attempt: number;
  readonly of: number;
  readonly wait_ms: number;
  /** The call waits until the connection is back, at most wait_ms. */
  readonly offline?: boolean;
  readonly agent?: string;
}

/** v0.8.3: a plan step's status; step is its 1-based index in plan.steps. */
export type PlanStepStatus = "in_progress" | "done" | "failed" | "skipped";

/** v0.10.0 group 4: an agent_spawn frame (additive; the board data itself is
 *  read from the session-detail agent_tasks rows). */
export interface AgentSpawnData {
  readonly agent?: string;
  readonly task?: string;
  readonly depends_on?: readonly string[];
}

/** v0.10.0 group 4: an agent_wait frame (a task waiting on a dependency). */
export interface AgentWaitData {
  readonly agent?: string;
  readonly task?: string;
  readonly on?: string;
}

export interface PlanProgressData {
  readonly step: number;
  readonly status: PlanStepStatus;
  /** The call's short description, masked. */
  readonly note?: string;
  /** v0.10.0: the agent/task id that worked this plan step (additive). */
  readonly agent?: string;
  readonly task?: string;
  /** The server's frame time (RFC 3339). */
  readonly started_at?: string;
}

/** v0.8.3: one reported step in the active-turn snapshot. */
export interface ActivePlanStep {
  readonly step: number;
  readonly status: PlanStepStatus;
  readonly note?: string;
  /** v0.10.0 additive: the agent/task id that worked this plan step. */
  readonly agent?: string;
  readonly task?: string;
  readonly started_at?: string;
  readonly ended_at?: string;
}

/** v0.8.3: one coalesced, masked piece of the model's reasoning. */
export interface ReasoningDeltaData {
  readonly delta: string;
  readonly agent?: string;
}

/** v0.8 R13: coalesced model-call progress for one running turn. */
export interface ModelStatusData {
  readonly phase: ModelPhase | string;
  readonly tokens?: number;
  readonly elapsed_ms?: number;
}

/** WEB-25 G3: one completed model call, emitted after each call. */
export interface ModelCallData {
  readonly model?: string;
  readonly started_at?: string;
  readonly duration_ms?: number;
  readonly first_token_ms?: number | null;
  readonly generation_ms?: number | null;
  readonly prompt_tokens?: number | null;
  readonly completion_tokens?: number | null;
  readonly reasoning_tokens?: number | null;
  readonly reasoning?: string;
  readonly tool_calls?: readonly TrajectoryToolCall[];
  /** v0.8.1: the 429 waits of this call; absent when none. */
  readonly rate_limits?: readonly TrajectoryRateLimit[];
  /** v0.8.3: prompt tokens served from the cache, and the context window. */
  readonly cached_tokens?: number;
  readonly context_window?: number;
}

/** v0.8 R13: one live stdout/stderr delta of a running shell tool. */
export interface ToolOutputData {
  readonly id: string;
  readonly delta: string;
  readonly truncated?: boolean;
}

/** v0.8: one read-only scout started inside the turn. */
export interface AgentStartedData {
  readonly agent: string;
  /** v0.9.0: the agent's readable name; the id stays the key. */
  readonly name?: string;
  readonly call_id?: string;
  readonly task: string;
  readonly model?: string;
  readonly started_at: string;
}

/** v0.8: one scout ended (done, partial, failed or stopped). */
export interface AgentEndedData {
  readonly agent: string;
  readonly name?: string;
  readonly status: string;
  readonly summary?: string;
  readonly error?: string;
  readonly tokens_in: number;
  readonly tokens_out: number;
  readonly duration_ms: number;
}

export interface StreamFrameOf<T extends StreamEventType> {
  readonly id: string | null;
  readonly type: T;
  readonly data: StreamEventMap[T];
}

export type StreamFrame = { [K in StreamEventType]: StreamFrameOf<K> }[StreamEventType];

export interface StreamEnvelope {
  readonly version: number;
  readonly type: string;
  readonly data: unknown;
}

/** "network": the request never reached the server (0.7.1 A11). */
export type ApiErrorCode = "unauthorized" | "forbidden" | "busy" | "not_found" | "bad_request" | "conflict" | "internal" | "network" | "no_vision" | "pick_changed" | "model_gone" | "no_database" | TeamErrorCode;

/** changed: somebody saved the card meanwhile. ask_remote: the words would go to a provider. */
export type TeamErrorCode = "changed" | "card" | "team" | "teams" | "off" | "no_sandbox" | "idle" | "refused" | "ask_remote";

export interface ApiErrorBody {
  readonly error: {
    readonly code: ApiErrorCode;
    readonly message: string;
  };
}

export interface SessionsQuery {
  readonly project?: string;
  readonly q?: string;
}

/** One page of a session detail: R2 paging uses before/limit and a cursor. */
export interface SessionQuery {
  /** 1..500; the server clamps values above 500 and 400s a non-int. */
  readonly limit?: number;
  /** Opaque next_cursor from a previous page; never reinterpreted here. */
  readonly before?: string;
}

/** WEB-18 commands API. Interactive/terminal-only commands are listed but
 * cannot be run from the page. */
export type CommandClass = "data" | "interactive" | "terminal_only" | "unknown";

export interface CommandInfo {
  readonly name: string;
  readonly description: string;
  /** The command's argument usage, e.g. " <n>" or " [--project]". */
  readonly usage: string;
  readonly class: CommandClass;
  readonly runnable: boolean;
}

export interface CommandRunRequest {
  readonly name: string;
  readonly args: readonly string[];
}

/** WEB-18 history API scopes; the page always sends the confirmed phrase. */
export type ClearScope = "all" | "project";

export interface ClearScopeInfo {
  readonly scope: ClearScope;
  /** The exact, case-sensitive phrase the user must type for this scope. */
  readonly confirm: string;
}

/** GET /api/sessions/clear metadata; the page builds the dialog from it. */
export interface ClearMetadata {
  readonly scopes: readonly ClearScopeInfo[];
  readonly includeFactsDefault: boolean;
  readonly factsNote: string;
}

export interface ClearSessionsRequest {
  readonly scope: ClearScope;
  readonly include_facts: boolean;
  readonly confirm: string;
}

/** POST /api/sessions/clear response counts. */
export interface ClearCounts {
  readonly sessions: number | null;
  readonly messages: number | null;
  readonly actions: number | null;
  readonly fileChanges: number | null;
  readonly turnStats: number | null;
  readonly userFacts: number | null;
  readonly projectFacts: number | null;
}

// ---------------------------------------------------------------------------
// v0.8 server routes the page consumes (R2/R3/R5/R9/R11). Every reader for
// these lives in a pure module and tolerates older/partial adapters.
// ---------------------------------------------------------------------------

/** v0.8 R8: GET /api/turns/active is a list now; idle is {"turns":[]}. */
export interface ActiveTurnsResponse {
  readonly turns: readonly ActiveTurn[];
}

/** v0.8 R2: GET /api/sessions/{id}/regenerate. */
export interface RegenerateInfo {
  readonly can_regenerate: boolean;
  readonly running: boolean;
  readonly last_user_message: string;
  readonly files_changed: number;
}

export interface RegenerateRequest {
  readonly undo_files: boolean;
  /** The composer's model for the replayed turn; omitted keeps the main model. */
  readonly model?: string;
  /** When this turn may use sub-agents; omitted keeps the setting. */
  readonly sub_agents?: "auto" | "on" | "off";
}

/** v0.8 R3: PATCH /api/sessions/{id} accepts one or more of the fields. */
export interface SessionPatch {
  readonly title?: string;
  readonly approval_mode?: ApprovalPolicy;
  /** A model of the menu, as modelKey names it. */
  readonly model?: string;
  readonly sub_agents?: "auto" | "on" | "off";
}

/** v0.8 R5: GET /api/workspaces. */
export interface WorkspaceInfo {
  /** The opaque project id the @ routes take instead of a path. */
  readonly id?: string;
  readonly path: string;
  readonly name: string;
  readonly last_activity: string;
  readonly current: boolean;
  readonly sessions: readonly SessionSummary[];
}

export interface WorkspacesResponse {
  readonly current: string;
  readonly workspaces: readonly WorkspaceInfo[];
  /** The chats, newest first. */
  readonly chats?: readonly SessionSummary[];
}

/** v0.8 R5: GET /api/fs/list and POST /api/fs/mkdir. */
export interface FsEntry {
  readonly name: string;
  readonly path: string;
}

export interface FsListResponse {
  readonly path: string;
  readonly entries: readonly FsEntry[];
  readonly truncated?: boolean;
}

export interface FsListQuery {
  readonly path?: string;
  readonly hidden?: boolean;
}

export interface FsMkdirRequest {
  readonly path: string;
  readonly name: string;
}

/** WEB-24 F3: GET /api/fs/workspace's safe-to-open check. */
/** WEB-24 F4: one project preference row. */
export interface ProjectPref {
  readonly path: string;
  readonly label: string;
  readonly hidden: boolean;
  readonly position: number;
  readonly parent: string;
}

export interface ProjectPrefsResponse {
  readonly profile: string;
  readonly projects: readonly ProjectPref[];
}

export interface ProjectPrefUpdate {
  readonly path: string;
  readonly label?: string;
  readonly hidden?: boolean;
  readonly parent?: string | null;
}

export interface FsWorkspaceResponse {
  readonly path: string;
  readonly allowed: boolean;
}

export interface FsMkdirResponse {
  readonly path: string;
}

/** v0.8 R11: one exported terminal palette. Colors are CSS-ready strings. */
/** WEB-24 F13: bootstrap.theme = {current, options}; current defaults to amber. */
export interface ThemePreference {
  readonly current: string;
  readonly options: readonly string[];
}

export interface ThemeInfo {
  readonly name: string;
  readonly label: string;
  /** Dark appearance color map, CSS color strings keyed by page role. */
  readonly colors: Readonly<Record<string, string>>;
  /** Light appearance color map (R11); absent on older adapters. */
  readonly light?: Readonly<Record<string, string>>;
}

export interface AppearanceInfo {
  readonly current: "auto" | "dark" | "light" | string;
  readonly options: readonly string[];
}

/** v0.8 R9: GET /api/config (one key row; secrets never carry a value). */
/** R11: a config value as the wire can express it. */
export type ConfigValue = string | number | boolean | readonly string[];

/** R9 model roles. */
export type ConfigRole = "main" | "fast";

export interface ConfigKey {
  readonly key: string;
  readonly value?: unknown;
  readonly default?: unknown;
  readonly type: string;
  readonly description: string;
  readonly source: string;
  readonly editable: boolean;
  readonly restart_needed: boolean;
  readonly limits?: { readonly min?: number; readonly max?: number };
  readonly options?: readonly string[];
  readonly set?: boolean;
  readonly note?: string;
}

export interface ConfigSection {
  readonly name: string;
  readonly keys: readonly ConfigKey[];
}

export interface ConfigResponse {
  readonly sections: readonly ConfigSection[];
}

export interface ConfigUpdateRequest {
  readonly key: string;
  readonly value: unknown;
}

export interface ConfigUpdateResponse {
  readonly key: string;
  readonly value: unknown;
  readonly source: string;
  readonly restart_needed: boolean;
}

export interface SecretStatus {
  readonly name: string;
  readonly set: boolean;
}

export interface SecretsResponse {
  readonly secrets: readonly SecretStatus[];
  /** Stored keys that no model uses. An older server does not say it. */
  readonly unused?: readonly string[];
}

export interface ProfileInfo {
  readonly current: string;
  readonly profiles: readonly string[];
}

export interface ConfigModel {
  readonly name: string;
  readonly model: string;
  readonly endpoint: string;
  readonly remote: boolean;
  readonly key_set: boolean;
  readonly roles: readonly string[];
  readonly price_in?: number;
  readonly price_out?: number;
  /** Missing when it is not set: cached tokens then cost price_in. 0 is a price. */
  readonly price_cached?: number;
  /** The most USD the model may cost in a day. 0 and missing: no limit. */
  readonly day_limit?: number;
  /** It reads pictures. Missing when it is not set: the server decides by the model. */
  readonly vision?: boolean;
  readonly thinking_kwargs?: boolean;
  /** The context window in tokens. 0 and missing: not set. */
  readonly context?: number;
  /** What the models of its provider have. Missing when the provider is not known. */
  readonly provider_context?: number;
}

export interface ConfigModelsResponse {
  readonly models: readonly ConfigModel[];
  readonly roles: { readonly main: string; readonly fast: string | null };
}

export interface ModelProbeResponse {
  readonly status: string;
  readonly latency_ms: number | null;
}

export interface AboutResponse {
  readonly version: string;
  readonly config_path: string;
  readonly state_path: string;
  readonly secrets_path: string;
  readonly database_url_set: boolean;
}

/** One task of the v0.10.0 agent task board (session-detail agent_tasks row). */
export type AgentTaskStatus = "pending" | "running" | "done" | "failed" | "blocked" | "cancelled";

export interface AgentTask {
  /** The stored row id. */
  readonly id: number;
  /** The short task key ("t1") the board and plan steps name. */
  readonly key: string;
  /** The lead turn that created the task. */
  readonly turn: number;
  readonly title: string;
  readonly brief: string;
  /** The owning agent id ("a1"). */
  readonly owner: string;
  readonly effort: string;
  readonly targets: readonly string[];
  /** Keys of the tasks this one waits for ("t1"). */
  readonly dependsOn: readonly string[];
  readonly acceptance: string;
  readonly status: AgentTaskStatus;
  /** The agent_runs row that worked the task, when linked. */
  readonly agentRunID: number | null;
  /** Prompt + completion tokens of the owner's run, when the server reports it. */
  readonly tokens: number;
}

/** One optional task attribution a plan_progress report may carry (additive). */
export interface PlanProgressTaskLink {
  readonly agent?: string;
  readonly task?: string;
}
