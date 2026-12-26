// The key of this page. The link of the terminal carries a token behind "#",
// which signIn swaps for a key. Every request goes through apiFetch, which sends
// the key in a header. No cookie gives access, because a browser sends a cookie to
// every program on the same host name, and storage belongs to one port.

const STORED = "konsolai.key";
export const KEY_HEADER = "X-Konsolai-Key";

/** The key where the browser does not let the page store it. A reload loses it. */
let unstored = "";
let onSignedOut: () => void = () => undefined;

export function readKey(): string {
  try {
    return window.localStorage.getItem(STORED) ?? unstored;
  } catch {
    return unstored;
  }
}

function writeKey(key: string): void {
  unstored = key;
  try {
    if (key.length > 0) {
      window.localStorage.setItem(STORED, key);
    } else {
      window.localStorage.removeItem(STORED);
    }
  } catch {
    // unstored has it.
  }
}

/** linkToken is the token of the link in a location's hash, or "". */
export function linkToken(hash: string): string {
  return /^#token=([\w-]+)$/.exec(hash)?.[1] ?? "";
}

/**
 * signIn takes the token out of the address and swaps it for a key. A used link
 * changes nothing: the key from before still counts. It says whether there is one.
 */
export async function signIn(): Promise<boolean> {
  const token = linkToken(window.location.hash);
  if (token.length > 0) {
    window.history.replaceState(null, "", window.location.pathname);
    try {
      const response = await fetch("/api/key", {
        method: "POST",
        credentials: "omit",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ token }),
      });
      const body = response.ok ? ((await response.json()) as { readonly key?: unknown }) : {};
      if (typeof body.key === "string" && body.key.length > 0) {
        writeKey(body.key);
      }
    } catch {
      // The server is gone. The page says so with its first request.
    }
  }
  return readKey().length > 0;
}

/** whenSignedOut names what runs when the server does not know the key. */
export function whenSignedOut(run: () => void): void {
  onSignedOut = run;
}

/** whenLinkOpened runs when a link or a key arrives while the page is open. */
export function whenLinkOpened(run: () => void): () => void {
  const hash = (): void => {
    if (linkToken(window.location.hash).length > 0) {
      run();
    }
  };
  const stored = (event: StorageEvent): void => {
    if (event.key === STORED && event.newValue !== null) {
      run();
    }
  };
  window.addEventListener("hashchange", hash);
  window.addEventListener("storage", stored);
  return () => {
    window.removeEventListener("hashchange", hash);
    window.removeEventListener("storage", stored);
  };
}

/** apiFetch is fetch with the key, for a path of this server and nothing else. */
export async function apiFetch(path: string, init: RequestInit = {}): Promise<Response> {
  if (!/^\/(?![/\\])/.test(path)) {
    throw new Error("the key goes only to this server");
  }
  for (;;) {
    const key = readKey();
    const headers = new Headers(init.headers);
    headers.set(KEY_HEADER, key);
    const response = await fetch(path, { ...init, credentials: "omit", headers });
    if (response.status !== 401) {
      return response;
    }
    const now = readKey();
    if (now.length > 0 && now !== key) {
      continue; // another tab signed in meanwhile
    }
    writeKey("");
    onSignedOut();
    return response;
  }
}
