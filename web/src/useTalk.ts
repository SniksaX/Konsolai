// What one member of a team did in a run, loaded again and again while it works.
import * as React from "react";

import { readAgentRuns } from "./agents";
import type { LiveAgent } from "./agents";
import type { WebClient } from "./api";
import { isRecord } from "./read";
import { LEAD } from "./teamBoard";
import type { BoardMember } from "./teamBoard";

/** useTalk loads what one member did, again and again while it works. */
export function useTalk(client: Pick<WebClient, "teamTalk">, sessionId: string, member: BoardMember, turn: number, live: boolean): { readonly talk: LiveAgent | null; readonly missing: boolean } {
  const [state, setState] = React.useState<{ readonly key: string; readonly talk: LiveAgent | null; readonly missing: boolean }>({ key: "", talk: null, missing: false });
  const key = `${sessionId} ${turn} ${member.name}`;
  const works = live && member.state === "working";
  React.useEffect(() => {
    if (member.name === LEAD || turn <= 0 || client.teamTalk === undefined) {
      return;
    }
    let here = true;
    let timer = 0;
    const load = (): void => {
      client
        .teamTalk?.(sessionId, member.name, turn)
        .then((body) => {
          if (here) {
            // The reader knows sub-agents by their number; a worker has a name.
            const talk = isRecord(body) && isRecord(body["talk"]) ? { ...body["talk"], agent: "a1" } : null;
            setState({ key, talk: readAgentRuns([talk])[0] ?? null, missing: false });
          }
        })
        .catch(() => {
          if (here) {
            setState((before) => (before.key === key ? before : { key, talk: null, missing: true }));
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
    // A task that is over is read once more, so its last step is there.
  }, [key, works, member.task, client]);
  return state.key === key ? state : { talk: null, missing: false };
}
