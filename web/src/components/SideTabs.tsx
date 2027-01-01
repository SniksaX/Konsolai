// The row of tabs over what stands beside the chat (sideTabs.ts), as in a browser.
import { AppWindow, FileCode, FileText, Image, LayoutTemplate, Table, X } from "lucide-react";
import type { Copy } from "lucide-react";
import * as React from "react";

import { cx, reveal } from "../format";
import type { SideTab } from "../sideTabs";
import "../styles/sidetabs.css";
import { openMenu } from "./ContextMenu";
import { copyOut } from "./Toast";

function iconOf(tab: SideTab): typeof Copy {
  if (tab.kind !== "file") {
    return tab.kind === "app" ? AppWindow : LayoutTemplate;
  }
  if (/\.(?:png|jpe?g|gif|webp|svg)$/i.test(tab.full)) {
    return Image;
  }
  return /\.(?:csv|tsv)$/i.test(tab.full) ? Table : /\.(?:md|mdx|txt|pdf)$/i.test(tab.full) ? FileText : FileCode;
}

export interface SideTabsProps {
  readonly tabs: readonly SideTab[];
  /** The tab in front; "" while the list stands there. */
  readonly front: string;
  readonly onPick: (tab: SideTab) => void;
  readonly onClose: (ids: readonly string[]) => void;
  /** The button that opens something else. */
  readonly more: React.ReactNode;
}

export function SideTabs({ tabs, front, onPick, onClose, more }: SideTabsProps): React.ReactElement {
  const row = React.useRef<HTMLDivElement | null>(null);
  React.useEffect(() => {
    row.current?.querySelector<HTMLElement>('[aria-selected="true"]')?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
  }, [front]);
  const onKeyDown = (event: React.KeyboardEvent<HTMLButtonElement>, index: number): void => {
    const to = event.key === "ArrowRight" ? index + 1 : event.key === "ArrowLeft" ? index - 1 : null;
    const tab = tabs[index];
    if (event.key === "Delete" && tab !== undefined) {
      event.preventDefault();
      onClose([tab.id]);
    } else if (to !== null) {
      event.preventDefault();
      const at = (to + tabs.length) % tabs.length;
      const next = tabs[at];
      if (next !== undefined) {
        onPick(next);
        row.current?.querySelectorAll<HTMLElement>('[role="tab"]')[at]?.focus();
      }
    }
  };
  return (
    <div className="side-tabs">
      <div ref={row} className="side-tabs__row" role="tablist" aria-label="Open beside the chat">
        {tabs.map((tab, index) => {
          const Icon = iconOf(tab);
          const on = tab.id === front;
          const others = tabs.filter((one) => one.id !== tab.id).map((one) => one.id);
          return (
            <span
              key={tab.id}
              className={cx("side-tabs__tab", on && "side-tabs__tab--on")}
              role="presentation"
              onAuxClick={(event: React.MouseEvent<HTMLElement>) => {
                if (event.button === 1) {
                  event.preventDefault();
                  onClose([tab.id]);
                }
              }}
              onContextMenu={(event: React.MouseEvent<HTMLElement>) =>
                openMenu(event, {
                  label: `Menu of ${reveal(tab.name)}`,
                  things: [
                    { value: "close", name: "Close" },
                    ...(others.length > 0 ? [{ value: "others", name: "Close the others" }] : []),
                    ...(tab.file !== null ? [{ value: "path", name: "Copy the path" }] : []),
                  ],
                  onPick: (value) => (value === "path" ? copyOut(tab.full) : onClose(value === "others" ? others : [tab.id])),
                })
              }
            >
              <button
                type="button"
                role="tab"
                className="side-tabs__name"
                aria-selected={on}
                tabIndex={on || (front === "" && index === 0) ? 0 : -1}
                title={reveal(tab.full)}
                onClick={() => onPick(tab)}
                onKeyDown={(event: React.KeyboardEvent<HTMLButtonElement>) => onKeyDown(event, index)}
              >
                <Icon size={14} strokeWidth={1.8} aria-hidden="true" />
                <span className="side-tabs__text">{reveal(tab.name)}</span>
              </button>
              <button type="button" className="side-tabs__close" aria-label={`Close ${reveal(tab.name)}`} title="Close" tabIndex={on ? 0 : -1} onClick={() => onClose([tab.id])}>
                <X size={13} strokeWidth={2} aria-hidden="true" />
              </button>
            </span>
          );
        })}
      </div>
      {more}
    </div>
  );
}
