// The page that a worker makes, beside the chat: how it looks now, what the worker does,
// and a box to ask for a change of what was clicked.
import { Copy, MessageSquarePlus } from "lucide-react";
import * as React from "react";

import "../styles/teams.css";
import "../styles/appview.css";
import type { WebClient } from "../api";
import { storedAgentAnswerView } from "../conversation";
import { cx, reveal } from "../format";
import { Glyph } from "../glyphs";
import { IconClose } from "../icons";
import type { MemberNow } from "../memberNow";
import { pageSource, partAt, partWords, pickOf, placeOf, readParts } from "../memberPage";
import type { MemberPage, PagePart, PageView } from "../memberPage";
import type { Picked } from "../pick";
import { pictureData } from "../pictures";
import { memberState } from "../teamBoard";
import type { BoardMember, TeamRun } from "../teamBoard";
import { useTalk } from "../useTalk";
import { useStage } from "../useStage";
import { openMenu } from "./ContextMenu";
import { DesignBar } from "./DesignBar";
import { MemberNowView } from "./MemberNow";
import { copyOut } from "./Toast";
import { TellBox } from "./TellBox";
import { StepRows } from "./TurnView";

/** How many of its last steps stand below the page. */
const STEPS = 4;

export interface DesignViewProps {
  readonly client: Pick<WebClient, "teamTalk" | "teamPageParts">;
  readonly sessionId: string;
  readonly run: TeamRun;
  readonly member: BoardMember;
  readonly now: number;
  /** What it does between two steps, or null. */
  readonly doesNow: MemberNow | null;
  /** The turn of the team runs in this page. */
  readonly live: boolean;
  /** Somebody reads a message now. */
  readonly hears: boolean;
  readonly noSandbox: boolean;
  /** The screen that is shown first, such as phone. */
  readonly size: string;
  /** Something else stands in its place. It keeps what it shows. */
  readonly hidden: boolean;
  /** It stands in place of the chat, on a small screen. */
  readonly alone: boolean;
  /** The conversation with the worker stands beside it, with its steps and a box to write. */
  readonly besideTalk: boolean;
  /** The tab over it has the cross. */
  readonly tabbed?: boolean;
  readonly onTell: (text: string, pick: Picked | null) => Promise<void>;
  readonly onClose: () => void;
}

/** Look is a picture that is loaded, with the page that it is of. */
interface Look {
  readonly path: string;
  readonly view: PageView;
  readonly src: string;
}

function viewOf(page: MemberPage | null, size: string): PageView | null {
  const there = page?.views.filter((view) => view.hash.length > 0) ?? [];
  return there.find((view) => view.name === size) ?? there[0] ?? null;
}

