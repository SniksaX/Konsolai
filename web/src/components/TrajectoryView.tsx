import * as React from "react";
import type { Lane, SessionDetail, TrajectoryEvent, TrajectoryResponse } from "../types";
import { cx, formatMs, formatTimestamp, formatTokens, humanKind, laneLabel } from "../format";
import { IconAssistant, IconChat, IconContext, IconRefresh, IconTool, IconUser } from "../icons";

export interface TrajectoryViewProps {
  readonly trajectory: TrajectoryResponse | null;
  readonly session: SessionDetail | null;
  readonly loading: boolean;
  readonly error: string | null;
  /** C4: the same live frames update this tab; shows a live badge and running durations. */
  readonly live?: boolean;
  /** Wall clock for running durations; App ticks it once per second while active. */
  readonly now?: number | null;
  readonly onRefresh: () => void;
  readonly onBackToChat: () => void;
}

const LANES: readonly Lane[] = ["input", "model", "tools"];
const KINDS: ReadonlySet<string> = new Set(["USER", "ASSISTANT", "TOOL", "CONTEXT"]);
const LANE_HEIGHT = 56;
const CHART_WIDTH = 960;
const CHART_PADDING = 24;

interface Bar {
  readonly event: TrajectoryEvent;
  readonly x: number;
  readonly width: number;
  readonly laneIndex: number;
}

function safeText(value: unknown): string {
  return typeof value === "string" ? value : "";
}

function safeNumber(value: unknown): number | null {
  return typeof value === "number" && Number.isFinite(value) ? value : null;
}

/**
 * readEvent normalizes one stored or live trajectory event. A malformed entry
 * is dropped; a missing id or a new kind/lane falls back to a renderable form,
 * so a version skew cannot blank the tab.
 */
function readEvent(value: unknown, index: number): TrajectoryEvent | null {
  if (value === null || typeof value !== "object") {
    return null;
  }
  const record = value as Record<string, unknown>;
  const rawKind = safeText(record["kind"]);
  const rawLane = safeText(record["lane"]);
  const summary = safeText(record["summary"]);
  if (summary.length === 0 && safeText(record["detail"]).length === 0) {
    return null;
  }
  return {
    id: safeText(record["id"]).length > 0 ? safeText(record["id"]) : `event-${index}`,
    kind: (KINDS.has(rawKind) ? rawKind : "CONTEXT") as TrajectoryEvent["kind"],
    lane: (LANES as readonly string[]).includes(rawLane) ? (rawLane as Lane) : "model",
    summary: summary.length > 0 ? summary : "(no summary recorded)",
    detail: safeText(record["detail"]).length > 0 ? safeText(record["detail"]) : null,
    start: safeText(record["start"]).length > 0 ? safeText(record["start"]) : null,
    duration_ms: safeNumber(record["duration_ms"]),
    tokens: safeNumber(record["tokens"]),
    result: safeText(record["result"]).length > 0 ? safeText(record["result"]) : null,
  };
}

function normalizeEvents(trajectory: TrajectoryResponse | null | undefined): readonly TrajectoryEvent[] {
  const rawEvents =
    trajectory !== null && typeof trajectory === "object" && Array.isArray(trajectory.events) ? trajectory.events : [];
  const events: TrajectoryEvent[] = [];
  rawEvents.forEach((value, index) => {
    const event = readEvent(value, index);
    if (event !== null && !events.some((existing) => existing.id === event.id)) {
      events.push(event);
    }
  });
  return events;
}

function parseStart(value: string | null): number | null {
  if (value === null) {
    return null;
  }
  const time = new Date(value).getTime();
  return Number.isNaN(time) ? null : time;
}

