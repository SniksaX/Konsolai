// Client-side collapsing for long preformatted text. R2 already caps tool
// output server-side; this helper must not collapse that text again (the
// server marker is the honest end of the data). It is only for long un-capped
// text such as a pasted answer, a command result or an older stored message.

export interface CollapsePolicy {
  readonly maxLines?: number;
  readonly maxChars?: number;
}

const DEFAULT_MAX_LINES = 14;
const DEFAULT_MAX_CHARS = 1400;

/** needsClientCollapse is false for server-capped text and for short text. */
export function needsClientCollapse(
  value: unknown,
  serverTruncated: boolean,
  policy: CollapsePolicy = {},
): boolean {
  if (serverTruncated) {
    return false;
  }
  const text = typeof value === "string" ? value : "";
  if (text.length === 0) {
    return false;
  }
  const maxLines = policy.maxLines ?? DEFAULT_MAX_LINES;
  const maxChars = policy.maxChars ?? DEFAULT_MAX_CHARS;
  if (text.length > maxChars) {
    return true;
  }
  let lines = 1;
  for (let index = 0; index < text.length; index += 1) {
    if (text[index] === "\n") {
      lines += 1;
      if (lines > maxLines) {
        return true;
      }
    }
  }
  return false;
}

export interface CollapsedPreview {
  readonly text: string;
  /** How many characters/lines are hidden behind "Show more". */
  readonly hiddenChars: number;
}

/** collapsedPreview returns the head of the text up to the policy limits. */
export function collapsedPreview(value: unknown, policy: CollapsePolicy = {}): CollapsedPreview {
  const text = typeof value === "string" ? value : "";
  const maxLines = policy.maxLines ?? DEFAULT_MAX_LINES;
  const maxChars = policy.maxChars ?? DEFAULT_MAX_CHARS;
  if (text.length <= maxChars) {
    // Cut at the line limit when it is reached first.
    let seen = 0;
    let lineStart = 0;
    for (let index = 0; index < text.length; index += 1) {
      if (text[index] === "\n") {
        seen += 1;
        if (seen >= maxLines) {
          lineStart = index + 1;
          break;
        }
      }
    }
    if (lineStart <= 0 || lineStart >= text.length) {
      return { text, hiddenChars: 0 };
    }
    return { text: text.slice(0, lineStart).replace(/\n$/, ""), hiddenChars: text.length - lineStart };
  }
  const head = text.slice(0, maxChars);
  const lastNewline = head.lastIndexOf("\n");
  const cut = lastNewline > maxChars / 2 ? lastNewline : head.length;
  return { text: text.slice(0, cut), hiddenChars: text.length - cut };
}
