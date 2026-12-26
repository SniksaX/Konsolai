import * as React from "react";
import "../styles/usage.css";
import { describeApiError } from "../api";
import { cx } from "../format";
import { IconSidebar } from "../icons";
import {
  axisTicks,
  browserTimeZone,
  cachedText,
  costText,
  dayName,
  dayText,
  firstMeasure,
  groupRows,
  nothingPriced,
  pickDay,
  sumRows,
  tokensText,
  unpricedText,
  usageDays,
} from "../usage";
import type { UsageAnswer, UsageGroupBy, UsageMeasure, UsageRange } from "../usage";

export interface UsagePageProps {
  readonly load: (days: UsageRange, tz: string) => Promise<UsageAnswer>;
  readonly onClose: () => void;
  readonly onOpenSession: (id: string) => void;
  /** The header opens the sidebar only while it is closed. */
  readonly sidebarOpen: boolean;
  readonly onOpenSidebar: () => void;
  /** Test seam: a state that needs a reply of the server or a click. */
  readonly initial?: UsageStart;
}

export interface UsageStart {
  readonly range?: UsageRange;
  readonly usage?: UsageAnswer;
  readonly error?: string;
  readonly day?: string;
  readonly over?: string;
  readonly measure?: UsageMeasure;
  readonly group?: UsageGroupBy;
}

interface Choice<T> {
  readonly value: T;
  readonly name: string;
}

const RANGES: readonly Choice<UsageRange>[] = [
  { value: 7, name: "7 days" },
  { value: 30, name: "30 days" },
];
const MEASURES: readonly Choice<UsageMeasure>[] = [
  { value: "cost", name: "Cost" },
  { value: "tokens", name: "Tokens" },
];
const GROUPS: readonly Choice<UsageGroupBy>[] = [
  { value: "project", name: "Project" },
  { value: "model", name: "Model" },
  { value: "session", name: "Session" },
];

function Switch<T extends string | number>({
  label,
  choices,
  value,
  onPick,
}: {
  readonly label: string;
  readonly choices: readonly Choice<T>[];
  readonly value: T;
  readonly onPick: (value: T) => void;
}): React.ReactElement {
  return (
    <div className="usage__switch" role="group" aria-label={label}>
      {choices.map((choice) => (
        <button
          key={choice.value}
          type="button"
          className="usage__choice"
          aria-pressed={choice.value === value}
          onClick={() => {
            onPick(choice.value);
          }}
        >
          {choice.name}
        </button>
      ))}
    </div>
  );
}

/** Chart is one bar for each day. A bar is a button that picks its day. */
function Chart({
  usage,
  measure,
  day,
  onDay,
  initialOver,
}: {
  readonly usage: UsageAnswer;
  readonly measure: UsageMeasure;
  readonly day: string | null;
  readonly onDay: (day: string | null) => void;
  readonly initialOver: string | null;
}): React.ReactElement {
  const [over, setOver] = React.useState<string | null>(initialOver);
  const days = usageDays(usage);
  const values = days.map((entry) => (measure === "cost" ? (entry.sum.cost ?? 0) : entry.sum.tokens));
  const ticks = axisTicks(Math.max(...values), measure);
  const top = ticks[ticks.length - 1]?.value ?? 0;
  // Room for the longest label at the left, 52 px for "$0.15".
  const left = Math.max(52, 10 + Math.ceil(7.3 * Math.max(...ticks.map((tick) => tick.label.length))));
  const gap = days.length > 7 ? 5 : 1;
  // The day that is picked is already in the total, so it has no tip.
  const hot = over === day ? -1 : days.findIndex((entry) => entry.day === over);
  const tip = days[hot];
  const at = (hot + 0.5) / days.length;
  return (
    <div className="usage__chart">
      {ticks.map((tick) => (
        <div key={tick.value} className="usage__line" aria-hidden="true" style={{ bottom: `${24 + (top > 0 ? tick.value / top : 0) * 192}px` }}>
          <span className="usage__step" style={{ width: `${left - 10}px` }}>
            {tick.label}
          </span>
        </div>
      ))}
      <div className="usage__days" style={{ left: `${left}px` }}>
        {days.map((entry, index) => (
          <button
            key={entry.day}
            type="button"
            className="usage__day"
            aria-label={`${dayName(entry.day)}, ${dayText(entry)}`}
            aria-pressed={entry.day === day}
            onClick={() => {
              onDay(pickDay(day, entry));
            }}
            onMouseEnter={() => {
              setOver(entry.day);
            }}
            onMouseLeave={() => {
              setOver(null);
            }}
            onFocus={() => {
              setOver(entry.day);
            }}
            onBlur={() => {
              setOver(null);
            }}
          >
            {(values[index] ?? 0) > 0 ? (
              <span
                className={cx("usage__bar", day !== null && day !== entry.day && "usage__bar--faded")}
                style={{ height: `${((values[index] ?? 0) / top) * 100}%` }}
              />
            ) : null}
          </button>
        ))}
      </div>
      <div className={cx("usage__names", days.length === 7 && "usage__names--week")} aria-hidden="true" style={{ left: `${left}px` }}>
        {days.map((entry, index) => (
          <span key={entry.day} className="usage__name">
            {(days.length - 1 - index) % gap === 0 ? <span>{dayName(entry.day)}</span> : null}
          </span>
        ))}
      </div>
      {tip !== undefined ? (
        <div
          className="usage__tip"
          aria-hidden="true"
          style={{ left: `calc(${left}px + (100% - ${left}px) * ${at})`, transform: `translateX(${at < 0.1 ? -10 : at > 0.9 ? -90 : -50}%)` }}
        >
          <strong>{dayName(tip.day)}</strong>
          <span>{tip.used ? dayText(tip) : "Nothing"}</span>
        </div>
      ) : null}
    </div>
  );
}

