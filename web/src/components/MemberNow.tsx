// What a worker does right now: the line, and its thoughts while they come.
import * as React from "react";

import { Glyph } from "../glyphs";
import { nowLine } from "../memberNow";
import type { MemberNow } from "../memberNow";

export function MemberNowView({ now, title, unread = false }: { readonly now: MemberNow; readonly title: string; /** The user wrote something that it did not read yet. */ readonly unread?: boolean }): React.ReactElement {
  // A command can hang, so its time goes on while nothing else comes.
  const counts = now.since > 0;
  const [at, setAt] = React.useState(() => Date.now());
  React.useEffect(() => {
    if (!counts) {
      return undefined;
    }
    setAt(Date.now());
    const timer = window.setInterval(() => setAt(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [counts, now.since]);
  return (
    <div className="team-now">
      <p className="team-talk__step">
        <Glyph name="run" label="running" />
        <span>{nowLine(now, at)}</span>
      </p>
      {now.phase === "runs" && now.text.length > 0 ? <pre className="team-now__command">{now.text}</pre> : null}
      {now.phase !== "runs" && now.text.length > 0 ? (
        <div className="team-now__text" role="region" aria-label={`What ${title} thinks`} tabIndex={0}>
          <p>{now.text}</p>
        </div>
      ) : null}
      {unread ? <p className="team-talk__none">It reads your message right after this.</p> : null}
    </div>
  );
}
