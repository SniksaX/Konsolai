// The one menu of the page: a button that says what is chosen, and a list with
// a name and one short line for each choice.
import * as React from "react";
import { createPortal } from "react-dom";

import { cx } from "../format";
import { Glyph } from "../glyphs";
import { menuPlace, menuTarget } from "../menu";
import type { MenuChoice } from "../menu";
import "../styles/menu.css";

export interface MenuButtonProps<T extends string> {
  /** What is chosen here, such as "Effort". */
  readonly label: string;
  /** The choice, as the button shows it. */
  readonly text: string;
  /** Shown before the text, and cut before the text is. */
  readonly lead?: string;
  /** The whole name when text is only a part of it: on hover and read out. */
  readonly full?: string | undefined;
  /** Shown after the text, quieter; a long text is cut before it. */
  readonly tail?: string;
  /** Read out after the text: what the button shows only as a mark. */
  readonly detail?: string;
  readonly icon?: React.ReactNode;
  /** null: nothing is chosen yet. */
  readonly value: T | null;
  readonly choices: readonly MenuChoice<T>[];
  /** Another choice than the current one. The focus is on the button again by then. */
  readonly onPick: (value: T) => void;
  readonly disabled?: boolean;
  /** The text in the accent color: something is still to choose. */
  readonly accent?: boolean;
  /** The text in the warn color: the choice cannot be used. */
  readonly warn?: boolean;
  /** Below the choices, for example a MenuSwitch. */
  readonly children?: React.ReactNode;
  /** With open the caller holds the state. */
  readonly open?: boolean;
  readonly onOpenChange?: (open: boolean) => void;
  readonly align?: "left" | "right";
  /** Only three dots: a menu of things to do, so nothing in it is chosen. The label is all its text. */
  readonly dots?: boolean;
  /** The menu is drawn apart from its button, for one in the sidebar that slides. */
  readonly apart?: boolean;
}

function entriesOf(menu: HTMLElement): HTMLElement[] {
  return [...menu.querySelectorAll<HTMLElement>('[role^="menuitem"]')];
}

export function MenuButton<T extends string>({
  label,
  text,
  lead = "",
  full = text,
  tail = "",
  detail = "",
  icon,
  value,
  choices,
  onPick,
  disabled = false,
  accent = false,
  warn = false,
  children,
  open,
  onOpenChange,
  align = "left",
  dots = false,
  apart = dots,
}: MenuButtonProps<T>): React.ReactElement {
  const [ownOpen, setOwnOpen] = React.useState(false);
  const shown = (open ?? ownOpen) && !disabled;
  const button = React.useRef<HTMLButtonElement | null>(null);
  const menu = React.useRef<HTMLDivElement | null>(null);

  const setOpen = (next: boolean): void => {
    setOwnOpen(next);
    onOpenChange?.(next);
  };
  const close = (): void => {
    button.current?.focus();
    setOpen(false);
  };

  React.useLayoutEffect(() => {
    if (!shown) {
      return undefined;
    }
    const place = (): void => {
      const list = menu.current;
      if (button.current === null || list === null) {
        return;
      }
      list.style.maxHeight = "none";
      const at = menuPlace(
        button.current.getBoundingClientRect(),
        { width: list.offsetWidth, height: list.offsetHeight },
        { width: document.documentElement.clientWidth, height: window.innerHeight },
        align,
      );
      list.style.left = `${at.left}px`;
      list.style.top = at.top === null ? "auto" : `${at.top}px`;
      list.style.bottom = at.bottom === null ? "auto" : `${at.bottom}px`;
      list.style.maxHeight = `${at.maxHeight}px`;
    };
    place();
    const entries = menu.current === null ? [] : entriesOf(menu.current);
    (entries.find((entry) => entry.getAttribute("aria-checked") === "true") ?? entries[0])?.focus();
    window.addEventListener("resize", place);
    return () => {
      window.removeEventListener("resize", place);
    };
  }, [shown, align]);

  const onMenuKey = (event: React.KeyboardEvent<HTMLDivElement>): void => {
    if (event.ctrlKey || event.metaKey || event.altKey) {
      return;
    }
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      close();
      return;
    }
    if (event.key === "Tab") {
      // From the button, so Tab goes on to what comes after it.
      close();
      return;
    }
    const entries = entriesOf(event.currentTarget);
    const at = entries.findIndex((entry) => entry === document.activeElement);
    const next = menuTarget(event.key, at, entries.map((entry) => entry.textContent ?? ""));
    if (next !== null) {
      event.preventDefault();
      event.stopPropagation();
      entries[next]?.focus();
    }
  };

  return (
    <span className="menu-button">
      <button
        ref={button}
        type="button"
        className={dots ? "icon-button menu-dots" : cx("menu-button__button", accent && "menu-button__button--accent", warn && "menu-button__button--warn")}
        aria-haspopup="menu"
        aria-expanded={shown}
        aria-label={dots ? label : [`${label}: ${full}`, tail, detail].filter((part) => part.length > 0).join(", ")}
        title={dots ? undefined : full}
        disabled={disabled}
        onClick={() => setOpen(true)}
        onKeyDown={(event: React.KeyboardEvent<HTMLButtonElement>) => {
          if (event.key === "ArrowDown" || event.key === "ArrowUp") {
            event.preventDefault();
            setOpen(true);
          }
        }}
      >
        {dots ? (
          <svg aria-hidden="true" width="14" height="14" viewBox="0 0 12 12">
            <path fill="currentColor" d="M1 5h2v2H1zM5 5h2v2H5zM9 5h2v2H9z" />
          </svg>
        ) : (
          <>
            {icon}
            {lead.length > 0 ? (
              <span className="menu-button__parts">
                <span className="menu-button__lead">{lead}</span>
                <span className="menu-button__text">{text}</span>
              </span>
            ) : (
              <span className="menu-button__text">{text}</span>
            )}
            {tail.length > 0 ? <span className="menu-button__tail">{tail}</span> : null}
            <svg className="menu-button__arrow" aria-hidden="true" width="10" height="10" viewBox="0 0 10 10" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round">
              <path d="M2 3.5 5 6.5 8 3.5" />
            </svg>
          </>
        )}
      </button>
      {shown ? (
        <Over apart={apart}>
          {/* A click outside only closes the menu; the focus stays where it is. */}
          <div className="menu-outside" aria-hidden="true" onMouseDown={(event: React.MouseEvent) => event.preventDefault()} onClick={close} />
          <div ref={menu} className="menu" role="menu" aria-label={label} onKeyDown={onMenuKey}>
            {choices.map((choice, index) => (
              <button
                key={`${index}-${choice.value}`}
                type="button"
                role={dots ? "menuitem" : "menuitemradio"}
                tabIndex={-1}
                className={cx("menu__item", dots && "menu__item--plain", choice.quiet === true && "menu__item--quiet")}
                aria-checked={dots ? undefined : choice.value === value}
                aria-disabled={choice.disabled === true ? true : undefined}
                onClick={() => {
                  if (choice.disabled === true) {
                    return;
                  }
                  close();
                  if (choice.value !== value) {
                    onPick(choice.value);
                  }
                }}
              >
                {dots ? null : <span className="menu__mark">{choice.value === value ? <Glyph name="ok" size={12} /> : null}</span>}
                <span className="menu__words">
                  <span className="menu__name" title={choice.full}>
                    {choice.name}
                  </span>{" "}
                  {choice.full !== undefined ? <span className="sr-only">{choice.full}</span> : null}
                  {choice.note !== undefined ? <span className="menu__note">{choice.note}</span> : null}
                </span>
              </button>
            ))}
            {children !== undefined && choices.length > 0 ? <div className="menu__line" role="separator" /> : null}
            {children}
          </div>
        </Over>
      ) : null}
    </span>
  );
}

