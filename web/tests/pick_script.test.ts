// The script that Konsolai puts into the app: which element a point means, what
// it is called, what is around it, and whether the app is a production build.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import vm from "node:vm";

type Box = readonly [left: number, top: number, width: number, height: number];
type Fiber = { readonly type: unknown; return: Fiber | null; _debugOwner?: Fiber | null };

/** As much of an element as the script asks for. */
class El {
  parentElement: El | null = null;
  readonly children: El[] = [];
  readonly childNodes: unknown[] = [];
  readonly isConnected = true;
  readonly shadowRoot = null;
  readonly tag: string;
  readonly box: Box;
  readonly attributes: Readonly<Record<string, string>>;
  readonly words: string;
  constructor(tag: string, box: Box, attributes: Readonly<Record<string, string>> = {}, inside: readonly (El | string)[] = []) {
    [this.tag, this.box, this.attributes] = [tag, box, attributes];
    this.words = inside.filter((part) => typeof part === "string").join(" ");
    for (const part of inside) {
      if (typeof part !== "string") {
        part.parentElement = this;
        this.children.push(part);
      }
    }
  }
  get tagName(): string {
    return this.tag === "svg" || this.tag === "path" ? this.tag : this.tag.toUpperCase();
  }
  get id(): string {
    return this.attributes["id"] ?? "";
  }
  get classList(): readonly string[] {
    return (this.attributes["class"] ?? "").split(" ").filter(Boolean);
  }
  get childElementCount(): number {
    return this.children.length;
  }
  getAttribute(name: string): string | null {
    return this.attributes[name] ?? null;
  }
  hasAttribute(name: string): boolean {
    return name in this.attributes;
  }
  matches(selector: string): boolean {
    return selector.split(",").some((part) => part === this.tag || part === `[role=${this.attributes["role"]}]`);
  }
  closest(selector: string): El | null {
    return this.matches(selector) ? this : (this.parentElement?.closest(selector) ?? null);
  }
  contains(other: El | null): boolean {
    return other !== null && (other === this || this.contains(other.parentElement));
  }
  getBoundingClientRect() {
    const [left, top, width, height] = this.box;
    return { left, top, width, height, right: left + width, bottom: top + height };
  }
  get all(): El[] {
    return [this, ...this.children.flatMap((child) => child.all)];
  }
}
class Svg extends El {}

type Answer = Record<string, unknown> & { readonly names?: readonly string[] };

/** The app with this content; ask sends a question of Konsolai's page. */
function app(content: readonly El[], scripts: readonly string[] = []): (question: Record<string, unknown>) => Answer {
  const body = new El("body", [0, 0, 1000, 1000], {}, content);
  let hear: (event: unknown) => void = () => undefined;
  let said: Answer = {};
  const parent = { postMessage: (answer: Answer) => void (said = JSON.parse(JSON.stringify(answer)) as Answer) };
  const hit = (at: El, x: number, y: number): El | null => {
    const { left, top, right, bottom } = at.getBoundingClientRect();
    return x < left || x >= right || y < top || y >= bottom ? null : (at.children.map((child) => hit(child, x, y)).filter((found) => found !== null).at(-1) ?? at);
  };
  const document = {
    body, documentElement: null, scripts: scripts.map((src) => ({ src })),
    getElementsByTagName: () => body.all,
    elementFromPoint: (x: number, y: number) => hit(body, x, y),
    createTreeWalker: (root: El) => {
      const list = root.all.filter((element) => element.words.length > 0).map((element) => ({ data: element.words, parentElement: element }));
      let at = -1;
      return { nextNode: () => (at += 1) < list.length, get currentNode() { return list[at]; } };
    },
  };
  Object.defineProperty(El.prototype, "innerHTML", { configurable: true, set: () => undefined, get: () => "" });
  Object.defineProperty(El.prototype, "outerHTML", { configurable: true, set: () => undefined, get: () => "" });
  const context: Record<string, unknown> = {
    document, Document: class {}, Element: El, SVGElement: Svg, NodeFilter: { SHOW_TEXT: 4 }, CSS: { escape: (text: string) => text },
    location: { href: "http://app.test/", origin: "http://app.test" }, getComputedStyle: () => ({ visibility: "visible" }),
    addEventListener: (_: string, run: (event: unknown) => void) => void (hear = run), parent,
  };
  context["window"] = context;
  vm.runInNewContext(readFileSync("../internal/design/pick.js", "utf8"), context);
  return (question) => {
    said = {};
    hear({ origin: "KONSOLAI_PAGE", source: parent, data: { id: 1, ...question }, stopImmediatePropagation: () => undefined });
    return said;
  };
}

/** React wrote these elements: each with the component that it is the outermost element of. */
function react(element: El, component: string, dev: boolean, around: Fiber | null = null): void {
  const own: Fiber | null = component.length === 0 ? around : { type: Object.defineProperty(() => undefined, "name", { value: component }), return: around };
  Object.assign(element, { __reactFiber$x: { type: element.tag, return: own, ...(dev ? { _debugOwner: own } : {}) } });
}

