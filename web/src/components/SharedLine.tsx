// The line below an answer: the shared files that the model really read.
import * as React from "react";

import type { SharedSource, TurnShared } from "../shared";

/** More names than this are folded: the line is a hint, the project page is the list. */
const SHOWN = 4;

export function SharedLine({ shared, onOpen }: { readonly shared: TurnShared; readonly onOpen?: ((id: number) => void) | undefined }): React.ReactElement {
  const [all, setAll] = React.useState(false);
  if (shared.refused.length > 0) {
    return (
      <p className="sources">
        Answered without the files of {shared.name}: {shared.refused} may not read them.
      </p>
    );
  }
  const open = shared.gone ? undefined : onOpen;
  const names = all || shared.read.length <= SHOWN + 1 ? shared.read : shared.read.slice(0, SHOWN);
  const one = (file: SharedSource): React.ReactElement =>
    open === undefined || file.gone ? (
      <span key={file.name} className="sources__file" title={shared.gone ? `The project ${shared.name} was deleted` : undefined}>
        {file.name}
        {file.gone ? <span className="sources__gone"> removed</span> : null}
      </span>
    ) : (
      <button
        key={file.name}
        type="button"
        className="sources__file sources__file--opens"
        title={`Open the project ${shared.name}`}
        onClick={() => {
          open(shared.project);
        }}
      >
        {file.name}
      </button>
    );
  return (
    <div className="sources" role="group" aria-label={`Files of ${shared.name} that were read`}>
      <span className="sources__word">Read</span>
      {names.map(one)}
      {names.length < shared.read.length ? (
        <button
          type="button"
          className="sources__file sources__file--opens"
          onClick={() => {
            setAll(true);
          }}
        >
          +{shared.read.length - names.length} more
        </button>
      ) : null}
    </div>
  );
}
