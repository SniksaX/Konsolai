// The teams of every project, and the runs of the conversation that is open.
import * as React from "react";

import { isUnsupportedEndpoint } from "./api";
import type { WebClient } from "./api";
import { readRuns } from "./teamBoard";
import type { TeamRuns } from "./teamBoard";
import { anyTeamWorks, readTeams } from "./teams";
import type { TeamsState } from "./teams";

const WORKS_MS = 2500;
const QUIET_MS = 20_000;
/** So long after the last work the list is still asked for often: the general lead writes then. */
const AFTER_MS = 60_000;
/** So long the next request waits for the answer of the one before. */
const PATIENCE_MS = 15_000;

export interface TeamsList {
  /** null: not loaded yet, or a server without teams (see asked). */
  readonly state: TeamsState | null;
  readonly asked: boolean;
  readonly refresh: () => void;
  readonly show: (raw: unknown) => void;
}

/** useTeams keeps the list: more often while a team works, because it does that without this page. */
export function useTeams(client: Pick<WebClient, "teams"> | null): TeamsList {
  const [state, setState] = React.useState<TeamsState | null>(null);
  const [asked, setAsked] = React.useState(false);
  const newest = React.useRef(0);
  // When the newest request began, 0 when it has its answer.
  const open = React.useRef(0);
  const show = React.useCallback((raw: unknown): void => {
    setState(readTeams(raw));
    setAsked(true);
  }, []);
  const refresh = React.useCallback((): void => {
    if (client === null) {
      return;
    }
    if (client.teams === undefined) {
      setAsked(true);
      return;
    }
    newest.current += 1;
    const mine = newest.current;
    open.current = Date.now();
    client.teams().then(
      (raw) => {
        // An older answer never takes the place of a newer one.
        if (mine === newest.current) {
          open.current = 0;
          show(raw);
        }
      },
      (error: unknown) => {
        if (mine === newest.current) {
          open.current = 0;
        }
        if (isUnsupportedEndpoint(error)) {
          setState(null);
        }
        setAsked(true);
      },
    );
  }, [client, show]);
  React.useEffect(() => {
    refresh();
  }, [refresh]);
  const on = state?.on === true;
  const works = on && anyTeamWorks(state.teams);
  const [often, setOften] = React.useState(works);
  React.useEffect(() => {
    if (works) {
      setOften(true);
      return undefined;
    }
    const timer = window.setTimeout(() => setOften(false), AFTER_MS);
    return () => window.clearTimeout(timer);
  }, [works]);
  React.useEffect(() => {
    if (!on) {
      return undefined;
    }
    const timer = window.setInterval(
      () => {
        // A slow server gets no second request, or its answers would never count.
        if (document.visibilityState === "visible" && Date.now() - open.current > PATIENCE_MS) {
          refresh();
        }
      },
      works || often ? WORKS_MS : QUIET_MS,
    );
    // Something can have happened while the window was hidden.
    const back = (): void => {
      if (document.visibilityState === "visible") {
        refresh();
      }
    };
    document.addEventListener("visibilitychange", back);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", back);
    };
  }, [on, works || often, refresh]);
  return { state, asked, refresh, show };
}

const RUNS_MS = 4000;

/** useTeamRuns loads the runs of a conversation; turn is the one that works now, "" without one. A new number in again loads them again. */
export function useTeamRuns(client: Pick<WebClient, "teamRuns"> | null, sessionId: string | null, turn: string, again = 0): TeamRuns | null {
  const [got, setGot] = React.useState<{ readonly id: string; readonly runs: TeamRuns } | null>(null);
  React.useEffect(() => {
    if (client === null || client.teamRuns === undefined || sessionId === null) {
      return undefined;
    }
    let here = true;
    const load = (): void => {
      client.teamRuns?.(sessionId).then(
        (raw) => {
          const runs = readRuns(raw);
          if (here && runs !== null) {
            setGot({ id: sessionId, runs });
          }
        },
        () => undefined,
      );
    };
    load();
    // The stream has the board; this says whether the lead reads messages now.
    const timer = turn.length > 0 ? window.setInterval(load, RUNS_MS) : undefined;
    return () => {
      here = false;
      window.clearInterval(timer);
    };
  }, [client, sessionId, turn, again]);
  return got !== null && got.id === sessionId ? got.runs : null;
}
