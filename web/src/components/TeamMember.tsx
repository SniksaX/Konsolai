// The conversation with one worker: everything it did in this conversation of the
// team, and a box to write to it.
import * as React from "react";

import "../styles/teams.css";
import type { WebClient } from "../api";
import { storedAgentAnswerView } from "../conversation";
import { effortLabel, readEffort } from "../effort";
import { IconChevron } from "../icons";
import { isRecord, readArray } from "../read";
import type { BoardMember, TeamRun } from "../teamBoard";
import { sentence } from "../teams";
import { keepTyped, memberParts, typedTo } from "../teamMember";
import type { MemberPart } from "../teamMember";
import type { MemberNow } from "../memberNow";
import type { Message } from "../types";
import { MemberNowView } from "./MemberNow";
import { ModelName } from "./ModelName";
import { TeamWords } from "./TeamWords";
import { WorkCard } from "./TurnView";

/** TellBox writes to a member. It gives the text back when the message did not go. id names the box, so its text stays while it is hidden. */
export function TellBox({ id, to, onTell }: { readonly id: string; readonly to: string; readonly onTell: (text: string) => Promise<void> | void }): React.ReactElement {
  const [text, setText] = React.useState(() => typedTo(id));
  const write = (next: string): void => {
    keepTyped(id, next);
    setText(next);
  };
  const [note, setNote] = React.useState("");
  return (
    <>
      {note.length > 0 ? (
        <p className="team-tell__note" role="alert">
          {note}
        </p>
      ) : null}
      <form
        className="team-tell"
        onSubmit={(event: React.FormEvent<HTMLFormElement>) => {
          event.preventDefault();
          const words = text.trim();
          if (words.length === 0) {
            return;
          }
          write("");
          setNote("");
          Promise.resolve(onTell(words)).catch((error: unknown) => {
            write([words, typedTo(id)].filter((part) => part.length > 0).join(" "));
            setNote(error instanceof Error ? error.message : "The message did not go.");
          });
        }}
      >
        <label>
          <span className="sr-only">Message to {to}</span>
          <input type="text" autoComplete="off" placeholder={`Write to ${to}`} value={text} onChange={(event: React.ChangeEvent<HTMLInputElement>) => write(event.target.value)} />
        </label>
        <button type="submit" className="composer__send" aria-label="Send" title="Send">
          <svg aria-hidden="true" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
            <path d="M8 13V3M3.5 7.5 8 3l4.5 4.5" />
          </svg>
        </button>
      </form>
    </>
  );
}

export function MemberPartView({ part, title, noSandbox, now }: { readonly part: MemberPart; readonly title: string; readonly noSandbox: boolean; readonly now: number }): React.ReactElement {
  if (part.by === "you") {
    return (
      <article className="message message--user" aria-label={`Your message to ${title}`}>
        <div className="message__body">
          <p>{part.text}</p>
        </div>
      </article>
    );
  }
  if (part.by === "report") {
    return (
      <div className="team-member-talk__lead">
        <p className="team-member-talk__who">The report of the lead</p>
        <TeamWords text={part.text} label="The report of the lead" />
      </div>
    );
  }
  if (part.by === "lead") {
    return (
      <div className="team-member-talk__lead">
        {part.text.length > 0 ? (
          <>
            <p className="team-member-talk__who">The lead gave it this</p>
            <TeamWords text={part.text} label="The task" />
          </>
        ) : null}
        {part.more.length > 0 ? (
          <details className="team-run__details">
            <summary>{part.text.length > 0 ? "What came with it" : "The team told it something"}</summary>
            <p>{part.more}</p>
          </details>
        ) : null}
      </div>
    );
  }
  return (
    <>
      {part.steps !== null ? <WorkCard view={storedAgentAnswerView(part.steps, now)} live={part.running} tryFirst={true} noSandbox={noSandbox} /> : null}
      {part.answer.length > 0 ? <TeamWords text={part.answer} label={`The answer of ${title}`} /> : null}
    </>
  );
}

/** useTalks loads what one member did in all runs, again and again while it works. */
function useTalks(client: Pick<WebClient, "teamTalk">, sessionId: string, name: string, works: boolean, changed: string): { readonly rows: readonly unknown[] | null; readonly missing: boolean } {
  const [state, setState] = React.useState<{ readonly rows: readonly unknown[] | null; readonly missing: boolean }>({ rows: null, missing: false });
  React.useEffect(() => {
    let here = true;
    let timer = 0;
    const load = (): void => {
      client
        .teamTalk?.(sessionId, name, 0)
        .then((body) => {
          if (here) {
            setState({ rows: isRecord(body) ? readArray(body["talks"]) : [], missing: false });
          }
        })
        .catch(() => {
          if (here) {
            setState((before) => ({ rows: before.rows, missing: before.rows === null }));
          }
        })
        .finally(() => {
          if (here && works) {
            timer = window.setTimeout(load, 2000);
          }
        });
    };
    load();
    return () => {
      here = false;
      window.clearTimeout(timer);
    };
  }, [client, sessionId, name, works, changed]);
  return state;
}

