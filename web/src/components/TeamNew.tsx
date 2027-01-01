// A new team: the user says who does what, and gets a card to check. Nothing
// starts here and nothing is saved.
import * as React from "react";

import "../styles/teams.css";
import { ApiError, describeApiError } from "../api";
import type { WebClient } from "../api";
import { keepTeamWords, readCard, readTeamWords } from "../teams";
import type { TeamCard } from "../teams";
import { isRecord, readTrimmed } from "../read";

export interface TeamNewProps {
  readonly client: Pick<WebClient, "suggestTeam">;
  /** The project, 0 for "No project". */
  readonly place: number;
  /** Why no team can start here, and what helps. */
  readonly why: string;
  readonly fix: string;
  /** The project has no general lead. */
  readonly canLead: boolean;
  /** Keeps the words for this tab. */
  readonly storage?: Pick<Storage, "getItem" | "setItem" | "removeItem"> | null;
  /** There is a card that is not saved. */
  readonly kept?: boolean;
  readonly onOpenKept?: (() => void) | undefined;
  /** here: the user still looks at this page. */
  readonly onCard: (card: TeamCard, why: string, here: boolean, job: string) => void;
  /** An empty card with these words as the goal. */
  readonly onEmpty: (goal: string) => void;
  readonly onGeneral: () => void;
}

/** MissingLine says what teams need here and how to get it. */
export function MissingLine({ why, fix }: { readonly why: string; readonly fix: string }): React.ReactElement | null {
  return why.length === 0 ? null : (
    <p className="team-missing" role="status">
      {why} {fix}
    </p>
  );
}

/** DayLine says that a model of the team has nearly no money left today, and leads to the setting. */
export function DayLine({ text, onLimits }: { readonly text: string; readonly onLimits: () => void }): React.ReactElement | null {
  return text.length === 0 ? null : (
    <p className="team-missing" role="status">
      {text}{" "}
      <button type="button" className="team-link" onClick={onLimits}>
        Change the daily limit
      </button>
    </p>
  );
}

export function TeamNew({ client, place, why, fix, canLead, storage = null, kept = false, onOpenKept, onCard, onEmpty, onGeneral }: TeamNewProps): React.ReactElement {
  const [text, setText] = React.useState(() => readTeamWords(storage, place));
  const [busy, setBusy] = React.useState(false);
  const [note, setNote] = React.useState("");
  // The provider that would get the words. It needs a yes.
  const [host, setHost] = React.useState("");
  const here = React.useRef(true);
  React.useEffect(() => {
    here.current = true;
    return () => {
      here.current = false;
    };
  }, []);
  const field = React.useRef<HTMLTextAreaElement>(null);
  const make = (allowed: string): void => {
    const words = text.trim();
    if (words.length === 0) {
      setNote("Say first what the team should do.");
      field.current?.focus();
      return;
    }
    if (client.suggestTeam === undefined || busy) {
      return;
    }
    setBusy(true);
    setNote("");
    setHost("");
    client.suggestTeam(place, words, allowed).then(
      (answer) => {
        if (isRecord(answer)) {
          // The words stay until the team is saved, so a card that is lost costs no typing.
          onCard(readCard(answer["card"]), [readTrimmed(answer["why"]), readTrimmed(answer["note"])].filter((line) => line.length > 0).join(" "), here.current, words);
        }
      },
      (error: unknown) => {
        if (!here.current) {
          return;
        }
        setBusy(false);
        if (error instanceof ApiError && error.code === "ask_remote" && error.host.length > 0) {
          setHost(error.host);
          return;
        }
        setNote(error instanceof ApiError && error.status >= 400 && error.status < 500 ? error.message : describeApiError(error));
      },
    );
  };
  return (
    <section className="team-new">
      <div className="team-new__column">
        <h2 className="team-new__title">What should the team do?</h2>
        <p className="team-new__line">Teams is in beta: it works, and it is still being worked on.</p>
        <MissingLine why={why} fix={fix} />
        <div className="composer team-new__box">
          <label>
            <span className="sr-only">What should the team do?</span>
            <textarea
              ref={field}
              className="composer__text"
              autoFocus
              value={text}
              placeholder="Say who does what, in your own words"
              readOnly={busy}
              onChange={(event: React.ChangeEvent<HTMLTextAreaElement>) => {
                setText(event.target.value);
                keepTeamWords(storage, place, event.target.value);
                setHost("");
                setNote("");
              }}
            />
          </label>
          {host.length > 0 ? (
            <div className="team-new__ask" role="alert">
              <p>To make the card, your words go to {host}. Nothing else goes there now.</p>
              <button type="button" className="button button--ghost" onClick={() => setHost("")}>
                Don't send
              </button>
              <button type="button" className="button button--primary" onClick={() => make(host)}>
                Send to {host}
              </button>
            </div>
          ) : (
            <div className="team-new__buttons">
              <button type="button" className="button button--ghost" disabled={busy} onClick={() => onEmpty(text.trim())}>
                Fill in the card myself
              </button>
              <button type="button" className="button button--primary" disabled={busy} aria-busy={busy} onClick={() => make("")}>
                {busy ? "Making the card…" : "Make the card"}
              </button>
            </div>
          )}
        </div>
        {note.length > 0 ? (
          <p className="team-new__line team-new__line--warn" role="alert">
            {note}
          </p>
        ) : null}
        <p className="team-new__line">You get a card to check and change. Nothing starts yet.</p>
        {kept && onOpenKept !== undefined ? (
          <p className="team-new__line">
            You have a card that is not saved. A new card takes its place.{" "}
            <button type="button" className="team-link" onClick={onOpenKept}>
              Open it
            </button>
          </p>
        ) : null}
        {canLead ? (
          <p className="team-new__line">
            More than one team?{" "}
            <button type="button" className="team-link" onClick={onGeneral}>
              Create the general lead
            </button>
            . It follows all teams of the project, also the ones that come later.
          </p>
        ) : null}
      </div>
    </section>
  );
}