function barsFor(events: readonly TrajectoryEvent[]): { readonly bars: readonly Bar[]; readonly span: number } {
  const times = events.map((event) => parseStart(event.start)).filter((time): time is number => time !== null);
  const starts = times.length > 0 ? times : [0];
  const first = Math.min(...starts);
  const last = Math.max(...starts.map((time, index) => time + (safeNumber(events[index]?.duration_ms) ?? 0)));
  const span = Math.max(1, last - first);
  const usable = CHART_WIDTH - CHART_PADDING * 2;
  const bars = events.map((event) => {
    const start = parseStart(event.start) ?? first;
    const duration = safeNumber(event.duration_ms) ?? 0;
    const width = Math.max(8, Math.min(usable, (duration / span) * usable + 8));
    const laneIndex = LANES.indexOf(event.lane);
    return {
      event,
      x: CHART_PADDING + ((start - first) / span) * Math.max(1, usable - width),
      width,
      laneIndex: laneIndex < 0 ? LANES.length - 1 : laneIndex,
    };
  });
  return { bars, span };
}

function eventIcon(kind: TrajectoryEvent["kind"]): React.ReactElement {
  if (kind === "USER") {
    return <IconUser />;
  }
  if (kind === "ASSISTANT") {
    return <IconAssistant />;
  }
  if (kind === "TOOL") {
    return <IconTool />;
  }
  return <IconContext />;
}

/** durationText shows a stored duration, or the running elapsed time live. */
function durationText(event: TrajectoryEvent, live: boolean, now: number | null): string {
  const stored = safeNumber(event.duration_ms);
  if (stored !== null) {
    return formatMs(stored);
  }
  if (!live || now === null) {
    return "n/a";
  }
  const start = parseStart(event.start);
  if (start === null) {
    return "running";
  }
  return `${formatMs(Math.max(0, now - start))} · running`;
}

function Timeline({
  bars,
  selectedId,
  onSelect,
}: {
  readonly bars: readonly Bar[];
  readonly selectedId: string | null;
  readonly onSelect: (id: string) => void;
}): React.ReactElement {
  const height = LANES.length * LANE_HEIGHT + 24;
  if (bars.length === 0) {
    return <p className="muted">No recorded events for this session.</p>;
  }
  return (
    <div className="timeline" role="img" aria-label="Trajectory timeline: input, model and tools lanes">
      <svg viewBox={`0 0 ${CHART_WIDTH} ${height}`} width="100%" role="presentation" focusable="false">
        {LANES.map((lane, index) => (
          <g key={lane}>
            <line
              x1={CHART_PADDING}
              y1={index * LANE_HEIGHT + LANE_HEIGHT / 2}
              x2={CHART_WIDTH - CHART_PADDING}
              y2={index * LANE_HEIGHT + LANE_HEIGHT / 2}
              className="timeline__lane-line"
            />
            <text x={0} y={index * LANE_HEIGHT + LANE_HEIGHT / 2 + 4} className="timeline__lane-label">
              {laneLabel(lane)}
            </text>
          </g>
        ))}
        {bars.map((bar) => {
          const y = bar.laneIndex * LANE_HEIGHT + LANE_HEIGHT / 2 - 10;
          return (
            <rect
              key={bar.event.id}
              x={bar.x}
              y={y}
              width={bar.width}
              height={20}
              rx={5}
              className={cx(
                "timeline__bar",
                `timeline__bar--${bar.event.kind.toLowerCase()}`,
                bar.event.id === selectedId && "timeline__bar--selected",
              )}
              onClick={() => {
                onSelect(bar.event.id);
              }}
            >
              <title>
                {bar.event.kind} · {bar.event.summary}
              </title>
            </rect>
          );
        })}
      </svg>
    </div>
  );
}