function Report({
  usage,
  range,
  measure,
  onMeasure,
  group,
  onGroup,
  initial,
  onOpenSession,
}: {
  readonly usage: UsageAnswer;
  readonly range: UsageRange;
  readonly measure: UsageMeasure;
  readonly onMeasure: (measure: UsageMeasure) => void;
  readonly group: UsageGroupBy;
  readonly onGroup: (group: UsageGroupBy) => void;
  readonly initial: UsageStart;
  readonly onOpenSession: (id: string) => void;
}): React.ReactElement {
  const [day, setDay] = React.useState<string | null>(initial.day ?? null);
  const shown = day === null ? usage.rows : usage.rows.filter((row) => row.day === day);
  const sum = sumRows(shown);
  const noPrices = nothingPriced(usage.rows);
  const note = noPrices ? "Set prices in Settings to see the cost." : unpricedText(sum);
  return (
    <>
      <div className="usage__sum">
        <div className="usage__figure" aria-live="polite">
          <p className="usage__period">{day === null ? `Last ${range} days` : dayName(day)}</p>
          <p className="usage__total">{noPrices ? `${tokensText(sum.tokens)} tokens` : costText(sum.cost)}</p>
          {note.length > 0 ? <p className="usage__gap">{note}</p> : null}
        </div>
        <p className="usage__tokens">
          {tokensText(sum.input)} tokens in, {cachedText(sum)} of them from cache
          <br />
          {tokensText(sum.output)} tokens out
        </p>
      </div>
      <section className="usage__part" aria-labelledby="usage-days">
        <div className="usage__head">
          <h2 id="usage-days">{measure === "cost" ? "Cost per day" : "Tokens per day"}</h2>
          {day !== null ? (
            <button
              type="button"
              className="button button--ghost"
              onClick={() => {
                setDay(null);
              }}
            >
              Show all days
            </button>
          ) : null}
          <Switch label="What the bars show" choices={MEASURES} value={measure} onPick={onMeasure} />
        </div>
        <Chart usage={usage} measure={measure} day={day} onDay={setDay} initialOver={initial.over ?? null} />
      </section>
      <section className="usage__part" aria-labelledby="usage-where">
        <div className="usage__head">
          <h2 id="usage-where">Where it went</h2>
          <Switch label="Group the table by" choices={GROUPS} value={group} onPick={onGroup} />
        </div>
        <table className="usage__table">
          <thead>
            <tr>
              <th scope="col">{GROUPS.find((choice) => choice.value === group)?.name}</th>
              <th scope="col">Turns</th>
              <th scope="col">Tokens in</th>
              <th scope="col">Tokens out</th>
              <th scope="col">Cost</th>
            </tr>
          </thead>
          <tbody>
            {groupRows(shown, group).map((row) => (
              <tr
                key={row.key}
                {...(group === "session"
                  ? {
                      className: "usage__session",
                      // The button in the row has no handler of its own: its click arrives here.
                      onClick: () => {
                        onOpenSession(row.key);
                      },
                    }
                  : {})}
              >
                <th scope="row">
                  {group === "session" ? (
                    <button type="button" className="usage__open">
                      {row.name}
                    </button>
                  ) : (
                    row.name
                  )}
                  {row.note.length > 0 ? <span className="usage__note"> {row.note}</span> : null}
                </th>
                <td>{row.sum.turns}</td>
                <td>{tokensText(row.sum.input)}</td>
                <td>{tokensText(row.sum.output)}</td>
                <td className={cx((row.sum.cost ?? 0) === 0 && "usage__free")}>{costText(row.sum.cost)}</td>
              </tr>
            ))}
          </tbody>
        </table>
        <p className="usage__about">
          Cost is an estimate from the prices in your config. Models on this machine cost nothing here. Deleted sessions are not counted.
        </p>
      </section>
    </>
  );
}

