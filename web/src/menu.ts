// The pure part of a menu: where it stands, and what a key does in it.

export interface MenuChoice<T extends string> {
  readonly value: T;
  readonly name: string;
  readonly note?: string;
  /** The whole name, when name is only a part of it. */
  readonly full?: string;
  /** Shown with its reason in note, but it cannot be picked. */
  readonly disabled?: boolean;
  /** Looks like one that cannot be picked, but a click leads to what is missing. */
  readonly quiet?: boolean;
}

export interface MenuPlace {
  readonly left: number;
  /** One of the two is set: the edge that stands next to the button. */
  readonly top: number | null;
  readonly bottom: number | null;
  readonly maxHeight: number;
}

interface Size {
  readonly width: number;
  readonly height: number;
}

/** Between the button and its menu, and between the menu and the window. */
const GAP = 8;

/**
 * menuPlace puts a menu below its button, or above it when it does not fit
 * below and there is more room above. It never leaves the window: a menu that
 * is too high gets a smaller height and scrolls.
 */
export function menuPlace(
  button: { readonly left: number; readonly right: number; readonly top: number; readonly bottom: number },
  menu: Size,
  view: Size,
  align: "left" | "right" = "left",
): MenuPlace {
  const below = view.height - button.bottom - 2 * GAP;
  const above = button.top - 2 * GAP;
  const up = menu.height > below && above > below;
  const wanted = align === "left" ? button.left : button.right - menu.width;
  return {
    left: Math.max(GAP, Math.min(wanted, view.width - menu.width - GAP)),
    top: up ? null : button.bottom + GAP,
    bottom: up ? view.height - button.top + GAP : null,
    maxHeight: Math.max(0, up ? above : below),
  };
}

/**
 * menuTarget is the entry that a key goes to, or null for a key that does not
 * move. at is the entry with the focus, -1 for none. A letter goes to the next
 * entry that starts with it.
 */
export function menuTarget(key: string, at: number, names: readonly string[]): number | null {
  const count = names.length;
  if (count === 0) {
    return null;
  }
  switch (key) {
    case "ArrowDown":
      return (at + 1) % count;
    case "ArrowUp":
      return at <= 0 ? count - 1 : at - 1;
    case "Home":
      return 0;
    case "End":
      return count - 1;
  }
  const letter = key.toLowerCase();
  if ([...letter].length !== 1 || letter === " ") {
    return null;
  }
  for (let step = 1; step <= count; step += 1) {
    const index = (at + step) % count;
    if ((names[index] ?? "").trim().toLowerCase().startsWith(letter)) {
      return index;
    }
  }
  return null;
}
