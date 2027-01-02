// What the page asks the server for a general lead: the questions of its teams, and
// what each team does.
import * as React from "react";

import type { WebClient } from "./api";
import { readAsks } from "./generalLead";
import type { TeamAsk } from "./generalLead";
import { readRuns } from "./teamBoard";
import type { TeamRuns } from "./teamBoard";

const ASKS_MS = 3000;
const BOARDS_MS = 4000;
const NO_ASKS: readonly TeamAsk[] = [];

/** useAsks keeps the open questions. key changes when the list of teams says something new; asks: one is open. */
export function useAsks(client: Pick<WebClient, "teamAsks"> | null, sessionId: string | null, key: string, asks: boolean): { readonly asks: readonly TeamAsk[]; readonly refresh: () => void } {
  const [got, setGot] = React.useState<{ readonly id: string; readonly asks: readonly TeamAsk[] } | null>(null);
  const newest = React.useRef(0);
  const refresh = React.useCallback((): void => {
    if (client?.teamAsks === undefined || sessionId === null) {
      return;
    }
    newest.current += 1;
    const mine = newest.current;
    client.teamAsks(sessionId).then(
      (raw) => {
        if (mine === newest.current) {
          setGot({ id: sessionId, asks: readAsks(raw) });
        }
      },
      () => undefined,
    );
  }, [client, sessionId]);
  React.useEffect(() => {
    refresh();
    const timer = asks ? window.setInterval(refresh, ASKS_MS) : undefined;
    return () => window.clearInterval(timer);
  }, [refresh, key, asks]);
  return { asks: got !== null && got.id === sessionId ? got.asks : NO_ASKS, refresh };
}

/** useTeamBoards loads the runs of these conversations, and again while one of them works. */
export function useTeamBoards(client: Pick<WebClient, "teamRuns"> | null, ids: readonly string[], works: boolean): ReadonlyMap<string, TeamRuns> {
  const [got, setGot] = React.useState<ReadonlyMap<string, TeamRuns>>(new Map());
  const key = ids.join(" ");
  React.useEffect(() => {
    if (client?.teamRuns === undefined || key.length === 0) {
      return undefined;
    }
    let here = true;
    const load = (): void => {
      for (const id of key.split(" ")) {
        client.teamRuns?.(id).then(
          (raw) => {
            const runs = readRuns(raw);
            if (here && runs !== null) {
              setGot((previous) => new Map([...previous, [id, runs]]));
            }
          },
          () => undefined,
        );
      }
    };
    load();
    const timer = works ? window.setInterval(load, BOARDS_MS) : undefined;
    return () => {
      here = false;
      window.clearInterval(timer);
    };
  }, [client, key, works]);
  return got;
}
