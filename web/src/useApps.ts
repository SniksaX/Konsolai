import * as React from "react";
import { ApiError } from "./api";
import type { WebClient } from "./api";
import { appOf, isAlive, readApps } from "./apps";
import type { AppInfo, SessionPlace } from "./apps";

const POLL_MS = 3000;

/** useApps is the app of the selected session's project. It asks the server again only when that can change. */
export function useApps(
  client: WebClient | null,
  place: SessionPlace | null,
): { readonly app: AppInfo | null; readonly refresh: () => void; readonly stop: (id: string) => Promise<void> } {
  const [apps, setApps] = React.useState<readonly AppInfo[]>([]);
  const asked = React.useRef(0);
  const refresh = React.useCallback((): void => {
    if (client?.apps === undefined) {
      return;
    }
    asked.current += 1;
    const number = asked.current;
    client.apps().then(
      (answer) => {
        if (number === asked.current) {
          setApps(readApps(answer));
        }
      },
      // An older server has no apps, and a lost answer comes with the next one.
      () => undefined,
    );
  }, [client]);
  const app = appOf(apps, place);
  const alive = isAlive(app);
  React.useEffect(refresh, [refresh, place?.id]);
  React.useEffect(() => {
    if (!alive) {
      return undefined;
    }
    const poll = (): void => {
      if (document.visibilityState === "visible") {
        refresh();
      }
    };
    const timer = window.setInterval(poll, POLL_MS);
    document.addEventListener("visibilitychange", poll);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", poll);
    };
  }, [alive, refresh]);
  const stop = React.useCallback(
    async (id: string): Promise<void> => {
      try {
        await client?.stopApp?.(id);
      } catch (error) {
        // It is gone already.
        if (!(error instanceof ApiError && error.status === 404)) {
          throw error;
        }
      } finally {
        refresh();
      }
    },
    [client, refresh],
  );
  return { app, refresh, stop };
}
