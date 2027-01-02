// The header of a page that is no session: its title, and the way to the sidebar.
import * as React from "react";

import { IconSidebar } from "../icons";
import { LeadButton } from "./LeadButton";
import type { LeadWay } from "./TopBar";

export function PageBar({ title, sidebarOpen, onOpenSidebar, lead = null }: { readonly title: string; readonly lead?: LeadWay | null; readonly sidebarOpen: boolean; readonly onOpenSidebar: () => void }): React.ReactElement {
  return (
    <header className="topbar">
      <div className="topbar__leading">
        {sidebarOpen ? null : (
          <button type="button" className="icon-button topbar__sidebar" onClick={onOpenSidebar} aria-label="Open the sidebar" title="Open the sidebar">
            <IconSidebar size={18} />
          </button>
        )}
        {lead !== null ? <LeadButton name={lead.name} onClick={lead.onOpen} /> : null}
        <div className="topbar__heading">
          <h1>{title}</h1>
        </div>
      </div>
    </header>
  );
}
