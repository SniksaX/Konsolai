// A marked part of an answer above the message box. It goes with the next message.
import * as React from "react";

import { IconClose } from "../icons";
import type { Mention } from "../quote";
import "../styles/appview.css";

export function MentionCard({ mention, onRemove }: { readonly mention: Mention; readonly onRemove: () => void }): React.ReactElement {
  return (
    <div className="pick-card pick-card--box" role="group" aria-label="Mentioned part">
      <p className="mention-card__quote" title={mention.quote}>
        {mention.quote}
      </p>
      {mention.comment.length > 0 ? <p>{mention.comment}</p> : null}
      <button type="button" className="pick-card__remove" aria-label="Remove the mentioned part" title="Remove" onClick={onRemove}>
        <IconClose size={14} />
      </button>
    </div>
  );
}
