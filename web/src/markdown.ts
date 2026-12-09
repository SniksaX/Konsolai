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

/**
 * previewText is the ONE one-line preview of markdown-ish text (WEB-33 group
 * 3f): it strips the markers that must never leak into a one-line label or
 * tooltip (**, *, __, _, `, #, blockquotes, list dashes and numbers, images and
 * link targets), collapses whitespace and truncates with an ellipsis. Full
 * answers still go through answerHtmlFromMarkdown/MarkdownBlock.
 */
export function previewText(value: unknown, limit = 120): string {
  let text = typeof value === "string" ? value : "";
  if (text.trim().length === 0) {
    return "";
  }
  text = text.replace(/\r\n?/g, "\n");
  text = text.replace(/!\[([^\]]*)\]\([^)]*\)/g, "$1");
  text = text.replace(/\[([^\]]+)\]\([^)]*\)/g, "$1");
  text = text.replace(/```[A-Za-z0-9_+-]*\n?/g, "");
  text = text.replace(/^\s{0,3}#{1,6}\s+/gm, "");
  text = text.replace(/^\s{0,3}>\s?/gm, "");
  text = text.replace(/^\s*(?:[-*+]|\d+[.)])\s+/gm, "");
  text = text.replace(/^\s*[-*_]{3,}\s*$/gm, "");
  text = text.replace(/(?<![A-Za-z0-9])(\*\*|__)(.*?)\1(?![A-Za-z0-9])/g, "$2");
  text = text.replace(/(?<![A-Za-z0-9])(\*|_)(.*?)\1(?![A-Za-z0-9])/g, "$2");
  text = text.replace(/~~(.*?)~~/g, "$1");
  text = text.replace(/`([^`]*)`/g, "$1");
  text = text.replace(/\s+/g, " ").trim();
  if (text.length <= limit) {
    return text;
  }
  return `${text.slice(0, Math.max(0, limit - 1)).trimEnd()}…`;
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

// ---------------------------------------------------------------------------
// WEB-32 A2: defense-in-depth hardening + client-side file links.
//
// The server already sanitizes markdown HTML (goldmark, unsafe links and raw
// HTML disabled). These transforms are a second, cheap layer for older or
// misconfigured servers and turn readable file references into link targets
// for the page's onOpenFile callback.

const UNSAFE_BLOCK = /<(script|style|iframe|object|embed|form|link|meta|base|template)\b[\s\S]*?(?:<\/\1\s*>|$)/gi;
const EVENT_ATTR = /\s+on[a-zA-Z]+\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+)/g;
const ANCHOR = /<a\b([^>]*)>([\s\S]*?)<\/a>/gi;
const HREF_ATTR = /href\s*=\s*(?:"([^"]*)"|'([^']*)')/i;
const TARGET_ATTR = /\s+target\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+)/gi;
const REL_ATTR = /\s+rel\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+)/gi;
const HEADING = /<(\/?)h([12])\b([^>]*)>/gi;
const TABLE = /<table\b[\s\S]*?<\/table>/gi;

