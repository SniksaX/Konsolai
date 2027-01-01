// A very small DOM for react-dom/client in Node: enough to mount a component,
// call its handlers and read its text. Only for mounted.test.tsx.
type Listener = (event: any) => void;

class FakeNode {
  childNodes: FakeNode[] = [];
  parentNode: FakeNode | null = null;
  ownerDocument: any = null;
  nodeValue: string | null = null;
  listeners = new Map<string, Set<Listener>>();
  nodeType: number;
  nodeName: string;
  constructor(nodeType: number, nodeName: string) {
    this.nodeType = nodeType;
    this.nodeName = nodeName;
  }
  get firstChild() { return this.childNodes[0] ?? null; }
  get lastChild() { return this.childNodes.at(-1) ?? null; }
  get nextSibling(): FakeNode | null { const all = this.parentNode?.childNodes ?? []; return all[all.indexOf(this) + 1] ?? null; }
  get parentElement() { return this.parentNode; }
  get isConnected(): boolean { return this.nodeType === 9 || (this.parentNode?.isConnected ?? false); }
  get data() { return this.nodeValue; }
  set data(value) { this.nodeValue = value; }
  appendChild(child: FakeNode) { return this.insertBefore(child, null); }
  insertBefore(child: FakeNode, before: FakeNode | null) {
    child.parentNode?.removeChild(child);
    const at = before === null ? this.childNodes.length : this.childNodes.indexOf(before);
    this.childNodes.splice(at, 0, child);
    child.parentNode = this;
    return child;
  }
  removeChild(child: FakeNode) {
    this.childNodes.splice(this.childNodes.indexOf(child), 1);
    child.parentNode = null;
    const doc = this.ownerDocument ?? this;
    if (doc.activeElement !== undefined && child.contains(doc.activeElement)) doc.activeElement = doc.body;
    return child;
  }
  contains(other: FakeNode | null): boolean { for (let at = other; at !== null; at = at.parentNode) if (at === this) return true; return false; }
  get textContent(): string { return this.nodeType === 3 ? (this.nodeValue ?? "") : this.childNodes.map((one) => one.textContent).join(""); }
  set textContent(text: string) {
    if (this.nodeType === 3) { this.nodeValue = text; return; }
    this.childNodes = [];
    if (text !== "") this.appendChild(document.createTextNode(text) as never);
  }
  addEventListener(type: string, run: Listener) { if (!this.listeners.has(type)) this.listeners.set(type, new Set()); this.listeners.get(type)!.add(run); }
  removeEventListener(type: string, run: Listener) { this.listeners.get(type)?.delete(run); }
  fire(type: string, event: any) { for (const run of [...(this.listeners.get(type) ?? [])]) run(event); }
}

