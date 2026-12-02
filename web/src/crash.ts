// WEB-23: read a view name from an error boundary's component stack so the error
// card can say which view crashed. Only component names are kept: file paths,
// line numbers and the framework frames are dropped.

const SKIP = new Set(["ErrorBoundary", "App", "Fragment", "Suspense", "Root"]);

/**
 * firstComponentName returns the first named component in a React
 * componentStack (for example "\n    at ChatView\n    at App") that is not the
 * boundary or the app shell itself. It never returns a path or a location.
 */
export function firstComponentName(componentStack: string | null | undefined): string | null {
  if (typeof componentStack !== "string" || componentStack.length === 0) {
    return null;
  }
  for (const line of componentStack.split("\n")) {
    const match = /^\s*at\s+([A-Za-z_$][A-Za-z0-9_$]*)\b/.exec(line);
    if (match === null) {
      continue;
    }
    const name = match[1] ?? "";
    if (name.length === 0 || SKIP.has(name)) {
      continue;
    }
    return name;
  }
  return null;
}

/** crashLocationLabel renders the view detail for the error card. */
export function crashLocationLabel(component: string | null | undefined): string {
  const name = typeof component === "string" ? firstComponentName(component.length > 0 ? `at ${component}` : "") : null;
  return name !== null ? `Crashed in ${name}` : "";
}