function escapeAttr(value: string): string {
  return value.replace(/&/g, "&amp;").replace(/"/g, "&quot;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
}

function isExternalHref(href: string): boolean {
  return /^https?:\/\//i.test(href.trim());
}

/**
 * hardenMarkdownHtml is the client-side safety net for answer markdown: it
 * drops raw script/frame/form markup and event handlers, demotes h1/h2 to h3
 * (the answer never outranks the page), only lets http(s) anchors be clickable
 * with a safe target/rel, and wraps tables in their own horizontal scroller.
 */
export function hardenMarkdownHtml(value: unknown): string {
  if (typeof value !== "string" || value.length === 0) {
    return "";
  }
  let html = value.replace(UNSAFE_BLOCK, "").replace(EVENT_ATTR, "");
  html = html.replace(HEADING, (_match, slash: string, _level: string, attrs: string) => `<${slash}h3${attrs}>`);
  html = html.replace(ANCHOR, (_match, attrs: string, inner: string) => {
    const hrefMatch = HREF_ATTR.exec(attrs);
    const href = (hrefMatch?.[1] ?? hrefMatch?.[2] ?? "").trim();
    if (!isExternalHref(href)) {
      // mailto:, data:, javascript: and relative links are shown as plain text.
      return `<span class="link-plain">${inner}</span>`;
    }
    const cleanAttrs = attrs
      .replace(HREF_ATTR, "")
      .replace(TARGET_ATTR, "")
      .replace(REL_ATTR, "");
    return `<a${cleanAttrs} href="${escapeAttr(href)}" target="_blank" rel="noopener noreferrer">${inner}</a>`;
  });
  return html.replace(TABLE, (match) => `<div class="table-scroll" tabindex="0">${match}</div>`);
}

/** ResolvedFileLink is the one file position a click opens. */
export interface ResolvedFileLink {
  /** Path relative to the workspace root (the server resolves it). */
  readonly path: string;
  readonly lineStart: number | null;
  readonly lineEnd: number | null;
  /** The text the page shows (relative path with its line suffix). */
  readonly display: string;
}

/** FileLinkResolver turns one parsed reference into a target, or null. */
export type FileLinkResolver = (reference: FileReference) => ResolvedFileLink | null;

/** FileReference is a parsed path/line reference before resolution. */
export interface FileReference {
  readonly path: string;
  readonly lineStart: number | null;
  readonly lineEnd: number | null;
}

const FILE_EXTENSIONS: ReadonlySet<string> = new Set([
  "ts", "tsx", "js", "jsx", "mjs", "cjs", "json", "jsonc", "go", "py", "rs", "java", "kt", "kts",
  "c", "h", "cc", "cpp", "hpp", "cs", "rb", "php", "swift", "scala", "sql", "sh", "bash", "zsh",
  "fish", "yaml", "yml", "toml", "ini", "cfg", "conf", "md", "markdown", "txt", "css", "scss",
  "sass", "less", "html", "htm", "vue", "svelte", "proto", "mod", "sum", "lock", "env", "mk",
]);

function normaliseRoot(root: unknown): string {
  const value = typeof root === "string" ? root.trim() : "";
  const cleaned = value.replace(/\/+$/, "");
  if (cleaned.length === 0 || cleaned === "/") {
    return "";
  }
  return cleaned.startsWith("/") ? cleaned : `/${cleaned}`;
}

interface ParsedToken {
  readonly path: string;
  readonly lineStart: number | null;
  readonly lineEnd: number | null;
  readonly display: string;
}

/** parseFileToken validates one candidate token against the workspace root. */
function parseFileToken(token: unknown, root: string): ParsedToken | null {
  const raw = typeof token === "string" ? token.trim() : "";
  if (raw.length === 0 || raw.includes("://") || raw.includes("\\") || raw.length > 240) {
    return null;
  }
  let rest = raw;
  let lineStart: number | null = null;
  let lineEnd: number | null = null;
  const hashLine = /^(.*?)#L(\d+)(?:-L?(\d+))?$/.exec(rest);
  if (hashLine !== null && hashLine[1] !== undefined) {
    rest = hashLine[1];
    lineStart = Number(hashLine[2]);
    lineEnd = hashLine[3] !== undefined ? Number(hashLine[3]) : null;
  } else {
    const colonLine = /^(.*?):(\d+)(?:-(\d+))?$/.exec(rest);
    if (colonLine !== null && colonLine[1] !== undefined) {
      rest = colonLine[1];
      lineStart = Number(colonLine[2]);
      lineEnd = colonLine[3] !== undefined ? Number(colonLine[3]) : null;
    }
  }
  let relative = rest;
  if (relative.startsWith("/")) {
    // An absolute path is readable only inside the workspace root and is shown
    // relative there; anything outside it is never linkified.
    if (root.length === 0) {
      return null;
    }
    if (relative === root) {
      return null;
    }
    if (!relative.startsWith(`${root}/`)) {
      return null;
    }
    relative = relative.slice(root.length + 1);
  } else if (relative.startsWith("./")) {
    relative = relative.slice(2);
  } else if (relative.startsWith("../") || relative.includes("/../")) {
    return null;
  }
  if (relative.length === 0 || relative.startsWith("/")) {
    return null;
  }
  const segments = relative.split("/");
  const base = segments[segments.length - 1] ?? "";
  const dot = base.lastIndexOf(".");
  const extension = dot > 0 ? base.slice(dot + 1).toLowerCase() : "";
  const hasDirectory = segments.length > 1;
  if (!FILE_EXTENSIONS.has(extension) && !hasDirectory) {
    return null;
  }
  const suffix =
    lineStart === null ? "" : lineEnd !== null && lineEnd !== lineStart ? `:${lineStart}-${lineEnd}` : `:${lineStart}`;
  return { path: relative, lineStart, lineEnd, display: `${relative}${suffix}` };
}

/**
 * resolveFileLinks is the default client resolver: it accepts references that
 * stay inside the workspace root and returns null otherwise. The Lead wires the
 * page to POST /api/sessions/{id}/files/resolve; the resolver seam keeps that
 * decision out of the pure linkifier.
 */
export function resolveFileLinks(root: string, reference: FileReference): ResolvedFileLink | null {
  const token = parseFileToken(
    `${reference.path}${reference.lineStart !== null ? `:${reference.lineStart}` : ""}${reference.lineEnd !== null ? `-${reference.lineEnd}` : ""}`,
    normaliseRoot(root),
  );
  if (token === null) {
    return null;
  }
  return { path: token.path, lineStart: token.lineStart, lineEnd: token.lineEnd, display: token.display };
}

/**
 * FILE_RESOLVE_LIMIT is the most paths one POST /files/resolve batch may carry
 * (the server's fileResolveMaxPaths). A larger batch is refused as a whole.
 */
export const FILE_RESOLVE_LIMIT = 200;

/**
 * fileResolveInputs builds one resolve batch from a session's messages: every
 * file reference once, with its line suffix, the user and answer text before
 * tool output (a search output alone can name hundreds of files), and never
 * more than FILE_RESOLVE_LIMIT paths, so a long session still resolves the
 * links its answers show.
 */
export function fileResolveInputs(
  messages: readonly { readonly role?: unknown; readonly content?: unknown }[],
  root: unknown,
  limit: number = FILE_RESOLVE_LIMIT,
): readonly string[] {
  const ordered = [
    ...messages.filter((message) => message.role !== "tool"),
    ...messages.filter((message) => message.role === "tool"),
  ];
  const seen = new Set<string>();
  const inputs: string[] = [];
  for (const message of ordered) {
    for (const ref of fileRefsInText(message.content, root)) {
      const suffix =
        ref.lineStart === null
          ? ""
          : ref.lineEnd !== null && ref.lineEnd !== ref.lineStart
            ? `:${ref.lineStart}-${ref.lineEnd}`
            : `:${ref.lineStart}`;
      const input = `${ref.path}${suffix}`;
      if (seen.has(input)) {
        continue;
      }
      seen.add(input);
      inputs.push(input);
      if (inputs.length >= limit) {
        return inputs;
      }
    }
  }
  return inputs;
}

const CANDIDATE = /\/?(?:[\w.@+-]+\/)*[\w.@+-]+\.[A-Za-z][A-Za-z0-9]{0,7}(?::\d+(?:-\d+)?|#L\d+(?:-L?\d+)?)?/g;

/** fileRefsInText finds the file references in one plain-text run. */
export function fileRefsInText(text: unknown, root: unknown): readonly ParsedToken[] {
  const value = typeof text === "string" ? text : "";
  const base = normaliseRoot(root);
  const refs: ParsedToken[] = [];
  CANDIDATE.lastIndex = 0;
  for (;;) {
    const match = CANDIDATE.exec(value);
    if (match === null) {
      break;
    }
    const token = match[0];
    const start = match.index;
    const before = start > 0 ? value[start - 1] ?? "" : "";
    const after = value[start + token.length] ?? "";
    if (/[\w.@/:-]/.test(before) || /[\w/]/.test(after)) {
      continue;
    }
    const parsed = parseFileToken(token.replace(/^\//, ""), base);
    if (parsed === null) {
      continue;
    }
    // Absolute paths must have been inside the root: parseFileToken only gets
    // the relative form, so re-check the raw token when it started with "/".
    if (token.startsWith("/") && base.length > 0) {
      const absolute = parseFileToken(token, base);
      if (absolute === null) {
        continue;
      }
      refs.push(absolute);
      continue;
    }
    refs.push(parsed);
  }
  return refs;
}

function fileLinkAnchor(link: ResolvedFileLink, display: string): string {
  const lines =
    link.lineStart === null
      ? ""
      : ` data-line-start="${link.lineStart}"${link.lineEnd !== null && link.lineEnd !== link.lineStart ? ` data-line-end="${link.lineEnd}"` : ""}`;
  return `<a class="file-link" href="#" role="button" data-file-path="${escapeAttr(link.path)}"${lines}>${display}</a>`;
}

/**
 * linkifyFileRefsInHtml turns readable file references in sanitized answer
 * HTML into .file-link anchors (inline code, plain text and relative markdown
 * links). Paths outside the workspace and unsafe anchors stay plain text.
 */
export function linkifyFileRefsInHtml(html: unknown, root: unknown, resolve?: FileLinkResolver): string {
  if (typeof html !== "string" || html.length === 0) {
    return "";
  }
  const base = normaliseRoot(root);
  const resolver: FileLinkResolver =
    resolve ?? ((reference) => resolveFileLinks(base, reference));
  const linkFor = (reference: FileReference): string | null => {
    const link = resolver(reference);
    return link === null ? null : fileLinkAnchor(link, escapeAttr(link.display));
  };

  // 1. Relative markdown links first: the anchor text is the file reference.
  let output = html.replace(ANCHOR, (match, attrs: string, inner: string) => {
    const hrefMatch = HREF_ATTR.exec(attrs);
    const href = (hrefMatch?.[1] ?? hrefMatch?.[2] ?? "").trim();
    if (isExternalHref(href)) {
      return match;
    }
    const parsed = parseFileToken(href, base);
    const anchor = parsed === null ? null : linkFor({ path: parsed.path, lineStart: parsed.lineStart, lineEnd: parsed.lineEnd });
    return anchor ?? `<span class="link-plain">${stripTags(inner)}</span>`;
  });

  // 2. Then plain text and inline code, but never inside an anchor we created.
  const tokens = output.split(/(<[^>]*>)/);
  let insideAnchor = false;
  for (let index = 0; index < tokens.length; index += 1) {
    const part = tokens[index] ?? "";
    if (part.startsWith("<")) {
      const tag = part.toLowerCase();
      if (tag.startsWith("<a ") || tag === "<a>") {
        insideAnchor = true;
      } else if (tag.startsWith("</a")) {
        insideAnchor = false;
      }
      continue;
    }
    if (insideAnchor || part.length === 0) {
      continue;
    }
    const references = fileRefsInText(part, base);
    if (references.length === 0) {
      continue;
    }
    let replaced = "";
    let last = 0;
    const used = new Set<string>();
    for (const reference of references) {
      const anchor = linkFor({ path: reference.path, lineStart: reference.lineStart, lineEnd: reference.lineEnd });
      if (anchor === null) {
        continue;
      }
      const found = part.indexOf(reference.display, last);
      if (found < 0) {
        continue;
      }
      const key = `${found}:${reference.display}`;
      if (used.has(key)) {
        continue;
      }
      used.add(key);
      replaced += part.slice(last, found) + anchor;
      last = found + reference.display.length;
    }
    if (last > 0) {
      tokens[index] = replaced + part.slice(last);
    }
  }
  output = tokens.join("");
  return output;
}

/** answerHtmlFromMarkdown renders agent-owned plain markdown (final summary,
 *  generated answer, warning text) as the same sanitised HTML shape the lead
 *  Answer panel consumes: escaped text, paragraphs, fenced code blocks, inline
 *  code and bold. Lead answers keep their server markdown HTML unchanged. */
export function answerHtmlFromMarkdown(text: unknown): string {
  const value = typeof text === "string" ? text : "";
  if (value.trim().length === 0) {
    return "";
  }
  const escape = (part: string): string =>
    part.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
  const inline = (part: string): string =>
    escape(part)
      .replace(/!\[([^\]]*)\]\([^)]*\)/g, "$1")
      .replace(/\[([^\]]+)\]\([^)]*\)/g, "$1")
      .replace(/`([^`]+)`/g, "<code>$1</code>")
      .replace(/(?<![A-Za-z0-9])(\*\*|__)([^*_]+)\1(?![A-Za-z0-9])/g, "<strong>$2</strong>")
      .replace(/~~([^~]+)~~/g, "<del>$1</del>")
      .replace(/(?<![A-Za-z0-9])(\*|_)([^*_]+)\1(?![A-Za-z0-9])/g, "<em>$2</em>")
      .replace(/\n/g, "<br/>");
  const lines = value.replace(/\r\n?/g, "\n").split("\n");
  const out: string[] = [];
  let paragraph: string[] = [];
  const flushParagraph = (): void => {
    if (paragraph.length === 0) {
      return;
    }
    const body = paragraph.join(" ").trim();
    if (body.length > 0) {
      out.push(`<p>${inline(body)}</p>`);
    }
    paragraph = [];
  };
  for (let index = 0; index < lines.length; index += 1) {
    const line = lines[index] as string;
    const fence = /^\s*```([A-Za-z0-9_+-]*)\s*$/.exec(line);
    if (fence !== null) {
      flushParagraph();
      const code: string[] = [];
      index += 1;
      while (index < lines.length && !/^\s*```\s*$/.test(lines[index] as string)) {
        code.push(lines[index] as string);
        index += 1;
      }
      const language = fence[1] ?? "";
      const languageClass = language.length > 0 ? ` class="language-${escape(language)}"` : "";
      out.push(`<pre><code${languageClass}>${escape(code.join("\n"))}</code></pre>`);
      continue;
    }
    const heading = /^\s{0,3}(#{1,6})\s+(.*)$/.exec(line);
    if (heading !== null) {
      flushParagraph();
      out.push(`<h3>${inline((heading[2] ?? "").trim())}</h3>`);
      continue;
    }
    if (/^\s{0,3}([-*_])\1{2,}\s*$/.test(line)) {
      flushParagraph();
      out.push("<hr/>");
      continue;
    }
    if (/^\s{0,3}>\s?/.test(line)) {
      flushParagraph();
      const quote: string[] = [];
      while (index < lines.length && /^\s{0,3}>\s?/.test(lines[index] as string)) {
        quote.push((lines[index] as string).replace(/^\s{0,3}>\s?/, ""));
        index += 1;
      }
      index -= 1;
      out.push(`<blockquote>${inline(quote.join(" "))}</blockquote>`);
      continue;
    }
    if (/^\s*(?:[-*+]|\d+[.)])\s+/.test(line)) {
      flushParagraph();
      const items: string[] = [];
      while (index < lines.length && /^\s*(?:[-*+]|\d+[.)])\s+/.test(lines[index] as string)) {
        items.push((lines[index] as string).replace(/^\s*(?:[-*+]|\d+[.)])\s+/, ""));
        index += 1;
      }
      index -= 1;
      out.push(`<ul>${items.map((item) => `<li>${inline(item.trim())}</li>`).join("")}</ul>`);
      continue;
    }
    if (line.trim().length === 0) {
      flushParagraph();
      continue;
    }
    paragraph.push(line.trim());
  }
  flushParagraph();
  return out.join("");
}
