// Tells what happens in the conversations that the user does not see (news.ts).
import * as React from "react";

import { toast } from "./components/Toast";
import { SETTLED_MS, noticeWords, noticesOf, showNotice } from "./news";
import type { Work } from "./news";

/** A window that lies behind another one is not seen either. */
function looksHere(): boolean {
  return document.visibilityState === "visible" && document.hasFocus();
}

/** useNews: in the page a few words with a button, and outside of it a notification of the system when they are on. */
export function useNews(work: readonly Work[], ready: boolean, shown: string, on: boolean, onOpen: (id: string) => void): void {
  const before = React.useRef<readonly Work[] | null>(null);
  const latest = React.useRef({ work, shown, on, onOpen });
  latest.current = { work, shown, on, onOpen };
  const key = work.map((one) => `${one.id} ${one.state}`).join("\n");
  React.useEffect(() => {
    if (!ready) {
      return undefined;
    }
    const timer = window.setTimeout(() => {
      const now = latest.current;
      const notices = noticesOf(before.current, now.work);
      before.current = now.work;
      for (const notice of notices) {
        if (!looksHere()) {
          if (now.on) {
            showNotice(notice, (id) => latest.current.onOpen(id));
          }
        } else if (notice.id !== now.shown) {
          toast(`${noticeWords(notice)}: ${notice.title}`, () => latest.current.onOpen(notice.id), "Open");
        }
      }
    }, SETTLED_MS);
    return () => window.clearTimeout(timer);
  }, [key, ready]);
}