function Detail({
  event,
  live,
  now,
}: {
  readonly event: TrajectoryEvent | null;
  readonly live: boolean;
  readonly now: number | null;
}): React.ReactElement {
  const [tab, setTab] = React.useState<"summary" | "detail" | "result">("summary");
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
  const tabs: readonly { readonly id: "summary" | "detail" | "result"; readonly label: string }[] = [
    { id: "summary", label: "Summary" },
    { id: "detail", label: "Detail" },
    { id: "result", label: "Result" },
  ];
  const body =
    tab === "summary"
      ? event.summary
      : tab === "detail"
        ? event.detail ?? "Not recorded."
        : event.result ?? "Not recorded.";
  return (
    <aside className="inspector" aria-label="Event detail">
      <header className="inspector__header">
        <span className={cx("kind-tag", `kind-tag--${event.kind.toLowerCase()}`)}>{event.kind}</span>
        <span className="muted">{laneLabel(event.lane)} lane</span>
      </header>
      <dl className="inspector__meta">
        <div>
          <dt>Started</dt>
          <dd>{formatTimestamp(event.start)}</dd>
        </div>
        <div>
          <dt>Duration</dt>
          <dd>{durationText(event, live, now)}</dd>
        </div>
        <div>
          <dt>Tokens</dt>
          <dd>{formatTokens(event.tokens)}</dd>
        </div>
      </dl>
      <div className="tabs tabs--small" role="tablist" aria-label="Event detail sections">
        {tabs.map((item) => (
          <button
            key={item.id}
            type="button"
            role="tab"
            className={cx("tab", tab === item.id && "tab--active")}
            aria-selected={tab === item.id}
            onClick={() => {
              setTab(item.id);
            }}
          >
            {item.label}
          </button>
        ))}
      </div>
      <pre className="inspector__body" role="tabpanel">
        {body}
      </pre>
    </aside>
  );
}

export function TrajectoryView({
  trajectory,
  session,
  loading,
  error,
  live = false,
  now = null,
  onRefresh,
  onBackToChat,
}: TrajectoryViewProps): React.ReactElement {
  const events = normalizeEvents(trajectory);
  const nowMs = safeNumber(now);
  const [selectedId, setSelectedId] = React.useState<string | null>(null);
  const selected = events.find((event) => event.id === selectedId) ?? events[0] ?? null;
  const title = safeText(session?.title).trim().length > 0 ? safeText(session?.title) : "No session";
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
  const { bars } = barsFor(events);
  return (
    <div className="trajectory">
      <div className="trajectory__main">
        <header className="trajectory__header">
          <div>
            <h2>
              Trajectory {live ? <span className="tag tag--live">live</span> : null}
            </h2>
            <p className="muted">
              {title} · {events.length} events{live ? " · updating from the event stream" : ""}
            </p>
          </div>
          <div className="trajectory__actions">
            <button type="button" className="button button--ghost button--small" onClick={onRefresh}>
              <IconRefresh /> Refresh
            </button>
            <button type="button" className="button button--ghost button--small" onClick={onBackToChat}>
              <IconChat /> Chat
            </button>
          </div>
        </header>
        {events.length === 0 ? (
          <div className="empty-state empty-state--inline">
            <h3>No trajectory recorded for this session</h3>
            <p className="muted">Run a turn and the input, model and tool events appear here.</p>
            <button type="button" className="button button--ghost button--small" onClick={onRefresh}>
              <IconRefresh /> Refresh
            </button>
          </div>
        ) : (
          <Timeline bars={bars} selectedId={selected?.id ?? null} onSelect={setSelectedId} />
        )}
        <ul className="event-list" aria-label="Events">
          {events.map((event) => (
            <li key={event.id}>
              <button
                type="button"
                className={cx("event-row", selected?.id === event.id && "event-row--selected")}
                onClick={() => {
                  setSelectedId(event.id);
                }}
                aria-pressed={selected?.id === event.id}
              >
                <span className={cx("kind-tag", `kind-tag--${event.kind.toLowerCase()}`)}>{event.kind}</span>
                <span className="event-row__body">
                  <span className="event-row__summary">{event.summary}</span>
                  <span className="event-row__meta">
                    {laneLabel(event.lane)} · {durationText(event, live, nowMs)} · {formatTokens(event.tokens)} tokens
                  </span>
                </span>
              </button>
            </li>
          ))}
        </ul>
      </div>
      <Detail event={selected} live={live} now={nowMs} />
    </div>
  );
}

// Referenced for the kind legend so the icon set is used consistently.
export const TRAJECTORY_KIND_ICON = eventIcon;
export const TRAJECTORY_KIND_LABEL = humanKind;
