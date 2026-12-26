import * as React from "react";
import type { SessionDetail, TrajectoryEvent, TrajectoryResponse } from "../types";
import { useSteady } from "../steady";
import { cx, formatMs, formatTimestamp, formatTokens, laneLabel } from "../format";
import { IconChat, IconRefresh } from "../icons";
import {
  callKind,
  decisionRow,
  DEFAULT_TRAJECTORY_FILTERS,
  detailTabsFor,
  eventKindLabel,
  exitCodeRow,
  filterEvents,
  hasDuration,
  hasReasoning,
  hasStart,
  laneRows,
  listResultText,
  NOT_RECORDED,
  olderSessionRow,
  payloadText,
  previewText,
  reasoningText,
  readTrajectoryResponse,
  readTrajectoryTokens,
  resultText,
  rowClass,
  schemaText,
  timelineWindow,
  rateLimitSpanText,
  rateLimitTotalMs,
  timingRows,
  tokenRows,
  turnOptions,
  agentFilterOptions,
  turnStepLabel,
} from "../trajectory";
import type { DetailRow, DetailTab, TimelineBar, TrajectoryFilters } from "../trajectory";
import type { AgentLane } from "../agents";
import { scoutSpawnView } from "../trajectory_agents";
import type { SpawnEvent } from "../trajectory_agents";
import { CodeBlock } from "./CodeBlock";
import { CollapsibleText } from "./CollapsibleText";
import { DiffBlock } from "./DiffBlock";
import { ToolResult } from "./ToolResult";
import { isMCPTool, prettyJson, textKind } from "../transcript";
import { previewText as previewMarkdown } from "../markdown";

export interface TrajectoryViewProps {
  readonly trajectory: TrajectoryResponse | null;
  readonly session: SessionDetail | null;
  readonly loading: boolean;
  readonly error: string | null;
  readonly live?: boolean;
  readonly now?: number | null;
  readonly onRefresh: () => void;
  readonly onBackToChat: () => void;
  /** v0.8: one lane per read-only scout, live or stored. */
  readonly agentLanes?: readonly AgentLane[];
  /** v0.9.0: agent names by id, for the agent filter and row labels. */
  readonly agentNames?: Readonly<Record<string, string>>;
  /** v0.9.0: open one agent's own view from its Spawn row in the event list. */
  readonly onOpenAgent?: (agentId: string) => void;
  /** Test/SSR seams: open with a selected event, tab, filters or zoom. */
  readonly initialSelectedId?: string | null;
  readonly initialTab?: DetailTab;
  readonly initialFilters?: TrajectoryFilters;
  readonly initialZoom?: 1 | 2 | 4;
}

function safeText(value: unknown): string {
  return typeof value === "string" ? value : "";
}

function durationText(event: TrajectoryEvent, live: boolean, now: number | null): string {
  const timing = event.timing?.duration_ms ?? event.duration_ms;
  if (timing !== null && timing !== undefined) {
    return formatMs(timing);
  }
  if (!live || now === null || event.start === null) {
    return NOT_RECORDED;
  }
  const start = new Date(event.start).getTime();
  if (Number.isNaN(start)) {
    return "running";
  }
  return `${formatMs(Math.max(0, now - start))} · running`;
}

function tokenText(event: TrajectoryEvent): string {
  const tokens = readTrajectoryTokens(event.tokens);
  if (tokens === null) {
    return "tokens not recorded";
  }
  const parts: string[] = [];
  if (tokens.prompt !== null) {
    parts.push(`${formatTokens(tokens.prompt)} prompt`);
  }
  if (tokens.completion !== null) {
    parts.push(`${formatTokens(tokens.completion)} completion`);
  }
  if (tokens.reasoning !== null) {
    parts.push(`${formatTokens(tokens.reasoning)} reasoning`);
  }
  return parts.length > 0 ? parts.join(" · ") : "tokens not recorded";
}

function DetailRows({ rows }: { readonly rows: readonly DetailRow[] }): React.ReactElement {
  return (
    <dl className="inspector__meta inspector__meta--rows">
      {rows.map((row) => (
        <div key={row.label} className={row.missing ? "inspector__row--missing" : undefined}>
          <dt>{row.label}</dt>
          <dd>{row.value}</dd>
        </div>
      ))}
    </dl>
  );
}

/**
 * TextBlock is one labelled inspector text. v0.8.3: JSON shows in a CodeBlock,
 * a unified diff in a DiffBlock, an MCP result as text or a table, and long
 * text in the shared collapsible block (a max-height scroll box when opened).
 */
