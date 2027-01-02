// The work of a team: who does what on a time line, and the talk of one member.
import { CircleStop, LayoutTemplate, MessagesSquare } from "lucide-react";
import * as React from "react";

import "../styles/teams.css";
import type { WebClient } from "../api";
import { storedAgentAnswerView } from "../conversation";
import { effortLabel, readEffort } from "../effort";
import { cx } from "../format";
import { Glyph } from "../glyphs";
import { IconChevron } from "../icons";
import { LEAD, ROW, WAITS_FOR_USER, boardTitle, busyWorkers, hasJob, leadLine, memberLine, memberState, runFoot, timeLine } from "../teamBoard";
import type { Bar, Board, BoardMember, BoardSpan, Join, TeamRun, TimeLine } from "../teamBoard";
import { hasPicture } from "../memberPage";
import { typedTo } from "../teamMember";
import { dollars } from "../teams";
import { stepsOf, thinksOf } from "../teamTurns";
import { useTalk } from "../useTalk";
import type { TeamTurn } from "../teamTurns";
import type { MembersNow } from "../memberNow";
import type { Picked } from "../pick";
import type { Message } from "../types";
import { openMenu } from "./ContextMenu";
import { LimitButton } from "./TeamRun";
import { MemberNowView } from "./MemberNow";
import { MemberPageView } from "./MemberPage";
import { ModelName } from "./ModelName";
import { TeamMember } from "./TeamMember";
import { TellBox } from "./TellBox";
import { StepRows, ThinkingBlock } from "./TurnView";

export interface TeamWorkProps {
  readonly client: Pick<WebClient, "teamTalk" | "teamPageParts">;
  readonly sessionId: string;
  /** What the user asked for. */
  readonly job: string;
  /** The newest run; null before the first one. */
  readonly run: TeamRun | null;
  /** All runs of the conversation, the newest last. */
  readonly runs: readonly TeamRun[];
  readonly messages: readonly Message[];
  /** The turns of the conversation, with the steps of the lead in each. */
  readonly turns?: readonly TeamTurn[];
  /** Whose conversation to open, null for the whole team. A new number is a new wish. */
  readonly goes?: { readonly to: string | null; readonly number: number };
  /** Opens the page of a worker beside the chat. */
  readonly onOpenPage?: (member: string, size: string) => void;
  /** Says whose conversation is open, or null for the whole team. */
  readonly onMember?: (member: string | null) => void;
  /** The worker whose page stands beside its conversation, or "". */
  readonly pageOf?: string;
  /** Puts the page of a worker beside its conversation. */
  readonly onShowPage?: (member: string) => void;
  /** Messages of this page that the history does not have yet. */
  readonly said: readonly string[];
  /** The member whose question is open, by its name, or "". */
  readonly asks: string;
  /** The card of that question, so it is answered here too. */
  readonly question?: React.ReactNode;
  /** That question is about the work, so words to a worker are a change to it. */
  readonly asksForWork?: boolean;
  readonly now: number;
  /** What each worker does between two steps, by its name. */
  readonly membersNow?: MembersNow;
  /** Its turn works in this page. */
  readonly live: boolean;
  readonly stopping: boolean;
  readonly noSandbox: boolean;
  /** The lead reads messages now. */
  readonly hears: boolean;
  readonly onEdit: () => void;
  readonly onStop: () => void;
  readonly onGoOn: () => void;
  /** Opens the daily limits of the models. */
  readonly onLimits: () => void;
  readonly onStopWorker: (name: string) => void;
  readonly onTell: (text: string) => void;
  readonly onTellWorker: (member: BoardMember, text: string, pick?: Picked) => Promise<void>;
  /** Opens the conversation, which is that of the lead. */
  readonly onChat: () => void;
}

const percent = (value: number): string => `${Math.round(value * 100) / 100}%`;

const BAR_WORD: Readonly<Record<Bar["kind"], string>> = { done: "done", now: "now", waits: "waits", failed: "did not work" };

