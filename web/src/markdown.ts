// Server markdown HTML handling for the page. The server sanitizes the HTML
// (goldmark, raw HTML and unsafe links disabled) so the page only needs to
// split fenced code blocks out to attach a copy button and chroma styles. All
// parsing is pure and tolerant: malformed HTML stays one html segment.

export interface MarkdownHtmlPart {
  readonly kind: "html";
  readonly html: string;
}

export interface MarkdownCodePart {
  readonly kind: "code";
  /** Language from class="language-x"; empty when the fence had none. */
  readonly language: string;
  /** Inner code HTML, trusted server-sanitized markup (chroma spans included). */
  readonly html: string;
  /** Copy text: entities decoded and tags stripped. */
  readonly text: string;
}

export type MarkdownPart = MarkdownHtmlPart | MarkdownCodePart;

const CODE_BLOCK = /<pre\b[^>]*>\s*<code\b([^>]*)>([\s\S]*?)<\/code>\s*<\/pre>/gi;
const CLASS_ATTR = /class\s*=\s*"([^"]*)"/i;
const LANGUAGE = /language-([A-Za-z0-9_+-]+)/;

const NAMED_ENTITIES: Readonly<Record<string, string>> = {
  amp: "&",
  lt: "<",
  gt: ">",
  quot: '"',
  apos: "'",
  nbsp: "\u00a0",
  hellip: "…",
  mdash: "—",
  ndash: "–",
};

const ENTITY = /&(#x?[0-9a-fA-F]+|[a-zA-Z][a-zA-Z0-9]*);/g;

/** decodeEntities decodes each HTML entity exactly once. */
export function decodeEntities(value: string): string {
  return value.replace(ENTITY, (match, body: string) => {
    if (body.startsWith("#")) {
      const hex = body.startsWith("#x") || body.startsWith("#X");
      const digits = hex ? body.slice(2) : body.slice(1);
      const code = Number.parseInt(digits, hex ? 16 : 10);
      if (!Number.isFinite(code) || code < 0 || code > 0x10ffff) {
        return match;
      }
      try {
        return String.fromCodePoint(code);
      } catch {
        return match;
      }
    }
    const named = NAMED_ENTITIES[body.toLowerCase()];
    return named === undefined ? match : named;
  });
}

/** stripTags removes every tag; used for copy text and plain-text previews. */
export function stripTags(value: string): string {
  return value.replace(/<!--[\s\S]*?-->/g, "").replace(/<[^>]*>/g, "");
}

/** plainText converts sanitized answer HTML to the text a Copy button sends. */
export function plainText(value: unknown): string {
  if (typeof value !== "string" || value.length === 0) {
    return "";
  }
  return decodeEntities(stripTags(value)).replace(/\s+$/g, "");
}

function languageOf(attributes: string): string {
  const classMatch = CLASS_ATTR.exec(attributes);
  if (classMatch === null) {
    return "";
  }
  const language = LANGUAGE.exec(classMatch[1] ?? "");
  return language === null ? "" : (language[1] ?? "").toLowerCase();
}

/**
 * splitCodeBlocks splits sanitized markdown HTML into text and fenced code
 * segments so the renderer can put a copy button and a language bar on every
 * code block. No code block means one html segment; no HTML means no parts.
 */
export function splitCodeBlocks(value: unknown): readonly MarkdownPart[] {
  if (typeof value !== "string" || value.length === 0) {
    return [];
  }
  const parts: MarkdownPart[] = [];
  CODE_BLOCK.lastIndex = 0;
  let lastIndex = 0;
  for (;;) {
    const match = CODE_BLOCK.exec(value);
    if (match === null) {
      break;
    }
    const start = match.index;
    if (start > lastIndex) {
      parts.push({ kind: "html", html: value.slice(lastIndex, start) });
    }
    const codeHtml = match[2] ?? "";
    parts.push({
      kind: "code",
      language: languageOf(match[1] ?? ""),
      html: codeHtml,
      text: decodeEntities(stripTags(codeHtml)).replace(/\n$/, ""),
    });
    lastIndex = start + match[0].length;
  }
  if (lastIndex < value.length) {
    parts.push({ kind: "html", html: value.slice(lastIndex) });
  }
  return parts;
}

/** markdownLanguages lists the languages found, for tests and diagnostics. */
export function markdownLanguages(value: unknown): readonly string[] {
  const languages: string[] = [];
  for (const part of splitCodeBlocks(value)) {
    if (part.kind === "code" && part.language.length > 0) {
      languages.push(part.language);
    }
  }
  return languages;
}
