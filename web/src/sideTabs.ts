// The tabs at the right of a conversation: the running app, the page of a designer
// and the files that are open. The button in the bar puts them away and brings them
// back, and only the cross of a tab closes one.

import type { OpenedFile } from "./spots.ts";

export const APP_TAB = "app";
export const PAGE_TAB = "page";
/** So many files are open at once; the one that was opened first goes. */
export const MOST_TABS = 12;

export interface SideTab {
  readonly id: string;
  readonly kind: "app" | "page" | "file";
  readonly name: string;
  /** The whole name, on hover. */
  readonly full: string;
  readonly file: OpenedFile | null;
}

/** fileTab is the id of the tab of a file. Another line of the same file is the same tab. */
export function fileTab(file: OpenedFile): string {
  return `file ${file.project ?? ""} ${file.path}`;
}

/** withTab opens a file at the end, or changes the line in its own tab. */
export function withTab(files: readonly OpenedFile[], file: OpenedFile): readonly OpenedFile[] {
  const id = fileTab(file);
  return files.some((one) => fileTab(one) === id) ? files.map((one) => (fileTab(one) === id ? file : one)) : [...files, file].slice(-MOST_TABS);
}

/** withoutTab closes the file of a tab. */
export function withoutTab(files: readonly OpenedFile[], id: string): readonly OpenedFile[] {
  return files.filter((file) => fileTab(file) !== id);
}

/** tabsOf lists them from the left. Two files with one name also say their folder. */
export function tabsOf(app: string | null, page: string | null, files: readonly OpenedFile[]): readonly SideTab[] {
  const parts = files.map((file) => file.path.split("/"));
  const last = parts.map((part) => part.at(-1) ?? "");
  return [
    ...(app !== null ? [{ id: APP_TAB, kind: "app" as const, name: "App", full: app, file: null }] : []),
    ...(page !== null ? [{ id: PAGE_TAB, kind: "page" as const, name: page, full: page, file: null }] : []),
    ...files.map((file, index): SideTab => {
      const twice = last.filter((name) => name === last[index]).length > 1;
      return { id: fileTab(file), kind: "file", name: (twice ? parts[index]?.slice(-2).join("/") : last[index]) ?? file.path, full: file.path, file };
    }),
  ];
}

/** tabAfter is the tab that comes forward when this one closes: the next one, or the one before. */
export function tabAfter(tabs: readonly SideTab[], id: string): SideTab | null {
  const at = tabs.findIndex((tab) => tab.id === id);
  return at < 0 ? null : (tabs[at + 1] ?? tabs[at - 1] ?? null);
}