export function DesignView(props: DesignViewProps): React.ReactElement {
  const { client, sessionId, run, member } = props;
  const page = member.page ?? null;
  const [size, setSize] = React.useState(props.size);
  // The picture and its address change together, and the last one stays after the run.
  const [look, setLook] = React.useState<Look | null>(null);
  const [parts, setParts] = React.useState<readonly PagePart[]>([]);
  const [over, setOver] = React.useState<PagePart | null>(null);
  const [chosen, setChosen] = React.useState<PagePart | null>(null);
  const next = viewOf(page, size);
  const held = chosen !== null;
  const newer = held && next !== null && look !== null && next.hash !== look.view.hash;
  React.useEffect(() => setSize(props.size), [props.size]);
  React.useEffect(() => {
    if (next === null || held) {
      return undefined;
    }
    let here = true;
    const path = page?.path ?? "";
    pictureData(pageSource(sessionId, next)).then(
      (src) => {
        if (here) {
          setLook({ path, view: next, src });
        }
      },
      () => undefined, // the look before stays
    );
    return () => {
      here = false;
    };
  }, [sessionId, next?.hash, page?.path, held]);
  const hash = look?.view.hash ?? "";
  React.useEffect(() => {
    setParts([]);
    setOver(null);
    if (hash.length === 0) {
      return undefined;
    }
    let here = true;
    client.teamPageParts?.(sessionId, hash).then(
      (body) => {
        if (here) {
          setParts(readParts(body));
        }
      },
      () => undefined, // the picture can still be seen, and words still go
    );
    return () => {
      here = false;
    };
  }, [client, sessionId, hash]);
  const works = props.live && member.state === "working";
  const { talk } = useTalk(client, sessionId, member, run.turn, props.live);
  const steps = talk === null ? [] : storedAgentAnswerView(talk, props.now).rows.slice(-STEPS);
  const state = memberState(run.board, member);
  const canPick = props.hears && parts.length > 0;
  const at = (event: React.MouseEvent<HTMLDivElement>): PagePart | null => {
    const place = event.currentTarget.getBoundingClientRect();
    return look === null ? null : partAt(parts, look.view, (event.clientX - place.left) / place.width, (event.clientY - place.top) / place.height);
  };
  const view = useStage(look?.view.width ?? 0);
  const [listed, setListed] = React.useState(false);
  const problems = page === null ? [] : [...(page.why.length > 0 ? [page.why] : []), ...page.found];
  return (
    <aside className="right-panel app-view design-view" aria-label={`The page of ${member.title}`} hidden={props.hidden}>
      <header className="app-view__head">
        <p className="design-view__title">
          <Glyph name={state.mark} label={state.text} className={`tone--${state.tone}`} />
          <span className="design-view__path" title={reveal(look?.path ?? "")}>
            {look === null ? member.title : reveal(look.path)}
          </span>
        </p>
        <span className="app-view__end">
          {problems.length > 0 ? (
            <button type="button" className="button button--ghost button--small" aria-expanded={listed} onClick={() => setListed(!listed)}>
              <Glyph name="warn" size={11} /> {problems.length} to check
            </button>
          ) : null}
          {props.alone ? (
            <button type="button" className="button button--ghost button--small" onClick={props.onClose}>
              {props.besideTalk ? `Back to ${member.title}` : "Back to the chat"}
            </button>
          ) : props.tabbed === true ? null : (
            <button type="button" className="icon-button" aria-label="Close the page view" title="Close" onClick={props.onClose}>
              <IconClose />
            </button>
          )}
        </span>
      </header>
      <DesignBar
        size={size}
        onSize={(name) => {
          setChosen(null);
          setSize(name);
        }}
        tool={view.tool}
        onTool={view.setTool}
        zoom={view.shown}
        fits={view.zoom === null}
        onZoom={view.setZoom}
        disabled={look === null}
      />
      <div ref={view.stage} className={cx("design-view__stage", view.moves && "design-view__stage--moves")} tabIndex={0} role="region" aria-label="The page" onKeyDown={view.onKeyDown} onKeyUp={view.onKeyUp} onPointerDown={view.onPointerDown}>
        {look === null ? (
          <p className="team-talk__none">{works ? `The page comes here as soon as ${member.title} opens it.` : "There is no picture of the page any more."}</p>
        ) : (
          <div
            className={cx("page-shot__frame", canPick && !view.moves && "page-shot__frame--pick", view.zoom !== null && "page-shot__frame--zoomed")}
            // A phone is as wide as a phone, also where there is more room.
            style={view.zoom === null ? { maxWidth: `min(100%, ${look.view.width}px)` } : { width: `${Math.round(look.view.width * view.zoom)}px` }}
            onMouseMove={(event: React.MouseEvent<HTMLDivElement>) => setOver(canPick && !view.moves ? at(event) : null)}
            onMouseLeave={() => setOver(null)}
            onContextMenu={(event: React.MouseEvent<HTMLDivElement>) => {
              const part = at(event);
              if (part !== null) {
                openMenu(event, {
                  label: `Menu of ${partWords(part)}`,
                  things: [
                    ...(canPick ? [{ value: "ask", name: "Ask for a change here", Icon: MessageSquarePlus }] : []),
                    ...(part.text.trim().length > 0 ? [{ value: "copy", name: "Copy its text", Icon: Copy }] : []),
                  ],
                  onPick: (value) => (value === "ask" ? setChosen(part) : copyOut(part.text)),
                });
              }
            }}
            onClick={(event: React.MouseEvent<HTMLDivElement>) => {
              if (canPick && !view.moves) {
                setChosen(at(event));
              }
            }}
          >
            <img className="page-shot__image" draggable={false} src={look.src} alt={`${reveal(look.path)}, ${look.view.name}, ${look.view.width} wide`} width={look.view.across} height={look.view.down} />
            {over !== null && over !== chosen ? <span className="page-shot__part" style={placeOf(over, look.view)} /> : null}
            {chosen !== null ? <span className="page-shot__part page-shot__part--chosen" style={placeOf(chosen, look.view)} /> : null}
          </div>
        )}
      </div>
      {newer ? (
        <p className="design-view__newer" role="status">
          The page changed since.{" "}
          <button type="button" className="team-link" onClick={() => setChosen(null)}>
            Show it now
          </button>
        </p>
      ) : null}
      {props.besideTalk && !(listed && problems.length > 0) ? null : (
        <section className="design-view__does" aria-label={props.besideTalk ? "What was found" : `What ${member.title} does`}>
          {(listed ? problems : []).map((line, index) => (
            <p key={`${index}-${line}`} className="member-page__found">
              {reveal(line)}
            </p>
          ))}
          {!props.besideTalk && steps.length > 0 ? <StepRows rows={steps} noSandbox={props.noSandbox} /> : null}
          {!props.besideTalk && works && props.doesNow !== null ? <MemberNowView now={props.doesNow} title={member.title} /> : null}
          {!props.besideTalk && !works ? <p className="team-talk__none">{state.text}</p> : null}
        </section>
      )}
      {props.hears && (!props.besideTalk || chosen !== null) ? (
        <div className={cx("design-view__ask", !props.besideTalk && "design-view__ask--end")}>
          <p className="page-shot__about" aria-live="polite">
            {chosen !== null ? (
              <>
                About: {partWords(chosen)}{" "}
                <button type="button" className="team-link" onClick={() => setChosen(null)}>
                  {props.besideTalk ? "Not this" : "The whole page"}
                </button>
              </>
            ) : canPick ? (
              "Click what should change, or write about the whole page."
            ) : (
              "Write what should change."
            )}
          </p>
          {/* Beside the conversation there is a box already: this one is only for the chosen part. */}
          {props.besideTalk && chosen === null ? null : <TellBox id={`${sessionId} ${member.name} page`} to={member.title} onTell={(text) => props.onTell(text, chosen === null ? null : pickOf(chosen)).then(() => setChosen(null))} />}
        </div>
      ) : null}
    </aside>
  );
}
