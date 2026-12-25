// When the chat follows new text, and when it leaves the reader alone. The
// decision is here, without a browser; useFollow.ts gives it the events.

/** Where a scroller stands: its scrollTop, clientHeight and scrollHeight. */
export interface ScrollBox {
  readonly top: number;
  readonly view: number;
  readonly height: number;
}

export interface FollowState {
  readonly following: boolean;
  /** The scroll bar is held, so the page must not move it. */
  readonly held: boolean;
  /** The last known position, and the position of the end at that time. */
  readonly top: number;
  readonly end: number;
}

/**
 * - seen: a scroll event came, or the content or the size changed
 * - up, down: the reader asked for a move, and the page has not moved yet
 * - hold, release: the scroll bar
 * - follow: "Jump to latest", a message was sent, or a session was opened
 * - placed: the page itself set the position
 */
export type FollowEvent = "seen" | "up" | "down" | "hold" | "release" | "follow" | "placed";

export type Move = "up" | "down";

/** Browsers round heights, so the end is reached a little before it. */
const END_TOLERANCE = 2;

/** Less than this is rounding. */
const HALF_PIXEL = 0.5;

export function createFollowState(): FollowState {
  return { following: true, held: false, top: 0, end: 0 };
}

export function endOf(box: ScrollBox): number {
  return Math.max(0, box.height - box.view);
}

/** clamped is true when shorter content pulled the position up, not the reader. */
function clamped(state: FollowState, top: number, end: number): boolean {
  return end < state.end && end - top <= END_TOLERANCE;
}

function seen(state: FollowState, top: number, end: number): FollowState {
  if (state.following) {
    if (clamped(state, top, end)) {
      return { ...state, top, end };
    }
    if (state.top - top >= HALF_PIXEL) {
      return { ...state, following: false, top, end };
    }
    // A smaller move up is kept in mind, so that many of them count.
    return { ...state, top: Math.max(state.top, top), end };
  }
  // Only a move down to the end starts it again, not an end that came closer.
  const back = top > state.top && end - top < state.end - state.top && end - top <= END_TOLERANCE;
  return { ...state, following: back, top, end };
}

/** nextFollow is the state after an event; box is where the scroller stands now. */
export function nextFollow(state: FollowState, event: FollowEvent, box: ScrollBox): FollowState {
  const end = endOf(box);
  // A page that bounces at its end is past it for a moment.
  const top = Math.min(box.top, end);
  switch (event) {
    case "seen":
      return seen(state, top, end);
    case "up":
      return top > 0 ? { ...state, following: false } : state;
    case "down":
      return end - top <= END_TOLERANCE ? { ...state, following: true } : state;
    case "hold":
      return { ...state, held: true };
    case "release":
      return { ...state, held: false };
    case "follow":
      return { ...state, following: true, held: false };
    case "placed":
      return { ...state, top, end };
  }
}

/** goesToEnd says if the page has to move to the end now. */
export function goesToEnd(state: FollowState, box: ScrollBox): boolean {
  return state.following && !state.held && endOf(box) - box.top >= 1;
}

/** leavesMore says if "Jump to latest" has somewhere to go. */
export function leavesMore(state: FollowState): boolean {
  return !state.following && state.end - state.top > END_TOLERANCE;
}

/** wheelMove is null for zoom and for a move to the side. */
export function wheelMove(event: { readonly deltaX: number; readonly deltaY: number; readonly ctrlKey: boolean; readonly shiftKey: boolean }): Move | null {
  if (event.ctrlKey || event.shiftKey || event.deltaY === 0 || Math.abs(event.deltaX) > Math.abs(event.deltaY)) {
    return null;
  }
  return event.deltaY < 0 ? "up" : "down";
}

/** keyMove knows the plain keys. What another key moves is seen by its scroll. */
export function keyMove(event: { readonly key: string; readonly shiftKey: boolean; readonly ctrlKey: boolean; readonly altKey: boolean; readonly metaKey: boolean }): Move | null {
  if (event.ctrlKey || event.altKey || event.metaKey) {
    return null;
  }
  if (event.key === " ") {
    return event.shiftKey ? "up" : "down";
  }
  if (event.shiftKey) {
    return null;
  }
  switch (event.key) {
    case "ArrowUp":
    case "PageUp":
    case "Home":
      return "up";
    case "ArrowDown":
    case "PageDown":
    case "End":
      return "down";
    default:
      return null;
  }
}