export interface TeamMemberProps {
  readonly client: Pick<WebClient, "teamTalk">;
  readonly sessionId: string;
  readonly member: BoardMember;
  readonly runs: readonly TeamRun[];
  readonly messages: readonly Message[];
  /** Messages of this page that the history does not have yet. */
  readonly said: readonly string[];
  readonly now: number;
  /** What it does between two steps, or null. */
  readonly doesNow?: MemberNow | null;
  /** The turn of the team runs in this page. */
  readonly live: boolean;
  readonly noSandbox: boolean;
  /** A question of the team is open: nobody reads a message now. */
  readonly asks: boolean;
  /** The card of that question. */
  readonly question?: React.ReactNode;
  readonly asksForWork?: boolean;
  readonly onBack: () => void;
  readonly onOpenQuestion: () => void;
  readonly onStopWorker: (name: string) => void;
  readonly onTell: (member: BoardMember, text: string) => Promise<void>;
}

export function TeamMember(props: TeamMemberProps): React.ReactElement {
  const { member, runs, live } = props;
  const works = live && member.state === "working";
  const { rows, missing } = useTalks(props.client, props.sessionId, member.name, works, `${runs.length} ${live} ${member.state} ${member.task}`);
  const parts = memberParts({ member, talks: rows ?? [], runs, messages: props.messages, said: props.said });
  const box = React.useRef<HTMLDivElement>(null);
  const atEnd = React.useRef(true);
  const last = parts.at(-1);
  const doesNow = works ? (props.doesNow ?? null) : null;
  const shown = `${doesNow?.phase ?? ""} ${doesNow !== null && doesNow.text.length > 0} ${parts.length} ${last?.by === "member" ? `${last.steps?.transcript?.length ?? 0} ${last.answer.length}` : ""}`;
  React.useEffect(() => {
    if (atEnd.current && box.current !== null) {
      box.current.scrollTop = box.current.scrollHeight;
    }
  }, [shown]);
  return (
    <div className="team-work">
      <div
        className="team-work__scroll"
        ref={box}
        onScroll={(event: { readonly currentTarget: HTMLDivElement }) => {
          const { scrollHeight, scrollTop, clientHeight } = event.currentTarget;
          atEnd.current = scrollHeight - scrollTop - clientHeight < 60;
        }}
      >
        <div className="team-member-talk">
          <header className="team-member-talk__head">
            <button type="button" className="button button--ghost button--small team-member-talk__back" autoFocus onClick={props.onBack}>
              <IconChevron className="topbar__back-icon" />
              Back to the team
            </button>
            <div className="team-member-talk__title">
              <h2>{member.title}</h2>
              <span className="team-talk__model">
                <ModelName name={member.model} />, {effortLabel(readEffort(member.effort)).toLowerCase()} effort
              </span>
            </div>
            {works ? (
              <button type="button" className="button button--ghost" onClick={() => props.onStopWorker(member.name)}>
                Stop only this one
              </button>
            ) : null}
          </header>
          {parts.map((part) => (
            <div key={part.key} className="team-member-talk__part">
              <MemberPartView part={part} title={member.title} noSandbox={props.noSandbox} now={props.now} />
            </div>
          ))}
          {doesNow !== null ? <MemberNowView now={doesNow} title={member.title} unread={last?.by === "you"} /> : null}
          {member.state === "stopped" && last?.by !== "you" ? <p className="team-talk__none">It is stopped. Write what it should do, and it gets that as new work.</p> : null}
          {parts.length === 0 ? <p className="team-talk__none">{missing ? "What it did could not be loaded." : rows === null ? "Loading what it did" : "It did nothing yet."}</p> : null}
        </div>
      </div>
      {props.asks && props.question ? <div className="ask-dock">{props.question}</div> : null}
      <div className="team-work__dock">
        {props.asks && (!props.question || props.asksForWork === true) ? (
          <p className="team-tell__note">
            {props.asksForWork === true ? `The team asks to keep its work. What you write to ${member.title} is a change to it.` : "The team waits for your answer."}{" "}
            <button type="button" className="team-link" onClick={props.onOpenQuestion}>
              Open the question
            </button>
          </p>
        ) : null}
        {member.state === "gone" ? (
          <p className="team-tell__note">{[`${member.title} is not in the team any more`, sentence(member.why ?? "")].filter((part) => part.length > 0).join(". ")}</p>
        ) : (
          <TellBox id={`${props.sessionId} ${member.name}`} to={member.title} onTell={(text) => props.onTell(member, text)} />
        )}
      </div>
    </div>
  );
}
