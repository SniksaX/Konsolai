// The dependency allowlist for this app is exactly react, react-dom, vite,
// @vitejs/plugin-react and typescript, so the React type declarations are
// local: the subset this UI uses, with no `any`.
declare module "react" {
  export type Key = string | number;
  /** The component stack React passes to an error boundary's componentDidCatch. */
  export interface ErrorInfo {
    readonly componentStack: string;
  }
  export interface ReactElement {
    readonly type: unknown;
    readonly props: unknown;
    readonly key: Key | null;
  }
  export type ReactNode =
    | ReactElement
    | string
    | number
    | boolean
    | null
    | undefined
    | readonly ReactNode[];
  export type ComponentType<P = Record<string, unknown>> = (props: P) => ReactElement | null;
  export const Fragment: ComponentType<{ children?: ReactNode }>;
  export function createElement(
    type: unknown,
    props?: Record<string, unknown> | null,
    ...children: ReactNode[]
  ): ReactElement;
  /**
   * Class components are the only way React supports error boundaries; the
   * local subset declares just the lifecycle members this app uses.
   */
  export class Component<P = Record<string, unknown>, S = Record<string, unknown>> {
    constructor(props: P);
    readonly props: P;
    state: S;
    setState(next: S | ((prev: S) => S)): void;
    componentDidCatch?(error: unknown, info: ErrorInfo): void;
    render(): ReactNode;
  }
  export function useState<S>(initial: S | (() => S)): [S, (next: S | ((prev: S) => S)) => void];
  export function useEffect(effect: () => void | (() => void), deps?: readonly unknown[]): void;
  export function useLayoutEffect(effect: () => void | (() => void), deps?: readonly unknown[]): void;
  export function memo<P>(component: (props: P) => ReactElement): (props: P) => ReactElement;
  export function useMemo<T>(factory: () => T, deps: readonly unknown[]): T;
  export function useRef<T>(initial: T): { current: T };
  export function useRef<T>(initial: T | null): { current: T | null };
  export function useCallback<T extends (...args: never[]) => unknown>(fn: T, deps: readonly unknown[]): T;
  export interface MouseEvent<T = Element> {
    readonly defaultPrevented: boolean;
    readonly target: T;
    readonly currentTarget: T;
    readonly button: number;
    readonly clientX: number;
    readonly clientY: number;
    /** A user did it, and no script. */
    readonly isTrusted: boolean;
    readonly metaKey: boolean;
    readonly ctrlKey: boolean;
    readonly shiftKey: boolean;
    preventDefault(): void;
    stopPropagation(): void;
  }
  export interface PointerEvent<T = Element> extends MouseEvent<T> {
    readonly pointerId: number;
  }
  export interface KeyboardEvent<T = Element> {
    readonly target: T;
    readonly currentTarget: T;
    readonly key: string;
    readonly metaKey: boolean;
    readonly ctrlKey: boolean;
    readonly shiftKey: boolean;
    readonly altKey: boolean;
    readonly nativeEvent: globalThis.KeyboardEvent;
    preventDefault(): void;
    stopPropagation(): void;
  }
  export interface ChangeEvent<T = Element> {
    readonly target: T & { value: string };
    readonly currentTarget: T & { value: string };
  }
  export interface ClipboardEvent<T = Element> {
    readonly currentTarget: T;
    readonly clipboardData: DataTransfer;
    preventDefault(): void;
  }
  export interface DragEvent<T = Element> {
    readonly currentTarget: T;
    readonly relatedTarget: EventTarget | null;
    readonly dataTransfer: DataTransfer;
    preventDefault(): void;
  }
  export interface FormEvent<T = Element> {
    readonly target: T;
    readonly currentTarget: T;
    preventDefault(): void;
  }
}
declare module "react-dom" {
  import type { ReactElement, ReactNode } from "react";
  export function createPortal(node: ReactNode, container: Element): ReactElement;
}
declare module "react-dom/server" {
  import type { ReactNode } from "react";
  export function renderToString(node: ReactNode): string;
}
declare module "react-dom/client" {
  import type { ReactNode } from "react";
  export function createRoot(container: Element | DocumentFragment): {
    render(node: ReactNode): void;
    unmount(): void;
  };
}
declare namespace JSX {
  type Element = import("react").ReactElement;
  interface ElementChildrenAttribute {
    children: unknown;
  }
  interface IntrinsicAttributes {
    key?: import("react").Key;
  }
  interface IntrinsicElements {
    [elem: string]: Record<string, unknown>;
  }
}
