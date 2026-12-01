// Clipboard copying with a dependency-free fallback. navigator.clipboard is
// preferred; when it is missing or rejects, a temporary textarea plus
// document.execCommand("copy") is the fallback. Outside a browser (SSR, dev
// tests) copyText reports false instead of throwing.

export interface CopyTextArea {
  value: string;
  readonly style: Record<string, string>;
  setAttribute(name: string, value: string): void;
  select(): void;
  remove?(): void;
}

export interface CopyDocument {
  createElement(tagName: string): CopyTextArea;
  readonly body: { appendChild(node: unknown): void } | null;
  execCommand?(command: string): boolean;
}

export interface CopyEnvironment {
  readonly clipboard?: { readonly writeText?: (text: string) => Promise<void> } | null;
  readonly document?: CopyDocument | null;
}

function globalEnvironment(): CopyEnvironment {
  const global = globalThis as Record<string, unknown>;
  const navigatorValue = global["navigator"] as { clipboard?: { writeText?: (text: string) => Promise<void> } } | undefined;
  const documentValue = global["document"] as CopyDocument | undefined;
  return {
    clipboard: navigatorValue?.clipboard ?? null,
    document: documentValue ?? null,
  };
}

function legacyCopy(text: string, documentValue: CopyDocument): boolean {
  const body = documentValue.body;
  if (body === null) {
    return false;
  }
  let textarea: CopyTextArea | null = null;
  try {
    textarea = documentValue.createElement("textarea");
    textarea.value = text;
    textarea.setAttribute("readonly", "");
    textarea.style.position = "fixed";
    textarea.style.top = "0";
    textarea.style.left = "0";
    textarea.style.opacity = "0";
    body.appendChild(textarea);
    textarea.select();
    return documentValue.execCommand?.("copy") === true;
  } catch {
    return false;
  } finally {
    try {
      textarea?.remove?.();
    } catch {
      // Removing a detached node is best effort.
    }
  }
}

/**
 * copyText writes text to the clipboard. It resolves to true only when a
 * clipboard write actually happened, so callers can show Copied/Copy failed.
 */
export async function copyText(value: unknown, environment: CopyEnvironment = globalEnvironment()): Promise<boolean> {
  const text = typeof value === "string" ? value : "";
  if (text.length === 0) {
    return false;
  }
  const clipboard = environment.clipboard;
  if (clipboard?.writeText !== undefined) {
    try {
      await clipboard.writeText(text);
      return true;
    } catch {
      // Permission denied or a non-secure context: try the legacy path.
    }
  }
  if (environment.document) {
    return legacyCopy(text, environment.document);
  }
  return false;
}
