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
