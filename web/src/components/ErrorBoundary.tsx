import * as React from "react";
import { IconRefresh, IconWarning } from "../icons";

export interface ErrorCardProps {
  /** The thrown error's message; empty gets a neutral fallback. */
  readonly message: string;
  /** Optional view name, e.g. "the conversation view". */
  readonly label?: string;
  /** Reload hook, injectable for tests; defaults to reloading the page. */
  readonly onReload?: () => void;
}

/** reloadPage is the production recovery action: a fresh page bootstraps again. */
export function reloadPage(): void {
  if (typeof window !== "undefined" && typeof window.location !== "undefined") {
    window.location.reload();
  }
}

/**
 * ErrorCard is the readable replacement for a blank page: the message and a
 * Reload button. It is rendered both by the boundary and by the boot error
 * path, and rendered directly in the SSR render tests.
 */
export function ErrorCard({ message, label, onReload }: ErrorCardProps): React.ReactElement {
  const text = typeof message === "string" ? message.trim() : "";
  const heading =
    label !== undefined && label.length > 0 ? `${label} could not be shown` : "This view could not be shown";
  return (
    <div className="error-boundary" role="alert">
      <div className="error-boundary__card">
        <span className="error-boundary__mark" aria-hidden="true">
          <IconWarning size={22} />
        </span>
        <h2>{heading}</h2>
        <p className="error-boundary__message">{text.length > 0 ? text : "an unexpected error stopped this view"}</p>
        <p className="muted">Reload the page to start the view again.</p>
        <button type="button" className="button button--primary" onClick={onReload ?? reloadPage}>
          <IconRefresh /> Reload
        </button>
      </div>
    </div>
  );
}

export interface ErrorBoundaryProps {
  readonly children?: React.ReactNode;
  readonly label?: string;
}

interface ErrorBoundaryState {
  readonly error: Error | null;
}

/**
 * ErrorBoundary keeps a renderer crash from blanking the page: React catches
 * the error, this class shows ErrorCard, and the Reload button goes back to a
 * fresh bootstrap. It wraps the shell in main.tsx and each main view in App.
 */
export class ErrorBoundary extends React.Component<ErrorBoundaryProps, ErrorBoundaryState> {
  constructor(props: ErrorBoundaryProps) {
    super(props);
    this.state = { error: null };
  }

  static getDerivedStateFromError(error: unknown): ErrorBoundaryState {
    if (error instanceof Error && error.message.length > 0) {
      return { error };
    }
    if (typeof error === "string" && error.length > 0) {
      return { error: new Error(error) };
    }
    return { error: new Error("unexpected error") };
  }

  componentDidCatch(error: unknown): void {
    if (typeof console !== "undefined" && typeof console.error === "function") {
      console.error("web: a view crashed; showing the error card", error);
    }
  }

  render(): React.ReactNode {
    const error = this.state.error;
    if (error !== null) {
      return <ErrorCard message={error.message} label={this.props.label} />;
    }
    return this.props.children ?? null;
  }
}
