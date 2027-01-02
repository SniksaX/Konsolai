// "Mention": a marked part of an answer waits above the message box with a comment,
// and goes out as a quote with the next message. The text of the quote, the message,
// and where the button stands. No markup.

/** The most a quote can have, in characters. */
export const MAX_QUOTE = 2000;

const TEXT_NODE = 3;
const ELEMENT_NODE = 1;

/** What quoteText reads of a node of the page. */
export interface QuoteNode {
  readonly nodeType: number;
  readonly nodeName: string;
  readonly nodeValue: string | null;
  readonly childNodes: ArrayLike<QuoteNode>;
  readonly className?: unknown;
}

/** Between these stands an empty line, as in the answer. */
const PARAGRAPHS = new Set(["P", "PRE", "UL", "OL", "TABLE", "BLOCKQUOTE", "H1", "H2", "H3", "H4", "H5", "H6", "HR"]);
const LINES = new Set(["DIV", "LI", "TR", "SECTION", "DT", "DD"]);
/** Not text of the answer: the name and the buttons of a code block, line numbers and pictures. */
const LEFT_OUT = new Set(["BUTTON", "SVG", "STYLE", "SCRIPT"]);
const LEFT_OUT_CLASS = /(^|\s)(code-block__bar|ln|lnt|sr-only)(\s|$)/;

/** quoteText is the marked part as the reader sees it. inCode: the mark is inside a code block. */
export function quoteText(root: QuoteNode, inCode = false): string {
  let out = "";
  // Line ends and spaces wait until there is text after them.
  let ends = 0;
  let space = false;
  const add = (text: string): void => {
    if (text.length === 0) {
      return;
    }
    out += out.length === 0 ? "" : ends > 0 ? "\n".repeat(ends) : space ? " " : "";
    ends = 0;
    space = false;
    out += text;
  };
  const walk = (node: QuoteNode, code: boolean, inItem: boolean): void => {
    if (node.nodeType === TEXT_NODE) {
      const text = node.nodeValue ?? "";
      if (code) {
        add(text);
        return;
      }
      const words = text.replace(/\s+/g, " ");
      space = space || words.startsWith(" ");
      add(words.trim());
      space = words.trim().length > 0 ? words.endsWith(" ") : space;
      return;
    }
    const name = node.nodeName.toUpperCase();
    if (node.nodeType === ELEMENT_NODE) {
      if (LEFT_OUT.has(name) || (typeof node.className === "string" && LEFT_OUT_CLASS.test(node.className))) {
        return;
      }
      if (name === "BR") {
        ends += 1;
        return;
      }
    }
    // A list in a list, and the text of an item, go on in the next line.
    const apart = PARAGRAPHS.has(name) ? (inItem ? 1 : 2) : LINES.has(name) ? 1 : 0;
    ends = Math.max(ends, apart);
    if (name === "TD" || name === "TH") {
      space = true;
    }
    for (let at = 0; at < node.childNodes.length; at += 1) {
      walk(node.childNodes[at] as QuoteNode, code || name === "PRE", inItem || name === "LI");
    }
    if (name === "PRE") {
      out = out.trimEnd(); // code ends with a line end of its own
    }
    ends = Math.max(ends, apart);
  };
  walk(root, inCode, false);
  return out.replace(/^(?:[ \t]*\n)+/, "").trimEnd();
}

/** clipQuote cuts a long quote after a whole word. */
export function clipQuote(text: string): { readonly text: string; readonly cut: boolean } {
  const letters = Array.from(text);
  if (letters.length <= MAX_QUOTE) {
    return { text, cut: false };
  }
  const part = letters.slice(0, MAX_QUOTE - 3).join("");
  const whole = /\s/.test(letters[MAX_QUOTE - 3] ?? "") ? part : part.replace(/\s+\S*$/, "");
  return { text: `${(whole.length > 0 ? whole : part).trimEnd()}...`, cut: true };
}