function TextBlock({ label, value, mcp = false }: { readonly label: string; readonly value: string; readonly mcp?: boolean }): React.ReactElement {
  const missing = value === NOT_RECORDED;
  const kind = missing ? "text" : textKind(value);
  let body: React.ReactElement;
  if (mcp && !missing) {
    body = <ToolResult text={value} bodyClassName="inspector__body" />;
  } else if (kind === "json") {
    body = <CodeBlock language="json" text={prettyJson(value)} />;
  } else if (kind === "diff") {
    body = <DiffBlock diff={value} path={label} />;
  } else {
    body = (
      <CollapsibleText
        text={value}
        label="text"
        bodyClassName={cx("inspector__body", missing && "inspector__body--missing")}
        maxLines={60}
        maxChars={20000}
      />
    );
  }
  return (
    <section className="inspector__section" aria-label={label}>
      <h4>{label}</h4>
      {body}
    </section>
  );
}

function mcpEvent(event: TrajectoryEvent): boolean {
  return (event.tool_calls ?? []).some((call) => isMCPTool(call.name));
}

/**
 * RateLimitSpans is the collapsed list of a model call's 429 waits, nested in
 * the call step. A call with no 429 renders nothing.
 */
function RateLimitSpans({ event }: { readonly event: TrajectoryEvent }): React.ReactElement | null {
  const spans = event.rate_limits ?? [];
  if (spans.length === 0) {
    return null;
  }
  const total = rateLimitTotalMs(spans);
  return (
    <details className="inspector__section inspector__rate-limits" aria-label="Rate limit waits">
      <summary>
        Rate limited: {spans.length} {spans.length === 1 ? "wait" : "waits"}, {formatMs(total)}
      </summary>
      <ul className="inspector__calls">
        {spans.map((span, index) => (
          <li key={`${span.attempt}-${index}`} className="inspector__rate-limit">
            {rateLimitSpanText(span)}
          </li>
        ))}
      </ul>
    </details>
  );
}