function TimeBar({ bar }: { readonly bar: Bar }): React.ReactElement {
  return (
    <li style={{ left: percent(bar.left), width: percent(bar.width) }} className={cx("team-bar", `team-bar--${bar.kind}`)} title={`${bar.text}, ${BAR_WORD[bar.kind]}`}>
      <span className="team-bar__text">{bar.text}</span>
      <span className="sr-only">, {BAR_WORD[bar.kind]}</span>
    </li>
  );
}

function JoinMark({ join }: { readonly join: Join }): React.ReactElement {
  return (
    <li style={{ left: percent(join.at) }} className={cx("team-join", !join.running && !join.ok && "team-join--bad", join.running && "team-join--runs")} title={join.label}>
      <Glyph name={join.running ? "run" : join.ok ? "ok" : "bad"} label={join.label} size={12} />
    </li>
  );
}

function Tick({ tick }: { readonly tick: TimeLine["ticks"][number] }): React.ReactElement {
  return (
    <span style={{ left: percent(tick.at) }} className={cx("team-tick", tick.now && "team-tick--now", tick.at === 0 && "team-tick--first", tick.at >= 97 && "team-tick--last")}>
      {tick.text}
    </span>
  );
}

/** The steps of the lead that the board knows, as rows. */
function LeadSteps({ board, live }: { readonly board: Board; readonly live: boolean }): React.ReactElement | null {
  const title = (span: BoardSpan): string => board.tasks.find((task) => task.id === span.task)?.title ?? "";
  const said = (span: BoardSpan): { readonly mark: "ok" | "bad" | "run" | "dot"; readonly label: string; readonly text: string } => {
    const open = span.to === null && live;
    if (span.what === "agreement") {
      return { mark: open ? "run" : "ok", label: open ? "running" : "done", text: open ? "Agrees the plan with the workers" : "Agreed the plan with the workers" };
    }
    if (span.task.length === 0) {
      return span.red ? { mark: "dot", label: "done", text: "Tried the check on the start of the work. It did not pass yet" } : { mark: open ? "run" : "ok", label: open ? "running" : "done", text: "Checked all of it" };
    }
    const task = title(span);
    return open ? { mark: "run", label: "running", text: `Joins ${task} and runs the check` } : span.red ? { mark: "bad", label: "failed", text: `Joined ${task}. The check found a mistake` } : { mark: "ok", label: "done", text: `Joined ${task}. The check passed` };
  };
  return board.lead.length === 0 ? null : (
    <ul className="work__row-list">
      {board.lead.map((span, index) => {
        const row = said(span);
        return (
          <li key={index} className="team-talk__step">
            <Glyph name={row.mark} label={row.label} />
            <span>{row.text}</span>
          </li>
        );
      })}
    </ul>
  );
}

const NO_TURNS: readonly TeamTurn[] = [];

function MemberPanel({ props, run, member, live, onOpen }: { readonly props: TeamWorkProps; readonly run: TeamRun; readonly member: BoardMember; readonly live: boolean; readonly onOpen: () => void }): React.ReactElement {
  const { board } = run;
  const { talk, missing } = useTalk(props.client, props.sessionId, member, run.turn, live);
  const own = member.name === LEAD ? stepsOf(props.turns ?? NO_TURNS, run) : [];
  const rows = talk === null ? [] : storedAgentAnswerView(talk, props.now).rows;
  const line = memberLine(board, member);
  const page = member.page ?? null;
  const works = live && member.state === "working";
  const doesNow = works ? props.membersNow?.[member.name] : undefined;
  const now = doesNow === undefined ? null : <MemberNowView now={doesNow} title={member.title} />;
  return (
    <section className="team-talk" aria-label={`The work of ${member.title}`}>
      <div className="team-talk__head">
        <h3>{member.title}</h3>
        <span className="team-talk__model">
          <ModelName name={member.model} />, {effortLabel(readEffort(member.effort)).toLowerCase()} effort
        </span>
        {works && member.name !== LEAD ? (
          <button type="button" className="button button--ghost" onClick={() => props.onStopWorker(member.name)}>
            Stop only this one
          </button>
        ) : null}
        <button type="button" className="button button--ghost" onClick={onOpen}>
          Open conversation
        </button>
      </div>
      {member.role.length > 0 ? <p className="team-talk__job">{member.role}</p> : null}
      {member.name === LEAD ? (
        <>
          <LeadSteps board={board} live={run.live} />
          {own.length > 0 ? <StepRows rows={own} noSandbox={props.noSandbox} /> : board.lead.length === 0 && doesNow === undefined ? <p className="team-talk__none">{works ? "The lead makes the plan." : "Its steps are in the conversation."}</p> : null}
          <ThinkingBlock text={thinksOf(props.turns ?? NO_TURNS, run)} />
          {now}
        </>
      ) : (
        <>
          <p className="team-talk__job">{line.text}</p>
          {page !== null ? (
            <MemberPageView sessionId={props.sessionId} page={page} title={member.title} onOpen={(size) => props.onOpenPage?.(member.name, size)} />
          ) : null}
          {now}
          {rows.length > 0 ? <StepRows rows={rows} noSandbox={props.noSandbox} /> : doesNow !== undefined ? null : <p className="team-talk__none">{missing ? "What it did could not be loaded." : member.state === "working" ? "It begins." : "It did nothing yet."}</p>}
        </>
      )}
    </section>
  );
}

