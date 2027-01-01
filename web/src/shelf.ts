// The list behind the small button at the right: what was made in a conversation
// to look at, and what the user opened.

import type { FileChangeView } from "./diff.ts";
import { hasPicture } from "./memberPage.ts";
import type { OpenedFile } from "./spots.ts";
import type { BoardMember } from "./teamBoard.ts";

/** What one reads or looks at. Code stands in Changes. */
const DOCUMENT = /\.(?:md|mdx|txt|pdf|html?|png|jpe?g|gif|webp|svg|csv|docx|xlsx|pptx)$/i;
const MOST_MADE = 20;
export const MOST_OPENED = 12;

export type ShelfThing =
  | { readonly kind: "page"; readonly member: string; readonly name: string; readonly note: string }
  | { readonly kind: "file"; readonly file: OpenedFile; readonly name: string; readonly note: string };

export interface Shelf {
  readonly made: readonly ShelfThing[];
  readonly opened: readonly ShelfThing[];
}

function fileThing(file: OpenedFile): ShelfThing {
  const at = file.path.lastIndexOf("/");
  return { kind: "file", file, name: file.path.slice(at + 1), note: at > 0 ? file.path.slice(0, at) : "" };
}

/** shelfOf puts the newest first. A file that was made is not in both lists. */
export function shelfOf(changes: readonly FileChangeView[], members: readonly BoardMember[], opened: readonly OpenedFile[]): Shelf {
  const last = new Map<string, FileChangeView>();
  for (const change of changes) {
    last.delete(change.path);
    last.set(change.path, change);
  }
  const documents = [...last.values()]
    .filter((change) => !change.deleted && change.fileCount === 0 && DOCUMENT.test(change.path))
    .reverse()
    .slice(0, MOST_MADE);
  const pages = members.filter((member) => hasPicture(member.page)).map((member): ShelfThing => ({ kind: "page", member: member.name, name: `The page of ${member.title}`, note: member.page?.path ?? "" }));
  const made = new Set(documents.map((change) => change.path));
  return {
    made: [...pages, ...documents.map((change) => fileThing({ path: change.path, lineStart: null, lineEnd: null, project: null }))],
    opened: opened.filter((file) => !made.has(file.path)).map(fileThing),
  };
}

/** withOpened puts a file first in the list of what was opened. */
export function withOpened(opened: readonly OpenedFile[], file: OpenedFile): readonly OpenedFile[] {
  return [file, ...opened.filter((one) => one.path !== file.path || one.project !== file.project)].slice(0, MOST_OPENED);
}