function Detail({
  event,
  live,
  now,
  initialTab = "summary",
}: {
  readonly event: TrajectoryEvent | null;
  readonly live: boolean;
  readonly now: number | null;
  readonly initialTab?: DetailTab;
}): React.ReactElement {
  const tabs = detailTabsFor(event);
  const [tab, setTab] = React.useState<DetailTab>(initialTab);
  React.useEffect(() => {
    setTab("summary");
  }, [event?.id]);
  if (event === null) {
    return (
      <aside className="inspector" aria-label="Event detail">
        <p className="muted">Select an event in the timeline or the list to inspect it.</p>
      </aside>
    );
  }
  const kind = callKind(event);
  const activeTab = tabs.some((item) => item.id === tab) ? tab : "summary";
  const timing = timingRows(event);
  const tokens = tokenRows(event);
  const exitCode = exitCodeRow(event);
  const duration = durationText(event, live, now);
  let body: React.ReactNode;
  if (activeTab === "summary") {
    const rows: DetailRow[] = [
      { label: "Turn / step", value: turnStepLabel(event), missing: false },
      ...(event.agent !== undefined ? [{ label: "Agent", value: event.agent, missing: false }] : []),
      { label: "Lane", value: laneLabel(event.lane), missing: false },
      { label: "Kind", value: eventKindLabel(event), missing: false },
    ];
    if (hasStart(event)) {
      rows.push({ label: "Started", value: event.start === null ? NOT_RECORDED : formatTimestamp(event.start), missing: event.start === null });
    }
    const decision = decisionRow(event);
    if (decision !== null) {
      rows.push(decision);
    }
    if (hasDuration(event)) {
      rows.push({ label: "Duration", value: duration, missing: duration === NOT_RECORDED });
    }
    if (exitCode !== null) {
      rows.push(exitCode);
    }
    rows.push(...tokens);
    const older = olderSessionRow(event);
    if (older !== null) {
      rows.push(older);
    }
    const result = listResultText(event);
    body = (
      <>
        {event.description !== undefined ? <TextBlock label="Description" value={event.description} /> : null}
        <TextBlock label="Summary" value={event.summary} />
        <DetailRows rows={rows} />
        <RateLimitSpans event={event} />
        {kind === "tool" ? (
          <>
            <TextBlock label="Result preview" value={resultText(event)} mcp={mcpEvent(event)} />
            <TextBlock label="Schema" value={schemaText(event)} />
          </>
        ) : null}
        {hasReasoning(event) ? <TextBlock label="Reasoning" value={reasoningText(event)} /> : null}
        {kind === "other" && result !== null ? <TextBlock label="Result" value={result} /> : null}
      </>
    );
  } else if (activeTab === "payload") {
    body = <TextBlock label="Payload" value={payloadText(event)} />;
  } else if (activeTab === "result") {
    body = (
      <>
        <TextBlock label="Result" value={resultText(event)} mcp={mcpEvent(event)} />
        {event.result !== null && event.result_preview !== null && event.result !== event.result_preview ? (
          <TextBlock label="Stored result" value={event.result} />
        ) : null}
      </>
    );
  } else if (activeTab === "schema") {
    body = <TextBlock label="Schema" value={schemaText(event)} />;
  } else if (activeTab === "preview") {
    body = <TextBlock label="Preview" value={previewText(event)} />;
  } else if (activeTab === "timing") {
    body = (
      <>
        <h4 className="inspector__section-title">Request timing</h4>
        <DetailRows rows={timing} />
        <RateLimitSpans event={event} />
        {tokens.length > 0 ? (
          <>
            <h4 className="inspector__section-title">Tokens</h4>
            <DetailRows rows={tokens} />
          </>
        ) : null}
      </>
    );
  } else {
    // Model Raw tab: thinking block, tool-call blocks and request details;
    // a block the call did not produce is absent.
    const calls = event.tool_calls ?? [];
    body = (
      <>
        {hasReasoning(event) ? <TextBlock label="Reasoning / thinking" value={reasoningText(event)} /> : null}
        {calls.length > 0 ? (
          <section className="inspector__section" aria-label="Tool-call blocks">
            <h4>Tool-call blocks</h4>
            <ul className="inspector__calls">
              {calls.map((call, index) => (
                <li key={`${call.id}-${index}`}>
                  <code className="inspector__call-name">{call.name}</code>
                  {call.arguments.length > 0 && textKind(call.arguments) === "json" ? (
                    <CodeBlock language="json" text={prettyJson(call.arguments)} />
                  ) : (
                    <CollapsibleText text={call.arguments.length > 0 ? call.arguments : NOT_RECORDED} label="text" bodyClassName="inspector__body" maxLines={60} maxChars={20000} />
                  )}
                </li>
              ))}
            </ul>
          </section>
        ) : null}
        {timing.length > 0 ? (
          <>
            <h4 className="inspector__section-title">Request timing</h4>
            <DetailRows rows={timing} />
            <RateLimitSpans event={event} />
          </>
        ) : null}
        {tokens.length > 0 ? (
          <>
            <h4 className="inspector__section-title">Tokens</h4>
            <DetailRows rows={tokens} />
          </>
        ) : null}
        <TextBlock label="Preview" value={previewText(event)} />
      </>
    );
  }
  return (
    <aside className="inspector" aria-label="Event detail">
      <header className="inspector__header">
        <span className={cx("kind-tag", `kind-tag--${event.kind.toLowerCase()}`)}>{eventKindLabel(event)}</span>
        <span className="muted">{turnStepLabel(event)}</span>
      </header>
      <div className="tabs tabs--small" role="tablist" aria-label="Event detail sections">
        {tabs.map((item) => (
          <button
            key={item.id}
            type="button"
            role="tab"
            className={cx("tab", activeTab === item.id && "tab--active")}
            aria-selected={activeTab === item.id}
            onClick={() => {
              setTab(item.id);
            }}
          >
            {item.label}
          </button>
        ))}
      </div>
      <div role="tabpanel" className="inspector__panel">
        {body}
      </div>
    </aside>
  );
}

