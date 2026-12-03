// WEB-24 F11: attention visuals, favicon/title and the ding preference/player.

import test from "node:test";
import assert from "node:assert/strict";

import {
  attentionVisual,
  BASE_FAVICON_HREF,
  createDingPlayer,
  DING_STORAGE_KEY,
  faviconHref,
  readDingEnabled,
  resolveAttentionPalette,
  shouldDing,
  titleWithPrefix,
  writeDingEnabled,
} from "../src/attention.ts";
import type { AttentionInput, AttentionPalette } from "../src/attention.ts";

// WEB-27 P5: colours are supplied by the theme palette, never hard-coded.
const PALETTE: AttentionPalette = {
  question: "palette-warn",
  error: "palette-bad",
  working: "palette-ok",
  ink: "palette-ink",
};
const INPUT = { questionWaiting: false, failed: false, connectionLost: false, working: false } as const;
function visual(input: AttentionInput) {
  return attentionVisual(input, PALETTE);
}
import type { AudioContextLike } from "../src/attention.ts";

test("F11 the attention state maps to one palette color and title prefix", () => {
  assert.deepEqual(visual(INPUT), {
    tone: "idle",
    color: null,
    titlePrefix: "",
    label: "idle",
  });
  assert.equal(visual({ ...INPUT, questionWaiting: true, working: true }).tone, "question");
  assert.equal(visual({ ...INPUT, questionWaiting: true, failed: true, working: true }).tone, "error");
  assert.equal(visual({ ...INPUT, connectionLost: true, working: true }).tone, "error");
  assert.equal(visual({ ...INPUT, working: true }).tone, "working");
  assert.equal(visual({ ...INPUT, questionWaiting: true }).color, PALETTE.question);
  assert.equal(visual({ ...INPUT, failed: true }).color, PALETTE.error);
  assert.equal(visual({ ...INPUT, working: true }).color, PALETTE.working);
  // Title carries the prefix only while something needs attention.
  const idle = visual(INPUT);
  const question = visual({ ...INPUT, questionWaiting: true });
  assert.equal(titleWithPrefix(idle.titlePrefix, "Fix the retry"), "Fix the retry");
  assert.equal(titleWithPrefix(question.titlePrefix, "Fix the retry"), "● Fix the retry");
  assert.equal(titleWithPrefix(question.titlePrefix, "   "), "● Konsolai");
});

test("F11 the favicon is the served icon when idle, a palette-coloured badge otherwise", () => {
  const idle = visual(INPUT);
  assert.equal(faviconHref(idle, PALETTE), BASE_FAVICON_HREF);
  const question = visual({ ...INPUT, questionWaiting: true });
  const error = visual({ ...INPUT, failed: true });
  const working = visual({ ...INPUT, working: true });
  for (const [state, color] of [
    [question, PALETTE.question],
    [error, PALETTE.error],
    [working, PALETTE.working],
  ] as const) {
    const href = faviconHref(state, PALETTE);
    assert.match(href, /^data:image\/svg\+xml,/);
    const decoded = decodeURIComponent(href);
    assert.match(decoded, new RegExp(`fill="${color}"`));
    assert.match(decoded, new RegExp(`fill="${PALETTE.ink}"`));
  }
  // WEB-27 P5: the badge carries the shared Konsolai pixel prompt mark.
  assert.match(decodeURIComponent(faviconHref(question, PALETTE)), /id="konsolai-prompt"/);
  assert.match(decodeURIComponent(faviconHref(error, PALETTE)), /data-mark="konsolai-prompt"/);
  assert.equal((decodeURIComponent(faviconHref(question, PALETTE)).match(/<rect/g) ?? []).length >= 8, true);
});

