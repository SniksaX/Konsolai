// When the chat follows new text, and when it leaves the reader alone.

import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

import { createFollowState, goesToEnd, innerTakes, keptTop, keyMove, leavesMore, nextFollow, placeOf, shiftOf, wheelMove } from "../src/follow.ts";
import type { Block, FollowEvent, FollowState, Log, ScrollBox } from "../src/follow.ts";

/** A scroller of 400 pixels, and the page that follows in it. */
class Page {
  top = 0;
  view = 400;
  height = 1000;
  state: FollowState = createFollowState();

  constructor() {
    this.on("follow");
  }
  get box(): ScrollBox {
    return { top: this.top, view: this.view, height: this.height };
  }
  get end(): number {
    return Math.max(0, this.height - this.view);
  }
  /** What the hook does with each event. */
  on(event: FollowEvent): boolean {
    this.state = nextFollow(this.state, event, this.box);
    if (goesToEnd(this.state, this.box)) {
      this.top = this.end;
      this.state = nextFollow(this.state, "placed", this.box);
    }
    return this.state.following;
  }
  /** The content changes; the browser pulls the position up when it gets too short. */
  content(height: number, view = this.view): boolean {
    this.height = height;
    this.view = view;
    this.top = Math.min(this.top, this.end);
    return this.on("seen");
  }
  /** The reader moves the page, and the scroll event comes. */
  scroll(by: number): boolean {
    this.top = Math.min(this.end, Math.max(0, this.top + by));
    return this.on("seen");
  }
}

test("follow: it starts at the end and stays there while text comes", () => {
  const page = new Page();
  assert.equal(page.top, 600);
  for (let height = 1010; height < 1300; height += 7) {
    assert.equal(page.content(height), true);
    assert.equal(page.top, page.end);
    // The scroll event of that move comes later and is not the reader.
    assert.equal(page.on("seen"), true);
  }
});

test("follow: a move up by one pixel stops it at once, and new text does not bring it back", () => {
  const page = new Page();
  assert.equal(page.scroll(-1), false);
  page.content(1200);
  page.content(1400);
  assert.equal(page.top, 599);
  // Also when new text comes before the scroll event.
  const early = new Page();
  early.top -= 1;
  assert.equal(early.content(1200), false);
  assert.equal(early.top, 599);
});

test("follow: the wheel, a finger or a key stops it before the page has moved", () => {
  const page = new Page();
  assert.equal(page.on("up"), false);
  assert.equal(page.content(1024), false);
  assert.equal(page.top, 600, "the text that came in between did not move it");
  for (let step = 0; step < 5; step += 1) {
    assert.equal(page.scroll(-3), false);
    page.content(page.height + 24);
  }
  assert.equal(page.top, 585);
});

test("follow: many moves of less than half a pixel count together", () => {
  const page = new Page();
  assert.equal(page.scroll(-0.3), true);
  assert.equal(page.scroll(-0.3), false);
});

test("follow: only the end, Jump to latest or a sent message starts it again", () => {
  const page = new Page();
  page.scroll(-100);
  assert.equal(page.scroll(50), false);
  assert.equal(page.scroll(47), false, "3 pixels before the end");
  assert.equal(page.scroll(3), true);
  page.scroll(-100);
  assert.equal(page.on("follow"), true);
  assert.equal(page.top, 600);
  // One pixel up is inside the tolerance of the end, but it is a move up.
  page.on("up");
  assert.equal(page.scroll(-1), false);
  assert.equal(page.on("seen"), false);
  assert.equal(page.scroll(1), true);
  // At the end already: the wheel moves nothing, but the reader asked for it.
  page.on("up");
  assert.equal(page.on("down"), true);
  page.scroll(-100);
  assert.equal(page.on("down"), false);
});

test("follow: a block that gets smaller or larger is not a move by the reader", () => {
  const page = new Page();
  assert.equal(page.content(700), true, "the steps fold");
  assert.equal(page.top, 300);
  assert.equal(page.content(1500), true);
  assert.equal(page.content(1500, 250), true, "a question opens under the chat");
  assert.equal(page.top, 1250);
  assert.equal(page.content(1500, 400), true, "and closes");
  assert.equal(page.content(300), true, "shorter than the view");
  assert.equal(page.top, 0);
  assert.equal(page.content(900), true);
  assert.equal(page.top, 500);
});

test("follow: an end that comes to the reader does not start it again", () => {
  const page = new Page();
  page.scroll(-200);
  assert.equal(page.content(700), false);
  assert.equal(page.top, 300);
  assert.equal(page.content(900), false);
  assert.equal(page.top, 300);
});