function Filters({
  filters,
  turns,
  agents,
  onChange,
}: {
  readonly filters: TrajectoryFilters;
  readonly turns: readonly number[];
  /** v0.9.0: the agent filter's choices; empty hides it. */
  readonly agents: readonly { readonly value: string; readonly label: string }[];
  readonly onChange: (filters: TrajectoryFilters) => void;
}): React.ReactElement {
  return (
    <form className="trajectory-filters" aria-label="Trajectory filters" onSubmit={(event: React.FormEvent<HTMLFormElement>) => event.preventDefault()}>
      <label className="field">
        <span>Duration</span>
        <select
          value={String(filters.minDurationMs)}
          onChange={(event: React.ChangeEvent<HTMLSelectElement>) => onChange({ ...filters, minDurationMs: Number(event.target.value) })}
        >
          <option value="0">All durations</option>
          <option value="1000">≥ 1 s</option>
          <option value="5000">≥ 5 s</option>
        </select>
      </label>
      <label className="field">
        <span>Turns</span>
        <select
          value={filters.turn === null ? "all" : String(filters.turn)}
          onChange={(event: React.ChangeEvent<HTMLSelectElement>) =>
            onChange({ ...filters, turn: event.target.value === "all" ? null : Number(event.target.value) })
          }
        >
          <option value="all">All turns</option>
          {turns.map((turn) => (
            <option key={turn} value={String(turn)}>
              Turn {turn}
            </option>
          ))}
        </select>
      </label>
      {agents.length > 0 ? (
        <label className="field">
          <span>Agent</span>
          <select
            aria-label="Agent"
            value={filters.agent ?? "all"}
            onChange={(event: React.ChangeEvent<HTMLSelectElement>) => onChange({ ...filters, agent: event.target.value })}
          >
            {agents.map((option) => (
              <option key={option.value} value={option.value}>
                {option.label}
              </option>
            ))}
          </select>
        </label>
      ) : null}
      <label className="field">
        <span>Calls</span>
        <select
          value={filters.calls}
          onChange={(event: React.ChangeEvent<HTMLSelectElement>) =>
            onChange({ ...filters, calls: event.target.value === "model" ? "model" : event.target.value === "tool" ? "tool" : "all" })
          }
        >
          <option value="all">All calls</option>
          <option value="model">Model calls</option>
          <option value="tool">Tool calls</option>
        </select>
      </label>
      <label className="settings-check">
        <input
          type="checkbox"
          checked={filters.subcallsOnly}
          onChange={(event: React.ChangeEvent<HTMLInputElement>) => onChange({ ...filters, subcallsOnly: event.target.checked })}
        />
        <span>Subcalls only</span>
      </label>
      <label className="field trajectory-filters__search">
        <span>Search</span>
        <input
          type="search"
          value={filters.search}
          placeholder="summary, result, payload…"
          onChange={(event: React.ChangeEvent<HTMLInputElement>) => onChange({ ...filters, search: event.target.value })}
        />
      </label>
    </form>
  );
}

const NO_LANES: NonNullable<TrajectoryViewProps["agentLanes"]> = [];
const NO_NAMES: NonNullable<TrajectoryViewProps["agentNames"]> = {};

const FIRST_ROWS = 40;

/** useAllRows: a long session has hundreds of rows. The page opens with the first ones, and the others come right after. */
function useAllRows(): boolean {
  const [all, setAll] = React.useState(false);
  React.useEffect(() => {
    const timer = window.setTimeout(() => setAll(true), 50);
    return () => window.clearTimeout(timer);
  }, []);
  return all;
}

/** EventRow is one event of the list. A click changes two of the many rows, so the others stay. */
const EventRow = React.memo(function EventRow({
  event,
  selected,
  live,
  now,
  agentNames,
  onSelect,
}: {
  readonly event: TrajectoryEvent;
  readonly selected: boolean;
  readonly live: boolean;
  readonly now: number | null;
  readonly agentNames: Readonly<Record<string, string>>;
  readonly onSelect: (id: string) => void;
}): React.ReactElement {
  return (
    <li>
      <button
        type="button"
        className={cx("event-row", selected && "event-row--selected")}
        onClick={() => onSelect(event.id)}
        aria-pressed={selected}
      >
        <span className={cx("kind-tag", `kind-tag--${(eventKindLabel(event) === "MODEL" ? "assistant" : event.kind.toLowerCase())}`)}>
          {eventKindLabel(event)}
        </span>
        <span className="event-row__body">
          <span className="event-row__summary" title={event.description !== undefined ? event.summary : undefined}>
            {event.description ?? event.summary}
          </span>
          <span className="event-row__meta">
            {event.agent !== undefined ? `${agentNames[event.agent] || event.agent} · ` : ""}
            {turnStepLabel(event)} · {laneLabel(event.lane)}
            {hasDuration(event) ? ` · ${durationText(event, live, now)}` : ""}
          </span>
          {listResultText(event) !== null ? <span className="event-row__result">{listResultText(event)}</span> : null}
        </span>
        {/* A25: only a model call spends tokens; tool, input and no-call rows have no cell. */}
        {rowClass(event) === "model" ? <span className="muted event-row__tokens">{tokenText(event)}</span> : null}
      </button>
    </li>
  );
});