const icon = (): El => new Svg("svg", [20, 110, 16, 16], {}, [new Svg("path", [20, 110, 16, 16])]);
const side = () => {
  const label = new El("span", [40, 110, 60, 16], {}, ["Dashboard"]);
  const link = new El("button", [10, 100, 180, 36], { class: "nav-item is-active" }, [icon(), label, new El("kbd", [160, 110, 12, 16], {}, ["D"])]);
  const other = new El("button", [10, 140, 180, 36], { class: "nav-item" }, [new El("span", [40, 150, 60, 16], {}, ["Tasks"])]);
  const nav = new El("nav", [10, 100, 180, 80], { "aria-label": "Views" }, [link, other]);
  const all = new El("aside", [0, 0, 200, 900], { class: "flex p-4 side-bar" }, [new El("h1", [10, 10, 100, 30], {}, ["Shop"]), nav]);
  return { all, nav, link, label };
};
const at = (x: number, y: number) => ({ konsolai: "at", x, y, whole: true });

test("the smallest useful element is picked, not what is around it", () => {
  const ask = app([side().all]);
  for (const [x, y, name, tag, why] of [
    [50, 115, "Dashboard", "button", "the text of a button is the button"],
    [25, 115, "svg", "svg", "an icon beside a text is its own element, whole"],
    [100, 137, "Dashboard", "button", "between two buttons the closer one is meant"],
    [50, 20, "Shop", "h1", "a title"],
    [100, 700, "Side bar", "aside", "far from everything it is what is around"],
  ] as const) {
    const answer = ask(at(x, y));
    assert.deepEqual([answer["name"], answer["tag"]], [name, tag], why);
  }
});

test("the name is short: a component, a label or a class, never all of the text", () => {
  const { all, nav } = side();
  const ask = app([all]);
  assert.deepEqual(ask(at(50, 115)).names, ["Dashboard", "Views", "Side bar"]);
  assert.equal(ask({ konsolai: "up", up: 1, whole: true })["name"], "Views");
  assert.equal(ask({ konsolai: "up", up: 9, whole: true })["konsolai"], "none");
  react(all, "Sidebar", true);
  react(nav, "", true);
  const long = new El("p", [300, 0, 300, 40], {}, ["A sentence that is much longer than any name can be, so it is cut."]);
  const again = app([all, long]);
  assert.deepEqual(again(at(50, 115)).names, ["Dashboard", "Views", "Sidebar"]);
  assert.equal(String(again(at(310, 10))["name"]).length, 40);
});

test("a parent is picked from the last pick, also when the mouse moved on", () => {
  const ask = app([side().all]);
  ask(at(50, 115));
  ask({ konsolai: "at", x: 50, y: 20 });
  const views = ask({ konsolai: "up", up: 1, whole: true });
  assert.deepEqual([views["tag"], views["box"], views.names], ["nav", [10, 100, 180, 80], ["Dashboard", "Views", "Side bar"]]);
});

test("a production build says so", () => {
  const about = { konsolai: "about" };
  const page = (dev: boolean | null, scripts: readonly string[]): unknown => {
    const { all } = side();
    if (dev !== null) {
      react(all, "Sidebar", dev);
    }
    return app([all], scripts)(about)["built"];
  };
  assert.equal(page(true, []), false);
  assert.equal(page(false, []), true);
  assert.equal(page(null, ["http://app.test/assets/index-B4x9Zk2Q.js"]), true);
  assert.equal(page(null, ["http://app.test/@vite/client", "http://app.test/src/main.js"]), false);
  assert.equal(page(null, ["http://app.test/main.js"]), false);
  assert.equal(page(null, []), false);
});

test("the page that a build fills is not named as the source", () => {
  const { all } = side();
  react(all, "Sidebar", false);
  const root = new El("div", [0, 0, 1000, 1000], { id: "root", "data-konsolai-tag": "4" }, [all]);
  assert.deepEqual(app([root])(at(100, 700))["clues"], []);
  const plain = new El("div", [0, 0, 1000, 1000], { "data-konsolai-tag": "4" }, [new El("p", [0, 0, 900, 40], { "data-konsolai-tag": "5" }, ["Hello"])]);
  assert.deepEqual((app([plain])(at(10, 10))["clues"] as { tag: number }[]).map((clue) => clue.tag), [5, 4]);
});

test("only Konsolai's page is answered", () => {
  let hear: (event: unknown) => void = () => undefined;
  const parent = { postMessage: () => assert.fail("it answered") };
  const context: Record<string, unknown> = { document: {}, Document: class {}, Element: El, addEventListener: (_: string, run: typeof hear) => void (hear = run), parent };
  context["window"] = context;
  vm.runInNewContext(readFileSync("../internal/design/pick.js", "utf8"), context);
  hear({ origin: "http://evil.test", source: parent, data: { konsolai: "about", id: 1 } });
  hear({ origin: "KONSOLAI_PAGE", source: {}, data: { konsolai: "about", id: 1 } });
});