/** cutJob is a long message in one line. */
function cutJob(text: string): string {
  const line = text.replace(/\s+/g, " ");
  return line.length > 160 ? `${line.slice(0, 160).trimEnd()}\u2026` : line;
}

/** endOf ends a title with a full stop, unless it has an end. */
function endOf(title: string): string {
  return title.length === 0 || /[.!?\u2026]$/.test(title) ? title : `${title}.`;
}

/** jobOf is the message that began a run. */
function jobOf(props: TeamWorkProps, run: TeamRun): string {
  const message = props.messages.find((one) => one.seq === run.userSeq && one.role === "user");
  return message !== undefined && message.content.trim().length > 0 ? message.content.trim() : props.job;
}

/** RunWork is one run: who waits for what on the time line, and what one member did. */
function RunWork({ props, run, live, picked, onPick, onOpen }: { readonly props: TeamWorkProps; readonly run: TeamRun; readonly live: boolean; readonly picked: string | null; readonly onPick: (name: string) => void; readonly onOpen: (name: string) => void }): React.ReactElement {
  const [all, setAll] = React.useState(false);
  const idle = run.board.members.filter((one) => !hasJob(run.board, one) && one.name !== picked && one.name !== (live ? props.asks : ""));
  const board = all || idle.length === 0 ? run.board : { ...run.board, members: run.board.members.filter((one) => !idle.includes(one)) };
  const time = timeLine({ ...run, board }, props.now);
  const lead = board.members.find((one) => one.name === LEAD);
  // The one that works now; while only the lead does, that is the lead.
  const member =
    board.members.find((one) => one.name === picked) ??
    board.members.find((one) => one.name !== LEAD && one.state === "working") ??
    (live ? lead : undefined) ??
    busyWorkers(board)[0] ??
    lead ??
    (board.members[0] as BoardMember);
  const steps = live ? stepsOf(props.turns ?? NO_TURNS, run) : [];
  return (
    <>
      <div className="team-board" role="region" tabIndex={0} aria-label="Who waits for what">
        <div className="team-board__in">
          <svg className="team-board__links" style={{ height: board.members.length * ROW }} viewBox={`0 0 1000 ${board.members.length * ROW}`} preserveAspectRatio="none" aria-hidden="true">
            <path className="team-board__link" d={time.links} />
            <path className="team-board__lead" d={`M0 ${ROW / 2}H${Math.round(time.now * 10)}`} />
          </svg>
          <ul className="team-board__rows">
            {board.members.map((one) => {
              const waits = live && props.asks === one.name;
              const state = waits ? WAITS_FOR_USER : one.name === LEAD ? { ...memberState(board, one), text: leadLine(board, steps) } : memberState(board, one);
              const line = waits || one.name === LEAD ? state : memberLine(board, one);
              return (
                <li
                  key={one.name}
                  className="team-board__row"
                  onContextMenu={(event: React.MouseEvent<HTMLElement>) =>
                    openMenu(event, {
                      label: `Menu of ${one.title}`,
                      things: [
                        { value: "talk", name: "Open the conversation", Icon: MessagesSquare },
                        ...(hasPicture(one.page) && props.onOpenPage !== undefined ? [{ value: "page", name: "Show the page", Icon: LayoutTemplate }] : []),
                        ...(live && one.name !== LEAD && one.state === "working" ? [{ value: "stop", name: "Stop only this one", Icon: CircleStop, danger: true }] : []),
                      ],
                      onPick: (value) => (value === "stop" ? props.onStopWorker(one.name) : value === "page" ? props.onOpenPage?.(one.name, "desktop") : onOpen(one.name)),
                    })
                  }
                >
                  <button type="button" className="team-board__member" autoFocus={one.name === picked} aria-pressed={one === member} title="Double click opens the conversation" onClick={() => onPick(one.name)} onDoubleClick={() => onOpen(one.name)}>
                    <Glyph name={state.mark} className={`tone--${state.tone}`} />
                    <span className="team-board__who">
                      <span className="team-board__name">{one.title}</span>
                      <span className="team-board__state">{state.text}</span>
                      {line.text !== state.text ? <span className="team-board__task">{line.text}</span> : null}
                    </span>
                    <span className="team-board__cost">{dollars(one.spent)}</span>
                  </button>
                  <ul className="team-board__time" aria-label={`The time of ${one.title}`}>
                    {(time.bars[one.name] ?? []).map((bar) => (
                      <TimeBar key={bar.key} bar={bar} />
                    ))}
                    {one.name === LEAD ? time.joins.map((join) => <JoinMark key={join.key} join={join} />) : null}
                  </ul>
                </li>
              );
            })}
          </ul>
          <div className="team-board__axis" aria-hidden="true">
            {time.ticks.map((tick) => (
              <Tick key={`${tick.text}-${tick.at === 0}`} tick={tick} />
            ))}
          </div>
        </div>
      </div>
      {idle.length > 0 ? (
        <button type="button" className="team-idle" aria-expanded={all} onClick={() => setAll(!all)}>
          <IconChevron className={cx("chevron", all && "chevron--open")} />
          <span>
            {idle.length} without a job: {idle.map((one) => one.title).join(", ")}
          </span>
        </button>
      ) : null}
      <MemberPanel key={member.name} props={props} run={run} member={member} live={live} onOpen={() => onOpen(member.name)} />
    </>
  );
}