/**
 * UsagePage is the Consumption page. It stands in the main panel, beside the
 * sidebar, in the place of the header and the chat. Esc closes it.
 */
export function UsagePage({ load, onClose, onOpenSession, sidebarOpen, onOpenSidebar, initial = {} }: UsagePageProps): React.ReactElement {
  const [range, setRange] = React.useState<UsageRange>(initial.range ?? 30);
  // Null until the user picks one: then the rows decide.
  const [measure, setMeasure] = React.useState<UsageMeasure | null>(initial.measure ?? null);
  const [group, setGroup] = React.useState<UsageGroupBy>(initial.group ?? "project");
  const [usage, setUsage] = React.useState<UsageAnswer | null>(initial.usage ?? null);
  const [error, setError] = React.useState<string | null>(initial.error ?? null);
  const [attempt, setAttempt] = React.useState(0);

  // The page of the app renders often and passes new functions each time.
  const loadRef = React.useRef(load);
  loadRef.current = load;
  const onCloseRef = React.useRef(onClose);
  onCloseRef.current = onClose;
  const sidebarRef = React.useRef(sidebarOpen);
  sidebarRef.current = sidebarOpen;

  React.useEffect(() => {
    let current = true;
    setUsage(null);
    setError(null);
    loadRef.current(range, browserTimeZone()).then(
      (answer) => {
        if (current) {
          setUsage(answer);
        }
      },
      (cause: unknown) => {
        if (current) {
          setError(describeApiError(cause));
        }
      },
    );
    return () => {
      current = false;
    };
  }, [range, attempt]);

  // In the capture phase, like Settings: the Esc of the app would stop a turn.
  // A dialog, an open menu, a text field and a sidebar over the page keep their own Esc.
  React.useEffect(() => {
    const onKeyDown = (event: KeyboardEvent): void => {
      if (event.key !== "Escape" || event.defaultPrevented) {
        return;
      }
      const inField = event.target instanceof HTMLElement && event.target.matches("input, textarea, select, [contenteditable]");
      const covered = sidebarRef.current && window.matchMedia("(max-width: 900px)").matches;
      if (inField || covered || document.querySelector('[aria-modal="true"], [role="menu"]') !== null) {
        return;
      }
      event.preventDefault();
      event.stopPropagation();
      onCloseRef.current();
    };
    document.addEventListener("keydown", onKeyDown, true);
    return () => {
      document.removeEventListener("keydown", onKeyDown, true);
    };
  }, []);

  return (
    <div className="usage">
      <header className="usage__header">
        {!sidebarOpen ? (
          <button type="button" className="icon-button topbar__sidebar" aria-label="Open the sidebar" title="Open the sidebar" onClick={onOpenSidebar}>
            <IconSidebar size={18} />
          </button>
        ) : null}
        <h1>Consumption</h1>
        <Switch label="Time" choices={RANGES} value={range} onPick={setRange} />
      </header>
      <div className="usage__scroll">
        <div className="usage__body">
          {error !== null ? (
            <div className="usage__state" role="alert">
              <p>Could not load the consumption. {error}</p>
              <button
                type="button"
                className="button"
                onClick={() => {
                  setAttempt((count) => count + 1);
                }}
              >
                Retry
              </button>
            </div>
          ) : usage === null ? (
            <p className="usage__state" role="status">
              Loading the consumption…
            </p>
          ) : usage.rows.length === 0 ? (
            <p className="usage__state">No session used a model in the last {range} days.</p>
          ) : (
            <Report
              usage={usage}
              range={range}
              measure={measure ?? firstMeasure(usage.rows)}
              onMeasure={setMeasure}
              group={group}
              onGroup={setGroup}
              initial={initial}
              onOpenSession={onOpenSession}
            />
          )}
        </div>
      </div>
    </div>
  );
}