test("follow: Jump to latest is there only while something is below", () => {
  const page = new Page();
  assert.equal(leavesMore(page.state), false);
  page.scroll(-200);
  assert.equal(leavesMore(page.state), true);
  // The steps fold, and all of the chat fits. New text is below again.
  page.content(300);
  assert.equal(leavesMore(page.state), false);
  page.content(900);
  assert.equal(leavesMore(page.state), true);
});

test("follow: without room to scroll, a move up changes nothing", () => {
  const page = new Page();
  page.content(300);
  assert.equal(page.on("up"), true);
});

test("follow: a held scroll bar is not moved by new text", () => {
  const page = new Page();
  page.on("hold");
  assert.equal(page.content(1200), true);
  assert.equal(page.top, 600);
  assert.equal(page.on("release"), true);
  assert.equal(page.top, 800);
  page.on("hold");
  page.scroll(-1);
  page.content(1300);
  assert.equal(page.on("release"), false);
  assert.equal(page.top, 799);
});

test("follow: rounded heights and a bounce at the end are not a move", () => {
  const page = new Page();
  // The browser stops at 599.4 where the heights say 600.
  page.top = 599.4;
  page.state = nextFollow(page.state, "placed", page.box);
  assert.equal(goesToEnd(page.state, page.box), false, "nothing to do");
  assert.equal(page.on("seen"), true);
  const bounce = new Page();
  bounce.top = 630;
  assert.equal(bounce.on("seen"), true);
  bounce.top = 600;
  assert.equal(bounce.on("seen"), true);
});

test("wheel: up and down, but not zoom and not to the side", () => {
  const wheel = (deltaY: number, more: object = {}): string | null => wheelMove({ deltaX: 0, deltaY, ctrlKey: false, shiftKey: false, ...more });
  assert.equal(wheel(-0.5), "up");
  assert.equal(wheel(3), "down");
  assert.equal(wheel(0), null);
  assert.equal(wheel(-3, { ctrlKey: true }), null);
  assert.equal(wheel(-3, { shiftKey: true }), null);
  assert.equal(wheel(-1, { deltaX: 8 }), null);
});

test("keys: the plain ones that scroll", () => {
  const key = (name: string, more: object = {}): string | null => keyMove({ key: name, shiftKey: false, ctrlKey: false, altKey: false, metaKey: false, ...more });
  assert.deepEqual(["ArrowUp", "PageUp", "Home"].map((name) => key(name)), ["up", "up", "up"]);
  assert.deepEqual(["ArrowDown", "PageDown", "End", " "].map((name) => key(name)), ["down", "down", "down", "down"]);
  assert.equal(key(" ", { shiftKey: true }), "up");
  assert.equal(key("a"), null);
  assert.equal(key("ArrowUp", { altKey: true }), null);
});

test("a scroller inside the chat takes the move while it has room for it", () => {
  const box = (top: number): ScrollBox => ({ top, view: 100, height: 300 });
  assert.equal(innerTakes([], "up"), false);
  assert.equal(innerTakes([box(50)], "up"), true);
  assert.equal(innerTakes([box(0)], "up"), false, "at its top the chat moves");
  assert.equal(innerTakes([box(0)], "down"), true);
  assert.equal(innerTakes([box(200)], "down"), false);
});

// ---- the place of the reader -----------------------------------------------

/** A block with a height or with blocks in it, laid out one below the other. */
class Part {
  children: Part[];
  parent: Part | null = null;
  names: string[];
  own: number;
  constructor(names: string, inside: number | Part[]) {
    this.names = names.split(" ");
    this.children = typeof inside === "number" ? [] : inside;
    this.own = typeof inside === "number" ? inside : 0;
  }
  get classList(): Block["classList"] {
    return { contains: (name) => this.names.includes(name), item: (index) => this.names[index] ?? null };
  }
  get height(): number {
    return this.children.length === 0 ? this.own : this.children.reduce((sum, child) => sum + child.height, 0);
  }
  get root(): Part {
    return this.parent === null ? this : this.parent.root;
  }
  get isConnected(): boolean {
    return this.root instanceof FakeLog;
  }
  get y(): number {
    if (this.parent === null) {
      return 0;
    }
    const before = this.parent.children.slice(0, this.parent.children.indexOf(this));
    return this.parent.y + before.reduce((sum, child) => sum + child.height, 0);
  }
  getBoundingClientRect(): { top: number; bottom: number } {
    if (!this.isConnected) {
      return { top: 0, bottom: 0 };
    }
    const top = 60 + this.y - (this.root as FakeLog).scrollTop;
    return { top, bottom: top + this.height };
  }
}

