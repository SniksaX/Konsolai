// Esc closes a page that stands in the place of the chat, such as Consumption.
import * as React from "react";

/**
 * useEscape listens in the capture phase, like Settings: the Esc of the app would
 * stop a turn behind the page. A dialog, an open menu, a text field and a sidebar
 * over the page keep their own Esc.
 */
export function useEscape(onClose: () => void, sidebarOpen: boolean): void {
  // The page of the app renders often and passes new functions each time.
  const closeRef = React.useRef(onClose);
  closeRef.current = onClose;
  const sidebarRef = React.useRef(sidebarOpen);
  sidebarRef.current = sidebarOpen;
  React.useEffect(() => {
    const onKeyDown = (event: KeyboardEvent): void => {
      if (event.key !== "Escape" || event.defaultPrevented) {
        return;
      }
      const inField = event.target instanceof HTMLElement && event.target.matches("input, textarea, select, [contenteditable]");
      const covered = sidebarRef.current && window.matchMedia("(max-width: 900px)").matches;
      if (inField || covered || document.querySelector('[aria-modal="true"], [role="menu"]') !== null) {
        return;
      }
      event.preventDefault();
      event.stopPropagation();
      closeRef.current();
    };
    document.addEventListener("keydown", onKeyDown, true);
    return () => {
      document.removeEventListener("keydown", onKeyDown, true);
    };
  }, []);
}
