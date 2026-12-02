import * as React from "react";
import type { ErrorInfo } from "react";
import { IconRefresh, IconWarning } from "../icons";
import { firstComponentName } from "../crash";

export interface ErrorCardProps {
  /** The thrown error's message; empty gets a neutral fallback. */
  readonly message: string;
  /** Optional view name, e.g. "the conversation view". */
  readonly label?: string;
  /** Reload hook, injectable for tests; defaults to reloading the page. */
  readonly onReload?: () => void;
  /** WEB-23: the first component named in the error boundary's component stack. */
  readonly component?: string | null;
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
export function ErrorCard({ message, label, onReload, component = null }: ErrorCardProps): React.ReactElement {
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
        {component !== null && component.length > 0 ? (
          <p className="error-boundary__component muted">Crashed in {component}</p>
        ) : null}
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
  /** WEB-23: the view that threw, read from the component stack without paths. */
  readonly crashedComponent: string | null;
}

/**
 * ErrorBoundary keeps a renderer crash from blanking the page: React catches
 * the error, this class shows ErrorCard, and the Reload button goes back to a
 * fresh bootstrap. It wraps the shell in main.tsx and each main view in App.
 */
export class ErrorBoundary extends React.Component<ErrorBoundaryProps, ErrorBoundaryState> {
  constructor(props: ErrorBoundaryProps) {
    super(props);
    this.state = { error: null, crashedComponent: null };
  }

  static getDerivedStateFromError(error: unknown): ErrorBoundaryState {
    if (error instanceof Error && error.message.length > 0) {
      return { error, crashedComponent: null };
    }
    if (typeof error === "string" && error.length > 0) {
      return { error: new Error(error), crashedComponent: null };
    }
    return { error: new Error("unexpected error"), crashedComponent: null };
  }

  componentDidCatch(error: unknown, info: ErrorInfo): void {
    const component = firstComponentName(info.componentStack);
    if (component !== null) {
      this.setState((previous) => ({ ...previous, crashedComponent: component }));
    }
    if (typeof console !== "undefined" && typeof console.error === "function") {
      console.error("web: a view crashed; showing the error card", component ?? "unknown view", error);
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