export function TrajectoryView({
  trajectory: newest,
  session,
  loading,
  error,
  live: runs = false,
  now: newestTime = null,
  onRefresh,
  onBackToChat,
  agentLanes: newestLanes = NO_LANES,
  agentNames = NO_NAMES,
  onOpenAgent,
  initialSelectedId = null,
  initialTab = "summary",
  initialFilters,
  initialZoom = 1,
}: TrajectoryViewProps): React.ReactElement {
  const [{ trajectory, live, now, agentLanes }, onMove] = useSteady({ trajectory: newest, live: runs, now: newestTime, agentLanes: newestLanes }, session?.id ?? "");
  const allRows = useAllRows();
  const response = React.useMemo(() => readTrajectoryResponse(trajectory), [trajectory]);
  // WEB-33 group 3c: the raw scout TOOL call/result rows become one Spawn event
  // per agent; the events the view renders carry no raw markup or JSON.
  const spawnView = React.useMemo(() => scoutSpawnView({ events: response.events, session, lanes: agentLanes, agentNames }), [response, session, agentLanes, agentNames]);
  const spawns = spawnView.spawns;
  const events = spawnView.events;
  const hiddenEvents = response.events.length - events.length;
  const rawTotal = response.total_count !== undefined && response.total_count >= response.events.length ? response.total_count : response.events.length;
  const totalCount = Math.max(events.length, rawTotal - hiddenEvents);
  const nowMs = typeof now === "number" && Number.isFinite(now) ? now : null;
  const [selectedId, setSelectedId] = React.useState<string | null>(initialSelectedId);
  const [filters, setFilters] = React.useState<TrajectoryFilters>(initialFilters ?? DEFAULT_TRAJECTORY_FILTERS);
  const [zoom, setZoom] = React.useState<1 | 2 | 4>(initialZoom);
  const filtered = filterEvents(events, filters);
  const selected = events.find((event) => event.id === selectedId) ?? filtered[0] ?? events[0] ?? null;
  const title = session !== null && safeText(session.title).trim().length > 0 ? safeText(session.title) : "No session";
  if (loading) {
    return (
      <div className="trajectory trajectory--loading" role="status" aria-label="Loading trajectory">
        <div className="skeleton skeleton--block" />
      </div>
    );
  }
  if (error !== null) {
    return (
      <div className="trajectory trajectory--error">
        <p className="error-line">{error}</p>
        <button type="button" className="button button--ghost" onClick={onRefresh}>
          <IconRefresh /> Retry
        </button>
      </div>
    );
  }
  const window = timelineWindow(filtered, zoom);
  const sequenceMode = window.mode === "sequence";
  const lanes = laneRows(window.bars);
  return (
    <div className="trajectory-page" onPointerMove={onMove}>
      <div className="trajectory">
        <div className="trajectory__main">
          <header className="trajectory__header">
            <div>
              <h2>
                Trajectory {live ? <span className="tag tag--live">live</span> : null}
              </h2>
              <p className="muted">
                {title} · {filtered.length} of {totalCount} events
                {events.length < totalCount ? ` · ${events.length} loaded` : ""}
                {live ? " · updating from the event stream" : ""}
                {sequenceMode ? " · no timing recorded · ordered by sequence" : ""}
              </p>
            </div>
            <div className="trajectory__actions">
              <div className="tabs tabs--small" role="group" aria-label="Timeline zoom">
                {([1, 2, 4] as const).map((level) => (
                  <button
                    key={level}
                    type="button"
                    className={cx("tab", zoom === level && "tab--active")}
                    disabled={sequenceMode}
                    aria-pressed={zoom === level}
                    onClick={() => setZoom(level)}
                  >
                    {level}×
                  </button>
                ))}
              </div>
              <button type="button" className="button button--ghost button--small" onClick={onRefresh}>
                <IconRefresh /> Refresh
              </button>
              <button type="button" className="button button--ghost button--small" onClick={onBackToChat}>
                <IconChat /> Chat
              </button>
            </div>
          </header>
          <Filters filters={filters} turns={turnOptions(events)} agents={agentFilterOptions(events, agentNames)} onChange={setFilters} />
          {events.length === 0 && spawns.length === 0 ? (
            <div className="empty-state empty-state--inline">
              <h3>No trajectory recorded for this session</h3>
              <p className="muted">Run a turn and the input, model and tool events appear here.</p>
            </div>
          ) : (
            <>
              {filtered.length > 0 ? (
                <div className="timeline" role="group" aria-label="Trajectory timeline: input, model and tools lanes">
                  {lanes.map((lane) => (
                    <div key={lane.lane} className="timeline__lane" data-lane={lane.lane} aria-label={`${lane.label} lane`}>
                      <span className="timeline__lane-label">{lane.label}</span>
                      <div className="timeline__track">
                        {lane.bars.map((bar) => (
                          <button
                            key={bar.event.id}
                            type="button"
                            className={cx(
                              "timeline__bar",
                              bandClass(bar.event),
                              selected?.id === bar.event.id && "timeline__bar--selected",
                            )}
                            style={barPlace(bar)}
                            title={`${turnStepLabel(bar.event)} · ${bar.event.summary}`}
                            aria-label={`${turnStepLabel(bar.event)} · ${bar.event.summary}`}
                            aria-pressed={selected?.id === bar.event.id}
                            onClick={() => setSelectedId(bar.event.id)}
                          />
                        ))}
                      </div>
                    </div>
                  ))}
                </div>
              ) : null}
              <ul className="event-list" aria-label="Events">
                {spawns.map((spawn) => (
                  <SpawnEventRow key={spawn.id} spawn={spawn} onOpen={onOpenAgent} />
                ))}
                {(allRows ? filtered : filtered.slice(0, FIRST_ROWS)).map((event) => (
                  <EventRow key={event.id} event={event} selected={selected?.id === event.id} live={live} now={live && hasDuration(event) ? nowMs : null} agentNames={agentNames} onSelect={setSelectedId} />
                ))}
                {filtered.length === 0 ? (
                  <li className="muted">No events match these filters</li>
                ) : null}
              </ul>
            </>
          )}
        </div>
        <Detail event={selected} live={live} now={nowMs} initialTab={initialTab} />
      </div>
    </div>
  );
}

