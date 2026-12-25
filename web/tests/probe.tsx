// Calls the handlers of a component in a render test, which has no browser: the
// component runs as the hooks of a probe, and a step that sets state during the
// first render makes it render again, as a click does in the page.
import * as React from "react";
import { renderToString } from "react-dom/server";

export type AnyElement = React.ReactElement<Record<string, unknown>>;

/** elementsOf lists the elements of a tree; it does not call components with hooks. */
export function elementsOf(node: unknown): AnyElement[] {
  if (Array.isArray(node)) {
    return node.flatMap(elementsOf);
  }
  if (typeof node !== "object" || node === null || !("props" in node)) {
    return [];
  }
  const element = node as AnyElement;
  return [element, ...elementsOf(element.props["children"])];
}

/** call runs a handler of an element, with an event that records nothing. */
export function call(element: AnyElement | undefined, handler: string, value?: unknown): void {
  const run = element?.props[handler];
  if (typeof run !== "function") {
    throw new Error(`the element has no ${handler}`);
  }
  (run as (value: unknown) => void)(value ?? { preventDefault: () => undefined, stopPropagation: () => undefined });
}

/** probe renders a component, runs the step once on its elements, and returns the markup after it. */
export function probe<P>(component: (props: P) => React.ReactElement | null, props: P, step: (elements: AnyElement[]) => void): string {
  let ran = false;
  const Probe = (): React.ReactElement | null => {
    const tree = component(props);
    if (!ran) {
      ran = true;
      step(elementsOf(tree));
    }
    return tree;
  };
  return renderToString(<Probe />).replaceAll("<!-- -->", "");
}
