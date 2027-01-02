// The box that writes to one member of a team.
import * as React from "react";

import { keepTyped, typedTo } from "../teamMember";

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