/** innerTakes is true when a scroller inside the chat still has room for the move. */
export function innerTakes(inner: readonly ScrollBox[], move: Move): boolean {
  return inner.some((box) => (move === "up" ? box.top >= 1 : endOf(box) - box.top >= 1));
}

// ---- the place of a reader who does not follow ------------------------------

/** The part of a DOM element that is needed here. */
export interface Block {
  readonly children: ArrayLike<Block>;
  readonly classList: { contains(name: string): boolean; item(index: number): string | null };
  readonly isConnected: boolean;
  getBoundingClientRect(): { readonly top: number; readonly bottom: number };
}

export interface Log extends Block {
  readonly scrollTop: number;
}

/** The blocks at the upper edge of the view, from the turn inwards. */
export interface Place {
  readonly blocks: readonly { readonly block: Block; readonly at: number }[];
  /** The same turn and its part, for a turn that is drawn anew when it ends. */
  readonly turnFromEnd: number;
  readonly part: string | null;
}

const childrenOf = (block: Block): Block[] => Array.from(block.children);

const turnsOf = (log: Block): Block[] => childrenOf(log).filter((child) => child.classList.contains("turn"));

/** The position of a block in the content, which scrolling does not change. */
function positionOf(log: Log, block: Block): number {
  return block.getBoundingClientRect().top - log.getBoundingClientRect().top + log.scrollTop;
}

/** placeOf remembers what stands at the upper edge of the view. */
export function placeOf(log: Log, scrolls: (block: Block) => boolean): Place {
  const edge = log.getBoundingClientRect().top;
  const turns = turnsOf(log);
  const blocks: { readonly block: Block; readonly at: number }[] = [];
  // The button for older messages is not what the reader reads.
  let inside = childrenOf(log).filter((child) => !child.classList.contains("chat__older"));
  for (;;) {
    const block = inside.find((child) => child.getBoundingClientRect().bottom > edge);
    if (block === undefined) {
      break;
    }
    blocks.push({ block, at: positionOf(log, block) });
    // What moves inside a scroller of its own says nothing about the chat.
    inside = scrolls(block) ? [] : childrenOf(block);
  }
  const turn = blocks[0] === undefined ? -1 : turns.indexOf(blocks[0].block);
  return {
    blocks,
    turnFromEnd: turn < 0 ? 0 : turns.length - turn,
    part: blocks[1]?.block.classList.item(0) ?? null,
  };
}

function shown(block: Block): boolean {
  const box = block.getBoundingClientRect();
  return block.isConnected && box.bottom > box.top;
}

/** shiftOf is how far the content at the place moved since it was remembered. */
export function shiftOf(log: Log, place: Place): number {
  for (let index = place.blocks.length - 1; index >= 0; index -= 1) {
    const known = place.blocks[index];
    if (known !== undefined && shown(known.block)) {
      return positionOf(log, known.block) - known.at;
    }
  }
  const turns = turnsOf(log);
  const turn = place.turnFromEnd > 0 ? turns[turns.length - place.turnFromEnd] : undefined;
  if (turn === undefined) {
    return 0;
  }
  const part = place.part;
  const same = part === null ? undefined : childrenOf(turn).find((child) => child.classList.contains(part));
  const known = same === undefined ? place.blocks[0] : place.blocks[1];
  return known === undefined ? 0 : positionOf(log, same ?? turn) - known.at;
}

/** keptTop is the position that shows the same content after it moved by shift. */
export function keptTop(state: FollowState, box: ScrollBox, shift: number): number {
  const end = endOf(box);
  // The browser already pulled the position up when the content got shorter.
  const from = clamped(state, box.top, end) ? state.top : box.top;
  return Math.min(end, Math.max(0, from + shift));
}