test("WEB-27 P5 resolveAttentionPalette is CSS-variable driven and changes badge colours", () => {
  const variables: Record<string, string> = {
    "--warn": " css-warn ",
    "--bad": "css-bad",
    "--ok": "css-ok",
    "--bg": "css-ink",
  };
  const palette = resolveAttentionPalette((name) => variables[name]);
  assert.deepEqual(palette, { question: "css-warn", error: "css-bad", working: "css-ok", ink: "css-ink" });
  // Missing variables fall back to currentColor (never a literal colour).
  const empty = resolveAttentionPalette(() => "");
  assert.deepEqual(empty, { question: "currentColor", error: "currentColor", working: "currentColor", ink: "currentColor" });
  // A different palette changes the badge colour and the ink.
  const other = resolveAttentionPalette((name) => ({ "--warn": "other-warn", "--bad": "other-bad", "--ok": "other-ok", "--bg": "other-ink" })[name]);
  const before = decodeURIComponent(faviconHref(attentionVisual({ ...INPUT, questionWaiting: true }, palette), palette));
  const after = decodeURIComponent(faviconHref(attentionVisual({ ...INPUT, questionWaiting: true }, other), other));
  assert.match(before, /fill="css-warn"/);
  assert.match(before, /fill="css-ink"/);
  assert.match(after, /fill="other-warn"/);
  assert.match(after, /fill="other-ink"/);
  assert.notEqual(before, after);
  assert.match(before, /id="konsolai-prompt"/);
  assert.match(after, /id="konsolai-prompt"/);
});

test("F11 the ding plays once per question id and respects the saved switch", () => {
  assert.equal(shouldDing("q1", null, true), true);
  assert.equal(shouldDing("q1", "q1", true), false);
  assert.equal(shouldDing("q2", "q1", true), true);
  assert.equal(shouldDing("q1", null, false), false);
  assert.equal(shouldDing(null, null, true), false);
  assert.equal(shouldDing("", null, true), false);

  const values = new Map<string, string>();
  const storage = {
    getItem: (key: string) => values.get(key) ?? null,
    setItem: (key: string, value: string) => {
      values.set(key, value);
    },
  };
  assert.equal(readDingEnabled(storage), true, "on by default");
  writeDingEnabled(storage, false);
  assert.equal(values.get(DING_STORAGE_KEY), "off");
  assert.equal(readDingEnabled(storage), false);
  writeDingEnabled(storage, true);
  assert.equal(readDingEnabled(storage), true);
  assert.equal(readDingEnabled(null), true);
  const broken = {
    getItem: () => {
      throw new Error("blocked");
    },
    setItem: () => {
      throw new Error("blocked");
    },
  };
  assert.equal(readDingEnabled(broken), true);
  writeDingEnabled(broken, false); // must not throw
});

function fakeContext(): { context: AudioContextLike; events: string[]; setState: (state: string) => void } {
  const events: string[] = [];
  let state = "suspended";
  const context: AudioContextLike = {
    get state() {
      return state;
    },
    currentTime: 10,
    destination: { id: "destination" },
    async resume() {
      events.push("resume");
      state = "running";
    },
    createOscillator() {
      events.push("oscillator");
      return {
        type: "sine",
        frequency: { setValueAtTime: (value: number) => events.push(`freq:${value}`) },
        connect: () => undefined,
        start: (at: number) => events.push(`start:${at}`),
        stop: (at: number) => events.push(`stop:${at}`),
      };
    },
    createGain() {
      events.push("gain");
      return {
        gain: {
          setValueAtTime: () => undefined,
          exponentialRampToValueAtTime: () => undefined,
        },
        connect: () => undefined,
      };
    },
  };
  return {
    context,
    events,
    setState: (next: string) => {
      state = next;
    },
  };
}

test("F11 the player waits for a gesture, queues one tone and never throws", async () => {
  const fake = fakeContext();
  const player = createDingPlayer(() => fake.context);
  // Before the gesture there is no tone; the request is queued.
  assert.equal(player.play("question"), false);
  assert.equal(fake.events.includes("oscillator"), false);
  assert.equal(await player.unlock(), true);
  assert.equal(fake.events.includes("resume"), true);
  assert.equal(fake.events.filter((event) => event === "oscillator").length, 1, "the queued tone plays on unlock");
  // After unlock a tone plays immediately.
  assert.equal(player.play("error"), true);
  assert.equal(fake.events.filter((event) => event === "oscillator").length, 2);
  assert.equal(fake.events.some((event) => event === "freq:320"), true);
  // A missing/failed context never throws at the page.
  const broken = createDingPlayer(() => {
    throw new Error("no audio");
  });
  assert.equal(broken.play("question"), false);
  assert.equal(await broken.unlock(), false);
});
