// WEB-24 layout state helpers (F1 right panel single toggle, F7 sidebar
// collapse, F10 top-bar menu keyboard). Pure functions so the states can be
// unit tested without a browser.

/** shellClass is the one sidebar-open/closed state both close paths set. */
export function shellClass(sidebarOpen: boolean): string {
  return sidebarOpen ? "shell shell--sidebar-open" : "shell shell--sidebar-collapsed";
}

/**
 * Both the top-bar "N running" control and the sidebar Running action drive
 * the SAME single right-hand Details panel: there is never a second panel.
 */
export type DetailsRequest = "toggle" | "open" | "close";

export function nextDetailsPanelOpen(current: boolean, request: DetailsRequest): boolean {
  if (request === "open") {
    return true;
  }
  if (request === "close") {
    return false;
  }
  return !current;
}

/** menuKeyAction maps the menu button's keydown to its state action. */
export function menuKeyAction(key: string): "close" | "toggle" | "none" {
  if (key === "Escape") {
    return "close";
  }
  if (key === "Enter" || key === " " || key === "Spacebar") {
    return "toggle";
  }
  return "none";
}

/** The discoverable settings label in the top-bar menu. */
export const SETTINGS_MENU_LABEL = "Settings";

// ---- WEB-27 P1: sidebar starts collapsed bug -----------------------------

/** The single responsive breakpoint above which the sidebar is in flow. */
export const SIDEBAR_BREAKPOINT = 900;

/** Page-local storage key for the last explicit sidebar toggle ("1"/"0"). */
export const SIDEBAR_STORAGE_KEY = "konsolai.web.sidebarOpen";

export interface SidebarStorageLike {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
}

/** readSidebarPreference reads the stored preference, never throwing. */
export function readSidebarPreference(storage: SidebarStorageLike | null | undefined): string | null {
  if (storage === null || storage === undefined) {
    return null;
  }
  try {
    const value = storage.getItem(SIDEBAR_STORAGE_KEY);
    return value === "0" || value === "1" ? value : null;
  } catch {
    return null;
  }
}

/** writeSidebarPreference persists the user's own open/closed choice. */
export function writeSidebarPreference(storage: SidebarStorageLike | null | undefined, open: boolean): void {
  if (storage === null || storage === undefined) {
    return;
  }
  try {
    storage.setItem(SIDEBAR_STORAGE_KEY, open ? "1" : "0");
  } catch {
    // Private mode/quota: the page still works, the choice is just unsaved.
  }
}

/**
 * initialSidebarOpen decides the first paint: above the breakpoint the in-flow
 * sidebar is open unless the user explicitly stored "0"; at or below it the
 * sidebar is the closed overlay even if "1" was stored on a wide window.
 */
export function initialSidebarOpen(windowWidth: number, stored: string | null): boolean {
  const width = Number.isFinite(windowWidth) ? windowWidth : 0;
  if (width > SIDEBAR_BREAKPOINT) {
    return stored !== "0";
  }
  return false;
}

/**
 * sidebarOpenForResize returns the new state only when a resize crosses the
 * breakpoint (narrow → closed overlay, wide → open unless explicitly stored
 * closed), null when the width stays on the same side.
 */
export function sidebarOpenForResize(windowWidth: number, previousWidth: number, stored: string | null): boolean | null {
  const width = Number.isFinite(windowWidth) ? windowWidth : 0;
  const previous = Number.isFinite(previousWidth) ? previousWidth : width;
  const wasWide = previous > SIDEBAR_BREAKPOINT;
  const isWide = width > SIDEBAR_BREAKPOINT;
  if (wasWide === isWide) {
    return null;
  }
  if (isWide) {
    return stored !== "0";
  }
  return false;
}