class FakeLog extends Part {
  scrollTop = 0;
  constructor(children: Part[]) {
    super("chat", children);
    this.set(children);
  }
  set(children: Part[]): void {
    const adopt = (part: Part, parent: Part | null): void => {
      part.parent = parent;
      part.children.forEach((child) => adopt(child, part));
    };
    this.children.forEach((child) => adopt(child, null));
    this.children = children;
    children.forEach((child) => adopt(child, this));
  }
  override getBoundingClientRect(): { top: number; bottom: number } {
    return { top: 60, bottom: 460 };
  }
}

const turn = (steps: number, answer: Part): Part => new Part("turn", [new Part("message message--user", 40), new Part("work", steps), answer]);
const answerOf = (): Part => new Part("answer", [new Part("p", 100), new Part("p", 100), new Part("p", 300)]);
const place = (log: FakeLog, scrolls: (block: Block) => boolean = () => false): ReturnType<typeof placeOf> => placeOf(log as unknown as Log, scrolls);
const shift = (log: FakeLog, from: ReturnType<typeof placeOf>): number => shiftOf(log as unknown as Log, from);

test("place: older messages above move the content, whatever the button for them does", () => {
  const older = new Part("chat__older", 44);
  const first = turn(200, answerOf());
  const log = new FakeLog([older, first]);
  const at = place(log);
  assert.equal(at.blocks[0]?.block, first as unknown as Block, "not the button");
  log.set([older, turn(100, answerOf()), first]);
  assert.equal(shift(log, at), 640);
  log.set([turn(100, answerOf()), first]);
  assert.equal(shift(log, at), 596);
});

test("place: steps that fold above the answer move it, also when the reader scrolled since", () => {
  const work = new Part("work", 400);
  const log = new FakeLog([new Part("turn", [work, answerOf()])]);
  log.scrollTop = 550;
  const at = place(log);
  assert.equal(at.blocks.length, 3, "the turn, the answer and its paragraph");
  log.scrollTop = 530;
  work.own = 30;
  assert.equal(shift(log, at), -370);
  // What comes below moves nothing.
  log.set([...log.children, turn(10, answerOf())]);
  assert.equal(shift(log, at), -370);
});

test("place: a turn that is drawn anew when it ends is found again", () => {
  const log = new FakeLog([turn(50, answerOf()), turn(400, answerOf())]);
  log.scrollTop = 590 + 40 + 400 + 150;
  const at = place(log);
  log.set([log.children[0] as Part, turn(30, answerOf())]);
  assert.equal(shift(log, at), -370);
  // Only the text of the answer is new.
  const again = place(log);
  const last = log.children[1] as Part;
  log.set([log.children[0] as Part, new Part("turn", [])]);
  last.children[2] = answerOf();
  log.set([log.children[0] as Part, last]);
  assert.equal(shift(log, again), 0);
  // Nothing of it is left.
  log.set([]);
  assert.equal(shift(log, again), 0);
});

test("place: what moves inside a scroller of its own does not count", () => {
  const output = new Part("output", [new Part("line", 500)]);
  const log = new FakeLog([new Part("turn", [output])]);
  log.scrollTop = 100;
  assert.equal(place(log, (block) => block === (output as unknown as Block)).blocks.length, 2);
  assert.equal(place(log).blocks.length, 3);
});

test("place: the new position, also after the browser moved the page itself", () => {
  const state: FollowState = { following: false, held: false, top: 500, end: 600 };
  assert.equal(keptTop(state, { top: 500, view: 400, height: 1300 }, 300), 800);
  assert.equal(keptTop(state, { top: 480, view: 400, height: 1300 }, 300), 780, "the reader moved on");
  // 370 less above: the end is at 230, and the browser went there from 500.
  assert.equal(keptTop(state, { top: 230, view: 400, height: 630 }, -370), 130);
  assert.equal(keptTop(state, { top: 500, view: 400, height: 1000 }, -900), 0);
});

test("the chat has one place for scrolling, and nothing in it is smooth", () => {
  const read = (path: string): string => readFileSync(new URL(`../src/${path}`, import.meta.url), "utf8");
  const chat = read("components/ChatView.tsx");
  assert.match(chat, /ref=\{logRef\}/);
  assert.equal(/scrollTop|scrollIntoView|onScroll/.test(chat), false);
  assert.match(read("styles/chat.css"), /\n\.chat \{[^}]*overflow-anchor: none;/);
  assert.equal(/smooth/.test(read("useFollow.ts") + read("styles/chat.css")), false);
});
