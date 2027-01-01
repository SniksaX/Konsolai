// The way back to the conversation with the general lead. It stands at the top of every
// conversation and card of a team whose project has one.
import { ArrowLeft } from "lucide-react";
import * as React from "react";

export function LeadButton({ name, onClick }: { readonly name: string; readonly onClick: () => void }): React.ReactElement {
  return (
    <button type="button" className="button button--ghost button--small topbar__lead" title={`Back to the conversation with ${name}`} onClick={onClick}>
      <ArrowLeft size={14} strokeWidth={1.7} aria-hidden="true" />
      General lead
    </button>
  );
}