/**
 * SpawnEventRow is one scout agent's single "Spawn" row in the Trajectory: the
 * agent name, effort, task, status, tokens, elapsed time and short outcome,
 * clickable to open that agent's view. It replaces the old Scouts block and the
 * raw scout call/result rows (WEB-33 group 3c item 4).
 */
export function SpawnEventRow({
  spawn,
  onOpen,
}: {
  readonly spawn: SpawnEvent;
  readonly onOpen?: ((agentId: string) => void) | undefined;
}): React.ReactElement {
  const meta: string[] = [];
  if (spawn.effort.length > 0) {
    meta.push(spawn.effort);
  }
  if (spawn.status.length > 0) {
    meta.push(spawn.status);
  }
  if (spawn.tokens > 0) {
    meta.push(`${formatTokens(spawn.tokens)} tokens`);
  }
  if (spawn.elapsedMs !== null) {
    meta.push(formatMs(spawn.elapsedMs));
  }
  // v0.10.0: the task the agent worked and the tasks it waited for.
  if (spawn.taskId.length > 0) {
    meta.push(`task ${previewMarkdown(spawn.taskId, 24)}`);
  }
  if (spawn.dependsOn.length > 0) {
    meta.push(`after ${previewMarkdown(spawn.dependsOn.join(", "), 60)}`);
  }
  return (
    <li data-spawn-agent={spawn.agent}>
      <button
        type="button"
        className="event-row"
        aria-label={`Spawn ${spawn.name} · open agent`}
        onClick={() => onOpen?.(spawn.agent)}
      >
        <span className="kind-tag">SPAWN</span>
        <span className="event-row__body">
          <span className="event-row__summary">{previewMarkdown(spawn.name, 64)}</span>
          <span className="event-row__meta">{meta.join(" · ")}</span>
          {spawn.task.length > 0 ? <span className="event-row__result">{previewMarkdown(spawn.task, 160)}</span> : null}
          {spawn.outcome.length > 0 ? <span className="event-row__result">{previewMarkdown(spawn.outcome, 160)}</span> : null}
        </span>
      </button>
    </li>
  );
}

/** barPlace keeps a bar in its lane: it is never too thin to click, and one at the end does not stick out. */
function barPlace(bar: TimelineBar): { readonly left: string; readonly width: string } {
  const width = Math.max(0.8, bar.width * 100);
  return { left: `${Math.min(bar.left * 100, 100 - width)}%`, width: `${width}%` };
}

function bandClass(event: TrajectoryEvent): string {
  const kind = callKind(event);
  return kind === "model" ? "timeline__bar--lane-model" : kind === "tool" ? "timeline__bar--lane-tools" : "timeline__bar--lane-input";
}