/** BeforeRun is the work of an older message: one line, and all of it after a click. */
function BeforeRun({ title, foot, open, onToggle, children }: { readonly title: string; readonly foot: string; readonly open: boolean; readonly onToggle: () => void; readonly children: React.ReactNode }): React.ReactElement {
  return (
    <li className="team-before__run">
      <button type="button" className="team-before__head" aria-expanded={open} onClick={onToggle}>
        <IconChevron className={cx("chevron", open && "chevron--open")} />
        <span className="team-before__title" title={title}>
          {cutJob(title)}
        </span>
        <span className="team-before__foot">{foot}</span>
      </button>
      {open ? <div className="team-before__body">{children}</div> : null}
    </li>
  );
}

export function TeamWork(props: TeamWorkProps): React.ReactElement {
  const { run, now, live } = props;
  // The member that is shown in a run. Without one it is the first that works.
  const [picked, setPicked] = React.useState<{ readonly turn: number; readonly name: string } | null>(null);
  // The older messages whose work is open.
  const [older, setOlder] = React.useState<ReadonlySet<number>>(new Set());
  // The worker whose conversation is open.
  const [opened, setOpened] = React.useState<string | null>(props.goes?.to ?? null);
  const { onMember, goes } = props;
  React.useEffect(() => {
    if (goes !== undefined) {
      setOpened(goes.to);
    }
  }, [goes?.number]);
  React.useEffect(() => onMember?.(opened), [opened]);
  const board = run?.board ?? null;
  if (run === null || board === null || board.members.length === 0) {
    return (
      <div className="team-work team-work--empty">
        <p>{live ? "The lead begins." : "The team has not worked here yet."}</p>
      </div>
    );
  }
  const talksTo = board.members.find((one) => one.name === opened && one.name !== LEAD);
  if (talksTo !== undefined) {
    return (
      <TeamMember
        key={talksTo.name}
        client={props.client}
        sessionId={props.sessionId}
        member={talksTo}
        runs={props.runs}
        messages={props.messages}
        said={props.said}
        now={now}
        doesNow={props.membersNow?.[talksTo.name] ?? null}
        live={live}
        noSandbox={props.noSandbox}
        asks={props.asks !== ""}
        question={props.question}
        asksForWork={props.asksForWork === true}
        onBack={() => setOpened(null)}
        pageShown={props.pageOf === talksTo.name}
        onShowPage={props.onShowPage}
        onOpenQuestion={props.onChat}
        onStopWorker={props.onStopWorker}
        onTell={props.onTellWorker}
      />
    );
  }
  const open = (turn: number, name: string): void => {
    setPicked({ turn, name });
    if (name === LEAD) {
      props.onChat();
    } else {
      setOpened(name);
    }
  };
  const part = (one: TeamRun): React.ReactElement => (
    <RunWork props={props} run={one} live={live && one === run} picked={picked?.turn === one.turn ? picked.name : null} onPick={(name) => setPicked({ turn: one.turn, name })} onOpen={(name) => open(one.turn, name)} />
  );
  const before = props.runs.filter((one) => one !== run && one.board.members.length > 0).reverse();
  const box = `${props.sessionId} ${LEAD}`;
  return (
    <div className="team-work">
      <div className="team-work__scroll">
        <div className="team-work__body">
          <header className="team-work__head">
            <div className="team-work__what">
              <h2>{live && props.asks !== "" ? (busyWorkers(board).some((one) => one.state === "working") ? `${boardTitle(board)}, one question waits for you` : "A question waits for you") : boardTitle(board)}</h2>
              <p title={jobOf(props, run)}>
                {endOf(cutJob(jobOf(props, run)))} {runFoot(run, now, false)}
              </p>
            </div>
            <button type="button" className="button button--ghost" onClick={props.onEdit}>
              Edit team
            </button>
            {live && props.asks !== "" && !props.question ? (
              <button type="button" className="button button--primary" onClick={props.onChat}>
                Show the question
              </button>
            ) : null}
            {live && run.live ? (
              <button type="button" className="button" disabled={props.stopping} aria-busy={props.stopping} onClick={props.onStop}>
                {props.stopping ? "Stopping…" : "Stop all"}
              </button>
            ) : null}
            {!live && board.line.state === "paused" && board.line.limit === "day" ? <LimitButton line={board.line} onLimits={props.onLimits} /> : null}
            {!live && board.line.state === "paused" ? (
              <button type="button" className="button button--primary" onClick={props.onGoOn}>
                Go on
              </button>
            ) : null}
          </header>
          {part(run)}
          {before.length > 0 ? (
            <section className="team-before" aria-labelledby="team-before-title">
              <h3 id="team-before-title">Before</h3>
              <ul>
                {before.map((one) => (
                  <BeforeRun
                    key={one.turn}
                    title={jobOf(props, one)}
                    foot={runFoot(one, now, false)}
                    open={older.has(one.turn)}
                    onToggle={() =>
                      setOlder((all) => {
                        const next = new Set(all);
                        if (!next.delete(one.turn)) {
                          next.add(one.turn);
                        }
                        return next;
                      })
                    }
                  >
                    {part(one)}
                  </BeforeRun>
                ))}
              </ul>
            </section>
          ) : null}
        </div>
      </div>
      {live && props.question ? <div className="ask-dock">{props.question}</div> : null}
      {/* Words that are not sent stay in sight, also when nobody reads them now. */}
      {(live && props.hears) || typedTo(box).length > 0 ? (
        <div className="team-work__dock">
          <TellBox id={box} to="the lead" onTell={props.onTell} />
        </div>
      ) : null}
    </div>
  );
}
