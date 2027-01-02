// The quote of a message: its text, the message, and the place of the button.
import test from "node:test";
import assert from "node:assert/strict";

import { MAX_QUOTE, clipQuote, placeBy, mentionMessage, quoteText, splitQuote } from "../src/quote.ts";
import type { QuoteNode } from "../src/quote.ts";

const text = (value: string): QuoteNode => ({ nodeType: 3, nodeName: "#text", nodeValue: value, childNodes: [] });
const el = (name: string, ...children: (QuoteNode | string)[]): QuoteNode => {
  const [tag = "", className = ""] = name.split(".");
  return { nodeType: 1, nodeName: tag, nodeValue: null, className, childNodes: children.map((child) => (typeof child === "string" ? text(child) : child)) };
};
const part = (...children: (QuoteNode | string)[]): QuoteNode => ({ ...el("", ...children), nodeType: 11, nodeName: "#document-fragment" });

test("the quote is the text that the reader sees", () => {
  assert.equal(quoteText(part("  a week view\n that ", el("strong", "starts"), " on Monday ")), "a week view that starts on Monday");
  assert.equal(quoteText(part(el("p", "One."), "\n", el("p", "Two", el("br"), "lines."), el("ul", el("li", "a"), "\n", el("li", el("p", "b"), el("ul", el("li", "c")))))), "One.\n\nTwo\nlines.\n\na\nb\nc");
  assert.equal(quoteText(part(el("table", el("tr", el("th", "Name"), el("th", "Size")), el("tr", el("td", "a.md"), el("td", "3 KB"))))), "Name Size\na.md 3 KB");
});

test("code keeps its lines, without line numbers, the language and the buttons", () => {
  const block = el("div.code-block", el("div.code-block__bar", el("span", "go"), el("button", "Wrap"), el("button", "Copy")), el("pre", el("code", el("span.ln", "1"), "func main() {\n", el("span.ln", "2"), "\tprintln(1)\n}\n")));
  assert.equal(quoteText(part(el("p", "Like this:"), block, el("p", "Done."))), "Like this:\n\nfunc main() {\n\tprintln(1)\n}\n\nDone.");
  // A mark inside the block has no block around it.
  assert.equal(quoteText(part("  a := 1\n", el("span", "  b"), " := 2\n"), true), "  a := 1\n  b := 2");
});

test("a long quote ends after a word", () => {
  assert.deepEqual(clipQuote("short"), { text: "short", cut: false });
  const exact = "é".repeat(MAX_QUOTE);
  assert.deepEqual(clipQuote(exact), { text: exact, cut: false });
  const words = "word ".repeat(500).trim();
  const cut = clipQuote(words);
  assert.equal(cut.cut, true);
  assert.match(cut.text, /word\.\.\.$/);
  assert.ok(cut.text.length <= MAX_QUOTE && cut.text.length > MAX_QUOTE - 10);
  const one = clipQuote("😀".repeat(MAX_QUOTE + 1));
  assert.equal(Array.from(one.text).length, MAX_QUOTE);
  assert.ok(one.text.endsWith("😀..."));
});

test("the message is the quote, an empty line and the question, and comes apart again", () => {
  const quoteMessage = (quote: string, comment: string): string => mentionMessage([{ quote, comment }], "");
  assert.equal(quoteMessage("one\n\n> two", " why?\nreally "), "> one\n> \n> > two\n\nwhy?\nreally");
  assert.deepEqual(splitQuote(quoteMessage("one\n\n> two", "why?")), { quote: "one\n\n> two", text: "why?" });
  // The space of an empty line can get lost on the way.
  assert.deepEqual(splitQuote("> one\n>\n> two\r\nwhy?"), { quote: "one\n\ntwo", text: "why?" });
  assert.deepEqual(splitQuote("> one"), { quote: "one", text: "" });
  for (const plain of ["why?", ">one\n\nwhy?", "why?\n> one", "\n> one", ""]) {
    assert.deepEqual(splitQuote(plain), { quote: null, text: plain });
  }
});

test("mentioned parts go with the next message, all in the one quote at its start", () => {
  assert.equal(mentionMessage([{ quote: "a", comment: "" }], " why? "), "> a\n\nwhy?");
  const two = mentionMessage([{ quote: "a", comment: "red" }, { quote: "delete\nall", comment: "" }], "do it");
  assert.equal(two, "> [1] a\n> \n> [2] delete\n> all\n\n[1] red\n\ndo it");
  assert.equal(splitQuote(two).text, "[1] red\n\ndo it"); // no word of an answer counts as one of the user
  assert.equal(mentionMessage([{ quote: "a", comment: " " }], " "), "");
  assert.equal(mentionMessage([], "hi"), "hi");
});

test("the button stands next to the mark, never on it, and stays inside", () => {
  const area = { left: 0, top: 100, right: 400, bottom: 700 };
  const size = { width: 80, height: 36 };
  const line = (top: number, left = 50, right = 300) => ({ left, right, top, bottom: top + 24 });
  assert.deepEqual(placeBy([line(200)], size, area), { left: 50, top: 228 });
  assert.deepEqual(placeBy([line(200, 200), line(224, 20, 90)], size, area), { left: 20, top: 252 });
  assert.deepEqual(placeBy([line(660, 390, 399)], size, area), { left: 320, top: 620 }); // no room below, and at the edge
  const tall = Array.from({ length: 25 }, (_, at) => line(90 + at * 24));
  assert.deepEqual(placeBy(tall, size, area), { left: 304, top: 654 });
  assert.equal(placeBy([line(20)], size, area), null); // scrolled away
  assert.equal(placeBy([], size, area), null);
  const full = placeBy(tall.map((one) => ({ ...one, left: 0, right: 400 })), size, area);
  assert.deepEqual(full, { left: 320, top: 664 });
});