class FakeElement extends FakeNode {
  attributes = new Map<string, string>();
  namespaceURI = "http://www.w3.org/1999/xhtml";
  style: any = { setProperty: () => undefined };
  scrollTop = 0; scrollHeight = 0; clientHeight = 0; offsetWidth = 0; offsetHeight = 0;
  constructor(tag: string) { super(1, tag.toUpperCase()); }
  get tagName() { return this.nodeName; }
  setAttribute(name: string, value: string) { this.attributes.set(name, String(value)); }
  getAttribute(name: string) { return this.attributes.get(name) ?? null; }
  hasAttribute(name: string) { return this.attributes.has(name); }
  removeAttribute(name: string) { this.attributes.delete(name); }
  getBoundingClientRect() { return { left: 0, top: 0, right: 0, bottom: 0, width: 0, height: 0 }; }
  focus() { this.ownerDocument.activeElement = this; }
  blur() { this.ownerDocument.activeElement = this.ownerDocument.body; }
  setSelectionRange() { /* no text cursor here */ }
  matches(selector: string): boolean {
    return selector.split(",").some((part) => {
      const one = part.trim().replace(/:not\([^)]*\)/g, "");
      const tag = /^[a-z]+/i.exec(one)?.[0];
      const attrs = [...one.matchAll(/\[([\w-]+)(?:(\^?)="([^"]*)")?\]/g)];
      const cls = /\.([\w-]+)/.exec(one)?.[1];
      return (tag === undefined || this.nodeName === tag.toUpperCase()) &&
        attrs.every(([, name, begins, value]) => value === undefined ? this.hasAttribute(name!) : begins === "^" ? (this.getAttribute(name!) ?? "").startsWith(value) : this.getAttribute(name!) === value) &&
        (cls === undefined || (this.getAttribute("class") ?? "").split(" ").includes(cls));
    });
  }
  closest(selector: string): FakeElement | null { for (let at: FakeNode | null = this; at !== null; at = at.parentNode) if (at instanceof FakeElement && at.matches(selector)) return at; return null; }
  querySelectorAll(selector: string): FakeElement[] { return all(this).filter((one) => one.matches(selector)); }
  querySelector(selector: string) { return this.querySelectorAll(selector)[0] ?? null; }
}

function all(root: FakeNode): FakeElement[] {
  return root.childNodes.flatMap((one) => (one instanceof FakeElement ? [one, ...all(one)] : []));
}

class FakeDocument extends FakeNode {
  documentElement: FakeElement; body: FakeElement; activeElement: any = null; defaultView: any = globalThis; visibilityState = "visible";
  constructor() {
    super(9, "#document");
    this.documentElement = this.createElement("html"); this.body = this.createElement("body");
    this.appendChild(this.documentElement); this.documentElement.appendChild(this.body); this.activeElement = this.body;
  }
  own<T extends FakeNode>(node: T): T { node.ownerDocument = this; return node; }
  createElement(tag: string) { return this.own(new FakeElement(tag)); }
  createElementNS(space: string, tag: string) { const one = this.createElement(tag); one.namespaceURI = space; return one; }
  createTextNode(text: string) { const one = this.own(new FakeNode(3, "#text")); one.nodeValue = text; return one; }
  createComment(text: string) { const one = this.own(new FakeNode(8, "#comment")); one.nodeValue = text; return one; }
  querySelector(selector: string) { return all(this).find((one) => one.matches(selector)) ?? null; }
  getElementById(id: string) { return this.querySelector(`[id="${id}"]`); }
}

const doc = new FakeDocument();
const hub = new FakeNode(1, "window");
Object.assign(globalThis, {
  document: doc, window: globalThis, Node: FakeNode, Element: FakeElement, HTMLElement: FakeElement, HTMLIFrameElement: class {}, HTMLInputElement: class {}, HTMLTextAreaElement: class {},
  addEventListener: hub.addEventListener.bind(hub), removeEventListener: hub.removeEventListener.bind(hub), innerWidth: 1440, innerHeight: 900,
  requestAnimationFrame: (run: () => void) => setTimeout(run, 0), getSelection: () => null, matchMedia: () => ({ matches: false, addEventListener: () => undefined, removeEventListener: () => undefined }),
});

export const page = doc;
/** React works in short pieces, one for each round. A busy machine needs many of them. */
export const tick = async (ms = 5): Promise<void> => {
  await new Promise((done) => setTimeout(done, ms));
  for (let round = 0; round < 100; round += 1) await new Promise((done) => setImmediate(done));
};
/** The handlers that React gave a node. */
export function on(node: any): any { return node[Object.keys(node).find((key) => key.startsWith("__reactProps$"))!]; }
export function find(selector: string, text = ""): any {
  const one = all(doc).find((node) => node.matches(selector) && node.textContent.includes(text));
  if (one === undefined) throw new Error(`nothing fits ${selector} with "${text}" in: ${doc.body.textContent}`);
  return one;
}
export function has(selector: string, text = ""): boolean { return all(doc).some((node) => node.matches(selector) && node.textContent.includes(text)); }
export async function type(node: any, value: string): Promise<void> { on(node).onChange({ target: { value } }); await tick(); }
export async function click(node: any): Promise<void> { node.focus(); on(node).onClick?.({ preventDefault: () => undefined, stopPropagation: () => undefined }); await tick(); }