/** A marked part that waits for the next message. */
export interface Mention {
  readonly quote: string;
  /** What the user says about it, or "". */
  readonly comment: string;
}

export const MENTION_TEXT_NEEDED = "Write what you want to know about the mentioned part before you send it.";

/** So many parts go with one message. */
export const MOST_MENTIONS = 5;

/**
 * mentionMessage is what goes out: a normal message that begins with the marked
 * parts. All of them stand in the one quote at the start, since only that is not
 * taken for words of the user (internal/quote). It is "" when nothing is said.
 */
export function mentionMessage(mentions: readonly Mention[], text: string): string {
  const many = mentions.length > 1;
  const mark = (at: number): string => (many ? `[${at + 1}] ` : "");
  const comments = mentions.flatMap((mention, at) => (mention.comment.trim().length > 0 ? [`${mark(at)}${mention.comment.trim()}`] : []));
  const said = [comments.join("\n"), text.trim()].filter((part) => part.length > 0).join("\n\n");
  if (mentions.length === 0 || said.length === 0) {
    return said;
  }
  const quote = mentions.map((mention, at) => `${mark(at)}${mention.quote}`).join("\n\n");
  return `${quote
    .split("\n")
    .map((line) => `> ${line}`)
    .join("\n")}\n\n${said}`;
}

/**
 * splitQuote parts a message after its quote, by the rule of the core
 * (internal/quote): the lines at the start that begin with "> ". The quote comes
 * without these marks, and is null when there is none.
 */
export function splitQuote(message: string): { readonly quote: string | null; readonly text: string } {
  const lines = message.split("\n");
  let count = 0;
  while (count < lines.length && (lines[count]!.startsWith("> ") || /^>[ \t\r]*$/.test(lines[count]!))) {
    count += 1;
  }
  if (count === 0) {
    return { quote: null, text: message };
  }
  const quote = lines.slice(0, count).map((line) => line.replace(/^> ?/, "").replace(/\r$/, ""));
  return { quote: quote.join("\n"), text: lines.slice(count).join("\n").trim() };
}

export interface Box {
  readonly left: number;
  readonly top: number;
  readonly right: number;
  readonly bottom: number;
}

const GAP = 4;

/**
 * placeBy puts something of a size next to the marked lines, inside an area:
 * below them, above them, or beside them. Marks that fill the area leave no free
 * place, so then it stands in the corner below.
 */
export function placeBy(lines: readonly Box[], size: { readonly width: number; readonly height: number }, area: Box): { readonly left: number; readonly top: number } | null {
  const seen = lines.filter((line) => line.bottom > area.top && line.top < area.bottom && line.right > line.left);
  if (seen.length === 0) {
    return null;
  }
  const mark = {
    left: Math.min(...seen.map((line) => line.left)),
    right: Math.max(...seen.map((line) => line.right)),
    top: Math.min(...seen.map((line) => line.top)),
    bottom: Math.max(...seen.map((line) => line.bottom)),
  };
  const across = (left: number): number => Math.max(area.left, Math.min(left, area.right - size.width));
  const down = (top: number): number => Math.max(area.top, Math.min(top, area.bottom - size.height));
  const last = seen.reduce((low, line) => (line.bottom > low.bottom || (line.bottom === low.bottom && line.left < low.left) ? line : low));
  if (mark.bottom + GAP + size.height <= area.bottom) {
    return { left: across(last.left), top: mark.bottom + GAP };
  }
  if (mark.top - GAP - size.height >= area.top) {
    return { left: across(mark.left), top: mark.top - GAP - size.height };
  }
  if (mark.right + GAP + size.width <= area.right) {
    return { left: mark.right + GAP, top: down(last.bottom - size.height) };
  }
  if (mark.left - GAP - size.width >= area.left) {
    return { left: mark.left - GAP - size.width, top: down(last.bottom - size.height) };
  }
  return { left: across(area.right), top: down(area.bottom) };
}