/** Over draws a menu apart from its button, for one in a row that fades or in a sidebar that slides: both would move or hide it. */
function Over({ apart, children }: { readonly apart: boolean; readonly children?: React.ReactNode }): React.ReactElement {
  return apart ? createPortal(<>{children}</>, document.body) : <>{children}</>;
}

/** MenuSwitch is an entry that is on or off; the menu stays open. */
export function MenuSwitch({
  name,
  note,
  on,
  disabled = false,
  onChange,
}: {
  readonly name: string;
  readonly note: string;
  readonly on: boolean;
  readonly disabled?: boolean;
  readonly onChange: (on: boolean) => void;
}): React.ReactElement {
  return (
    <button
      type="button"
      role="menuitemcheckbox"
      tabIndex={-1}
      className="menu__item menu__item--switch"
      aria-checked={on}
      aria-disabled={disabled ? true : undefined}
      onClick={() => {
        if (!disabled) {
          onChange(!on);
        }
      }}
    >
      <span className="menu__words">
        <span className="menu__name">{name}</span> <span className="menu__note">{note}</span>
      </span>
      <span className="menu__switch" aria-hidden="true" />
    </button>
  );
}

/** MenuCheck is one of several entries that can be chosen together; the menu stays open. */
export function MenuCheck({
  name,
  note,
  on,
  disabled = false,
  onChange,
}: {
  readonly name: string;
  readonly note: string;
  readonly on: boolean;
  readonly disabled?: boolean;
  readonly onChange: (on: boolean) => void;
}): React.ReactElement {
  return (
    <button
      type="button"
      role="menuitemcheckbox"
      tabIndex={-1}
      className="menu__item"
      aria-checked={on}
      aria-disabled={disabled ? true : undefined}
      onClick={() => {
        if (!disabled) {
          onChange(!on);
        }
      }}
    >
      <span className="menu__mark">{on ? <Glyph name="ok" size={12} /> : null}</span>
      <span className="menu__words">
        <span className="menu__name">{name}</span> <span className="menu__note">{note}</span>
      </span>
    </button>
  );
}

/** MenuOptions is one entry with a few short choices next to each other; the menu stays open. */
export function MenuOptions<T extends string>({
  name,
  note,
  value,
  choices,
  disabled = false,
  onPick,
}: {
  readonly name: string;
  readonly note: string;
  readonly value: T;
  readonly choices: readonly MenuChoice<T>[];
  readonly disabled?: boolean;
  readonly onPick: (value: T) => void;
}): React.ReactElement {
  return (
    <div className="menu__options" role="group" aria-label={name}>
      <span className="menu__words">
        <span className="menu__name">{name}</span> <span className="menu__note">{note}</span>
      </span>
      <span className="menu__row">
        {choices.map((choice) => (
          <button
            key={choice.value}
            type="button"
            role="menuitemradio"
            tabIndex={-1}
            className="menu__option"
            aria-checked={choice.value === value}
            aria-disabled={disabled ? true : undefined}
            onClick={() => {
              if (!disabled && choice.value !== value) {
                onPick(choice.value);
              }
            }}
          >
            {choice.name}
          </button>
        ))}
      </span>
    </div>
  );
}
