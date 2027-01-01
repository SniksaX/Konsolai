// What a worker does right now: the line, and its thoughts while they come.
import * as React from "react";

import { Glyph } from "../glyphs";
import { nowLine } from "../memberNow";
import type { MemberNow } from "../memberNow";

export function MemberNowView({ now, title, unread = false }: { readonly now: MemberNow; readonly title: string; /** The user wrote something that it did not read yet. */ readonly unread?: boolean }): React.ReactElement {
  return (
    <div className="team-now">
      <p className="team-talk__step">
        <Glyph name="run" label="running" />
        <span>{nowLine(now)}</span>
      </p>
      {now.text.length > 0 ? (
        <div className="team-now__text" role="region" aria-label={`What ${title} thinks`} tabIndex={0}>
          <p>{now.text}</p>
        </div>
      ) : null}
      {unread ? <p className="team-talk__none">It reads your message right after this.</p> : null}
    </div>
  );
}
